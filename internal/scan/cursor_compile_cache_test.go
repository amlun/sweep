package scan

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCursorCompileCaches(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Caches/cursor-compile-cache")
	molten := filepath.Join(home, "Library/Application Support/Cursor/molten")
	compile := filepath.Join(molten, "compile-cache")
	sibling := cache + "-old"
	for _, root := range []string{cache, compile, sibling} {
		writeFile(t, filepath.Join(root, "v26.15.0-arm64-310b2ce3-501/abc"), "cache")
		writeFile(t, filepath.Join(root, "v26.15.1-arm64-310b2ce3-501/def"), "cache")
	}
	for _, path := range []string{"cloud-blobs/data", "media-cache/data", "logs/log", "prefs", "account.json", "config.json", "compile-cache-old/data"} {
		writeFile(t, filepath.Join(molten, path), "keep")
	}
	ageTree(t, home)
	for _, mode := range []Mode{Smart, Deep} {
		t.Run(string(mode), func(t *testing.T) {
			running, known := false, true
			o := Options{Home: home, Mode: mode, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles,
				Process: func(_ context.Context, names []string) (bool, bool, error) {
					if !slices.Equal(names, []string{"Cursor", "Electron"}) {
						t.Fatalf("unexpected owners: %v", names)
					}
					return running, known, nil
				},
			}
			scan := func() []Entry {
				t.Helper()
				want := map[string]string{cache: "app.cursor.compile-cache", compile: "app.cursor.molten-compile-cache", sibling: "macos.user-caches"}
				var caches []Entry
				for _, e := range Run(t.Context(), o, nil).Entries {
					if id, ok := want[e.Path]; !ok || id != e.RuleID || !e.Directory || e.Override {
						t.Fatalf("unexpected or duplicate item: %+v", e)
					}
					delete(want, e.Path)
					if e.Path == sibling {
						continue
					}
					if e.Removable != (known && !running) {
						t.Fatalf("running=%v known=%v: %+v", running, known, e)
					}
					caches = append(caches, e)
				}
				if len(want) > 0 {
					t.Fatalf("missing caches: %v", want)
				}
				return caches
			}
			entries := scan()
			running = true
			scan()
			report := Recycle(t.Context(), entries, func(path string) error {
				t.Fatalf("recycled after Cursor started: %s", path)
				return nil
			})
			if len(report.Failed) != 2 {
				t.Fatalf("expected two owner holds: %+v", report)
			}
			running, known = false, false
			scan()
			known = true
			o.ProtectedPaths = []string{filepath.Join(cache, "v26.15.0-arm64-310b2ce3-501/abc"), compile}
			for _, e := range Run(t.Context(), o, nil).Entries {
				if e.Path != sibling {
					t.Fatalf("protected cache listed: %+v", e)
				}
			}
			report = Recycle(t.Context(), entries, func(string) error { return nil })
			if report.Moved != 2 {
				t.Fatalf("idle caches failed revalidation: %+v", report)
			}
		})
	}
}

func TestCursorCompileCacheExcludesUnsafeRoots(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, "Library/Caches/cursor-compile-cache")
	writeFile(t, cache, "not a directory")
	molten := filepath.Join(home, "Library/Application Support/Cursor/molten")
	writeFile(t, filepath.Join(molten, "account/data"), "keep")
	if err := os.Symlink("account", filepath.Join(molten, "compile-cache")); err != nil {
		t.Fatal(err)
	}
	ageTree(t, home)
	for _, mode := range []Mode{Smart, Deep} {
		r := Run(t.Context(), Options{Home: home, Mode: mode, Process: idleOwners, OpenFile: closedBrowserFiles}, nil)
		if len(r.Entries) != 0 {
			t.Fatalf("unsafe roots listed: %+v", r.Entries)
		}
	}
}
