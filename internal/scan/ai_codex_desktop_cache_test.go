package scan

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeCodexDesktopCacheLeaf(t *testing.T, path, content string, age bool) string {
	t.Helper()
	writeFile(t, filepath.Join(path, "Cache_Data", "entry"), content)
	if age {
		ageTree(t, path)
	}
	return path
}

func writeCodexDesktopCacheLayout(t *testing.T, home string, age bool) map[string]string {
	t.Helper()
	root := filepath.Join(home, "Library/Caches/Codex")
	leaves := map[string]string{
		"default-cache":   writeCodexDesktopCacheLeaf(t, filepath.Join(root, "Default", "Cache"), "http-cache", age),
		"default-code":    writeCodexDesktopCacheLeaf(t, filepath.Join(root, "Default", "Code Cache"), "code-cache", age),
		"app-cache":       writeCodexDesktopCacheLeaf(t, filepath.Join(root, "codex-browser-app", "Cache"), "app-http", age),
		"app-code":        writeCodexDesktopCacheLeaf(t, filepath.Join(root, "codex-browser-app", "Code Cache"), "app-code", age),
		"partition-cache": writeCodexDesktopCacheLeaf(t, filepath.Join(root, "Default", "Partitions", "codex-browser-app", "Cache"), "part-http", age),
		"partition-code":  writeCodexDesktopCacheLeaf(t, filepath.Join(root, "Default", "Partitions", "codex-browser-app", "Code Cache"), "part-code", age),
	}
	writeFile(t, filepath.Join(root, "Default", "GPUCache", "data"), "gpu")
	writeFile(t, filepath.Join(root, "Default", "Local Storage", "leveldb"), "storage")
	writeFile(t, filepath.Join(root, "Default", "Partitions", "codex-browser-app", "GPUCache", "data"), "part-gpu")
	if age {
		ageTree(t, root)
	}
	return leaves
}

func codexDesktopCacheEntries(r Result) map[string]Entry {
	found := map[string]Entry{}
	for _, e := range r.Entries {
		if e.AI != nil && e.AI.Action == AIActionCleanup && e.AI.Evidence == codexDesktopCacheEvidence {
			found[e.Path] = e
		}
	}
	return found
}

func TestCodexDesktopCacheLeavesListedInAIModeAndUnselectedByDefault(t *testing.T) {
	home := testDir(t)
	leaves := writeCodexDesktopCacheLayout(t, home, true)
	r := Run(context.Background(), sessionOptions(home), nil)
	found := codexDesktopCacheEntries(r)
	if len(found) != len(leaves) {
		t.Fatalf("AI scan listed %d cache leaves, want %d: %+v", len(found), len(leaves), found)
	}
	for _, path := range leaves {
		e, ok := found[path]
		if !ok {
			t.Fatalf("missing cache leaf %s: %+v", path, found)
		}
		if !e.Removable || e.AI.Kind != AICache || e.AI.Tool != "Codex" || e.AI.Action != AIActionCleanup || !e.Directory {
			t.Fatalf("cache leaf was not an individual cleanup item: %+v", e)
		}
		if e.AI.Impact == "" || e.Root != filepath.Join(home, "Library/Caches/Codex") {
			t.Fatalf("missing review text or cache root: %+v", e)
		}
		if r.Bytes < e.Size {
			t.Fatalf("cache leaf was omitted from the AI total: bytes=%d size=%d", r.Bytes, e.Size)
		}
	}
	root := filepath.Join(home, "Library/Caches/Codex")
	for _, path := range []string{
		root,
		filepath.Join(root, "Default"),
		filepath.Join(root, "Default", "Partitions"),
		filepath.Join(root, "Default", "Partitions", "codex-browser-app"),
		filepath.Join(root, "codex-browser-app"),
		filepath.Join(root, "Default", "GPUCache"),
		filepath.Join(root, "Default", "Local Storage"),
	} {
		if _, ok := found[path]; ok {
			t.Fatalf("non-leaf path was listed: %s", path)
		}
		for _, e := range r.Entries {
			if e.Path == path {
				t.Fatalf("AI scan listed parent or unrelated cache path %s: %+v", path, e)
			}
		}
	}
}

func TestCodexDesktopCachePolicyAndSafetyHolds(t *testing.T) {
	for _, scenario := range []string{"recent", "running-process", "running-bundle", "unknown-process", "unknown-bundle", "open", "protected", "changed", "probe-error"} {
		t.Run(scenario, func(t *testing.T) {
			home := testDir(t)
			path := writeCodexDesktopCacheLeaf(t, filepath.Join(home, "Library/Caches/Codex/Default/Cache"), "http-cache", scenario != "recent")
			opts := sessionOptions(home)
			switch scenario {
			case "running-process":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return true, true, nil }
			case "running-bundle":
				opts.RunningBundles = func(context.Context) (map[string]struct{}, bool, error) {
					return map[string]struct{}{"com.openai.codex": {}}, true, nil
				}
			case "unknown-process":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return false, false, nil }
			case "unknown-bundle":
				opts.RunningBundles = func(context.Context) (map[string]struct{}, bool, error) { return nil, false, nil }
			case "open":
				opts.OpenFile = func(context.Context, string) (bool, bool, error) { return true, true, nil }
			case "protected":
				opts.ProtectedPaths = []string{path}
			case "probe-error":
				opts.Process = func(context.Context, []string) (bool, bool, error) {
					return false, false, os.ErrPermission
				}
			}
			found := codexDesktopCacheEntries(Run(context.Background(), opts, nil))
			e, ok := found[path]
			if !ok {
				t.Fatalf("missing cache candidate: %+v", found)
			}
			switch scenario {
			case "recent", "running-process", "running-bundle", "unknown-process", "unknown-bundle":
				if e.Removable || !e.PolicyKept() {
					t.Fatalf("policy hold was not selectable after confirmation: %+v", e)
				}
				if scenario == "recent" && !strings.Contains(e.PolicyHold, "仍在保留期限内") {
					t.Fatalf("retention reason missing: %+v", e)
				}
				if (scenario == "running-process" || scenario == "running-bundle") && !strings.Contains(e.PolicyHold, "运行中") {
					t.Fatalf("running reason missing: %+v", e)
				}
				if (scenario == "unknown-process" || scenario == "unknown-bundle") && !strings.Contains(e.PolicyHold, "状态未知") {
					t.Fatalf("unknown-state reason missing: %+v", e)
				}
				report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("unconfirmed cache leaf recycled"); return nil })
				if report.Moved != 0 {
					t.Fatalf("unconfirmed cache leaf moved: %+v", report)
				}
				e.Override = true
				trash := filepath.Join(testDir(t), "trashed")
				report = Recycle(context.Background(), []Entry{e}, func(candidate string) error { return os.Rename(candidate, trash) })
				if report.Moved != 1 {
					t.Fatalf("confirmed cache leaf was not recycled: %+v", report)
				}
			case "changed":
				if !e.Removable {
					t.Fatalf("old idle cache leaf was not removable: %+v", e)
				}
				writeFile(t, filepath.Join(path, "Cache_Data", "entry"), "changed")
				report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("changed cache leaf recycled"); return nil })
				if report.Moved != 0 || len(report.Failed) != 1 {
					t.Fatalf("changed cache leaf was not rejected: %+v", report)
				}
			default:
				if e.Removable || e.PolicyKept() || e.PolicyHold != "" {
					t.Fatalf("safety hold became overridable: %+v", e)
				}
				if e.Note == "" {
					t.Fatalf("safety hold had no reason: %+v", e)
				}
			}
		})
	}
}

func TestCodexDesktopCacheIgnoresUnsafeAndUnrelatedPaths(t *testing.T) {
	home := shortTempDir(t)
	root := filepath.Join(home, "Library/Caches/Codex")
	keep := writeCodexDesktopCacheLeaf(t, filepath.Join(root, "Default", "Cache"), "keep", true)
	writeCodexDesktopCacheLeaf(t, filepath.Join(home, "Library/Caches/CodexHelper/Default/Cache"), "helper", true)
	writeCodexDesktopCacheLeaf(t, filepath.Join(home, "Library/Caches/Codex Something/Default/Cache"), "spaced", true)
	writeCodexDesktopCacheLeaf(t, filepath.Join(home, "Library/Application Support/Codex/Default/Cache"), "support", true)
	writeFile(t, filepath.Join(home, ".codex/.tmp/plugins/cache"), "plugin")
	writeFile(t, filepath.Join(home, ".codex/.tmp/marketplaces/item"), "market")
	writeFile(t, filepath.Join(home, ".codex/tmp/arg0"), "cli-tmp")
	writeFile(t, filepath.Join(home, "Library/Caches/Codex/codex-clipboard-image.png"), "clip")
	ageTree(t, filepath.Join(home, "Library/Caches"))
	ageTree(t, filepath.Join(home, ".codex"))
	if err := os.MkdirAll(filepath.Join(root, "Default", "Partitions", "linked"), 0700); err != nil {
		t.Fatal(err)
	}
	outside := testDir(t)
	writeCodexDesktopCacheLeaf(t, filepath.Join(outside, "Cache"), "outside", true)
	if err := os.RemoveAll(filepath.Join(root, "Default", "Code Cache")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "Cache"), filepath.Join(root, "Default", "Code Cache")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "Cache"), filepath.Join(root, "Default", "Partitions", "linked", "Cache")); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(root, "SingletonSocket")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Logf("skipping unix socket fixture: %v", err)
	} else {
		t.Cleanup(func() { ln.Close() })
	}
	found := codexDesktopCacheEntries(Run(context.Background(), sessionOptions(home), nil))
	if len(found) != 1 || found[keep].Path != keep || !found[keep].Removable {
		t.Fatalf("unsafe or unrelated paths became candidates: %+v", found)
	}
	for _, e := range Run(context.Background(), sessionOptions(home), nil).Entries {
		if strings.Contains(e.Path, "Application Support/Codex") || strings.Contains(e.Path, ".codex/.tmp") || strings.Contains(e.Path, "codex-clipboard") || strings.HasSuffix(e.Path, "SingletonSocket") {
			if e.AI != nil && e.AI.Evidence == codexDesktopCacheEvidence {
				t.Fatalf("excluded path listed by the cache rule: %+v", e)
			}
		}
	}
}

func TestCodexDesktopCacheSkipsSymlinkedParents(t *testing.T) {
	home := testDir(t)
	outside := testDir(t)
	writeCodexDesktopCacheLayout(t, outside, true)
	if err := os.MkdirAll(filepath.Join(home, "Library/Caches"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "Library/Caches/Codex"), filepath.Join(home, "Library/Caches/Codex")); err != nil {
		t.Fatal(err)
	}
	if found := codexDesktopCacheEntries(Run(context.Background(), sessionOptions(home), nil)); len(found) != 0 {
		t.Fatalf("symlinked Codex cache root produced candidates: %+v", found)
	}

	home = testDir(t)
	outside = testDir(t)
	writeCodexDesktopCacheLayout(t, outside, true)
	if err := os.MkdirAll(filepath.Join(home, "Library/Caches/Codex"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "Library/Caches/Codex/Default"), filepath.Join(home, "Library/Caches/Codex/Default")); err != nil {
		t.Fatal(err)
	}
	if found := codexDesktopCacheEntries(Run(context.Background(), sessionOptions(home), nil)); len(found) != 0 {
		t.Fatalf("symlinked Default produced candidates: %+v", found)
	}
}

func TestCodexDesktopCacheStaysOutOfGenericCleanup(t *testing.T) {
	home := testDir(t)
	leaves := writeCodexDesktopCacheLayout(t, home, true)
	helper := filepath.Join(home, "Library/Caches/CodexHelper")
	other := filepath.Join(home, "Library/Caches/com.example.editor")
	writeFile(t, filepath.Join(helper, "data"), "helper")
	writeFile(t, filepath.Join(other, "data"), "ordinary")
	writeFile(t, filepath.Join(home, "Library/Caches/Codex Something/data"), "spaced")
	ageTree(t, filepath.Join(home, "Library/Caches"))
	opts := Options{Mode: Smart, Home: home, Process: idleOwners, OpenFile: func(context.Context, string) (bool, bool, error) { return false, true, nil },
		RunningBundles: func(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil }}
	root := filepath.Join(home, "Library/Caches/Codex")
	for _, mode := range []Mode{Smart, Deep} {
		opts.Mode = mode
		found := map[string]Entry{}
		for _, e := range Run(context.Background(), opts, nil).Entries {
			found[e.Path] = e
			if e.Path == root || strings.HasPrefix(e.Path, root+string(filepath.Separator)) {
				t.Fatalf("%s offered Codex cache: %+v", mode, e)
			}
			for _, leaf := range leaves {
				if e.Path == leaf {
					t.Fatalf("%s offered Codex cache leaf: %+v", mode, e)
				}
			}
		}
		if _, ok := found[helper]; !ok {
			t.Fatalf("%s skipped sibling CodexHelper: %+v", mode, found)
		}
		if _, ok := found[other]; !ok {
			t.Fatalf("%s skipped ordinary cache: %+v", mode, found)
		}
		if _, ok := found[filepath.Join(home, "Library/Caches/Codex Something")]; !ok {
			t.Fatalf("%s treated Codex Something as Codex: %+v", mode, found)
		}
	}
}

func TestCodexDesktopCacheRecycleRejectsOutsideAllowedLeaves(t *testing.T) {
	home := testDir(t)
	path := writeCodexDesktopCacheLeaf(t, filepath.Join(home, "Library/Caches/Codex/Default/Cache"), "http-cache", true)
	found := codexDesktopCacheEntries(Run(context.Background(), sessionOptions(home), nil))
	e, ok := found[path]
	if !ok || !e.Removable {
		t.Fatalf("idle cache leaf was not removable at scan: %+v", found)
	}
	outside := e
	outside.Path = filepath.Join(home, "Library/Application Support/Codex/Default/Cache")
	writeCodexDesktopCacheLeaf(t, outside.Path, "support", true)
	report := Recycle(context.Background(), []Entry{outside}, func(string) error { t.Fatal("path outside allowed leaves recycled"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("path outside allowed leaves was not rejected: %+v", report)
	}
	parent := e
	parent.Path = filepath.Join(home, "Library/Caches/Codex/Default")
	report = Recycle(context.Background(), []Entry{parent}, func(string) error { t.Fatal("parent directory recycled"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("parent directory was not rejected: %+v", report)
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "Library/Caches/Codex/Default"), path); err != nil {
		t.Fatal(err)
	}
	report = Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("replaced cache leaf recycled"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("changed cache leaf path was not rejected: %+v", report)
	}
}

func TestCodexDesktopCacheRecycleRefreshesBundleState(t *testing.T) {
	home := testDir(t)
	path := writeCodexDesktopCacheLeaf(t, filepath.Join(home, "Library/Caches/Codex/Default/Code Cache"), "code-cache", true)
	running := false
	known := true
	opts := sessionOptions(home)
	opts.RunningBundles = func(context.Context) (map[string]struct{}, bool, error) {
		if !known {
			return nil, false, nil
		}
		if running {
			return map[string]struct{}{"com.openai.codex": {}}, true, nil
		}
		return nil, true, nil
	}
	found := codexDesktopCacheEntries(Run(context.Background(), opts, nil))
	e, ok := found[path]
	if !ok || !e.Removable {
		t.Fatalf("idle cache leaf was not removable at scan: %+v", found)
	}
	running = true
	report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("cache leaf recycled after Codex started"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("recycle reused the scan-time bundle cache: %+v", report)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("still-used cache leaf was moved: %v", err)
	}
	running = false
	known = false
	report = Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("cache leaf recycled with unknown bundle state"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("unknown recycle-time bundle state was not kept: %+v", report)
	}
}

func TestCodexDesktopCacheHonorsCacheDaysAboveSeven(t *testing.T) {
	home := testDir(t)
	path := writeCodexDesktopCacheLeaf(t, filepath.Join(home, "Library/Caches/Codex/Default/Cache"), "http-cache", false)
	old := time.Now().AddDate(0, 0, -10)
	if err := filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, old, old)
	}); err != nil {
		t.Fatal(err)
	}
	opts := sessionOptions(home)
	opts.Now = time.Now()
	opts.CacheDays = 14
	found := codexDesktopCacheEntries(Run(context.Background(), opts, nil))
	e, ok := found[path]
	if !ok || e.Removable || !e.PolicyKept() || !strings.Contains(e.PolicyHold, "仍在保留期限内") {
		t.Fatalf("CacheDays=14 did not keep a 10-day-old cache leaf: %+v", found)
	}
	opts.CacheDays = 7
	found = codexDesktopCacheEntries(Run(context.Background(), opts, nil))
	e, ok = found[path]
	if !ok || !e.Removable {
		t.Fatalf("CacheDays=7 did not release a 10-day-old cache leaf: %+v", found)
	}
}
