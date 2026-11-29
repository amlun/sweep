package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecycleRechecksObsoleteExtensionEvidence(t *testing.T) {
	for _, change := range []string{"unmarked", "false", "missing", "malformed", "linked", "still marked"} {
		t.Run(change, func(t *testing.T) {
			home := testDir(t)
			root := filepath.Join(home, ".cursor/extensions")
			manifest := filepath.Join(root, ".obsolete")
			writeFile(t, filepath.Join(root, "publisher.extension-1.0.0/package.json"), "{}")
			writeFile(t, manifest, `{"publisher.extension-1.0.0":true}`)
			ageTree(t, root)
			r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners}, nil)
			if len(r.Entries) != 1 || !r.Entries[0].Removable {
				t.Fatalf("expected one obsolete extension: %+v", r)
			}
			switch change {
			case "unmarked":
				writeFile(t, manifest, `{}`)
			case "false":
				writeFile(t, manifest, `{"publisher.extension-1.0.0":false}`)
			case "missing":
				if err := os.Remove(manifest); err != nil {
					t.Fatal(err)
				}
			case "malformed":
				writeFile(t, manifest, `{"publisher.extension-1.0.0":true} trailing`)
			case "linked":
				outside := filepath.Join(testDir(t), "manifest.json")
				writeFile(t, outside, `{"publisher.extension-1.0.0":true}`)
				if err := os.Remove(manifest); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, manifest); err != nil {
					t.Fatal(err)
				}
			}
			calls := 0
			report := Recycle(context.Background(), r.Entries, func(string) error { calls++; return nil })
			if change == "still marked" {
				if report.Moved != 1 || calls != 1 || len(report.Failed) != 0 {
					t.Fatalf("valid obsolete extension was kept: %+v calls=%d", report, calls)
				}
			} else if report.Moved != 0 || calls != 0 || len(report.Failed) != 1 || !strings.Contains(report.Failed[0], "扩展") {
				t.Fatalf("extension with %s evidence was recycled: %+v calls=%d", change, report, calls)
			}
		})
	}
}

func TestRecycleRechecksOwnersBetweenCandidates(t *testing.T) {
	for _, state := range []string{"running", "unknown", "error"} {
		t.Run(state, func(t *testing.T) {
			home := testDir(t)
			cache := filepath.Join(home, ".npm/_cacache")
			for _, name := range []string{"one", "two"} {
				writeFile(t, filepath.Join(cache, name), "old")
			}
			ageTree(t, cache)
			changed := false
			probes := 0
			probe := func(context.Context, []string) (bool, bool, error) {
				probes++
				if !changed {
					return false, true, nil
				}
				switch state {
				case "running":
					return true, true, nil
				case "error":
					return false, false, errors.New("owner probe failed")
				default:
					return false, false, nil
				}
			}
			r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: probe}, nil)
			if len(r.Entries) != 2 {
				t.Fatalf("expected two npm candidates: %+v", r)
			}
			probes = 0
			report := Recycle(context.Background(), r.Entries, func(string) error { changed = true; return nil })
			if report.Moved != 1 || report.Unprocessed != 1 || len(report.Failed) != 1 || probes != 2 {
				t.Fatalf("stale %s owner answer reused: %+v probes=%d", state, report, probes)
			}
		})
	}
}

func TestRecycleRechecksApplicationsBetweenCandidates(t *testing.T) {
	for _, state := range []string{"running", "unknown", "error"} {
		t.Run(state, func(t *testing.T) {
			home := testDir(t)
			for _, name := range []string{"com.example.first", "com.example.second"} {
				path := filepath.Join(home, "Library/Caches", name)
				writeFile(t, filepath.Join(path, "old"), "old")
				ageTree(t, path)
			}
			changed := false
			probes := 0
			bundles := func(context.Context) (map[string]struct{}, bool, error) {
				probes++
				if !changed {
					return nil, true, nil
				}
				switch state {
				case "running":
					return map[string]struct{}{"com.example.first": {}, "com.example.second": {}}, true, nil
				case "error":
					return nil, false, errors.New("application probe failed")
				default:
					return nil, false, nil
				}
			}
			r := Run(context.Background(), Options{Mode: Smart, Home: home, RunningBundles: bundles}, nil)
			if len(r.Entries) != 2 || probes != 1 {
				t.Fatalf("scan should share one application snapshot: %+v probes=%d", r, probes)
			}
			probes = 0
			report := Recycle(context.Background(), r.Entries, func(string) error { changed = true; return nil })
			if report.Moved != 1 || report.Unprocessed != 1 || len(report.Failed) != 1 || probes != 2 {
				t.Fatalf("stale %s application answer reused: %+v probes=%d", state, report, probes)
			}
		})
	}
}

func TestRunningCaseVariantApplicationRetainsCache(t *testing.T) {
	for _, suffix := range []string{".app", ".APP", ".App"} {
		t.Run(suffix, func(t *testing.T) {
			home := testDir(t)
			cache := filepath.Join(home, "Library/Caches/com.example.editor")
			writeFile(t, filepath.Join(cache, "data"), "cache")
			ageTree(t, cache)
			running := false
			lookup := func(ctx context.Context) (map[string]struct{}, bool, error) {
				var paths []string
				if running {
					paths = []string{"/Applications/Editor" + suffix + "/Contents/MacOS/Editor"}
				}
				ids, known := runningBundleIDs(ctx, paths, func(context.Context, string) (string, bool) {
					return "com.example.editor", true
				})
				return ids, known, nil
			}
			opts := Options{Mode: Smart, Home: home, RunningBundles: lookup}
			result := Run(context.Background(), opts, nil)
			if len(result.Entries) != 1 || !result.Entries[0].Removable {
				t.Fatalf("idle application cache not discovered: %+v", result)
			}
			running = true
			calls := 0
			report := Recycle(context.Background(), result.Entries, func(string) error { calls++; return nil })
			if calls != 0 || report.Moved != 0 || len(report.Failed) != 1 {
				t.Fatalf("newly running %s application was ignored: %+v", suffix, report)
			}
			active := Run(context.Background(), opts, nil)
			if len(active.Entries) != 1 || active.Entries[0].Removable {
				t.Fatalf("scan offered a running %s application's cache: %+v", suffix, active)
			}
		})
	}
}

func TestRecycleStopsWhenCanceledDuringFinalValidation(t *testing.T) {
	home := testDir(t)
	cache := filepath.Join(home, ".npm/_cacache/old")
	writeFile(t, filepath.Join(cache, "data"), "cache")
	ageTree(t, cache)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cancelInProbe := false
	probe := func(context.Context, []string) (bool, bool, error) {
		if cancelInProbe {
			cancel()
		}
		return false, true, nil
	}
	result := Run(context.Background(), Options{Mode: Deep, Home: home, Process: probe}, nil)
	if len(result.Entries) != 1 || !result.Entries[0].Removable {
		t.Fatalf("expected one idle npm candidate: %+v", result)
	}
	cancelInProbe = true
	calls := 0
	report := Recycle(ctx, result.Entries, func(string) error { calls++; return nil })
	if calls != 0 || report.Moved != 0 || len(report.Removed) != 0 || report.Unprocessed != 1 || !report.Canceled || len(report.Failed) != 1 || !strings.Contains(report.Failed[0], context.Canceled.Error()) {
		t.Fatalf("cancellation did not stop the trash adapter or preserve the report: calls=%d report=%+v", calls, report)
	}
	if _, err := os.Stat(filepath.Join(cache, "data")); err != nil {
		t.Fatalf("canceled target was not preserved: %v", err)
	}
}
