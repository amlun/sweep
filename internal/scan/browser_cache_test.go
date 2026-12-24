package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

var browserCacheFixtures = []string{
	"Library/Application Support/Arc/User Data/Default/Cache/Cache_Data",
	"Library/Application Support/Arc/Profile 1/Code Cache/js",
	"Library/Application Support/Vivaldi/Profile 1/Code Cache/js",
	"Library/Caches/Firefox/Profiles/abc.default/cache2/entries",
	"Library/Caches/Firefox/xyz.default/cache2/entries",
	"Library/Application Support/Firefox/Profiles/abc.default/cache2/entries",
	"Library/Caches/Google/Chrome/Default/Cache/Cache_Data",
	"Library/Caches/Google/Chrome/Profile 1/Code Cache/js",
	"Library/Caches/com.apple.Safari/WebKit/NetworkCache/Version 16/Records/partition/type",
	"Library/Caches/com.apple.Safari/WebKitCache/Version 17/Blobs/body",
	"Library/Containers/com.apple.Safari/Data/Library/Caches/WebKit/NetworkCache/Version 16/Records/partition/type",
	"Library/Containers/com.apple.Safari/Data/Library/Caches/com.apple.Safari/WebKitCache/Version 17/Blobs/body",
}

func closedBrowserFiles(context.Context, string) (bool, bool, error)          { return false, true, nil }
func closedBrowserBundles(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil }

func TestClosedBrowserCachesIncludeRecentContents(t *testing.T) {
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
				"Library/Caches/Firefox/abc.default/Cache/data",
				"Library/Caches/Firefox/Profiles/abc.default/GPUCache/data",
				"Library/Application Support/Firefox/Profiles/abc.default/Code Cache/data",
				"Library/Application Support/Firefox/Profiles/abc.default/cookies.sqlite",
				"Library/Application Support/Firefox/Profiles/abc.default/places.sqlite",
				"Library/Application Support/Firefox/Profiles/abc.default/logins.json",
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
				if !e.Directory || !e.Removable {
					t.Fatalf("unexpected browser candidate: %+v", e)
				}
				found[e.Path] = true
				if err := Revalidate(context.Background(), e); err != nil {
					t.Fatalf("browser entry failed revalidation: %v", err)
				}
			}
			for _, rel := range browserCacheFixtures {
				if !found[browserFixtureLeaf(home, rel)] {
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
	opts := Options{Mode: Deep, Home: home, Process: probe, OpenFile: closedBrowserFiles}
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
				held := Run(context.Background(), opts, nil)
				if len(held.Entries) != 1 {
					t.Fatalf("held browser cache was hidden: %+v", held)
				}
				for _, e := range held.Entries {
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
				held := Run(context.Background(), opts, nil)
				if len(held.Entries) != 1 {
					t.Fatalf("held browser cache was hidden: %+v", held)
				}
				for _, e := range held.Entries {
					if e.Removable {
						t.Fatalf("open or unknown cache removable: %+v", e)
					}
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

func TestBrowserSharedStoresAreWholeEvenWhenRecent(t *testing.T) {
	for _, mode := range []Mode{Smart, Deep} {
		home := testDir(t)
		for _, rel := range browserCacheFixtures {
			root := filepath.Join(home, rel)
			for _, name := range []string{"index", "data_0", "data_1", "f_000001", "Blobs/body", "recent"} {
				writeFile(t, filepath.Join(root, name), "cache")
			}
		}
		r := Run(context.Background(), Options{Mode: mode, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: func(context.Context) (map[string]struct{}, bool, error) {
			return map[string]struct{}{"com.apple.Safari": {}}, true, nil
		}}, nil)
		if len(r.Entries) != len(browserCacheFixtures) {
			t.Fatal(r)
		}
		for _, e := range r.Entries {
			if !e.Directory || !e.Removable {
				t.Fatal(e)
			}
			if err := Revalidate(context.Background(), e); err != nil {
				t.Fatal(err)
			}
			var fragmentPath string
			for _, rel := range browserCacheFixtures {
				if browserFixtureLeaf(home, rel) == e.Path {
					fragmentPath = filepath.Join(home, rel, "index")
				}
			}
			fragment, err := Capture(context.Background(), e.Root, fragmentPath, e.Category)
			if err != nil {
				t.Fatal(err)
			}
			if Revalidate(context.Background(), withRule(fragment, e.policy)) == nil {
				t.Fatal("partial store accepted")
			}
		}
	}
}

func browserFixtureLeaf(home, rel string) string {
	path := filepath.Join(home, rel)
	for filepath.Base(path) != "Cache" && filepath.Base(path) != "Code Cache" && filepath.Base(path) != "NetworkCache" && filepath.Base(path) != "WebKitCache" && filepath.Base(path) != "cache2" {
		path = filepath.Dir(path)
	}
	return path
}

func TestExpandedBrowserCacheLeavesExcludePersonalData(t *testing.T) {
	for _, mode := range []Mode{Smart, Deep} {
		home := testDir(t)
		paths := []string{
			"Application Support/Google/Chrome/Default/GPUCache",
			"Application Support/Arc/User Data/Default/Cache",
			"Application Support/Arc/User Data/ShaderCache",
			"Application Support/Arc/Profile 1/Code Cache",
			"Application Support/Arc/Profile 1/GPUCache",
			"Application Support/Arc/Profile 1/DawnCache",
			"Application Support/Arc/Profile 1/GrShaderCache",
			"Application Support/Arc/Profile 1/GraphiteDawnCache",
			"Application Support/Arc/ShaderCache",
			"Application Support/Arc/GrShaderCache",
			"Application Support/Arc/GraphiteDawnCache",
			"Application Support/Vivaldi/Profile 1/Code Cache",
			"Application Support/Vivaldi/ShaderCache",
			"Application Support/Google/Chrome/ShaderCache",
			"Application Support/Google/Chrome/GPUPersistentCache",
			"Application Support/Google/Chrome/extensions_crx_cache",
			"Application Support/Microsoft Edge/Profile 1/Code Cache",
			"Caches/Microsoft Edge/Default/Cache",
			"Application Support/BraveSoftware/Brave-Browser/Default/DawnCache",
			"Caches/BraveSoftware/Brave-Browser/Default/Cache",
			"Caches/Firefox/Profiles/abc.default/cache2",
		}
		for _, path := range paths {
			writeFile(t, filepath.Join(home, "Library", path, "data_0"), "recent cache")
		}
		for _, name := range []string{"Cookies", "History", "Login Data", "Local Storage/db", "IndexedDB/db", "Service Worker/CacheStorage/data", "Service Worker/ScriptCache/data"} {
			for _, profile := range []string{"Google/Chrome/Default", "Arc/User Data/Default", "Arc/Profile 1", "Vivaldi/Profile 1"} {
				writeFile(t, filepath.Join(home, "Library/Application Support", profile, name), "personal")
			}
		}
		r := Run(context.Background(), Options{Mode: mode, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles}, nil)
		if len(r.Entries) != len(paths) {
			t.Fatal(r)
		}
		expected := map[string]bool{}
		for _, path := range paths {
			expected[filepath.Join(home, "Library", path)] = true
		}
		for _, e := range r.Entries {
			if !expected[e.Path] || !e.Removable {
				t.Fatal(e)
			}
			report := Recycle(context.Background(), []Entry{e}, func(path string) error {
				if path != e.Path {
					t.Fatal(path)
				}
				return nil
			})
			if report.Moved != 1 {
				t.Fatal(report)
			}
		}
	}
}
