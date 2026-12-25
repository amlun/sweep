package scan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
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

func lchtimes(path string, stamp time.Time) error {
	ts := unix.NsecToTimeval(stamp.UnixNano())
	return unix.Lutimes(path, []unix.Timeval{ts, ts})
}

func fillCodexRuntimeInstallNodes(t *testing.T, dir string, n int) {
	t.Helper()
	payload := filepath.Join(dir, "payload")
	if err := os.MkdirAll(payload, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		path := filepath.Join(payload, fmt.Sprintf("n%05d", i))
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func codexRuntimeInstallByName(found map[string]Entry) map[string]Entry {
	byName := map[string]Entry{}
	for _, e := range found {
		byName[e.Name] = e
	}
	return byName
}

func ageCodexRuntimeInstall(t *testing.T, path string, days int) {
	t.Helper()
	old := time.Now().AddDate(0, 0, -days)
	if err := filepath.Walk(path, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, old, old)
	}); err != nil {
		t.Fatal(err)
	}
}

func TestCodexRuntimeInstallAllowsInternalSymlinksWithoutFollowing(t *testing.T) {
	home := testDir(t)
	outside := testDir(t)
	secret := filepath.Join(outside, "secret.bin")
	writeFile(t, secret, strings.Repeat("outside-target", 64))
	path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Link01", "runtime-archive", false)
	link := filepath.Join(path, "payload", "codex-primary-runtime", "dependencies", "python", "lib", "pkgconfig", "python3.pc")
	if err := os.MkdirAll(filepath.Dir(link), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	ageTree(t, path)
	old := time.Now().AddDate(0, 0, -30)
	if err := lchtimes(link, old); err != nil {
		t.Fatal(err)
	}
	found := codexRuntimeInstallEntries(Run(context.Background(), sessionOptions(home), nil))
	e, ok := found[path]
	if !ok || !e.Removable {
		t.Fatalf("installer directory with an internal runtime symlink was not listed: %+v", found)
	}
	if e.Size != int64(len("runtime-archive")) {
		t.Fatalf("internal symlink target was followed while measuring: size=%d", e.Size)
	}
	trash := filepath.Join(testDir(t), "trashed")
	report := Recycle(context.Background(), []Entry{e}, func(candidate string) error { return os.Rename(candidate, trash) })
	if report.Moved != 1 {
		t.Fatalf("installer directory with an internal symlink was not recycled: %+v", report)
	}
	if _, err := os.Lstat(secret); err != nil {
		t.Fatalf("symlink target outside the installer directory was removed: %v", err)
	}
}

func TestCodexRuntimeInstallListsTreesLargerThanAgentJunkLimit(t *testing.T) {
	home := testDir(t)
	path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Wide01", "runtime-archive", false)
	fillCodexRuntimeInstallNodes(t, path, 8500)
	opts := sessionOptions(home)
	opts.Now = time.Now().AddDate(0, 0, 30)
	found := codexRuntimeInstallEntries(Run(context.Background(), opts, nil))
	e, ok := found[path]
	if !ok || !e.Removable {
		t.Fatalf("extracted runtime tree above 8000 nodes was not listed: %+v", found)
	}
}

func TestCodexRuntimeInstallSkipsTreesOverNodeLimit(t *testing.T) {
	home := testDir(t)
	path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Huge01", "runtime-archive", false)
	fillCodexRuntimeInstallNodes(t, path, 40)
	ageTree(t, path)
	previous := maxCodexRuntimeInstallTreeNodes
	maxCodexRuntimeInstallTreeNodes = 16
	t.Cleanup(func() { maxCodexRuntimeInstallTreeNodes = previous })
	result := Run(context.Background(), sessionOptions(home), nil)
	if found := codexRuntimeInstallEntries(result); len(found) != 0 {
		t.Fatalf("over-limit installer directory was listed: %+v", found)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("over-limit installer directory was removed: %v", err)
	}
	warned := false
	for _, warning := range result.Warnings {
		if strings.Contains(warning, "超过扫描节点上限") {
			warned = true
			break
		}
	}
	if !warned {
		t.Fatalf("over-limit installer directory had no skip reason: %+v", result.Warnings)
	}
}

func TestCodexRuntimeInstallScanBudgetDoesNotStarveLaterAIScans(t *testing.T) {
	home := testDir(t)
	model := makeLMModel(t, home, "model.gguf", 0)
	writeCodexRuntimeInstall(t, home, "codex-runtime-install-Keep01", "keep", true)
	for i := 0; i < 8; i++ {
		writeCodexRuntimeInstall(t, home, fmt.Sprintf("codex-runtime-install-M%05d", i), "match", true)
	}
	previous := maxCodexRuntimeInstallScanNodes
	maxCodexRuntimeInstallScanNodes = 4
	t.Cleanup(func() { maxCodexRuntimeInstallScanNodes = previous })
	result := Run(context.Background(), sessionOptions(home), nil)
	found := codexRuntimeInstallEntries(result)
	byName := codexRuntimeInstallByName(found)
	if len(byName) == 0 {
		t.Fatalf("no matching installer directory listed before the independent scan budget: %+v", found)
	}
	if len(byName) >= 9 {
		t.Fatalf("independent installer scan budget did not stop later leftovers: %+v", found)
	}
	models := modelChildren(result, "LM Studio")
	seen := false
	for _, entry := range models {
		if entry.Path == model || entry.Name == filepath.Base(model) {
			seen = true
			break
		}
	}
	if !seen {
		t.Fatalf("later model scan was skipped after the installer scan budget: %+v", models)
	}
}

func TestCodexRuntimeInstallSkipsInternalHardLinks(t *testing.T) {
	home := testDir(t)
	path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Hard01", "runtime-archive", false)
	src := filepath.Join(path, "payload", "node-runtime.tar.xz")
	if err := os.Link(src, filepath.Join(path, "payload", "alias.tar.xz")); err != nil {
		t.Fatal(err)
	}
	ageTree(t, path)
	if found := codexRuntimeInstallEntries(Run(context.Background(), sessionOptions(home), nil)); len(found) != 0 {
		t.Fatalf("installer directory with an internal hard link became a candidate: %+v", found)
	}
}

func TestCodexRuntimeInstallSkipsUnreadableSubdirectories(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("directory permission denial cannot be established as root")
	}
	home := testDir(t)
	path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Deny01", "runtime-archive", false)
	blocked := filepath.Join(path, "payload", "locked")
	if err := os.MkdirAll(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(blocked, "secret.bin"), "hidden")
	ageTree(t, path)
	if err := os.Chmod(blocked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blocked, 0700) })
	if f, err := os.Open(blocked); err == nil {
		f.Close()
		t.Skip("test runner bypasses directory permissions")
	}
	if found := codexRuntimeInstallEntries(Run(context.Background(), sessionOptions(home), nil)); len(found) != 0 {
		t.Fatalf("installer directory with an unreadable child became a candidate: %+v", found)
	}
}

func TestCodexRuntimeInstallHonorsCacheDaysAboveSeven(t *testing.T) {
	home := testDir(t)
	path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Age010", "runtime-archive", false)
	ageCodexRuntimeInstall(t, path, 10)
	opts := sessionOptions(home)
	opts.Now = time.Now()
	opts.CacheDays = 14
	found := codexRuntimeInstallEntries(Run(context.Background(), opts, nil))
	e, ok := found[path]
	if !ok || e.Removable || !e.PolicyKept() || !strings.Contains(e.PolicyHold, "仍在保留期限内") {
		t.Fatalf("CacheDays=14 did not keep a 10-day-old installer directory: %+v", found)
	}
	opts.CacheDays = 7
	found = codexRuntimeInstallEntries(Run(context.Background(), opts, nil))
	e, ok = found[path]
	if !ok || !e.Removable {
		t.Fatalf("CacheDays=7 did not release a 10-day-old installer directory: %+v", found)
	}
}

func TestCodexRuntimeInstallUsesNewestChildTime(t *testing.T) {
	home := testDir(t)
	path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-New001", "runtime-archive", true)
	child := filepath.Join(path, "payload", "node-runtime.tar.xz")
	now := time.Now()
	if err := os.Chtimes(child, now, now); err != nil {
		t.Fatal(err)
	}
	found := codexRuntimeInstallEntries(Run(context.Background(), sessionOptions(home), nil))
	e, ok := found[path]
	if !ok {
		t.Fatalf("missing installer candidate after a nested file update: %+v", found)
	}
	if e.Removable || !e.PolicyKept() || !strings.Contains(e.PolicyHold, "仍在保留期限内") {
		t.Fatalf("nested file update did not refresh retention: %+v", e)
	}
	if e.Modified.Before(now.Add(-2 * time.Second)) {
		t.Fatalf("Modified did not follow the newest child time: modified=%s newest=%s", e.Modified, now)
	}
}

func TestCodexRuntimeInstallRecycleKeepsWhenProcessRestarts(t *testing.T) {
	home := testDir(t)
	path := writeCodexRuntimeInstall(t, home, "codex-runtime-install-Proc01", "runtime-archive", true)
	running := false
	opts := sessionOptions(home)
	opts.Process = func(context.Context, []string) (bool, bool, error) { return running, true, nil }
	found := codexRuntimeInstallEntries(Run(context.Background(), opts, nil))
	e, ok := found[path]
	if !ok || !e.Removable {
		t.Fatalf("idle installer directory was not removable at scan: %+v", found)
	}
	running = true
	report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("installer directory recycled after Codex restarted"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("recycle ignored a restarted Codex process: %+v", report)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("still-used installer directory was moved: %v", err)
	}
}
