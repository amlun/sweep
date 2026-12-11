package scan

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadBundleIdentifierXMLAndFallback(t *testing.T) {
	for _, tc := range []struct {
		name, data, id string
		fallback       bool
	}{
		{"xml", `<?xml version="1.0"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict><key>Other</key><array><dict><key>CFBundleIdentifier</key><string>wrong.nested.id</string></dict></array><key>CFBundleIdentifier</key><string> com.Example.editor_1 </string></dict></plist>`, "com.Example.editor_1", false},
		{"binary", "bplist00synthetic", "com.example.fallback", true},
		{"legacy", `{ CFBundleIdentifier = "com.example.legacy"; }`, "com.example.fallback", true},
		{"invalid id", `<plist><dict><key>CFBundleIdentifier</key><string>invalid</string></dict></plist>`, "com.example.fallback", true},
		{"two components", `<plist><dict><key>CFBundleIdentifier</key><string>com.editor</string></dict></plist>`, "com.example.fallback", true},
		{"duplicate key", `<plist><dict><key>CFBundleIdentifier</key><string>com.example.first</string><key>CFBundleIdentifier</key><string>com.example.last</string></dict></plist>`, "com.example.fallback", true},
		{"nested string", `<plist><dict><key>CFBundleIdentifier</key><string><string>com.example.editor</string></string></dict></plist>`, "com.example.fallback", true},
		{"multiple dictionaries", `<plist><dict><key>CFBundleIdentifier</key><string>com.example.editor</string></dict><dict/></plist>`, "com.example.fallback", true},
		{"malformed suffix", `<plist><dict><key>CFBundleIdentifier</key><string>com.example.editor</string></dict>`, "com.example.fallback", true},
		{"non string", `<plist><dict><key>CFBundleIdentifier</key><data>com.example.editor</data></dict></plist>`, "com.example.fallback", true},
		{"oversize", strings.Repeat(" ", maxBundlePlistBytes+1), "com.example.fallback", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle := filepath.Join(testDir(t), "Editor.app")
			writeFile(t, bundle+"/Contents/Info.plist", tc.data)
			calls := 0
			fallback := func(context.Context, string) (string, bool) { calls++; return "com.example.fallback", true }
			id, ok := readBundleIdentifierWithFallback(context.Background(), bundle, fallback)
			if !ok || id != tc.id || (calls == 1) != tc.fallback {
				t.Fatalf("id=%q ok=%v fallback calls=%d", id, ok, calls)
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			before := calls
			if _, ok := readBundleIdentifierWithFallback(ctx, bundle, fallback); ok || calls != before {
				t.Fatal("canceled read invoked fallback or succeeded")
			}
		})
	}
}

func TestRecycleCachesBundleIdentifiersButRechecksRunningApps(t *testing.T) {
	home := testDir(t)
	for _, name := range []string{"com.example.first", "com.example.second", "com.example.third"} {
		path := filepath.Join(home, "Library/Caches", name)
		writeFile(t, filepath.Join(path, "old"), "old")
		ageTree(t, path)
	}
	bundle := filepath.Join(testDir(t), "Editor.app")
	writeFile(t, bundle+"/Contents/Info.plist", "synthetic plist")
	late := filepath.Join(testDir(t), "Late.app")
	writeFile(t, late+"/Contents/Info.plist", "synthetic plist")
	var cache bundleIdentifierCache
	var reads atomic.Int32
	read := func(_ context.Context, path string) (string, bool) {
		reads.Add(1)
		if path == late {
			return "com.example.third", true
		}
		return "com.example.editor", true
	}
	probes, moved := 0, 0
	lookup := func(ctx context.Context) (map[string]struct{}, bool, error) {
		probes++
		paths := []string{bundle + "/Contents/MacOS/Editor"}
		// A newly started process must be seen even while its metadata is cached.
		if moved == 2 {
			paths = append(paths, late+"/Contents/MacOS/Late")
		}
		ids, known := runningBundleIDs(ctx, paths, func(ctx context.Context, bundle string) (string, bool) {
			return cache.get(ctx, bundle, read)
		})
		return ids, known, nil
	}
	result := Run(context.Background(), Options{Mode: Smart, Home: home, RunningBundles: lookup}, nil)
	if len(result.Entries) != 3 {
		t.Fatalf("expected three candidates: %+v", result)
	}
	slices.SortFunc(result.Entries, func(a, b Entry) int { return strings.Compare(a.Path, b.Path) })
	// Use a cold cache for execution, independently of scan-time metadata.
	cache = bundleIdentifierCache{}
	reads.Store(0)
	probes = 0
	report := Recycle(context.Background(), result.Entries, func(string) error { moved++; return nil })
	if probes != 3 || reads.Load() != 2 || report.Moved != 2 || len(report.Failed) != 1 {
		t.Fatalf("probes=%d reads=%d report=%+v", probes, reads.Load(), report)
	}
}

func TestBundleIdentifierCacheInvalidation(t *testing.T) {
	for _, change := range []string{"size", "mtime", "mode", "inode", "missing", "symlink target"} {
		t.Run(change, func(t *testing.T) {
			bundle := filepath.Join(testDir(t), "Editor.app")
			path := bundle + "/Contents/Info.plist"
			writeFile(t, path, "old")
			var cache bundleIdentifierCache
			calls := 0
			read := func(context.Context, string) (string, bool) { calls++; return "com.example.editor", true }
			ctx := context.Background()
			if _, ok := cache.get(ctx, bundle, read); !ok {
				t.Fatal("initial read failed")
			}
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "size":
				err = os.WriteFile(path, []byte("longer"), 0600)
			case "mtime":
				err = os.Chtimes(path, time.Now(), info.ModTime().Add(time.Second))
			case "mode":
				err = os.Chmod(path, 0400)
			case "inode":
				replacement := path + ".new"
				writeFile(t, replacement, "new")
				if err = os.Chtimes(replacement, info.ModTime(), info.ModTime()); err == nil {
					err = os.Rename(replacement, path)
				}
			case "missing":
				err = os.Remove(path)
			case "symlink target":
				target := path + ".target"
				writeFile(t, target, "new")
				if err = os.Remove(path); err == nil {
					err = os.Symlink(target, path)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			_, ok := cache.get(ctx, bundle, read)
			if change == "missing" {
				if ok || calls != 1 {
					t.Fatalf("missing plist reused: ok=%v calls=%d", ok, calls)
				}
			} else if !ok || calls != 2 {
				t.Fatalf("changed plist reused: ok=%v calls=%d", ok, calls)
			}
		})
	}
}

func TestBundleIdentifierCacheDoesNotCacheFailedOrUnstableReads(t *testing.T) {
	for _, failure := range []string{"failed", "invalid", "changed", "canceled"} {
		t.Run(failure, func(t *testing.T) {
			bundle := filepath.Join(testDir(t), "Editor.app")
			path := bundle + "/Contents/Info.plist"
			writeFile(t, path, "old")
			var cache bundleIdentifierCache
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			_, ok := cache.get(ctx, bundle, func(context.Context, string) (string, bool) {
				switch failure {
				case "failed":
					return "com.example.editor", false
				case "invalid":
					return "invalid", true
				case "changed":
					writeFile(t, path, "changed during read")
				case "canceled":
					cancel()
				}
				return "com.example.editor", true
			})
			if ok {
				t.Fatal("failed/unstable read accepted")
			}
			calls := 0
			read := func(context.Context, string) (string, bool) { calls++; return "com.example.editor", true }
			if _, ok := cache.get(context.Background(), bundle, read); !ok || calls != 1 {
				t.Fatal("failed read was cached")
			}
			canceled, stop := context.WithCancel(context.Background())
			stop()
			if _, ok := cache.get(canceled, bundle, read); ok || calls != 1 {
				t.Fatal("cancellation ignored on cache hit")
			}
		})
	}
}

func TestBundleIdentifierCacheBoundAndConcurrentAccess(t *testing.T) {
	var cache bundleIdentifierCache
	ctx := context.Background()
	read := func(context.Context, string) (string, bool) { return "com.example.editor", true }
	root := testDir(t)
	for i := range maxBundleIdentifiers + 1 {
		bundle := filepath.Join(root, time.Unix(int64(i), 0).Format("150405")+".app")
		writeFile(t, bundle+"/Contents/Info.plist", "plist")
		if _, ok := cache.get(ctx, bundle, read); !ok {
			t.Fatal("read failed")
		}
	}
	if len(cache.entries) != maxBundleIdentifiers || cache.recent.Len() != maxBundleIdentifiers {
		t.Fatal("cache exceeded bound")
	}
	bundle := filepath.Join(root, "Shared.app")
	writeFile(t, bundle+"/Contents/Info.plist", "plist")
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 10 {
				if _, ok := cache.get(ctx, bundle, read); !ok {
					t.Error("concurrent read failed")
				}
			}
		})
	}
	wg.Wait()
	if len(cache.entries) != maxBundleIdentifiers || cache.recent.Len() != maxBundleIdentifiers {
		t.Fatal("concurrent inserts exceeded bound")
	}
}
