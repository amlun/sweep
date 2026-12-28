package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func scanEntryAt(t *testing.T, r Result, path string) Entry {
	t.Helper()
	for _, e := range r.Entries {
		if e.Path == path {
			return e
		}
	}
	t.Fatalf("missing %s (%d entries, warnings %v)", path, len(r.Entries), r.Warnings)
	return Entry{}
}

func requireTrashOnce(t *testing.T, e Entry) {
	t.Helper()
	calls := 0
	report := Recycle(t.Context(), []Entry{e}, func(path string) error {
		calls++
		if path != e.Path {
			t.Fatalf("unexpected Trash path %s", path)
		}
		return nil
	})
	if calls != 1 || report.Moved != 1 {
		t.Fatalf("%s: calls=%d, report=%+v", e.Path, calls, report)
	}
}

func requireKept(t *testing.T, e Entry) {
	t.Helper()
	report := Recycle(t.Context(), []Entry{e}, func(path string) error { t.Fatalf("unexpected Trash call for %s", path); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("%s: %+v", e.Path, report)
	}
}

func TestContainerChildrenAndWholeDirectoriesRecycle(t *testing.T) {
	home := testDir(t)
	roots := map[string]string{
		"Library/Containers/com.example.editor/Data/Library/Caches/images":        "Library/Containers",
		"Library/Group Containers/group.com.example.editor/Library/Caches/thumbs": "Library/Group Containers",
		"Library/Group Containers/group.com.example.editor/Logs/current":          "Library/Group Containers",
		"Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/log":    "",
		"Library/Containers/com.tencent.xinWeChat/Data/.wxapplet/WMPF":            "",
		"Library/Logs/DiagnosticReports":                                          "",
		"Library/DiagnosticReports":                                               "",
		"Library/Application Support/obsidian/Cache":                              "",
	}
	for rel := range roots {
		writeFile(t, filepath.Join(home, rel, "entry"), "cache")
	}
	ageTree(t, home)
	for _, running := range []bool{false, true} {
		opts := Options{Home: home, Mode: Smart, OpenFile: closedBrowserFiles, Process: func(context.Context, []string) (bool, bool, error) { return running, true, nil }, RunningBundles: func(context.Context) (map[string]struct{}, bool, error) {
			if running {
				return map[string]struct{}{"com.example.editor": {}, "group.com.example.editor": {}}, true, nil
			}
			return nil, true, nil
		}}
		r := Run(t.Context(), opts, nil)
		for rel, root := range roots {
			if rel == "Library/Application Support/obsidian/Cache" && !running {
				continue
			}
			path := filepath.Join(home, rel)
			e := scanEntryAt(t, r, path)
			held := running && !strings.HasSuffix(rel, "DiagnosticReports")
			if root == "" {
				if e.Root != filepath.Dir(path) || e.policy.exact != path {
					t.Fatalf("missing exact boundary: %+v", e)
				}
			} else if e.Root != filepath.Join(home, root) {
				t.Fatalf("wrong root: %+v", e)
			}
			if e.PolicyKept() != held || e.Removable == held {
				t.Fatalf("running=%v: %+v", running, e)
			}
			if held {
				requireKept(t, e)
				e.Override = true
			}
			requireTrashOnce(t, e)
		}
	}
}

func TestCombinedCleanupHoldsAndHardBlocks(t *testing.T) {
	home := testDir(t)
	log := filepath.Join(home, "Library/Logs/current.log")
	writeFile(t, log, "log")
	cache := filepath.Join(home, "Library/Containers/com.example.notes/Data/Library/Caches/images")
	browser := filepath.Join(home, "Library/Application Support/Google/Chrome/Default/Cache")
	for _, p := range []string{cache, browser} {
		writeFile(t, filepath.Join(p, "entry"), "data")
	}
	opts := Options{Home: home, Mode: Smart, Process: func(context.Context, []string) (bool, bool, error) { return true, true, nil }, RunningBundles: func(context.Context) (map[string]struct{}, bool, error) {
		return map[string]struct{}{"com.example.notes": {}}, true, nil
	}, OpenFile: func(context.Context, string) (bool, bool, error) { return false, false, nil }}
	for _, mode := range []Mode{Smart, Deep} {
		opts.Mode = mode
		r := Run(t.Context(), opts, nil)
		for _, path := range []string{log, cache, browser} {
			e := scanEntryAt(t, r, path)
			if !e.PolicyKept() || !strings.Contains(e.PolicyHold, fileUnknownText) ||
				path != browser && !strings.Contains(e.PolicyHold, retentionHoldText) ||
				path != log && !strings.Contains(e.PolicyHold, "运行中") {
				t.Fatalf("missing holds: %+v", e)
			}
			e.Override = true
			partial := e
			partial.PolicyHold = fileUnknownText
			requireKept(t, partial)
			requireTrashOnce(t, e)
		}
	}
	for _, failure := range []error{nil, errors.New(fileUnknownText)} {
		opts.OpenFile = func(context.Context, string) (bool, bool, error) { return true, true, failure }
		r := Run(t.Context(), opts, nil)
		for _, path := range []string{log, cache, browser} {
			e := scanEntryAt(t, r, path)
			if e.Removable || e.PolicyHold != "" {
				t.Fatalf("hard block became selectable: %+v", e)
			}
			e.Override = true
			requireKept(t, e)
		}
	}
}

func TestServiceWorkerOriginRecheckedBeforeTrash(t *testing.T) {
	for _, rel := range []string{
		"Library/Application Support/Google/Chrome/Default",
		"Library/Application Support/obsidian",
		"Library/Containers/com.tencent.xinWeChat/Data/Documents/app_data/radium/web/profiles/tab",
		"Library/Containers/com.tencent.WeWorkMac/Data/Documents/cefcache/Default",
	} {
		t.Run(rel, func(t *testing.T) {
			home := testDir(t)
			origin := filepath.Join(home, rel, "Service Worker/CacheStorage/abcd1234")
			index := filepath.Join(origin, "index.txt")
			cache := filepath.Join(origin, "cache-uuid")
			writeFile(t, index, "https://example.com/")
			writeFile(t, filepath.Join(cache, "index"), "cache")
			ageTree(t, home)
			r := Run(t.Context(), Options{Home: home, Mode: Smart, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
			e := scanEntryAt(t, r, cache)
			requireTrashOnce(t, e)
			writeFile(t, index, "https://docs.google.com/")
			requireKept(t, e)
			if err := os.Rename(index, index+".old"); err != nil {
				t.Fatal(err)
			}
			requireKept(t, e)
			writeFile(t, index+".old", "https://example.com/")
			if err := os.Symlink(index+".old", index); err != nil {
				t.Fatal(err)
			}
			requireKept(t, e)
		})
	}
}

func TestCodexUnknownProcessChecksBundleEvidence(t *testing.T) {
	home, temp := testDir(t), testDir(t)
	useCodexDesktopTempDir(t, temp)
	paths := []string{
		writeCodexDesktopTemp(t, temp, ".com.openai.codex.Ab12Cd", "copy", true),
		writeCodexRuntimeInstall(t, home, "codex-runtime-install-test", "payload", true),
	}
	opts := sessionOptions(home)
	opts.Process = func(context.Context, []string) (bool, bool, error) { return false, false, nil }
	var failure error
	opts.RunningBundles = func(context.Context) (map[string]struct{}, bool, error) {
		return map[string]struct{}{codexDesktopTempBundle: {}}, false, failure
	}
	r := Run(t.Context(), opts, nil)
	failure = errors.New("bundle probe failed")
	failed := Run(t.Context(), opts, nil)
	for _, path := range paths {
		e := scanEntryAt(t, r, path)
		if !e.PolicyKept() || !strings.Contains(e.PolicyHold, "状态未知") || !strings.Contains(e.PolicyHold, "运行中") {
			t.Fatalf("missing evidence: %+v", e)
		}
		e.Override = true
		requireKept(t, e)
		blocked := scanEntryAt(t, failed, path)
		if blocked.Removable || blocked.PolicyHold != "" || blocked.Note != failure.Error() {
			t.Fatalf("bundle failure ignored: %+v", blocked)
		}
	}
}

func TestEmptyInventoryEntries(t *testing.T) {
	home := testDir(t)
	for mode, rel := range map[Mode]string{Trash: ".Trash/empty", Startup: "Library/LaunchAgents/empty.plist"} {
		path := filepath.Join(home, rel)
		writeFile(t, path, "")
		e := scanEntryAt(t, Run(t.Context(), Options{Home: home, Mode: mode}, nil), path)
		if e.Size != 0 || e.Removable != (mode == Trash) {
			t.Fatalf("empty inventory entry: %+v", e)
		}
	}
}

func TestConfirmedWholeDirectoryStillRequiresExactSnapshot(t *testing.T) {
	home := testDir(t)
	path := filepath.Join(home, "Library/DiagnosticReports")
	child := filepath.Join(path, "report")
	writeFile(t, child, "report")
	opts := Options{Home: home, Mode: Smart, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles, Process: idleOwners}
	e := scanEntryAt(t, Run(t.Context(), opts, nil), path)
	if !e.PolicyKept() {
		t.Fatalf("missing retention hold: %+v", e)
	}
	e.Override = true
	requireTrashOnce(t, e)
	requireKept(t, BindUserProtection(e, []string{child}))
	sibling := filepath.Join(e.Root, "Other")
	writeFile(t, filepath.Join(sibling, "report"), "report")
	other, err := Capture(t.Context(), e.Root, sibling, e.Category)
	if err != nil {
		t.Fatal(err)
	}
	other = withRule(other, e.policy)
	other.Removable, other.Override, other.PolicyHold = false, true, e.PolicyHold
	requireKept(t, other)
	writeFile(t, child, "updated report")
	requireKept(t, e)
	if err := os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path+".old", path); err != nil {
		t.Fatal(err)
	}
	requireKept(t, e)
}

func TestCodexUnknownProcessStillChecksBundleErrors(t *testing.T) {
	boom := errors.New("bundle probe failed")
	for _, kind := range []string{"temp", "runtime", "cache"} {
		t.Run(kind, func(t *testing.T) {
			home := testDir(t)
			opts := sessionOptions(home)
			opts.Process = func(context.Context, []string) (bool, bool, error) { return false, false, nil }
			opts.RunningBundles = func(context.Context) (map[string]struct{}, bool, error) { return nil, false, boom }
			var path string
			switch kind {
			case "temp":
				temp := testDir(t)
				useCodexDesktopTempDir(t, temp)
				path = writeCodexDesktopTemp(t, temp, ".com.openai.codex.Ab12Cd", "resource-copy", true)
			case "cache":
				path = writeCodexDesktopCacheLeaf(t, filepath.Join(home, "Library/Caches/Codex/Default/Cache"), "http-cache", true)
			default:
				path = writeCodexRuntimeInstall(t, home, "codex-runtime-install-Ab12Cd", "runtime-archive", true)
			}
			r := Run(t.Context(), opts, nil)
			e := scanEntryAt(t, r, path)
			if e.Removable || e.PolicyKept() || e.PolicyHold != "" {
				t.Fatalf("bundle probe error became confirmable: %+v", e)
			}
			if !strings.Contains(e.Note, boom.Error()) {
				t.Fatalf("bundle probe error missing: %+v", e)
			}
			e.Override = true
			requireKept(t, e)
		})
	}
}
