package scan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeCodexRuntimeInstall(t *testing.T, home, name, content string, age bool) string {
	t.Helper()
	path := filepath.Join(home, ".cache", "codex-runtimes", name)
	writeFile(t, filepath.Join(path, "payload", "node-runtime.tar.xz"), content)
	if age {
		ageTree(t, path)
	}
	return path
}

func codexRuntimeInstallEntries(r Result) map[string]Entry {
	found := map[string]Entry{}
	for _, e := range r.Entries {
		if e.AI != nil && e.AI.Action == AIActionCleanup && e.AI.Evidence == codexRuntimeInstallEvidence {
			found[e.Path] = e
		}
	}
	return found
}

func TestCodexRuntimeInstallBecomesSelectableWhenOldAndIdle(t *testing.T) {
	home := testDir(t)
	path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Ab12.cd_x", "runtime-archive", true)
	r := Run(context.Background(), sessionOptions(home), nil)
	found := codexRuntimeInstallEntries(r)
	e, ok := found[path]
	if !ok || len(found) != 1 {
		t.Fatalf("old idle installer directory was not listed: %+v", found)
	}
	if !e.Removable || e.AI.Kind != AIOutput || e.AI.Tool != "Codex" || e.AI.IncludedIn != "" || e.AI.Action != AIActionCleanup || !e.Directory {
		t.Fatalf("candidate was not an individual cleanup item: %+v", e)
	}
	if r.Bytes < e.Size {
		t.Fatalf("installer directory was omitted from the AI total: bytes=%d size=%d", r.Bytes, e.Size)
	}
	if e.AI.Impact == "" || e.Root != filepath.Join(home, ".cache", "codex-runtimes") {
		t.Fatalf("missing review text or runtime root: %+v", e)
	}
	trash := filepath.Join(testDir(t), "trashed")
	report := Recycle(context.Background(), []Entry{e}, func(candidate string) error { return os.Rename(candidate, trash) })
	if report.Moved != 1 {
		t.Fatalf("old idle installer directory was not recycled: %+v", report)
	}
}

func TestCodexRuntimeInstallPolicyAndSafetyHolds(t *testing.T) {
	for _, scenario := range []string{"recent", "running-process", "running-bundle", "unknown-process", "unknown-bundle", "open", "protected", "changed"} {
		t.Run(scenario, func(t *testing.T) {
			home := testDir(t)
			path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Zz9Yy8", "runtime-archive", scenario != "recent")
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
			}
			found := codexRuntimeInstallEntries(Run(context.Background(), opts, nil))
			e, ok := found[path]
			if !ok {
				t.Fatalf("missing installer candidate: %+v", found)
			}
			switch scenario {
			case "recent", "running-process", "running-bundle":
				if e.Removable || !e.PolicyKept() {
					t.Fatalf("policy hold was not selectable after confirmation: %+v", e)
				}
				if scenario == "recent" && !strings.Contains(e.PolicyHold, "仍在保留期限内") {
					t.Fatalf("retention reason missing: %+v", e)
				}
				if scenario != "recent" && !strings.Contains(e.PolicyHold, "正在运行") {
					t.Fatalf("running reason missing: %+v", e)
				}
				report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("unconfirmed installer directory recycled"); return nil })
				if report.Moved != 0 {
					t.Fatalf("unconfirmed installer directory moved: %+v", report)
				}
				e.Override = true
				trash := filepath.Join(testDir(t), "trashed")
				report = Recycle(context.Background(), []Entry{e}, func(candidate string) error { return os.Rename(candidate, trash) })
				if report.Moved != 1 {
					t.Fatalf("confirmed installer directory was not recycled: %+v", report)
				}
			case "changed":
				if !e.Removable {
					t.Fatalf("old idle installer directory was not removable: %+v", e)
				}
				writeFile(t, filepath.Join(path, "payload", "node-runtime.tar.xz"), "changed")
				report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("changed installer directory recycled"); return nil })
				if report.Moved != 0 || len(report.Failed) != 1 {
					t.Fatalf("changed installer directory was not rejected: %+v", report)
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

func TestCodexRuntimeInstallIgnoresUnsafeAndUnrelatedSiblings(t *testing.T) {
	home := testDir(t)
	keep := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Keep01", "keep", true)
	root := filepath.Join(home, ".cache", "codex-runtimes")
	writeCodexRuntimeInstall(t, home, "codex-primary-runtime", "installed", true)
	writeCodexRuntimeInstall(t, home, "codex-primary-runtime.backup-x", "backup", true)
	writeCodexRuntimeInstall(t, home, "manual-install-x", "manual", true)
	if err := os.Mkdir(filepath.Join(root, "codex-runtime-install-"), 0700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(root, "codex-runtime-install-", "payload.bin"), "empty-suffix")
	ageTree(t, filepath.Join(root, "codex-runtime-install-"))
	writeFile(t, filepath.Join(root, "codex-runtime-install-x"), "file")
	if err := os.Symlink(keep, filepath.Join(root, "codex-runtime-install-y")); err != nil {
		t.Fatal(err)
	}
	writeCodexRuntimeInstall(t, home, "codex-runtime-installx", "sibling", true)
	writeCodexRuntimeInstall(t, home, "codex-runtime-install-git", "git", true)
	writeFile(t, filepath.Join(root, "codex-runtime-install-git", ".git", "HEAD"), "ref: refs/heads/main\n")
	ageTree(t, filepath.Join(root, "codex-runtime-install-git"))
	found := codexRuntimeInstallEntries(Run(context.Background(), sessionOptions(home), nil))
	if len(found) != 1 || found[keep].Path != keep || !found[keep].Removable {
		t.Fatalf("unsafe or unrelated siblings became candidates: %+v", found)
	}
}

func TestCodexRuntimeInstallSkipsSymlinkedRootOrCache(t *testing.T) {
	home := testDir(t)
	outside := testDir(t)
	writeCodexRuntimeInstall(t, outside, "codex-runtime-install-Ab12Cd", "should-not-scan", true)
	if err := os.MkdirAll(filepath.Join(home, ".cache"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, ".cache", "codex-runtimes"), filepath.Join(home, ".cache", "codex-runtimes")); err != nil {
		t.Fatal(err)
	}
	if found := codexRuntimeInstallEntries(Run(context.Background(), sessionOptions(home), nil)); len(found) != 0 {
		t.Fatalf("symlinked runtime root produced candidates: %+v", found)
	}

	home = testDir(t)
	outside = testDir(t)
	writeCodexRuntimeInstall(t, outside, "codex-runtime-install-Ab12Cd", "should-not-scan", true)
	if err := os.Symlink(filepath.Join(outside, ".cache"), filepath.Join(home, ".cache")); err != nil {
		t.Fatal(err)
	}
	if found := codexRuntimeInstallEntries(Run(context.Background(), sessionOptions(home), nil)); len(found) != 0 {
		t.Fatalf("symlinked ~/.cache produced candidates: %+v", found)
	}
}

func TestCodexRuntimeInstallRecycleRefreshesBundleState(t *testing.T) {
	home := testDir(t)
	path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Ab12Cd", "runtime-archive", true)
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
	found := codexRuntimeInstallEntries(Run(context.Background(), opts, nil))
	e, ok := found[path]
	if !ok || !e.Removable {
		t.Fatalf("idle installer directory was not removable at scan: %+v", found)
	}
	running = true
	report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("installer directory recycled after Codex started"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("recycle reused the scan-time bundle cache: %+v", report)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("still-used installer directory was moved: %v", err)
	}
	running = false
	known = false
	report = Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("installer directory recycled with unknown bundle state"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("unknown recycle-time bundle state was not kept: %+v", report)
	}
}

func TestCodexRuntimeInstallUnrelatedSiblingsDoNotStarveLaterAIScans(t *testing.T) {
	home := testDir(t)
	model := makeLMModel(t, home, "model.gguf", 0)
	keep := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Keep01", "keep", true)
	root := filepath.Join(home, ".cache", "codex-runtimes")
	for i := 0; i < 24; i++ {
		writeCodexRuntimeInstall(t, home, fmt.Sprintf("unrelated-%02d", i), "sibling", true)
	}
	writeCodexRuntimeInstall(t, home, "codex-primary-runtime", "installed", true)
	for i := 0; i < 20; i++ {
		writeCodexRuntimeInstall(t, home, fmt.Sprintf("codex-runtime-install-M%05d", i), "match", true)
	}
	previous := maxAIMeasureNodes
	maxAIMeasureNodes = 16
	t.Cleanup(func() { maxAIMeasureNodes = previous })
	result := Run(context.Background(), sessionOptions(home), nil)
	found := codexRuntimeInstallEntries(result)
	if found[keep].Path != keep || len(found) < 2 {
		t.Fatalf("matching installer directories missing after a crowded runtime folder: %+v", found)
	}
	if _, err := os.Lstat(filepath.Join(root, "codex-primary-runtime")); err != nil {
		t.Fatal(err)
	}
	models := modelChildren(result, "LM Studio")
	if len(models) == 0 {
		t.Fatalf("later model scan was skipped after listing runtime siblings: %+v", result.Entries)
	}
	seen := false
	for _, entry := range models {
		if entry.Path == model {
			seen = true
			break
		}
	}
	if !seen {
		t.Fatalf("LM Studio model missing after runtime listing: %+v", models)
	}
}

func TestCodexRuntimeInstallStaysOutOfNonAIModes(t *testing.T) {
	home := testDir(t)
	path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Ab12Cd", "runtime-archive", true)
	opts := Options{Home: home, Process: idleOwners, OpenFile: func(context.Context, string) (bool, bool, error) { return false, true, nil },
		RunningBundles: func(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil }}
	for _, mode := range []Mode{Smart, Deep} {
		opts.Mode = mode
		for _, e := range Run(context.Background(), opts, nil).Entries {
			if e.Path == path || strings.HasPrefix(e.Path, path+string(filepath.Separator)) {
				t.Fatalf("%s listed Codex runtime installer directory: %+v", mode, e)
			}
		}
	}
}
