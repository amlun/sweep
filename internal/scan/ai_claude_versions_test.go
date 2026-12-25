package scan

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func claudeVersionsDir(home string) string {
	return filepath.Join(home, ".local", "share", "claude", "versions")
}

func writeClaudeVersion(t *testing.T, home, name, content string, ageDays int) string {
	t.Helper()
	path := filepath.Join(claudeVersionsDir(home), name)
	writeFile(t, path, content)
	if ageDays > 0 {
		old := time.Now().AddDate(0, 0, -ageDays)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func writeClaudeVersionDir(t *testing.T, home, name, content string, ageDays int) string {
	t.Helper()
	path := filepath.Join(claudeVersionsDir(home), name)
	writeFile(t, filepath.Join(path, "claude"), content)
	if ageDays > 0 {
		ageClaudeVersion(t, path, ageDays)
	}
	return path
}

func ageClaudeVersion(t *testing.T, path string, days int) {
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

func linkClaudeLauncher(t *testing.T, home, versionPath string) {
	t.Helper()
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0700); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(bin, "claude")
	_ = os.Remove(launcher)
	if err := os.Symlink(versionPath, launcher); err != nil {
		t.Fatal(err)
	}
}

func claudeVersionEntries(r Result) map[string]Entry {
	found := map[string]Entry{}
	for _, e := range r.Entries {
		if e.AI != nil && e.AI.Action == AIActionCleanup && e.AI.Evidence == claudeVersionEvidence {
			found[e.Path] = e
		}
	}
	return found
}

func TestClaudeVersionsListsOldIdleLeftovers(t *testing.T) {
	home := testDir(t)
	active := writeClaudeVersion(t, home, "2.0.10", "active-bin", 40)
	fallback := writeClaudeVersion(t, home, "2.0.9", "fallback-bin", 20)
	old := writeClaudeVersion(t, home, "1.0.33", "old-bin", 40)
	linkClaudeLauncher(t, home, active)
	r := Run(context.Background(), sessionOptions(home), nil)
	found := claudeVersionEntries(r)
	e, ok := found[old]
	if !ok || len(found) != 1 {
		t.Fatalf("old leftover version was not listed alone: %+v", found)
	}
	if !e.Removable || e.AI.Kind != AIRuntime || e.AI.Tool != "Claude Code" || e.AI.IncludedIn != "" || e.AI.Action != AIActionCleanup {
		t.Fatalf("candidate was not an individual cleanup item: %+v", e)
	}
	if r.Bytes < e.Size {
		t.Fatalf("old version was omitted from the AI total: bytes=%d size=%d", r.Bytes, e.Size)
	}
	if e.AI.Impact == "" || e.Root != claudeVersionsDir(home) {
		t.Fatalf("missing review text or versions root: %+v", e)
	}
	if _, err := os.Lstat(active); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(fallback); err != nil {
		t.Fatal(err)
	}
	trash := filepath.Join(testDir(t), "trashed")
	report := Recycle(context.Background(), []Entry{e}, func(candidate string) error { return os.Rename(candidate, trash) })
	if report.Moved != 1 {
		t.Fatalf("old idle leftover version was not recycled: %+v", report)
	}
}

func TestClaudeVersionsKeepsActiveAndNewestFallback(t *testing.T) {
	home := testDir(t)
	active := writeClaudeVersion(t, home, "1.0.0", "active-bin", 40)
	predownload := writeClaudeVersion(t, home, "1.0.2", "predownload-bin", 0)
	old := writeClaudeVersion(t, home, "0.9.0", "old-bin", 40)
	linkClaudeLauncher(t, home, active)
	found := claudeVersionEntries(Run(context.Background(), sessionOptions(home), nil))
	if _, ok := found[active]; ok {
		t.Fatalf("active version was listed: %+v", found)
	}
	if _, ok := found[predownload]; ok {
		t.Fatalf("pre-downloaded newest version was listed: %+v", found)
	}
	e, ok := found[old]
	if !ok || len(found) != 1 || !e.Removable {
		t.Fatalf("older leftover was not listed after keeping active and newest fallback: %+v", found)
	}
}

func TestClaudeVersionsKeepSetIgnoresReadDirOrder(t *testing.T) {
	home := testDir(t)
	active := writeClaudeVersion(t, home, "1.0.0", "active-bin", 50)
	newest := writeClaudeVersion(t, home, "2.0.0", "newest-fallback", 10)
	olderHighName := writeClaudeVersion(t, home, "9.0.0", "older-high-name", 40)
	olderLowName := writeClaudeVersion(t, home, "0.1.0", "older-low-name", 45)
	linkClaudeLauncher(t, home, active)
	found := claudeVersionEntries(Run(context.Background(), sessionOptions(home), nil))
	if _, ok := found[newest]; ok {
		t.Fatalf("newest non-active version depended on directory order: %+v", found)
	}
	if found[olderHighName].Path != olderHighName || found[olderLowName].Path != olderLowName || len(found) != 2 {
		t.Fatalf("keep set followed listing order instead of modification time: %+v", found)
	}
}

func TestClaudeVersionsSkipsWhenLauncherCannotConfirmActive(t *testing.T) {
	for _, scenario := range []string{"missing", "regular", "broken", "outside", "nested"} {
		t.Run(scenario, func(t *testing.T) {
			home := testDir(t)
			old := writeClaudeVersion(t, home, "1.0.0", "old-bin", 40)
			writeClaudeVersion(t, home, "2.0.0", "active-bin", 20)
			bin := filepath.Join(home, ".local", "bin")
			if err := os.MkdirAll(bin, 0700); err != nil {
				t.Fatal(err)
			}
			launcher := filepath.Join(bin, "claude")
			switch scenario {
			case "regular":
				writeFile(t, launcher, "not-a-link")
			case "broken":
				if err := os.Symlink(filepath.Join(claudeVersionsDir(home), "missing"), launcher); err != nil {
					t.Fatal(err)
				}
			case "outside":
				outside := filepath.Join(home, "outside-claude")
				writeFile(t, outside, "outside")
				if err := os.Symlink(outside, launcher); err != nil {
					t.Fatal(err)
				}
			case "nested":
				nestedRoot := writeClaudeVersionDir(t, home, "2.1.0", "nested-bin", 20)
				if err := os.Symlink(filepath.Join(nestedRoot, "claude"), launcher); err != nil {
					t.Fatal(err)
				}
			}
			if found := claudeVersionEntries(Run(context.Background(), sessionOptions(home), nil)); len(found) != 0 {
				t.Fatalf("%s launcher still listed versions: %+v", scenario, found)
			}
			if _, err := os.Lstat(old); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestClaudeVersionsPolicyAndSafetyHolds(t *testing.T) {
	for _, scenario := range []string{"recent", "running-process", "unknown-process", "open", "unknown-open", "protected", "changed"} {
		t.Run(scenario, func(t *testing.T) {
			home := testDir(t)
			active := writeClaudeVersion(t, home, "2.0.0", "active-bin", 40)
			fallbackAge := 20
			leftoverAge := 40
			if scenario == "recent" {
				fallbackAge = 0
				leftoverAge = 3
			}
			writeClaudeVersion(t, home, "1.9.0", "fallback-bin", fallbackAge)
			path := writeClaudeVersion(t, home, "1.0.0", "old-bin", leftoverAge)
			linkClaudeLauncher(t, home, active)
			opts := sessionOptions(home)
			switch scenario {
			case "running-process":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return true, true, nil }
			case "unknown-process":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return false, false, nil }
			case "open":
				opts.OpenFile = func(context.Context, string) (bool, bool, error) { return true, true, nil }
			case "unknown-open":
				opts.OpenFile = func(context.Context, string) (bool, bool, error) { return false, false, nil }
			case "protected":
				opts.ProtectedPaths = []string{path}
			}
			found := claudeVersionEntries(Run(context.Background(), opts, nil))
			if scenario == "protected" {
				if _, ok := found[path]; ok {
					t.Fatalf("protected version was listed: %+v", found)
				}
				return
			}
			e, ok := found[path]
			if !ok {
				t.Fatalf("missing leftover candidate: %+v", found)
			}
			switch scenario {
			case "recent", "running-process", "unknown-process", "unknown-open":
				if e.Removable || !e.PolicyKept() {
					t.Fatalf("policy hold was not selectable after confirmation: %+v", e)
				}
				if scenario == "recent" && !strings.Contains(e.PolicyHold, "仍在保留期限内") {
					t.Fatalf("retention reason missing: %+v", e)
				}
				if scenario == "running-process" && !strings.Contains(e.PolicyHold, "运行中") {
					t.Fatalf("running reason missing: %+v", e)
				}
				report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("unconfirmed leftover recycled"); return nil })
				if report.Moved != 0 {
					t.Fatalf("unconfirmed leftover moved: %+v", report)
				}
				e.Override = true
				trash := filepath.Join(testDir(t), "trashed")
				report = Recycle(context.Background(), []Entry{e}, func(candidate string) error { return os.Rename(candidate, trash) })
				if report.Moved != 1 {
					t.Fatalf("confirmed leftover was not recycled: %+v", report)
				}
			case "changed":
				if !e.Removable {
					t.Fatalf("old idle leftover was not removable: %+v", e)
				}
				writeFile(t, path, "changed")
				report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("changed leftover recycled"); return nil })
				if report.Moved != 0 || len(report.Failed) != 1 {
					t.Fatalf("changed leftover was not rejected: %+v", report)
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

func TestClaudeVersionsBusyFileStaysBlockedWhenProcessRuns(t *testing.T) {
	home := testDir(t)
	active := writeClaudeVersion(t, home, "2.0.0", "active-bin", 40)
	writeClaudeVersion(t, home, "1.9.0", "fallback-bin", 20)
	path := writeClaudeVersion(t, home, "1.0.0", "old-bin", 40)
	linkClaudeLauncher(t, home, active)
	opts := sessionOptions(home)
	opts.Process = func(context.Context, []string) (bool, bool, error) { return true, true, nil }
	opts.OpenFile = func(_ context.Context, candidate string) (bool, bool, error) {
		return candidate == path, true, nil
	}
	found := claudeVersionEntries(Run(context.Background(), opts, nil))
	e, ok := found[path]
	if !ok || e.Removable || e.PolicyKept() || e.PolicyHold != "" {
		t.Fatalf("occupied leftover became confirmable while Claude Code was running: %+v", found)
	}
	e.Override = true
	report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("occupied leftover recycled"); return nil })
	if report.Moved != 0 {
		t.Fatalf("occupied leftover moved after override: %+v", report)
	}
}

func TestClaudeVersionsIgnoresUnsafeAndUnrelatedSiblings(t *testing.T) {
	home := testDir(t)
	active := writeClaudeVersion(t, home, "3.0.0", "active-bin", 40)
	writeClaudeVersion(t, home, "2.0.0", "fallback-bin", 20)
	keep := writeClaudeVersion(t, home, "1.0.0", "old-bin", 40)
	root := claudeVersionsDir(home)
	writeFile(t, filepath.Join(root, "README"), "notes")
	writeFile(t, filepath.Join(root, "1"), "no-dot")
	writeFile(t, filepath.Join(root, "v1.0.0"), "prefixed")
	writeClaudeVersion(t, home, "1.0.1", "", 40)
	if err := os.Symlink(keep, filepath.Join(root, "1.0.2")); err != nil {
		t.Fatal(err)
	}
	hard := writeClaudeVersion(t, home, "1.0.3", "hard", 40)
	if err := os.Link(hard, filepath.Join(root, "hard-alias")); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(root, "1.0.4")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Logf("skipping unix socket fixture: %v", err)
	} else {
		t.Cleanup(func() { ln.Close() })
	}
	writeFile(t, filepath.Join(home, ".claude", "settings.json"), "keep-settings")
	writeFile(t, filepath.Join(home, ".claude", "paste-cache", "clip"), "keep-paste")
	writeFile(t, filepath.Join(home, ".claude", "projects", "demo", "session.jsonl"), "keep-session")
	linkClaudeLauncher(t, home, active)
	found := claudeVersionEntries(Run(context.Background(), sessionOptions(home), nil))
	if len(found) != 1 || found[keep].Path != keep || !found[keep].Removable {
		t.Fatalf("unsafe or unrelated siblings became candidates: %+v", found)
	}
	for _, path := range []string{
		filepath.Join(home, ".claude", "settings.json"),
		filepath.Join(home, ".claude", "paste-cache", "clip"),
		filepath.Join(home, ".claude", "projects", "demo", "session.jsonl"),
		root,
	} {
		if _, err := os.Lstat(path); err != nil {
			t.Fatalf("excluded path was removed: %s: %v", path, err)
		}
	}
}

func TestClaudeVersionsSkipsSymlinkedParents(t *testing.T) {
	home := testDir(t)
	outside := testDir(t)
	active := writeClaudeVersion(t, outside, "2.0.0", "active-bin", 20)
	writeClaudeVersion(t, outside, "1.9.0", "fallback-bin", 20)
	writeClaudeVersion(t, outside, "1.0.0", "old-bin", 40)
	linkClaudeLauncher(t, outside, active)
	if err := os.MkdirAll(filepath.Join(home, ".local", "share", "claude"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(claudeVersionsDir(outside), claudeVersionsDir(home)); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".local", "bin"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(active, filepath.Join(home, ".local", "bin", "claude")); err != nil {
		t.Fatal(err)
	}
	if found := claudeVersionEntries(Run(context.Background(), sessionOptions(home), nil)); len(found) != 0 {
		t.Fatalf("symlinked versions root produced candidates: %+v", found)
	}
}

func TestClaudeVersionsRecycleRejectsLauncherSwitchAndFileChange(t *testing.T) {
	home := testDir(t)
	active := writeClaudeVersion(t, home, "2.0.0", "active-bin", 40)
	fallback := writeClaudeVersion(t, home, "1.9.0", "fallback-bin", 20)
	path := writeClaudeVersion(t, home, "1.0.0", "old-bin", 40)
	linkClaudeLauncher(t, home, active)
	found := claudeVersionEntries(Run(context.Background(), sessionOptions(home), nil))
	e, ok := found[path]
	if !ok || !e.Removable {
		t.Fatalf("old leftover was not removable at scan: %+v", found)
	}
	linkClaudeLauncher(t, home, path)
	report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("leftover recycled after launcher switched"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("launcher switch still recycled the now-active version: %+v", report)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("now-active version was moved: %v", err)
	}
	linkClaudeLauncher(t, home, active)
	found = claudeVersionEntries(Run(context.Background(), sessionOptions(home), nil))
	e, ok = found[path]
	if !ok || !e.Removable {
		t.Fatalf("old leftover was not removable after restoring the launcher: %+v", found)
	}
	older := time.Now().AddDate(0, 0, -50)
	if err := os.Chtimes(fallback, older, older); err != nil {
		t.Fatal(err)
	}
	report = Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("leftover recycled after keep set changed"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("keep-set change still recycled: %+v", report)
	}
}

func TestClaudeVersionsDirectoryLeftoverUsesTreeTime(t *testing.T) {
	home := testDir(t)
	active := writeClaudeVersionDir(t, home, "2.0.0", "active-bin", 40)
	writeClaudeVersionDir(t, home, "1.9.0", "fallback-bin", 1)
	path := writeClaudeVersionDir(t, home, "1.0.0", "old-bin", 40)
	linkClaudeLauncher(t, home, active)
	found := claudeVersionEntries(Run(context.Background(), sessionOptions(home), nil))
	e, ok := found[path]
	if !ok || !e.Removable || !e.Directory {
		t.Fatalf("old directory version was not listed: %+v", found)
	}
	child := filepath.Join(path, "claude")
	recent := time.Now().AddDate(0, 0, -3)
	if err := os.Chtimes(child, recent, recent); err != nil {
		t.Fatal(err)
	}
	found = claudeVersionEntries(Run(context.Background(), sessionOptions(home), nil))
	e, ok = found[path]
	if !ok || e.Removable || !e.PolicyKept() || !strings.Contains(e.PolicyHold, "仍在保留期限内") {
		t.Fatalf("nested file update did not refresh retention: %+v", found)
	}
	if e.Modified.Before(recent.Add(-2 * time.Second)) {
		t.Fatalf("Modified did not follow the newest child time: modified=%s newest=%s", e.Modified, recent)
	}
}

func TestClaudeVersionsUnrelatedSiblingsDoNotStarveLaterAIScans(t *testing.T) {
	home := testDir(t)
	model := makeLMModel(t, home, "model.gguf", 0)
	active := writeClaudeVersion(t, home, "3.0.0", "active-bin", 40)
	writeClaudeVersion(t, home, "2.0.0", "fallback-bin", 20)
	keep := writeClaudeVersion(t, home, "1.0.0", "old-bin", 40)
	root := claudeVersionsDir(home)
	for i := 0; i < 24; i++ {
		writeFile(t, filepath.Join(root, fmt.Sprintf("unrelated-%02d", i)), "sibling")
	}
	linkClaudeLauncher(t, home, active)
	previous := maxAIMeasureNodes
	maxAIMeasureNodes = 16
	t.Cleanup(func() { maxAIMeasureNodes = previous })
	result := Run(context.Background(), sessionOptions(home), nil)
	found := claudeVersionEntries(result)
	if found[keep].Path != keep {
		t.Fatalf("matching leftover missing after a crowded versions folder: %+v", found)
	}
	models := modelChildren(result, "LM Studio")
	seen := false
	for _, entry := range models {
		if entry.Path == model {
			seen = true
			break
		}
	}
	if !seen {
		t.Fatalf("later model scan was skipped after listing Claude versions: %+v", models)
	}
}

func TestClaudeVersionsScanBudgetDoesNotStarveLaterAIScans(t *testing.T) {
	home := testDir(t)
	model := makeLMModel(t, home, "model.gguf", 0)
	active := writeClaudeVersion(t, home, "9.0.0", "active-bin", 10)
	writeClaudeVersion(t, home, "8.0.0", "fallback-bin", 20)
	for i := 0; i < 8; i++ {
		writeClaudeVersion(t, home, fmt.Sprintf("1.0.%d", i), "old-bin", 40)
	}
	linkClaudeLauncher(t, home, active)
	previous := maxClaudeVersionScanNodes
	maxClaudeVersionScanNodes = 4
	t.Cleanup(func() { maxClaudeVersionScanNodes = previous })
	result := Run(context.Background(), sessionOptions(home), nil)
	found := claudeVersionEntries(result)
	if len(found) != 0 {
		t.Fatalf("incomplete keep-set measurement still listed leftovers: %+v", found)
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
		t.Fatalf("later model scan was skipped after the Claude version scan budget: %+v", models)
	}
}

func TestClaudeVersionsStayOutOfNonAIModes(t *testing.T) {
	home := testDir(t)
	active := writeClaudeVersion(t, home, "2.0.0", "active-bin", 40)
	writeClaudeVersion(t, home, "1.9.0", "fallback-bin", 20)
	path := writeClaudeVersion(t, home, "1.0.0", "old-bin", 40)
	linkClaudeLauncher(t, home, active)
	opts := Options{Home: home, Process: idleOwners, OpenFile: func(context.Context, string) (bool, bool, error) { return false, true, nil },
		RunningBundles: func(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil }}
	for _, mode := range []Mode{Smart, Deep} {
		opts.Mode = mode
		for _, e := range Run(context.Background(), opts, nil).Entries {
			if e.Path == path || strings.HasPrefix(e.Path, path+string(filepath.Separator)) {
				t.Fatalf("%s listed Claude Code leftover version: %+v", mode, e)
			}
		}
	}
}

func TestClaudeVersionsHonorsCacheDaysAboveSeven(t *testing.T) {
	home := testDir(t)
	active := writeClaudeVersion(t, home, "2.0.0", "active-bin", 40)
	writeClaudeVersion(t, home, "1.9.0", "fallback-bin", 9)
	path := writeClaudeVersion(t, home, "1.0.0", "old-bin", 10)
	linkClaudeLauncher(t, home, active)
	opts := sessionOptions(home)
	opts.Now = time.Now()
	opts.CacheDays = 14
	found := claudeVersionEntries(Run(context.Background(), opts, nil))
	e, ok := found[path]
	if !ok || e.Removable || !e.PolicyKept() || !strings.Contains(e.PolicyHold, "仍在保留期限内") {
		t.Fatalf("CacheDays=14 did not keep a 10-day-old leftover: %+v", found)
	}
	opts.CacheDays = 7
	found = claudeVersionEntries(Run(context.Background(), opts, nil))
	e, ok = found[path]
	if !ok || !e.Removable {
		t.Fatalf("CacheDays=7 did not release a 10-day-old leftover: %+v", found)
	}
}

func TestClaudeVersionsRecycleKeepsWhenProcessRestarts(t *testing.T) {
	home := testDir(t)
	active := writeClaudeVersion(t, home, "2.0.0", "active-bin", 40)
	writeClaudeVersion(t, home, "1.9.0", "fallback-bin", 20)
	path := writeClaudeVersion(t, home, "1.0.0", "old-bin", 40)
	linkClaudeLauncher(t, home, active)
	running := false
	opts := sessionOptions(home)
	opts.Process = func(context.Context, []string) (bool, bool, error) { return running, true, nil }
	found := claudeVersionEntries(Run(context.Background(), opts, nil))
	e, ok := found[path]
	if !ok || !e.Removable {
		t.Fatalf("idle leftover was not removable at scan: %+v", found)
	}
	running = true
	report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("leftover recycled after Claude Code restarted"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("recycle ignored a restarted Claude Code process: %+v", report)
	}
}
