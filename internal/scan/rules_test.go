package scan

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/rules"
)

func TestRulePreservationOverridesGenericCacheCleanup(t *testing.T) {
	home := testDir(t)
	for _, name := range []string{"com.spotify.client", "com.raycast.macos", "com.example.editor"} {
		path := filepath.Join(home, "Library/Caches", name)
		writeFile(t, filepath.Join(path, "data"), "keep or clean")
		ageTree(t, path)
	}
	preservedRunning := func(context.Context) (map[string]struct{}, bool, error) {
		return map[string]struct{}{"com.spotify.client": {}, "com.raycast.macos": {}}, true, nil
	}
	for _, mode := range []Mode{Smart, Deep} {
		r := Run(context.Background(), Options{Mode: mode, Home: home, RunningBundles: preservedRunning}, nil)
		if r.RuleVersion == "" || r.Skipped != 0 || len(r.Entries) != 1 || r.Entries[0].Name != "com.example.editor" {
			t.Fatalf("mode %s failed application preservation: %+v", mode, r)
		}
		e := r.Entries[0]
		if e.RuleID != "macos.user-caches" || e.RuleName == "" || e.RuleVersion != r.RuleVersion || Revalidate(context.Background(), e) != nil {
			t.Fatalf("rule provenance lost: %+v", e)
		}
		e.RuleVersion = "other.version"
		if err := Revalidate(context.Background(), e); err == nil {
			t.Fatal("changed policy provenance authorized removal")
		}
	}
}

func TestSmartScanLeavesDeepOnlyToolCachesToTheirRules(t *testing.T) {
	home := testDir(t)
	for _, name := range []string{"Homebrew", "go-build", "com.example.editor"} {
		path := filepath.Join(home, "Library/Caches", name)
		writeFile(t, filepath.Join(path, "data"), "old")
		ageTree(t, path)
	}
	brewRunning := func(_ context.Context, names []string) (bool, bool, error) {
		return slices.Contains(names, "brew"), true, nil
	}
	r := Run(context.Background(), Options{Mode: Smart, Home: home, Process: brewRunning, RunningBundles: func(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil }}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Name != "com.example.editor" {
		t.Fatalf("smart scan offered tool caches without their owner checks: %+v", r.Entries)
	}
}

func TestSpecificRuleOwnsSubtreeAndRetentionAcrossPackChanges(t *testing.T) {
	data := []byte(`{"schemaVersion":1,"version":"test.1","rules":[
		{"id":"generic","name":"通用缓存","kind":"cleanup","modes":["deep"],"target":{"base":"user_caches","path":""},"category":"应用缓存","reason":"generic cache"},
		{"id":"editor-cache","name":"编辑器缓存","kind":"cleanup","modes":["deep"],"target":{"base":"user_caches","path":"{bundle_id}"},"bundleIDs":["com.example.editor"],"category":"应用缓存","reason":"editor cache requires longer retention","minAgeDays":30},
		{"id":"editor-keep","name":"保留数据","kind":"preserve","modes":["deep"],"target":{"base":"user_caches","path":"com.example.editor/keep"},"reason":"personal content"}
	]}`)
	set, err := rules.Load(data)
	if err != nil {
		t.Fatal(err)
	}
	home := testDir(t)
	root := filepath.Join(home, "Library/Caches/com.example.editor")
	for _, name := range []string{"old", "recent", "keep"} {
		writeFile(t, filepath.Join(root, name, "data"), "cache")
		ageTree(t, filepath.Join(root, name))
	}
	old := time.Now().AddDate(0, 0, -40)
	for _, path := range []string{filepath.Join(root, "old/data"), filepath.Join(root, "old")} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	recent := time.Now().AddDate(0, 0, -15)
	for _, path := range []string{filepath.Join(root, "recent/data"), filepath.Join(root, "recent")} {
		if err := os.Chtimes(path, recent, recent); err != nil {
			t.Fatal(err)
		}
	}
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Rules: set}, nil)
	var oldEntry *Entry
	for i := range r.Entries {
		if r.Entries[i].Path == filepath.Join(root, "keep") || within(r.Entries[i].Path, filepath.Join(root, "keep")) {
			t.Fatalf("generic rule bypassed retention or protection: %+v", r)
		}
		if r.Entries[i].Path == filepath.Join(root, "old") {
			oldEntry = &r.Entries[i]
		}
		if r.Entries[i].Path == filepath.Join(root, "recent") && (r.Entries[i].Removable || !r.Entries[i].PolicyKept()) {
			t.Fatalf("recent editor cache was not held: %+v", r.Entries[i])
		}
	}
	if r.Skipped != 0 || oldEntry == nil || oldEntry.RuleID != "editor-cache" || !oldEntry.Removable {
		t.Fatalf("generic rule bypassed retention or protection: %+v", r)
	}
	// A later pack is a separate snapshot; it cannot rewrite existing candidates.
	if _, err := rules.Load([]byte(`{"schemaVersion":1,"version":"test.2","rules":[{"id":"keep","name":"全部保留","kind":"preserve","modes":["deep"],"target":{"base":"user_caches","path":"com.example.editor"},"reason":"new policy"}]}`)); err != nil {
		t.Fatal(err)
	}
	if err := Revalidate(context.Background(), *oldEntry); err != nil {
		t.Fatalf("later rule loading changed an existing snapshot: %v", err)
	}
	writeFile(t, filepath.Join(root, "old/new"), "changed after scan")
	report := Recycle(context.Background(), []Entry{*oldEntry}, func(string) error { t.Fatal("changed rule target removed"); return nil })
	if report.Moved != 0 || report.Unprocessed != 1 || len(report.Failed) != 1 {
		t.Fatalf("changed target accepted: %+v", report)
	}
}

func TestInstallerRuleDoesNotCaptureDocumentsDirectoriesOrLinks(t *testing.T) {
	home, outside := testDir(t), testDir(t)
	for _, path := range []string{"Downloads/setup.DMG", "Downloads/document.pdf", "Downloads/folder.pkg/data"} {
		writeFile(t, filepath.Join(home, path), "data")
	}
	writeFile(t, filepath.Join(outside, "data"), "private")
	ageTree(t, filepath.Join(home, "Downloads"))
	if err := os.Symlink(filepath.Join(outside, "data"), filepath.Join(home, "Downloads/linked.dmg")); err != nil {
		t.Fatal(err)
	}
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Name != "setup.DMG" || r.Entries[0].RuleID != "downloads.installers" {
		t.Fatalf("installer rule widened file selection: %+v", r)
	}
}
