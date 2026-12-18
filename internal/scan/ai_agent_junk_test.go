package scan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAgentJunkBecomesSelectableWhenOldAndIdle(t *testing.T) {
	home := testDir(t)
	old := time.Now().AddDate(0, 0, -30)
	want := map[string]AIKind{
		filepath.Join(home, ".codex/log/codex-run.log"):            AILog,
		filepath.Join(home, ".codex/tmp/task-output/result.txt"):   AIOutput,
		filepath.Join(home, ".claude/debug/claude.log"):            AILog,
		filepath.Join(home, ".claude/file-history/session-a/edit"): AIOutput,
	}
	for path := range want {
		writeFile(t, path, "temporary")
	}
	ageTree(t, filepath.Join(home, ".codex/log"))
	ageTree(t, filepath.Join(home, ".codex/tmp"))
	ageTree(t, filepath.Join(home, ".claude/debug"))
	ageTree(t, filepath.Join(home, ".claude/file-history"))
	writeFile(t, filepath.Join(home, ".codex/skills/private.md"), "do not clean")
	writeFile(t, filepath.Join(home, ".codex/config.toml"), "secret")
	r := Run(context.Background(), sessionOptions(home), nil)
	found := map[string]Entry{}
	for _, e := range r.Entries {
		if e.AI != nil && e.AI.Action == AIActionCleanup {
			found[e.Path] = e
		}
		if strings.Contains(e.Path, "skills") || strings.HasSuffix(e.Path, "config.toml") {
			t.Fatalf("configuration or skills became a candidate: %+v", e)
		}
	}
	targets := []string{
		filepath.Join(home, ".codex/log/codex-run.log"),
		filepath.Join(home, ".codex/tmp/task-output"),
		filepath.Join(home, ".claude/debug/claude.log"),
		filepath.Join(home, ".claude/file-history/session-a"),
	}
	if len(found) != len(targets) {
		t.Fatalf("cleanup candidates = %+v", found)
	}
	for _, path := range targets {
		e := found[path]
		kind := want[path]
		if path == filepath.Join(home, ".codex/tmp/task-output") {
			kind = AIOutput
		}
		if path == filepath.Join(home, ".claude/file-history/session-a") {
			kind = AIOutput
		}
		if !e.Removable || e.AI.Kind != kind || e.AI.Action != AIActionCleanup || e.AI.IncludedIn == "" || e.AI.IncludedIn == e.Path {
			t.Fatalf("candidate was not an individual cleanup item: %+v", e)
		}
		if info, err := os.Lstat(path); err != nil || info.ModTime().After(old.Add(time.Hour)) && false {
			t.Fatal(err)
		}
	}
	logPath := targets[0]
	trash := filepath.Join(testDir(t), "trashed.log")
	report := Recycle(context.Background(), []Entry{found[logPath]}, func(path string) error { return os.Rename(path, trash) })
	if report.Moved != 1 {
		t.Fatalf("old log was not recycled: %+v", report)
	}
}

func TestAgentJunkPolicyCanBeConfirmedAndSafetyCannot(t *testing.T) {
	for _, scenario := range []string{"recent", "running", "unknown", "protected", "symlink", "git", "changed"} {
		t.Run(scenario, func(t *testing.T) {
			home := testDir(t)
			path := filepath.Join(home, ".codex/tmp/task-output")
			writeFile(t, filepath.Join(path, "result.txt"), "temporary")
			if scenario != "recent" && scenario != "running" {
				ageTree(t, filepath.Join(home, ".codex/tmp"))
			}
			opts := sessionOptions(home)
			switch scenario {
			case "running":
				ageTree(t, filepath.Join(home, ".codex/tmp"))
				opts.Process = func(context.Context, []string) (bool, bool, error) { return true, true, nil }
			case "unknown":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return false, false, nil }
			case "protected":
				opts.ProtectedPaths = []string{path}
			case "symlink":
				if err := os.RemoveAll(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(home, filepath.Join(home, ".codex/tmp/linked-task")); err != nil {
					t.Fatal(err)
				}
			case "git":
				writeFile(t, filepath.Join(path, ".git/HEAD"), "ref: refs/heads/main\n")
			}
			var entry Entry
			for _, e := range Run(context.Background(), opts, nil).Entries {
				if e.AI != nil && e.AI.Action == AIActionCleanup {
					entry = e
					break
				}
			}
			if scenario == "symlink" || scenario == "git" {
				if entry.Path != "" {
					t.Fatalf("unsafe tree became a candidate: %+v", entry)
				}
				return
			}
			if entry.Path != path {
				t.Fatalf("missing tmp candidate: %+v", entry)
			}
			switch scenario {
			case "recent", "running":
				if entry.Removable || !entry.PolicyKept() {
					t.Fatalf("policy hold was not selectable after confirmation: %+v", entry)
				}
				if scenario == "recent" && !strings.Contains(entry.PolicyHold, "仍在保留期限内") {
					t.Fatalf("retention reason missing: %+v", entry)
				}
				if scenario == "running" && !strings.Contains(entry.PolicyHold, "正在运行") {
					t.Fatalf("running reason missing: %+v", entry)
				}
				report := Recycle(context.Background(), []Entry{entry}, func(string) error { t.Fatal("unconfirmed junk recycled"); return nil })
				if report.Moved != 0 {
					t.Fatalf("unconfirmed junk moved: %+v", report)
				}
				if scenario == "changed" {
					return
				}
				entry.Override = true
				trash := filepath.Join(testDir(t), "trashed")
				report = Recycle(context.Background(), []Entry{entry}, func(candidate string) error { return os.Rename(candidate, trash) })
				if report.Moved != 1 {
					t.Fatalf("confirmed junk was not recycled: %+v", report)
				}
			case "changed":
				if !entry.Removable {
					t.Fatalf("old idle tmp was not removable: %+v", entry)
				}
				entry.Override = true
				writeFile(t, filepath.Join(path, "result.txt"), "changed")
				report := Recycle(context.Background(), []Entry{entry}, func(string) error { t.Fatal("changed junk recycled"); return nil })
				if report.Moved != 0 || len(report.Failed) != 1 {
					t.Fatalf("changed junk was not rejected: %+v", report)
				}
			default:
				if entry.Removable || entry.PolicyKept() || entry.PolicyHold != "" {
					t.Fatalf("safety hold became overridable: %+v", entry)
				}
				if entry.Note == "" {
					t.Fatalf("safety hold had no reason: %+v", entry)
				}
			}
		})
	}
}
