package system

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestProcessSelectionKeepsGlobalRankingWithBoundedStorage(t *testing.T) {
	var input strings.Builder
	for i := range 1000 {
		fmt.Fprintf(&input, "%d 1 0.1 /usr/bin/background-%d\n", 1000+i, i)
	}
	input.WriteString("70 10 1 last\n30 50 2 beta\n90 250 3 /Applications/Editor.app/Contents/MacOS/Editor\n20 50 2 alpha\n60 20 1 echo\n10 50 2 alpha\n50 30 1 delta\n40 40 1 gamma\n")
	input.WriteString("-1 999 1 invalid\n1 NaN 1 invalid\n2 +Inf 1 invalid\n3 999 +Inf invalid\n4 999 NaN invalid\n5 -1 1 invalid\n6 999 -1 invalid\nmalformed")
	rows, err := parseProcesses(input.String())
	if err != nil || len(rows) != 8 || cap(rows) != 8 {
		t.Fatalf("selection is not bounded: len=%d cap=%d err=%v", len(rows), cap(rows), err)
	}
	pids := make([]int, len(rows))
	for i, row := range rows {
		pids[i] = row.PID
	}
	if !slices.Equal(pids, []int{90, 10, 20, 30, 40, 50, 60, 70}) {
		t.Fatalf("global CPU/name/PID order changed: %v", pids)
	}
	if rows[0].CPU != 250 || rows[0].AppPath != "/Applications/Editor.app" {
		t.Fatalf("per-core usage or bundle identity lost: %+v", rows[0])
	}
	for _, text := range []string{"1 +Inf 1 invalid", "1 1 +Inf invalid", "1 NaN 1 invalid"} {
		if _, err := parseProcesses(text); err == nil {
			t.Fatalf("non-finite metrics accepted: %q", text)
		}
	}
}

func TestProcessApplicationPaths(t *testing.T) {
	for _, tc := range []struct{ command, want string }{
		{"/Applications/Xcode.app/Contents/MacOS/Xcode", "/Applications/Xcode.app"},
		{"/Applications/Foo  Bar.app/Contents/MacOS/Foo  Bar", "/Applications/Foo  Bar.app"},
		{"/Applications/Browser.app/Contents/Frameworks/Helper.app/Contents/MacOS/Helper", "/Applications/Browser.app"},
		{"/System/Applications/Utilities/Terminal.app/Contents/MacOS/Terminal", "/System/Applications/Utilities/Terminal.app"},
		{"/private/var/folders/translocated/App.app/Contents/MacOS/App", "/private/var/folders/translocated/App.app"},
		{"/Users/demo/not.app/folder/Real.app/Contents/MacOS/App", "/Users/demo/not.app/folder/Real.app"},
		{"/usr/bin/login", ""},
		{"node /Applications/Editor.app/Contents/server.js", ""},
		{"relative.app/Contents/MacOS/App", ""},
		{"/Applications/.app/Contents/MacOS/App", ""},
		{"/Applications/App.app/Contents/", ""},
		{"/Applications/App.app/Contents", ""},
		{"/Applications/App.app/../bin/tool", ""},
		{"/Applications/App.appx/Contents/MacOS/App", ""},
		{"", ""},
	} {
		t.Run(tc.command, func(t *testing.T) {
			if got := processApplicationPath(tc.command); got != tc.want {
				t.Fatalf("processApplicationPath(%q) = %q, want %q", tc.command, got, tc.want)
			}
		})
	}
}

func TestParseProcessesPreservesBundleIdentity(t *testing.T) {
	rows, err := parseProcesses("11 20.5 1.5 /Applications/Foo  Bar.app/Contents/MacOS/Helper\n12 10 2 /Applications/Other.app/Contents/MacOS/Helper\n13 1 0.5 Helper\n")
	if err != nil || len(rows) != 3 {
		t.Fatalf("rows = %+v, err = %v", rows, err)
	}
	if rows[0].Name != "Helper" || rows[0].AppPath != "/Applications/Foo  Bar.app" || rows[1].Name != "Helper" || rows[1].AppPath != "/Applications/Other.app" || rows[2].AppPath != "" {
		t.Fatalf("bundle identity lost for similarly named processes: %+v", rows)
	}
	// PID reuse must resolve from the new executable, not the old process.
	newRows, err := parseProcesses("11 20.5 1.5 /Applications/Other.app/Contents/MacOS/Helper\n")
	if err != nil || newRows[0].AppPath != rows[1].AppPath {
		t.Fatalf("reused PID retained a stale app: %+v, %v", newRows, err)
	}
}

func BenchmarkParseProcessesWithApplicationPaths(b *testing.B) {
	line := "11 20.5 1.5 /Applications/Browser.app/Contents/Frameworks/Browser Helper.app/Contents/MacOS/Browser Helper\n"
	input := strings.Repeat(line, 500)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := parseProcesses(input); err != nil {
			b.Fatal(err)
		}
	}
}
