package ui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestSpaceFailedRefreshPreservesFreshness(t *testing.T) {
	for _, stale := range []bool{false, true} {
		for _, hierarchy := range []bool{false, true} {
			for _, failure := range []string{"canceled", "truncated", "unreadable"} {
				t.Run(fmt.Sprintf("stale-%t-hierarchy-%t-%s", stale, hierarchy, failure), func(t *testing.T) {
					a, root, original := spaceSnapshotFixture(t)
					d := a.pages[page(scan.Space)]
					if !hierarchy {
						a.spaceSnapshot = nil
						a.spaceCache[d.scope] = spaceMeasurement{result: d.result, at: d.scannedAt}
					}
					if stale {
						a.markPageStale(page(scan.Space))
					}
					failed := scan.Result{}
					switch failure {
					case "canceled":
						failed.Canceled = true
					case "truncated":
						failed.Truncated = true
					case "unreadable":
						failed.Skipped = 1
					}
					if !a.acceptSpaceResult(d, failed, time.Now()) || d.stale != stale || !d.cached {
						t.Fatalf("retained measurement freshness changed: stale=%t cached=%t", d.stale, d.cached)
					}
					if hierarchy {
						a.openSpace(filepath.Join(root, "folder-00"))
						a.openSpace(root)
						if a.pages[a.page].stale != stale {
							t.Fatal("navigation lost retained measurement freshness")
						}
						v := native.NewTester(a.view, 960, 680)
						if stale && !v.HasText("清理后容量可能已变化，可刷新") {
							t.Fatal("clearing the temporary message hid the stale warning")
						}
					}
					if !a.acceptSpaceResult(a.pages[a.page], original, time.Now()) || a.pages[a.page].stale {
						t.Fatal("a replacement hierarchy did not clear the stale flag")
					}
				})
			}
		}
	}
}

func TestTrashShowsHiddenSelections(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			for _, contrast := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s-%d-contrast-%t", appearance, size[0], contrast), func(t *testing.T) {
					a := newApp("/Users/demo")
					a.page = page(scan.Trash)
					a.config.Appearance = appearance
					d := a.pages[a.page]
					d.scanned = true
					d.result.Entries = []scan.Entry{{Name: "Archive", Path: "/Users/demo/.Trash/archive", Size: 10, Removable: true}, {Name: "Video", Path: "/Users/demo/.Trash/video", Size: 20, Removable: true}}
					d.selected = []bool{true, true}
					d.recount()
					d.query = "Archive"
					d.filter()
					v := native.NewTesterWith(a.view, size[0], size[1], native.TesterOptions{Preferences: native.Preferences{HighContrast: contrast, ReduceTransparency: contrast, ReduceMotion: contrast}})
					label := "已选 2 项 · 30 B · 筛选外 1 项"
					if d.hiddenSelected != 1 || !v.HasText(label) {
						t.Fatalf("permanent-delete scope is not explicit: %v", v.Texts())
					}
					for _, text := range []string{label, "永久删除所选…", "清理全部…", "全选", "取消选择"} {
						bounds, ok := v.Find(text)
						if !ok || bounds.W <= 0 || bounds.X+bounds.W > float32(size[0]) || bounds.Y+bounds.H > float32(size[1]) {
							t.Fatalf("footer control %q clipped: %+v", text, bounds)
						}
					}
					if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
						if err := os.MkdirAll(dir, 0700); err != nil {
							t.Fatal(err)
						}
						f, err := os.Create(filepath.Join(dir, fmt.Sprintf("trash-hidden-%s-%d-contrast-%t.png", appearance, size[0], contrast)))
						if err != nil {
							t.Fatal(err)
						}
						err = png.Encode(f, v.Image())
						f.Close()
						if err != nil {
							t.Fatal(err)
						}
					}
					// Selecting the filtered row must preserve the hidden choice.
					d.selected[0] = false
					d.recount()
					v.Frame()
					if err := v.Click("全选"); err != nil {
						t.Fatal(err)
					}
					if d.count != 2 || d.hiddenSelected != 1 || !d.selected[1] {
						t.Fatal("filtered select-all lost the hidden target")
					}
					d.query = "no-match"
					d.filter()
					v.Frame()
					if !v.HasText("已选 2 项 · 30 B · 筛选外 2 项") {
						t.Fatal("empty filtered list hid the permanent-delete scope")
					}
					if err := v.Click("清除搜索"); err != nil {
						t.Fatal(err)
					}
					if d.count != 2 || d.hiddenSelected != 0 {
						t.Fatal("clearing search changed selected targets")
					}
					if err := v.Click("取消选择"); err != nil {
						t.Fatal(err)
					}
					if d.count != 0 || d.hiddenSelected != 0 {
						t.Fatal("cancel selection left a hidden permanent-delete target")
					}
				})
			}
		}
	}
}

func TestRecycledPageStorageMatchesSurvivingEntries(t *testing.T) {
	const count = 20000
	for _, remaining := range []int{0, 1, 20, count - 1, count} {
		t.Run(fmt.Sprint(remaining), func(t *testing.T) {
			d := &pageData{query: "cache", result: scan.Result{Entries: make([]scan.Entry, count)}, selected: make([]bool, count)}
			paths := make([]string, 0, count-remaining)
			for i := range d.result.Entries {
				path := fmt.Sprintf("/demo/cache/%05d", i)
				d.result.Entries[i] = scan.Entry{Path: path, Name: "cache", Removable: true, Size: int64(i + 1)}
				d.selected[i] = true
				if i < count-remaining {
					paths = append(paths, path)
				}
			}
			d.recount()
			d.filter()
			d.prepareCleanup()
			d.dropEntries(paths)
			if len(d.result.Entries) != remaining || cap(d.result.Entries) != remaining || cap(d.selected) != remaining || len(d.visible) != remaining || d.count != remaining {
				t.Fatalf("retained stale entries or selection: entries=%d cap=%d selection-cap=%d count=%d", len(d.result.Entries), cap(d.result.Entries), cap(d.selected), d.count)
			}
			for i, entry := range d.result.Entries {
				if entry.Path != fmt.Sprintf("/demo/cache/%05d", count-remaining+i) || !d.selected[i] {
					t.Fatal("survivor order or selection changed")
				}
			}
			if remaining == 0 && (d.searchSource != nil || cap(d.searchText) != 0 || cap(d.visible) != 0 || len(d.cleanup.groups) != 0 || cap(d.cleanup.rows) != 0) {
				t.Fatal("empty page retained its search or presentation cache")
			}
		})
	}
}

func TestSpaceReselectedScopeRestoresSnapshotFreshness(t *testing.T) {
	for _, stale := range []bool{false, true} {
		for _, hierarchy := range []bool{false, true} {
			t.Run(fmt.Sprintf("stale-%t-hierarchy-%t", stale, hierarchy), func(t *testing.T) {
				a, root, original := spaceSnapshotFixture(t)
				if !hierarchy {
					d := a.pages[page(scan.Space)]
					a.spaceSnapshot = nil
					a.spaceCache[root] = spaceMeasurement{result: d.result, at: d.scannedAt}
				}
				if stale {
					a.markPageStale(page(scan.Space))
				}
				// Choosing the same directory creates a new page before scanning.
				a.pages[page(scan.Space)] = &pageData{scope: root, scopeRoot: root}
				d := a.pages[page(scan.Space)]
				if !a.acceptSpaceResult(d, scan.Result{Canceled: true}, time.Now()) || d.stale != stale {
					t.Fatalf("restored snapshot lost freshness after scope reselection: stale=%t want=%t", d.stale, stale)
				}
				a.openSpace(root)
				if a.pages[page(scan.Space)].stale != stale {
					t.Fatal("navigation lost the restored snapshot's freshness")
				}
				a.message = ""
				v := native.NewTester(a.view, 960, 680)
				if stale && !v.HasText("清理后容量可能已变化，可刷新") {
					t.Fatal("restoring an invalidated snapshot hid the refresh warning")
				}
				d = a.pages[page(scan.Space)]
				if !a.acceptSpaceResult(d, original, time.Now()) || d.stale || a.spaceSnapshot.stale {
					t.Fatal("a successful replacement measurement did not reset freshness")
				}
			})
		}
	}
}

func TestProtectionPruningReleasesRemovedEntryStorage(t *testing.T) {
	const count = 20000
	for _, remaining := range []int{0, 1, count} {
		t.Run(fmt.Sprint(remaining), func(t *testing.T) {
			a := newApp("/Users/demo")
			d := a.pages[page(scan.Large)]
			d.scanned = true
			d.query = "cache"
			d.result.Entries = make([]scan.Entry, count)
			d.selected = make([]bool, count)
			for i := range d.result.Entries {
				parent := "/demo/cache/keep"
				if i < count-remaining {
					parent = "/demo/cache/protected"
				}
				d.result.Entries[i] = scan.Entry{Path: fmt.Sprintf("%s/%05d", parent, i), Name: "cache", Removable: true, Size: 1}
				d.selected[i] = true
			}
			d.recount()
			d.filter()
			d.prepareCleanup()
			a.config.ProtectedPaths = []string{"/demo/cache/protected"}
			a.pruneProtectedEntries()
			if len(d.result.Entries) != remaining || cap(d.result.Entries) != remaining || cap(d.selected) != remaining || len(d.visible) != remaining || d.count != 0 || d.hiddenSelected != 0 {
				t.Fatalf("pruning retained excess storage or selection: entries=%d cap=%d selected-cap=%d count=%d", len(d.result.Entries), cap(d.result.Entries), cap(d.selected), d.count)
			}
			if remaining == 0 && (d.searchSource != nil || cap(d.searchText) != 0 || cap(d.visible) != 0 || cap(d.cleanup.rows) != 0) {
				t.Fatal("empty protected page retained search or presentation data")
			}
		})
	}
}
