package scan

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenLogsAndRunningBrewAreKept(t *testing.T) {
	home := testDir(t)
	writeFile(t, filepath.Join(home, "Library/Logs/App/current.log"), "log")
	writeFile(t, filepath.Join(home, "Library/Logs/App/old.log"), "log")
	writeFile(t, filepath.Join(home, "Library/Caches/Homebrew/bottle"), "cache")
	ageTree(t, filepath.Join(home, "Library/Logs"))
	ageTree(t, filepath.Join(home, "Library/Caches/Homebrew"))
	closed := func(context.Context, string) (bool, bool, error) { return false, true, nil }
	idle := func(context.Context, []string) (bool, bool, error) { return false, true, nil }
	r := Run(context.Background(), Options{Mode: Smart, Home: home, OpenFile: closed, Process: idle}, nil)
	var log *Entry
	for i := range r.Entries {
		if r.Entries[i].Name == "App" {
			log = &r.Entries[i]
		}
	}
	if log == nil || !log.Removable || log.RuleID != "macos.user-logs" {
		t.Fatalf("idle log was not offered: %+v", r.Entries)
	}
	open := func(_ context.Context, path string) (bool, bool, error) {
		return filepath.Base(path) == "App", true, nil
	}
	r = Run(context.Background(), Options{Mode: Smart, Home: home, OpenFile: open, Process: idle}, nil)
	var openLog *Entry
	for i := range r.Entries {
		if r.Entries[i].Name == "App" {
			openLog = &r.Entries[i]
		}
	}
	if openLog == nil || openLog.Removable || openLog.PolicyKept() {
		t.Fatalf("open log was not listed as blocked: %+v", r.Entries)
	}
	unknown := func(context.Context, string) (bool, bool, error) { return false, false, nil }
	r = Run(context.Background(), Options{Mode: Smart, Home: home, OpenFile: unknown, Process: idle}, nil)
	var unknownLog *Entry
	for i := range r.Entries {
		if r.Entries[i].RuleID == "macos.user-logs" {
			unknownLog = &r.Entries[i]
		}
	}
	if unknownLog == nil || unknownLog.Removable || !unknownLog.PolicyKept() {
		t.Fatalf("unknown open state was not confirmable: %+v", r.Entries)
	}
	running := func(context.Context, []string) (bool, bool, error) { return true, true, nil }
	r = Run(context.Background(), Options{Mode: Deep, Home: home, OpenFile: closed, Process: running}, nil)
	var brew *Entry
	for i := range r.Entries {
		if r.Entries[i].Name == "Homebrew" {
			brew = &r.Entries[i]
		}
	}
	if brew == nil || brew.Removable || brew.RuleID != "developer.homebrew-cache" {
		t.Fatalf("running brew did not keep its cache: %+v", r.Entries)
	}
}

func TestParseOpenFilesKeepsOnlyPaths(t *testing.T) {
	got := parseOpenFiles("p501\nfcwd\nn/Users/demo/project\nftxt\nn/usr/lib/dyld\nf3\nn/Users/demo/Library/Logs/App/current.log\nf4\nn127.0.0.1:5000->127.0.0.1:61234\nf5\nn->0x1234abcd\np502\nf6\nn/Users/demo/Library/Logs/App/current.log\n")
	want := []string{"/Users/demo/project", "/usr/lib/dyld", "/Users/demo/Library/Logs/App/current.log", "/Users/demo/Library/Logs/App/current.log"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("parsed %q", got)
	}
}

func TestOpenFilesDecodeLsofEscapesAndIgnoreCase(t *testing.T) {
	// lsof -F under LC_ALL=C escapes bytes >= 0x80 and backslashes.
	got := parseOpenFiles(`n/Users/demo/Library/Logs/\xe9\x97\xb2\xe9\xb1\xbc \xe6\x97\xa5\xe5\xbf\x97/a.log` + "\n" + `n/tmp/back\\x41slash.log` + "\n" + `n/tmp/tab\tname.log` + "\n")
	want := []string{"/Users/demo/Library/Logs/闲鱼 日志/a.log", `/tmp/back\x41slash.log`, "/tmp/tab\tname.log"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("decoded %q", got)
	}
	l := &openFileLookup{fn: func(context.Context) ([]string, bool, error) {
		return append(got, "/Users/Demo/Library/Logs/Mixed/current.log"), true, nil
	}}
	for path, want := range map[string]bool{
		"/Users/demo/Library/Logs/闲鱼 日志": true,
		"/Users/demo/Library/Logs/mixed": true,
	} {
		if open, known, _ := l.open(context.Background(), path); !known || open != want {
			t.Fatalf("%s: open=%v known=%v", path, open, known)
		}
	}
	if _, known, _ := l.open(context.Background(), "/Users/demo/Library/Logs/bell\a.log"); known {
		t.Fatal("a path lsof cannot report unambiguously was treated as idle")
	}
}

func TestRecycleOpenFileListExpires(t *testing.T) {
	calls := 0
	l := &openFileLookup{maxAge: time.Minute, fn: func(context.Context) ([]string, bool, error) { calls++; return nil, true, nil }}
	l.open(context.Background(), "/a")
	l.open(context.Background(), "/b")
	l.at = l.at.Add(-2 * time.Minute)
	l.open(context.Background(), "/c")
	if calls != 2 {
		t.Fatalf("open-file list refreshed %d times", calls)
	}
}

func TestOpenFileListIsSharedAndMatchesDescendants(t *testing.T) {
	list := func(context.Context) ([]string, bool, error) {
		return []string{"/Users/demo/Library/Logs/App/current.log", "/Users/demo/Library/Logs/App-old/x.log", "/Users/demo/Library/Logs/single.log"}, true, nil
	}
	l := &openFileLookup{fn: list}
	for path, want := range map[string]bool{
		"/Users/demo/Library/Logs/App":             true,
		"/Users/demo/Library/Logs/App/current.log": true,
		"/Users/demo/Library/Logs/single.log":      true,
		"/Users/demo/Library/Logs/App/old.log":     false,
		"/Users/demo/Library/Logs/Ap":              false,
		"/Users/demo/Library/Logs/single.log.1":    false,
		"/Users/demo/Library/Logs/App-old/rotated": false,
	} {
		if open, known, err := l.open(context.Background(), path); err != nil || !known || open != want {
			t.Fatalf("%s: open=%v known=%v err=%v", path, open, known, err)
		}
	}
	if open, known, _ := (&openFileLookup{fn: func(context.Context) ([]string, bool, error) { return nil, false, nil }}).open(context.Background(), "/x"); open || known {
		t.Fatal("an unreadable open-file list was treated as known")
	}

	home := testDir(t)
	for i := range 20 {
		writeFile(t, filepath.Join(home, "Library/Logs", fmt.Sprintf("App%d", i), "old.log"), "log")
	}
	ageTree(t, filepath.Join(home, "Library/Logs"))
	calls := 0
	counted := func(context.Context) ([]string, bool, error) { calls++; return nil, true, nil }
	idle := func(context.Context, []string) (bool, bool, error) { return false, true, nil }
	noApps := func(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil }
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idle, RunningBundles: noApps, openFiles: &openFileLookup{fn: counted}}, nil)
	logs := 0
	for _, e := range r.Entries {
		if e.RuleID == "macos.user-logs" && e.Removable {
			logs++
		}
	}
	if logs != 20 || calls != 1 {
		t.Fatalf("open files listed %d times for %d logs", calls, logs)
	}
}
