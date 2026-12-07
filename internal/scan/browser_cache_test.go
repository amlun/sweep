package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

var browserCacheFixtures = []string{
	"Library/Caches/Google/Chrome/Default/Cache/Cache_Data",
	"Library/Caches/Google/Chrome/Profile 1/Code Cache/js",
	"Library/Caches/com.apple.Safari/WebKit/NetworkCache/Version 16/Records/partition/type",
	"Library/Containers/com.apple.Safari/Data/Library/Caches/WebKit/NetworkCache/Version 16/Records/partition/type",
}

func closedBrowserFiles(context.Context, string) (bool, bool, error)          { return false, true, nil }
func closedBrowserBundles(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil }

func TestBrowserCachesFindOldEntriesBesideFreshIndex(t *testing.T) {
	for _, mode := range []Mode{Smart, Deep} {
		t.Run(string(mode), func(t *testing.T) {
			home := testDir(t)
			for _, rel := range browserCacheFixtures {
				root := filepath.Join(home, rel)
				writeFile(t, filepath.Join(root, "old-entry"), "old cache")
				ageTree(t, filepath.Join(root, "old-entry"))
				writeFile(t, filepath.Join(root, "index"), "fresh index")
			}
			// These can contain offline pages, credentials or editor state. Even an
			// entirely old tree must stay outside the new browser cache scopes.
			for _, rel := range []string{
				"Library/Caches/Google/Chrome/Default/Service Worker/CacheStorage/data",
				"Library/Caches/Google/Chrome/Default/unknown/data",
				"Library/Application Support/Google/Chrome/Default/Cookies",
				"Library/Application Support/Google/Chrome/Default/History",
				"Library/Containers/com.apple.Safari/Data/Library/Caches/WebKit/CacheStorage/data",
				"Library/Containers/com.apple.Safari/Data/Library/Safari/History.db",
			} {
				path := filepath.Join(home, rel)
				writeFile(t, path, "personal data")
				ageTree(t, path)
			}
			r := Run(context.Background(), Options{Mode: mode, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}, nil)
			if r.Skipped != 0 || len(r.Entries) != len(browserCacheFixtures) {
				t.Fatalf("missing browser caches: %+v", r)
			}
			found := map[string]bool{}
			for _, e := range r.Entries {
				if e.Name != "old-entry" || !e.Removable {
					t.Fatalf("unexpected browser candidate: %+v", e)
				}
				found[filepath.Dir(e.Path)] = true
				if err := Revalidate(context.Background(), e); err != nil {
					t.Fatalf("browser entry failed revalidation: %v", err)
				}
			}
			for _, rel := range browserCacheFixtures {
				if !found[filepath.Join(home, rel)] {
					t.Errorf("cache was missed: %s", rel)
				}
			}
		})
	}
}

func TestCursorCachesFindOldEntriesAndHoldRunningOwner(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Library/Application Support/Cursor/Cache/Cache_Data")
	writeFile(t, filepath.Join(root, "old-entry"), "old cache")
	ageTree(t, filepath.Join(root, "old-entry"))
	writeFile(t, filepath.Join(root, "index"), "fresh index")
	running, known := false, true
	probe := func(context.Context, []string) (bool, bool, error) { return running, known, nil }
	opts := Options{Mode: Deep, Home: home, Process: probe}
	r := Run(context.Background(), opts, nil)
	if len(r.Entries) != 1 || r.Entries[0].Name != "old-entry" || !r.Entries[0].Removable {
		t.Fatalf("Cursor cache missed while closed: %+v", r)
	}
	running = true
	if err := Revalidate(context.Background(), r.Entries[0]); err == nil {
		t.Fatal("Cursor was opened after scanning but cache remained removable")
	}
	for _, state := range []struct{ running, known bool }{{true, true}, {false, false}} {
		running, known = state.running, state.known
		r = Run(context.Background(), opts, nil)
		if len(r.Entries) != 1 || r.Entries[0].Removable {
			t.Fatalf("Cursor owner protection lost: %+v", r)
		}
	}
}

func TestBrowserCacheSafety(t *testing.T) {
	for _, rel := range browserCacheFixtures {
		t.Run(rel, func(t *testing.T) {
			home := testDir(t)
			root := filepath.Join(home, rel)
			path := filepath.Join(root, "old-entry")
			writeFile(t, path, "old cache")
			ageTree(t, path)
			writeFile(t, filepath.Join(root, "index"), "fresh")
			running, known := false, true
			probe := func(context.Context, []string) (bool, bool, error) { return running, known, nil }
			busy, fileKnown := false, true
			openFile := func(context.Context, string) (bool, bool, error) { return busy, fileKnown, nil }
			opts := Options{Mode: Deep, Home: home, Process: probe, OpenFile: openFile, RunningBundles: closedBrowserBundles}
			r := Run(context.Background(), opts, nil)
			if len(r.Entries) != 1 || !r.Entries[0].Removable {
				t.Fatalf("missing fixture candidate: %+v", r)
			}
			entry := r.Entries[0]
			for _, state := range []struct{ running, known bool }{{true, true}, {false, false}} {
				running, known = state.running, state.known
				if err := Revalidate(context.Background(), entry); err == nil {
					t.Fatal("owner was not checked again")
				}
				for _, e := range Run(context.Background(), opts, nil).Entries {
					if e.Removable {
						t.Fatalf("generic rule bypassed browser owner hold: %+v", e)
					}
				}
			}
			running, known = false, true
			for _, state := range []struct{ busy, known bool }{{true, true}, {false, false}} {
				busy, fileKnown = state.busy, state.known
				if err := Revalidate(context.Background(), entry); err == nil {
					t.Fatal("open or unknown cache accepted")
				}
				if r := Run(context.Background(), opts, nil); len(r.Entries) != 0 {
					t.Fatalf("open or unknown cache listed: %+v", r)
				}
			}
			busy, fileKnown = false, true
			opts.ProtectedPaths = []string{path}
			if r := Run(context.Background(), opts, nil); len(r.Entries) != 0 {
				t.Fatalf("protected cache listed: %+v", r)
			}
			opts.ProtectedPaths = nil
			writeFile(t, path, "changed cache")
			if err := Revalidate(context.Background(), entry); err == nil {
				t.Fatal("changed cache accepted")
			}
			outside := testDir(t)
			writeFile(t, filepath.Join(outside, "data"), "personal")
			if err := os.Rename(root, filepath.Join(testDir(t), "saved-cache")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, root); err != nil {
				t.Fatal(err)
			}
			for _, e := range Run(context.Background(), opts, nil).Entries {
				if e.Removable {
					t.Fatalf("linked cache listed: %+v", e)
				}
			}
		})
	}
}

func TestBrowserCachePromotionLimitAndCancellation(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Library/Caches/Google/Chrome")
	for _, profile := range []string{"Default", "Profile 1"} {
		writeFile(t, filepath.Join(root, profile, "Cache/Cache_Data/entry"), "old cache")
		writeFile(t, filepath.Join(root, profile, "Service Worker/CacheStorage/offline"), "offline data")
	}
	ageTree(t, root)
	opts := Options{Mode: Smart, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}
	r := Run(context.Background(), opts, nil)
	if len(r.Entries) != 2 || r.Truncated {
		t.Fatalf("wrong old-cache grouping: %+v", r)
	}
	for _, e := range r.Entries {
		if !e.Directory || e.Name != "Cache" || e.Size != int64(len("old cache")) {
			t.Fatalf("cache promoted into offline data: %+v", e)
		}
		if err := Revalidate(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	opts.Limit = 1
	r = Run(context.Background(), opts, nil)
	if len(r.Entries) != 1 || !r.Truncated {
		t.Fatalf("browser limit was ignored: %+v", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := Run(ctx, opts, nil); !r.Canceled || len(r.Entries) != 0 {
		t.Fatalf("cancellation was ignored: %+v", r)
	}
}

func TestBrowserCacheKeepsOldMetadataBesideRecentPayload(t *testing.T) {
	for _, mode := range []Mode{Smart, Deep} {
		t.Run(string(mode), func(t *testing.T) {
			home := testDir(t)
			chrome := filepath.Join(home, "Library/Caches/Google/Chrome/Default/Cache/Cache_Data")
			safari := filepath.Join(home, "Library/Containers/com.apple.Safari/Data/Library/Caches/WebKit/NetworkCache/Version 16")
			for _, path := range []string{
				filepath.Join(chrome, "index"),
				filepath.Join(chrome, "index-dir/the-real-index"),
				filepath.Join(chrome, "data_0"),
				filepath.Join(chrome, "data_1"),
				filepath.Join(chrome, "data_2"),
				filepath.Join(chrome, "data_3"),
				filepath.Join(chrome, "data_4"),
				filepath.Join(safari, "salt"),
				filepath.Join(safari, "Blobs/shared-payload"),
			} {
				writeFile(t, path, "shared metadata")
			}
			ageTree(t, home)
			for _, root := range []string{chrome, filepath.Join(safari, "Records/partition/Resource")} {
				writeFile(t, filepath.Join(root, "recent-entry"), "recent cache")
				writeFile(t, filepath.Join(root, "old-entry"), "old cache")
				ageTree(t, filepath.Join(root, "old-entry"))
			}
			opts := Options{Mode: mode, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}
			r := Run(context.Background(), opts, nil)
			if len(r.Entries) != 2 || r.Skipped != 0 {
				t.Fatalf("metadata entered partial cleanup: %+v", r)
			}
			for _, e := range r.Entries {
				if e.Name != "old-entry" {
					t.Fatalf("shared metadata was split from recent cache: %+v", e)
				}
				var paths []string
				if e.RuleID == "browser.chrome-cache" {
					paths = []string{filepath.Join(chrome, "index"), filepath.Join(chrome, "index-dir"), filepath.Join(chrome, "data_4")}
				} else {
					paths = []string{filepath.Join(safari, "salt"), filepath.Join(safari, "Blobs"), filepath.Join(safari, "Blobs/shared-payload")}
				}
				for _, path := range paths {
					metadata, err := Capture(context.Background(), e.Root, path, e.Category)
					if err != nil {
						t.Fatal(err)
					}
					if err := Revalidate(context.Background(), withRule(metadata, e.policy)); err == nil {
						t.Fatalf("shared metadata passed execution checks: %s", path)
					}
				}
			}
			// A complete old cache can still be selected as a directory; keeping
			// metadata must not make every inactive cache permanently ineligible.
			ageTree(t, home)
			r = Run(context.Background(), opts, nil)
			if len(r.Entries) != 2 {
				t.Fatalf("whole old caches were hidden: %+v", r)
			}
			for _, e := range r.Entries {
				if !e.Directory || e.Name != "Cache" && e.Name != "Version 16" {
					t.Fatalf("old cache was split unnecessarily: %+v", e)
				}
				if err := Revalidate(context.Background(), e); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
