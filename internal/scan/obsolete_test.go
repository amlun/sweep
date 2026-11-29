package scan

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestObsoleteExtensionCleanupListsOnlyMarkedDirectories(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, ".cursor/extensions")
	if err := os.MkdirAll(root, 0700); err != nil {
		if os.IsPermission(err) {
			t.Skip("sandbox blocks editor extension directories")
		}
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "kept.publisher-1.0.0/package.json"), "{}")
	writeFile(t, filepath.Join(root, "old.publisher-1.0.0/package.json"), "{}")
	writeFile(t, filepath.Join(root, "false.publisher-1.0.0/package.json"), "{}")
	outside := testDir(t)
	writeFile(t, filepath.Join(outside, "secret"), "no")
	if err := os.Symlink(outside, filepath.Join(root, "linked.publisher-1.0.0")); err != nil {
		t.Fatal(err)
	}
	ageTree(t, root)
	manifest := map[string]any{
		"old.publisher-1.0.0":     true,
		"false.publisher-1.0.0":   false,
		"missing.publisher-1.0.0": true,
		"../escape":               true,
		"nested/child":            true,
		"linked.publisher-1.0.0":  true,
		".obsolete":               true,
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".obsolete"), data, 0600); err != nil {
		t.Fatal(err)
	}
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Name != "old.publisher-1.0.0" || !r.Entries[0].Removable || r.Entries[0].RuleID != "developer.cursor-obsolete" {
		t.Fatalf("obsolete list was not exact: %+v", r.Entries)
	}
	running := func(context.Context, []string) (bool, bool, error) { return true, true, nil }
	r = Run(context.Background(), Options{Mode: Deep, Home: home, Process: running}, nil)
	if len(r.Entries) != 1 || r.Entries[0].Removable || r.Entries[0].Note == "" {
		t.Fatalf("running editor did not keep the obsolete extension: %+v", r.Entries)
	}
	if err := os.WriteFile(filepath.Join(root, ".obsolete"), []byte(`{"old.publisher-1.0.0": true} trailing`), 0600); err != nil {
		t.Fatal(err)
	}
	r = Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners}, nil)
	if len(r.Entries) != 0 || r.Skipped == 0 {
		t.Fatalf("broken obsolete manifest still selected directories: %+v", r)
	}
}

func TestObsoleteExtensionIsMeasuredProtectedAndRecyclable(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, ".vscode/extensions")
	old := filepath.Join(root, "old.publisher-1.0.0")
	writeFile(t, filepath.Join(old, "dist/extension.js"), string(make([]byte, 64<<10)))
	if err := os.WriteFile(filepath.Join(root, ".obsolete"), []byte(`{"old.publisher-1.0.0": true}`), 0600); err != nil {
		t.Fatal(err)
	}
	ageTree(t, old)
	noApps := func(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil }
	protected := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, RunningBundles: noApps, ProtectedPaths: []string{filepath.Join(old, "dist")}}, nil)
	for _, e := range protected.Entries {
		if e.Path == old {
			t.Fatalf("protected extension offered for cleanup: %+v", e)
		}
	}
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, RunningBundles: noApps}, nil)
	var entry *Entry
	for i := range r.Entries {
		if r.Entries[i].Path == old {
			entry = &r.Entries[i]
		}
	}
	if entry == nil || !entry.Removable || entry.Size < 64<<10 {
		t.Fatalf("obsolete extension not measured as a tree: %+v", r.Entries)
	}
	var moved []string
	report := Recycle(context.Background(), []Entry{*entry}, func(path string) error { moved = append(moved, path); return nil })
	if report.Moved != 1 || len(moved) != 1 || moved[0] != old {
		t.Fatalf("obsolete extension could not be recycled: %+v", report)
	}
}
