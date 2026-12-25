package scan

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
)

func TestAppBundlePathKeepsAbsoluteOutermostBundle(t *testing.T) {
	for in, want := range map[string]string{
		"/Applications/Late Editor.app/Contents/MacOS/Late Editor":                      "/Applications/Late Editor.app",
		"/Applications/Editor.app/Contents/Frameworks/Helper.app/Contents/MacOS/Helper": "/Applications/Editor.app",
		"/System/Library/CoreServices/Finder.app/Contents/MacOS/Finder":                 "/System/Library/CoreServices/Finder.app",
		"/usr/libexec/logd": "",
		"Applications/Relative.app/Contents/MacOS/Relative": "",
	} {
		if got := appBundlePath(in); got != want {
			t.Fatalf("appBundlePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRunningBundleIDsPreferUserApplicationsWithinBound(t *testing.T) {
	var lines []string
	for i := range 100 {
		lines = append(lines, fmt.Sprintf("/System/Library/CoreServices/Agent%d.app/Contents/MacOS/Agent%d", i, i))
	}
	lines = append(lines, "/Applications/Editor.app/Contents/MacOS/Editor", "/Applications/Editor.app/Contents/Frameworks/Helper.app/Contents/MacOS/Helper", "/usr/libexec/logd")
	var calls atomic.Int32
	read := func(_ context.Context, bundle string) (string, bool) {
		calls.Add(1)
		return "com.example." + strings.TrimSuffix(bundle[strings.LastIndex(bundle, "/")+1:], ".app"), true
	}
	ids, known := runningBundleIDs(context.Background(), lines, read)
	if _, ok := ids["com.example.Editor"]; !ok || !known || len(ids) != 101 || calls.Load() != 101 {
		t.Fatalf("late application missing or bundles read twice: known=%v ids=%d calls=%d", known, len(ids), calls.Load())
	}
	for i := range maxRunningBundles {
		lines = append(lines, fmt.Sprintf("/System/Library/CoreServices/Late%d.app/Contents/MacOS/Late", i))
	}
	lines = append(lines, "/Applications/Late Editor.app/Contents/MacOS/Late Editor")
	ids, known = runningBundleIDs(context.Background(), lines, read)
	if _, ok := ids["com.example.Late Editor"]; !ok || known || len(ids) != maxRunningBundles {
		t.Fatalf("user application lost to system agents over the bound: known=%v ids=%d", known, len(ids))
	}
}

func TestRunningBundleIDsReportsUnreadableApplications(t *testing.T) {
	lines := []string{"/Applications/Editor.app/Contents/MacOS/Editor", "/Applications/Missing.app/Contents/MacOS/Missing"}
	ids, known := runningBundleIDs(context.Background(), lines, func(_ context.Context, bundle string) (string, bool) {
		if strings.Contains(bundle, "Missing") {
			return "", false
		}
		return "com.example.editor", true
	})
	if _, ok := ids["com.example.editor"]; !ok || known {
		t.Fatalf("partial bundle metadata was treated as complete: ids=%v known=%v", ids, known)
	}
	lookup := &bundleLookup{fn: func(context.Context) (map[string]struct{}, bool, error) { return ids, known, nil }}
	if held, _, err := holdBundle(context.Background(), lookup, "com.example.editor"); err != nil || !held {
		t.Fatalf("a known running app was lost in a partial list: held=%v err=%v", held, err)
	}
}

func TestRunningBundleIDsReportsCanceledCollection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if ids, known := runningBundleIDs(ctx, []string{"/Applications/Editor.app/Contents/MacOS/Editor"}, func(context.Context, string) (string, bool) {
		t.Fatal("read metadata after cancellation")
		return "", false
	}); known || len(ids) != 0 {
		t.Fatalf("canceled collection established completeness: ids=%v known=%v", ids, known)
	}
}

func TestProcessPatternMatchesScriptedToolsByArgument(t *testing.T) {
	cases := []struct {
		names []string
		args  string
		want  bool
	}{
		{[]string{"pip", "pip3"}, "/opt/homebrew/Cellar/python@3.12/Frameworks/Python.framework/Versions/3.12/Resources/Python.app/Contents/MacOS/Python /opt/homebrew/bin/pip3 install requests", true},
		{[]string{"pip", "pip3"}, "python3 -m pip download x", true},
		{[]string{"npm"}, "npm install", true},
		{[]string{"npm"}, "node /usr/local/bin/npm ci", true},
		{[]string{"yarn"}, "node /usr/local/bin/yarn add left-pad", true},
		{[]string{"brew", "brew.rb"}, "/opt/homebrew/Library/Homebrew/vendor/portable-ruby/current/bin/ruby -W1 --disable=gems,rubyopt /opt/homebrew/Library/Homebrew/brew.rb fetch wget", true},
		{[]string{"gradle", "org.gradle.launcher.daemon.bootstrap.GradleDaemon"}, "/usr/bin/java -Xmx512m -cp /Users/u/.gradle/wrapper/dists/gradle-8.5/lib/gradle-launcher-8.5.jar org.gradle.launcher.daemon.bootstrap.GradleDaemon 8.5", true},
		{[]string{"go"}, "/usr/local/go/bin/go build ./...", true},
		{[]string{"Google Chrome", "Google Chrome Helper"}, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", true},
		{[]string{"Google Chrome", "Google Chrome Helper"}, "/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer) --type=renderer", true},
		{[]string{"Google Chrome", "Google Chrome Helper"}, "/tmp/Google ChromeFake", false},
		{[]string{"Code - Insiders", "Electron"}, "/Applications/Visual Studio Code - Insiders.app/Contents/MacOS/Code - Insiders", true},
		{[]string{"Code - Insiders", "Electron"}, "Electron --type=renderer", true},
		{[]string{"Code - Insiders"}, "/Applications/Visual Studio Code.app/Contents/MacOS/Code", false},
		{[]string{"Code - Insiders"}, "/tmp/Code - InsidersFake", false},
		{[]string{"Code - Insiders"}, "Code - InsidersHelper", false},
		{[]string{"Trae CN", "Electron"}, "/Applications/Trae CN.app/Contents/MacOS/Trae CN", true},
		{[]string{"Trae CN", "Electron"}, "Electron --type=renderer", true},
		{[]string{"Trae CN"}, "/Applications/Trae.app/Contents/MacOS/Trae", false},
		{[]string{"Trae CN"}, "/tmp/Trae CNFake", false},
		{[]string{"Trae CN"}, "Trae CNHelper", false},
		{[]string{"Antigravity IDE", "Electron"}, "/Applications/Antigravity IDE.app/Contents/MacOS/Antigravity IDE", true},
		{[]string{"Antigravity IDE"}, "/Applications/Antigravity.app/Contents/MacOS/Antigravity", false},
		{[]string{"Antigravity IDE"}, "/tmp/Antigravity IDEFake", false},
		{[]string{"Antigravity IDE"}, "Antigravity IDEHelper", false},
		{[]string{"VSCodium", "Electron"}, "/Applications/VSCodium.app/Contents/MacOS/VSCodium", true},
		{[]string{"VSCodium"}, "/Applications/Visual Studio Code.app/Contents/MacOS/Code", false},
		{[]string{"VSCodium"}, "/tmp/VSCodiumFake", false},
		{[]string{"GitHub Desktop", "Electron"}, "/Applications/GitHub Desktop.app/Contents/MacOS/GitHub Desktop", true},
		{[]string{"GitHub Desktop", "Electron"}, "Electron --type=renderer", true},
		{[]string{"GitHub Desktop"}, "/Applications/GitHub.app/Contents/MacOS/GitHub", false},
		{[]string{"GitHub Desktop"}, "GitHub", false},
		{[]string{"GitHub Desktop"}, "/tmp/GitHub DesktopFake", false},
		{[]string{"GitHub Desktop"}, "GitHub DesktopHelper", false},
		{[]string{"python3"}, "/usr/local/bin/python3.13 -m pytest", true},
		{[]string{"python3"}, "python3.14 -m mypy", true},
		{[]string{"python3"}, "python3 -m pytest", true},
		{[]string{"python", "python3"}, "/Frameworks/Python.framework/Versions/3.13/Python script.py", true},
		{[]string{"python", "python3"}, "/bin/PythonHelper script.py", false},
		{[]string{"python3"}, "python3.13-config --includes", false},
		{[]string{"python3"}, "python3.13foo -m pytest", false},
		{[]string{"python3"}, "notpython3.13 -m pytest", false},
		{[]string{"go"}, "vim main.go", false},
		{[]string{"go"}, "/usr/local/bin/gopls serve", false},
		{[]string{"brew", "brew.rb"}, "/usr/bin/ruby /tmp/brewXrb", false},
	}
	for _, c := range cases {
		re, err := regexp.Compile(processPattern(c.names))
		if err != nil {
			t.Fatalf("%v: %v", c.names, err)
		}
		if got := re.MatchString(c.args); got != c.want {
			t.Fatalf("%v against %q = %v, want %v", c.names, c.args, got, c.want)
		}
	}
}

func TestAppBundlePathPreservesCaseAndComponentBoundaries(t *testing.T) {
	for input, want := range map[string]string{
		"/Applications/Editor.APP/Contents/MacOS/Editor":                             "/Applications/Editor.APP",
		"/Applications/编辑器.App/Contents/Frameworks/Helper.app/Contents/MacOS/Helper": "/Applications/编辑器.App",
		"/Applications/Editor.application/Helper.APP/Contents/MacOS/Helper":          "/Applications/Editor.application/Helper.APP",
		"/Applications/Editor.application/Contents/MacOS/Editor":                     "",
		"/Applications/Editor.APP":                                                   "/Applications/Editor.APP",
		"Applications/Relative.APP/Contents/MacOS/Relative":                          "",
		"/usr/libexec/logd": "",
	} {
		if got := appBundlePath(input); got != want {
			t.Fatalf("appBundlePath(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestProcessProbeCommandOutcomes(t *testing.T) {
	ctx := t.Context()
	read := func(context.Context, string) (string, bool) { return "", false }
	for _, command := range []func() *exec.Cmd{
		func() *exec.Cmd { return exec.Command(filepath.Join(t.TempDir(), "missing")) },
		func() *exec.Cmd { return exec.Command("/bin/sh", "-c", "exit 2") },
	} {
		if _, known, err := probeBundles(ctx, command(), read); known || err == nil {
			t.Fatal("ps failure ignored")
		}
		if _, known, err := probeOpenFiles(ctx, command()); known || err == nil {
			t.Fatal("lsof failure ignored")
		}
		if _, known, err := probeProcess(ctx, command()); known || err == nil {
			t.Fatal("pgrep failure ignored")
		}
	}
	if running, known, err := probeProcess(ctx, exec.Command("/bin/sh", "-c", "exit 1")); running || !known || err != nil {
		t.Fatalf("pgrep no match: %v %v %v", running, known, err)
	}
	if _, known, err := probeBundles(ctx, exec.Command("/bin/echo", "/Applications/Example.app/Contents/MacOS/Example"), read); known || err != nil {
		t.Fatalf("incomplete ps: %v %v", known, err)
	}
}
