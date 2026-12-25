package scan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/rules"
)

func ageTree(t *testing.T, path string) {
	t.Helper()
	old := time.Now().AddDate(0, 0, -30)
	if err := filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, old, old)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCleanupRootsDoNotAbsorbSiblingSupportFolders(t *testing.T) {
	home := "/Users/demo/Library/Application Support"
	for _, pair := range []struct{ root, sibling string }{
		{"Trae", "Trae CN"},
		{"Antigravity", "Antigravity IDE"},
		{"Code", "VSCodium"},
		{"Code", "Code - Insiders"},
	} {
		root := filepath.Join(home, pair.root)
		sibling := filepath.Join(home, pair.sibling)
		if within(root, sibling) || within(sibling, root) || within(root, filepath.Join(sibling, "Cache")) || within(sibling, filepath.Join(root, "Cache")) {
			t.Fatalf("%s absorbed %s", pair.root, pair.sibling)
		}
	}
}

func TestProtectionUsesPathBoundaries(t *testing.T) {
	for _, test := range []struct {
		path, protected string
		want            bool
	}{
		{"/cache/app", "/cache/app", true}, {"/cache/app/item", "/cache/app", true}, {"/cache/app", "/cache/app/item", true},
		{"/Cache/App/Item", "/cache/app", true}, {"/cache/app", "/Cache/App/Item", true},
		{"/cache/application", "/cache/app", false}, {"/cache/app", "/cache/application", false}, {"/cache/app", "/", true}, {"/", "/cache/app", true}, {"/cache/app", "relative", false},
	} {
		if got := IsProtected(test.path, []string{test.protected}); got != test.want {
			t.Fatalf("protection for %s / %s = %v", test.path, test.protected, got)
		}
	}
}

func TestDeepRulesPreserveDataAndSelectOldChildren(t *testing.T) {
	home := testDir(t)
	for _, item := range []string{".npm/_cacache/old/data", ".npm/_cacache/active/new", "Library/Caches/Editor/old/data", "Library/Caches/Editor/active/new", "Downloads/setup.dmg", "Downloads/report.pdf", "Library/Application Support/Editor/document"} {
		writeFile(t, filepath.Join(home, item), "data")
	}
	for _, item := range []string{".npm/_cacache/old", "Library/Caches/Editor/old", "Downloads/setup.dmg", "Downloads/report.pdf", "Library/Application Support/Editor/document"} {
		ageTree(t, filepath.Join(home, item))
	}
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles}, nil)
	if r.Skipped != 0 {
		t.Fatalf("wrong deep candidates: %+v", r)
	}
	var removable int
	for _, e := range r.Entries {
		if e.Removable {
			removable++
			if err := Revalidate(context.Background(), e); err != nil {
				t.Fatal(err)
			}
		} else if !e.PolicyKept() {
			t.Fatalf("unexpected retained candidate: %+v", e)
		}
	}
	if removable != 3 {
		t.Fatalf("wrong deep candidates: %+v", r)
	}
	protected := filepath.Join(home, "Library/Caches/Editor/old/data")
	r = Run(context.Background(), Options{Mode: Deep, Home: home, ProtectedPaths: []string{protected}, Process: idleOwners, OpenFile: closedBrowserFiles}, nil)
	var kept int
	for _, e := range r.Entries {
		if e.Removable {
			kept++
		}
	}
	if kept != 2 {
		t.Fatalf("protected descendant was not retained: %+v", r)
	}
	for _, e := range r.Entries {
		if IsProtected(e.Path, []string{protected}) {
			t.Fatal("protected path returned")
		}
	}
}

func TestDeepDoesNotFollowLinksAndHonorsLimit(t *testing.T) {
	home := testDir(t)
	outside := testDir(t)
	writeFile(t, filepath.Join(outside, "data"), "secret")
	ageTree(t, outside)
	root := filepath.Join(home, ".cache/go-build")
	writeFile(t, filepath.Join(root, "one"), "old")
	writeFile(t, filepath.Join(root, "two"), "old")
	ageTree(t, root)
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Limit: 1, Process: idleOwners}, nil)
	if !r.Truncated || len(r.Entries) != 1 || r.Entries[0].Name == "linked" {
		t.Fatalf("unsafe deep result: %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := Run(ctx, Options{Mode: Deep, Home: home}, nil); !r.Canceled {
		t.Fatal("cancellation ignored")
	}
}

func TestDeepNamesMacOSDeveloperCaches(t *testing.T) {
	home := testDir(t)
	for _, rel := range []string{"Library/Caches/go-build/object", "Library/Caches/pip/wheel", "Library/Caches/uv/crate"} {
		writeFile(t, filepath.Join(home, rel), "old")
	}
	ageTree(t, filepath.Join(home, "Library/Caches"))
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners}, nil)
	found := map[string]bool{}
	for _, e := range r.Entries {
		found[e.RuleID] = true
	}
	for _, id := range []string{"developer.go-build.macos", "developer.pip-cache.macos"} {
		if !found[id] {
			t.Fatalf("missing %s: %+v", id, r.Entries)
		}
	}
}

func idleOwners(context.Context, []string) (bool, bool, error) { return false, true, nil }

func TestDeepScanFindsOldNestedCacheBesideRecentData(t *testing.T) {
	set, err := rules.Load([]byte(`{"schemaVersion":1,"version":"test.deep-depth","rules":[{"id":"fixture-cache","name":"测试缓存","kind":"cleanup","modes":["deep"],"target":{"base":"developer_cache","path":"fixture-cache"},"category":"开发缓存","reason":"可重新生成的缓存","processes":["fixture-cache"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	home := testDir(t)
	root := filepath.Join(home, ".cache/fixture-cache")
	old := filepath.Join(root, "compiler/v1/entries/obsolete")
	writeFile(t, filepath.Join(old, "index"), "old generated cache")
	recent := filepath.Join(root, "compiler/v1/entries/active.lock")
	writeFile(t, recent, "recent cache data")
	ageTree(t, root)
	if err := os.Chtimes(recent, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}

	r := Run(context.Background(), Options{Mode: Deep, Home: home, Rules: set, Process: idleOwners}, nil)
	var oldEntry, recentEntry *Entry
	for i := range r.Entries {
		switch r.Entries[i].Path {
		case old:
			oldEntry = &r.Entries[i]
		case recent:
			recentEntry = &r.Entries[i]
		}
	}
	if r.Skipped != 0 || oldEntry == nil || !oldEntry.Removable {
		t.Fatalf("a recent sibling hid an old nested cache: %+v", r)
	}
	if recentEntry == nil || recentEntry.Removable || !recentEntry.PolicyKept() {
		t.Fatalf("recent nested cache was not listed for confirmation: %+v", r)
	}
	if err := Revalidate(context.Background(), *oldEntry); err != nil {
		t.Fatalf("nested cache lost its removal checks: %v", err)
	}
}

func TestRunningApplicationCacheIsKept(t *testing.T) {
	home := testDir(t)
	for _, rel := range []string{"Library/Caches/com.example.editor/data", "Library/Caches/Editor/data"} {
		writeFile(t, filepath.Join(home, rel), "old")
		ageTree(t, filepath.Join(home, filepath.Dir(rel)))
	}
	running := func(context.Context) (map[string]struct{}, bool, error) {
		return map[string]struct{}{"COM.EXAMPLE.EDITOR": {}}, true, nil
	}
	r := Run(context.Background(), Options{Mode: Smart, Home: home, RunningBundles: running}, nil)
	var editor, plain *Entry
	for i := range r.Entries {
		switch r.Entries[i].Name {
		case "com.example.editor":
			editor = &r.Entries[i]
		case "Editor":
			plain = &r.Entries[i]
		}
	}
	if editor == nil || editor.Removable || editor.Note != "com.example.editor 运行中，已保留" || plain == nil || !plain.Removable {
		t.Fatalf("running application cache was not kept separately: %+v", r.Entries)
	}
	report := Recycle(context.Background(), []Entry{*editor}, func(string) error {
		t.Fatal("running application cache removed")
		return nil
	})
	if report.Moved != 0 {
		t.Fatal(report)
	}
	editor.Override = true
	if !editor.ConfirmedHold() {
		t.Fatal("known running cache was not a confirmed policy hold")
	}
	removed := false
	report = Recycle(context.Background(), []Entry{*editor}, func(string) error { removed = true; return nil })
	if !removed || report.Moved != 1 {
		t.Fatalf("confirmed running cache was not recycled: %+v", report)
	}
	unknown := func(context.Context) (map[string]struct{}, bool, error) { return nil, false, nil }
	r = Run(context.Background(), Options{Mode: Smart, Home: home, RunningBundles: unknown}, nil)
	cache := scanEntryAt(t, r, filepath.Join(home, "Library/Caches/com.example.editor"))
	if !cache.PolicyKept() {
		t.Fatalf("unknown application state was not confirmable: %+v", cache)
	}
	cache.Override = true
	requireTrashOnce(t, cache)
}

func TestSmartModeAlsoHoldsDerivedDataWhileXcodeRuns(t *testing.T) {
	home := testDir(t)
	project := filepath.Join(home, "Library/Developer/Xcode/DerivedData/App/Build")
	writeFile(t, filepath.Join(project, "object"), "old")
	ageTree(t, filepath.Join(home, "Library/Developer/Xcode/DerivedData"))
	running := func(context.Context, []string) (bool, bool, error) { return true, true, nil }
	r := Run(context.Background(), Options{Mode: Smart, Home: home, Process: running}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Removable || !strings.Contains(r.Entries[0].Note, "运行中") {
		t.Fatalf("smart scan offered DerivedData while Xcode was running: %+v", r.Entries)
	}
}

func TestRecycleRechecksOwnerProcessAfterReview(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Caches/go-build")
	writeFile(t, filepath.Join(cache, "one"), "old")
	writeFile(t, filepath.Join(cache, "two"), "old")
	writeFile(t, filepath.Join(cache, "recent"), "new")
	ageTree(t, filepath.Join(cache, "one"))
	ageTree(t, filepath.Join(cache, "two"))
	var calls int
	probe := func(context.Context, []string) (bool, bool, error) {
		calls++
		if calls == 1 {
			return false, true, nil
		}
		return true, true, nil
	}
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: probe}, nil)
	var idle []Entry
	for _, e := range r.Entries {
		if e.Removable {
			idle = append(idle, e)
		}
	}
	if len(idle) != 2 {
		t.Fatalf("idle owner still blocked cleanup: %+v", r.Entries)
	}
	report := Recycle(context.Background(), idle, func(string) error {
		t.Fatal("cache removed after its owner started")
		return nil
	})
	if report.Moved != 0 || len(report.Failed) != 2 || !strings.Contains(report.Failed[0], "运行中") || calls != 3 {
		t.Fatalf("recycle repeated or skipped the owner check: calls=%d %+v", calls, report)
	}
}

func TestRecycleRechecksRunningApplicationsOnEveryCall(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Caches/com.example.editor")
	writeFile(t, filepath.Join(cache, "data"), "old")
	ageTree(t, cache)
	editorRunning := false
	bundles := func(context.Context) (map[string]struct{}, bool, error) {
		if editorRunning {
			return map[string]struct{}{"com.example.editor": {}}, true, nil
		}
		return map[string]struct{}{}, true, nil
	}
	r := Run(context.Background(), Options{Mode: Smart, Home: home, RunningBundles: bundles}, nil)
	if len(r.Entries) != 1 || !r.Entries[0].Removable {
		t.Fatalf("idle application cache not offered: %+v", r.Entries)
	}
	editorRunning = true
	report := Recycle(context.Background(), r.Entries, func(string) error {
		t.Fatal("cache removed after its application started")
		return nil
	})
	if report.Moved != 0 || len(report.Failed) != 1 || !strings.Contains(report.Failed[0], "运行中") {
		t.Fatalf("running application was not rechecked: %+v", report)
	}
	editorRunning = false
	report = Recycle(context.Background(), r.Entries, func(string) error { return nil })
	if report.Moved != 1 {
		t.Fatalf("an earlier recycle call's process state was reused: %+v", report)
	}
}

func TestRecycleOwnerCheckIsNotReusedAcrossCalls(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Caches/go-build")
	writeFile(t, filepath.Join(cache, "one"), "old")
	ageTree(t, cache)
	running := false
	probe := func(context.Context, []string) (bool, bool, error) { return running, true, nil }
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: probe}, nil)
	if len(r.Entries) != 1 || !r.Entries[0].Removable {
		t.Fatalf("idle owner blocked cleanup: %+v", r.Entries)
	}
	running = true
	if report := Recycle(context.Background(), r.Entries, func(string) error { return nil }); report.Moved != 0 {
		t.Fatalf("running owner ignored: %+v", report)
	}
	running = false
	if report := Recycle(context.Background(), r.Entries, func(string) error { return nil }); report.Moved != 1 {
		t.Fatalf("stale owner state blocked a later recycle: %+v", report)
	}
}

func TestDeveloperCacheStaysWhileItsOwnerRunsOrCannotBeChecked(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Caches/go-build")
	writeFile(t, filepath.Join(cache, "object"), "old")
	ageTree(t, cache)
	for _, probe := range []struct {
		name string
		note string
		fn   func(context.Context, []string) (bool, bool, error)
	}{
		{"running", "go 运行中，已保留", func(context.Context, []string) (bool, bool, error) { return true, true, nil }},
		{"unknown", "无法确认 go 是否在运行，已保留", func(context.Context, []string) (bool, bool, error) { return false, false, nil }},
	} {
		t.Run(probe.name, func(t *testing.T) {
			r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: probe.fn}, nil)
			if len(r.Entries) != 1 || r.Entries[0].Path != cache || r.Entries[0].Removable || r.Entries[0].Note != probe.note {
				t.Fatalf("owner cache was offered for cleanup: %+v", r.Entries)
			}
			report := Recycle(context.Background(), r.Entries, func(string) error {
				t.Fatal("held cache was removed")
				return nil
			})
			if report.Moved != 0 {
				t.Fatal(report)
			}
		})
	}
}

func TestSpaceCanMeasureLibraryButCannotRecycle(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Library")
	writeFile(t, filepath.Join(root, "Editor/data"), "12345")
	writeFile(t, filepath.Join(root, "Other/data"), "123")
	r := Run(context.Background(), Options{Mode: Space, Scope: root, Home: home}, nil)
	if len(r.Entries) != 2 || r.Bytes != 8 || r.Skipped != 0 {
		t.Fatalf("wrong space result: %+v", r)
	}
	for _, e := range r.Entries {
		if e.State != Complete || e.Removable {
			t.Fatalf("unexpected space state: %+v", e)
		}
	}
	result := Recycle(context.Background(), r.Entries, func(string) error { t.Fatal("analysis authorized removal"); return nil })
	if result.Moved != 0 || len(result.Failed) != 2 {
		t.Fatal(result)
	}
	if r := Run(context.Background(), Options{Mode: Large, Scope: root, Home: home}, nil); r.Skipped == 0 {
		t.Fatal("analysis expanded cleanup access")
	}
}

func TestSpaceDistinguishesUnavailableAndPartial(t *testing.T) {
	root := testDir(t)
	writeFile(t, filepath.Join(root, "partial/readable"), "1234")
	if err := os.MkdirAll(filepath.Join(root, "partial/blocked"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "unavailable"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(root, "partial/blocked"), filepath.Join(root, "unavailable")} {
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(path, 0700)
		if f, err := os.Open(path); err == nil {
			f.Close()
			t.Skip("test runner bypasses directory permissions")
		}
	}
	r := Run(context.Background(), Options{Mode: Space, Scope: root}, nil)
	if len(r.Entries) != 2 || r.Skipped != 2 {
		t.Fatalf("missing incomplete results: %+v", r)
	}
	if r.Entries[0].State != Partial || r.Entries[0].Size != 4 || r.Entries[1].State != Unavailable {
		t.Fatalf("incorrect partial measurements: %+v", r.Entries)
	}
	partial, ok := r.Space.Directory(filepath.Join(root, "partial"))
	if !ok || partial.Skipped != 1 || len(partial.Entries) != 2 || partial.Entries[1].State != Unavailable {
		t.Fatalf("hierarchy lost unreadable descendants: %+v", partial)
	}
	blocked, ok := r.Space.Directory(filepath.Join(root, "unavailable"))
	if !ok || blocked.Skipped != 1 || len(blocked.Entries) != 0 {
		t.Fatalf("unreadable directory was treated as a measured empty one: %+v", blocked)
	}
}

func TestProtectedDescendantStillAllowsUnprotectedSiblings(t *testing.T) {
	home := testDir(t)
	keepCache := filepath.Join(home, "Library/Caches/Editor/keep/data")
	cleanCache := filepath.Join(home, "Library/Caches/Editor/stale/data")
	writeFile(t, keepCache, "keep")
	writeFile(t, cleanCache, "clean")
	ageTree(t, filepath.Join(home, "Library/Caches/Editor"))

	r := Run(context.Background(), Options{Mode: Deep, Home: home, ProtectedPaths: []string{keepCache}}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Path != filepath.Dir(cleanCache) {
		t.Fatalf("expected unprotected sibling cache directory, got %+v", r.Entries)
	}
	if err := Revalidate(context.Background(), r.Entries[0]); err != nil {
		t.Fatalf("sibling candidate failed revalidation: %v", err)
	}

	downloads := filepath.Join(home, "Downloads")
	keepLarge := filepath.Join(downloads, "bundle/keep.bin")
	cleanLarge := filepath.Join(downloads, "bundle/clean.bin")
	writeFile(t, keepLarge, "123456")
	writeFile(t, cleanLarge, "123456")
	r = Run(context.Background(), Options{Mode: Large, Home: home, Scope: downloads, MinSize: 1, ProtectedPaths: []string{keepLarge}}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Path != cleanLarge {
		t.Fatalf("expected unprotected sibling large file, got %+v", r.Entries)
	}
}

func TestHarmlessSpecialFilesDoNotBreakDirectoryScansOrTrash(t *testing.T) {
	home := testDir(t)
	cacheDir := filepath.Join(home, "Library/Caches/App")
	writeFile(t, filepath.Join(cacheDir, "payload"), "cached")
	if err := syscall.Mkfifo(filepath.Join(cacheDir, "ipc.pipe"), 0600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	ageTree(t, cacheDir)

	for _, mode := range []Mode{Smart, Deep} {
		r := Run(context.Background(), Options{Mode: mode, Home: home}, nil)
		if len(r.Entries) != 1 || r.Skipped != 0 || r.Entries[0].Path != cacheDir {
			t.Fatalf("mode %s failed on pipe: %+v", mode, r)
		}
		if err := Revalidate(context.Background(), r.Entries[0]); err != nil {
			t.Fatalf("mode %s revalidate failed: %v", mode, err)
		}
	}

	space := Run(context.Background(), Options{Mode: Space, Home: home, Scope: filepath.Join(home, "Library/Caches")}, nil)
	if len(space.Entries) != 1 || space.Skipped != 0 || space.Entries[0].State != Complete || space.Entries[0].Size != 6 {
		t.Fatalf("space marked special file as failure: %+v", space)
	}

	trashDir := filepath.Join(home, ".Trash/AppTrash")
	writeFile(t, filepath.Join(trashDir, "data"), "trash")
	if err := syscall.Mkfifo(filepath.Join(trashDir, "ipc.pipe"), 0600); err != nil {
		t.Fatal(err)
	}
	tr := Run(context.Background(), Options{Mode: Trash, Home: home}, nil)
	if len(tr.Entries) != 1 || tr.Skipped != 0 {
		t.Fatalf("trash scan failed on pipe: %+v", tr)
	}
	empty := EmptyTrash(context.Background(), home, tr.Entries, nil, nil)
	if len(empty.Removed) != 1 || len(empty.Failed) != 0 {
		t.Fatalf("empty trash failed on pipe: %+v", empty)
	}
}
