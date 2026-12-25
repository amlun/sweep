package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChromiumMultiFileEntriesStayTogether(t *testing.T) {
	for _, rel := range []string{"Library/Caches/Google/Chrome/Default/Cache/Cache_Data", "Library/Application Support/Cursor/Cache/Cache_Data"} {
		t.Run(rel, func(t *testing.T) {
			home := testDir(t)
			root := filepath.Join(home, rel)
			for _, name := range []string{"0123456789abcdef_0", "0123456789abcdef_1", "fedcba9876543210_0"} {
				path := filepath.Join(root, name)
				writeFile(t, path, "old cache")
				ageTree(t, path)
			}
			writeFile(t, filepath.Join(root, "index"), "current index")
			o := Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}
			r := Run(context.Background(), o, nil)
			if r.Skipped != 0 || len(r.Entries) != 1 || (r.Entries[0].Name != "fedcba9876543210_0" && r.Entries[0].Name != "Cache") {
				t.Fatalf("split cache entry was offered: %+v", r)
			}
			e := r.Entries[0]
			writeFile(t, filepath.Join(root, "fedcba9876543210_s"), "new sparse stream")
			if err := Revalidate(context.Background(), e); err == nil {
				t.Fatal("new companion did not prevent recycling")
			}
			ageTree(t, home)
			r = Run(context.Background(), o, nil)
			if len(r.Entries) != 1 || !r.Entries[0].Directory {
				t.Fatalf("wholly old cache was not promoted: %+v", r)
			}
			if err := Revalidate(context.Background(), r.Entries[0]); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestChromiumBlockStoreIsNotSplit(t *testing.T) {
	for _, leaf := range []string{"Cache/Cache_Data", "GPUCache", "DawnGraphiteCache", "DawnWebGPUCache"} {
		t.Run(leaf, func(t *testing.T) {
			home := testDir(t)
			root := filepath.Join(home, "Library/Application Support/Cursor", leaf)
			for _, name := range []string{"index", "data_0", "f_000001"} {
				path := filepath.Join(root, name)
				writeFile(t, path, "old block")
				ageTree(t, path)
			}
			writeFile(t, filepath.Join(root, "data_1"), "active shared block")
			r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles}, nil)
			if len(r.Entries) != 1 || !r.Entries[0].Directory || r.Entries[0].Removable || !r.Entries[0].PolicyKept() || filepath.Base(r.Entries[0].Path) == "data_1" {
				t.Fatalf("shared block store was split: %+v", r)
			}
			ageTree(t, home)
			r = Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles}, nil)
			if len(r.Entries) != 1 || !r.Entries[0].Directory || !r.Entries[0].Removable {
				t.Fatalf("complete old store was hidden: %+v", r)
			}
			if err := Revalidate(context.Background(), r.Entries[0]); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCacheDependencyBoundaries(t *testing.T) {
	for _, tool := range []string{"Code", "Cursor", "CodeBuddy CN", "Code - Insiders", "VSCodium", "Antigravity", "Antigravity IDE", "Trae", "Trae CN", "Windsurf", "Kiro", "GitHub Desktop"} {
		t.Run(tool, func(t *testing.T) {
			home := testDir(t)
			root := filepath.Join(home, "Library/Application Support", tool, "Cache/Cache_Data")
			path := filepath.Join(root, "0123456789abcdef_0")
			writeFile(t, path, "old cache")
			ageTree(t, path)
			writeFile(t, filepath.Join(root, "index"), "current index")
			o := Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles}
			r := Run(context.Background(), o, nil)
			if len(r.Entries) != 1 {
				t.Fatalf("independent entry missed: %+v", r)
			}
			e := r.Entries[0]
			writeFile(t, filepath.Join(root, "data_0"), "new shared storage")
			if err := Revalidate(context.Background(), e); err == nil {
				t.Fatal("new shared store was not rechecked")
			}
			if err := os.Remove(filepath.Join(root, "data_0")); err != nil {
				t.Fatal(err)
			}
			outside := testDir(t)
			if err := os.Symlink(outside, path[:len(path)-1]+"1"); err != nil {
				t.Fatal(err)
			}
			r = Run(context.Background(), o, nil)
			for _, got := range r.Entries {
				if got.Removable {
					t.Fatalf("linked companion was ignored: %+v", r)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := cacheCompanionHold(ctx, e.policy.scope, path); !errors.Is(err, context.Canceled) {
				t.Fatalf("cancellation lost: %v", err)
			}
		})
	}
}

func TestEditorCacheRequiresKnownIdleFiles(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Library/Application Support/Cursor/Cache/Cache_Data")
	writeFile(t, filepath.Join(root, "payload"), "old cache")
	ageTree(t, home)
	for _, state := range []struct{ open, known, kept bool }{{true, true, false}, {false, false, true}} {
		r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: func(context.Context, string) (bool, bool, error) { return state.open, state.known, nil }}, nil)
		if len(r.Entries) != 1 || r.Entries[0].Removable || r.Entries[0].PolicyKept() != state.kept {
			t.Fatalf("busy or unknown editor cache became removable: %+v", r)
		}
	}
}

func TestChromiumWholeStoreRetainsSafetyChecks(t *testing.T) {
	for _, change := range []string{"protected", "running", "unknown-owner", "busy", "unknown-files", "changed", "canceled"} {
		t.Run(change, func(t *testing.T) {
			home := testDir(t)
			root := filepath.Join(home, "Library/Application Support/Cursor/GPUCache")
			block := filepath.Join(root, "data_0")
			writeFile(t, block, "old shared block")
			writeFile(t, filepath.Join(root, "index"), "old index")
			ageTree(t, home)
			running, ownerKnown, busy, filesKnown := false, true, false, true
			o := Options{Mode: Deep, Home: home,
				Process:  func(context.Context, []string) (bool, bool, error) { return running, ownerKnown, nil },
				OpenFile: func(context.Context, string) (bool, bool, error) { return busy, filesKnown, nil },
			}
			r := Run(context.Background(), o, nil)
			if len(r.Entries) != 1 || r.Entries[0].Path != root {
				t.Fatalf("complete store missing: %+v", r)
			}
			e := r.Entries[0]
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch change {
			case "protected":
				o.ProtectedPaths = []string{block}
				if protected := Run(ctx, o, nil); len(protected.Entries) != 0 {
					t.Fatalf("protected child did not block whole store: %+v", protected)
				}
				e = BindUserProtection(e, o.ProtectedPaths)
			case "running":
				running = true
			case "unknown-owner":
				ownerKnown = false
			case "busy":
				busy = true
			case "unknown-files":
				filesKnown = false
			case "changed":
				writeFile(t, block, "updated shared block")
			case "canceled":
				cancel()
			}
			if err := Revalidate(ctx, e); err == nil {
				t.Fatal("whole-store policy bypassed safety check")
			}
		})
	}
}

func TestSafariBlobStaysWithItsRecord(t *testing.T) {
	for _, rel := range browserCacheFixtures[2:] {
		t.Run(rel, func(t *testing.T) {
			home := testDir(t)
			root := filepath.Join(home, rel)
			record := filepath.Join(root, strings.Repeat("a", 40))
			writeFile(t, record, "old inline record")
			ageTree(t, record)
			o := Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, RunningBundles: closedBrowserBundles}
			r := Run(context.Background(), o, nil)
			if len(r.Entries) != 1 || !r.Entries[0].Directory || !r.Entries[0].Removable {
				t.Fatalf("standalone old record missed: %+v", r)
			}
			e := r.Entries[0]
			writeFile(t, record+"-blob", "shared body")
			ageTree(t, record+"-blob")
			if err := Revalidate(context.Background(), e); err == nil {
				t.Fatal("record with a new companion remained independently removable")
			}
			writeFile(t, record, "recently accessed record")
			r = Run(context.Background(), o, nil)
			if len(r.Entries) != 1 || !r.Entries[0].Directory || !r.Entries[0].Removable {
				t.Fatalf("whole closed-browser cache missing: %+v", r)
			}
		})
	}
}
