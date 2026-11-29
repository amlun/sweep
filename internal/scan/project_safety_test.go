package scan

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func projectGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	command := append([]string{"-c", "init.defaultBranch=main", "-c", "user.name=Sweep Test", "-c", "user.email=test@example.invalid", "-C", dir}, args...)
	cmd := exec.Command("/usr/bin/git", command...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0"}
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %s (%v)", args, output, err)
	}
}

func TestProjectKeepsGitTrackedArtifacts(t *testing.T) {
	home := testDir(t)
	project := filepath.Join(home, "Projects/android")
	makeProject(t, project, "build.gradle.kts", "build/handwritten-source.kt")
	projectGit(t, project, "init", "--quiet")
	projectGit(t, project, "add", "build/handwritten-source.kt")
	ageTree(t, home)
	path := filepath.Join(project, "build")
	e, ok := projectEntries(Run(context.Background(), projectOptions(home, project), nil))[path]
	if !ok || e.Removable || !strings.Contains(e.Note, "Git 已跟踪") {
		t.Fatalf("tracked artifact should explain why it is kept: %+v", e)
	}
}

func TestProjectKeepsNestedGitRepositoriesAndGitFiles(t *testing.T) {
	for _, separate := range []bool{false, true} {
		t.Run(map[bool]string{false: "repository", true: "git-file"}[separate], func(t *testing.T) {
			home := testDir(t)
			project := filepath.Join(home, "Projects/web")
			makeProject(t, project, "package.json", "node_modules/local-package/edited.js")
			nested := filepath.Join(project, "node_modules/local-package")
			args := []string{"init", "--quiet"}
			if separate {
				args = append(args, "--separate-git-dir", filepath.Join(testDir(t), "local.git"))
			}
			projectGit(t, nested, args...)
			ageTree(t, home)
			e, ok := projectEntries(Run(context.Background(), projectOptions(home, project), nil))[filepath.Join(project, "node_modules")]
			if !ok || e.Removable || !strings.Contains(e.Note, "嵌套 Git") {
				t.Fatalf("nested checkout should be kept: %+v", e)
			}
		})
	}
}

func TestProjectChecksDeepSourceActivity(t *testing.T) {
	for _, source := range []string{"src/app/main.js", "src/build/handwritten.js"} {
		t.Run(source, func(t *testing.T) {
			home := testDir(t)
			project := filepath.Join(home, "Projects/web")
			makeProject(t, project, "package.json", source, "node_modules/pkg/index.js")
			ageTree(t, home)
			now := time.Now()
			if err := os.Chtimes(filepath.Join(project, source), now, now); err != nil {
				t.Fatal(err)
			}
			if got := projectEntries(Run(context.Background(), projectOptions(home, project), nil)); len(got) != 0 {
				t.Fatalf("recent nested source edit should keep project artifacts: %+v", got)
			}
		})
	}
}

func TestProjectRechecksGitTrackingAndNestedActivity(t *testing.T) {
	for _, change := range []string{"git-index", "source"} {
		t.Run(change, func(t *testing.T) {
			home := testDir(t)
			project := filepath.Join(home, "Projects/web")
			makeProject(t, project, "package.json", "src/app/main.js", "node_modules/local-package/edited.js")
			projectGit(t, project, "init", "--quiet")
			ageTree(t, home)
			e, ok := projectEntries(Run(context.Background(), projectOptions(home, project), nil))[filepath.Join(project, "node_modules")]
			if !ok || !e.Removable || e.policy.project.cache != nil {
				t.Fatalf("need fresh executable artifact policy: %+v", e)
			}
			if change == "git-index" {
				projectGit(t, project, "add", "node_modules/local-package/edited.js")
			} else {
				now := time.Now()
				if err := os.Chtimes(filepath.Join(project, "src/app/main.js"), now, now); err != nil {
					t.Fatal(err)
				}
			}
			report := Recycle(context.Background(), []Entry{e}, func(string) error {
				t.Fatal("recycled an artifact after its project evidence changed")
				return nil
			})
			if report.Moved != 0 || len(report.Failed) != 1 {
				t.Fatalf("expected fresh project guard: %+v", report)
			}
		})
	}
}

func TestProjectSafetySupportsLinkedWorktrees(t *testing.T) {
	home := testDir(t)
	source := filepath.Join(home, "source")
	makeProject(t, source, "package.json")
	projectGit(t, source, "init", "--quiet")
	projectGit(t, source, "add", "package.json")
	projectGit(t, source, "commit", "--quiet", "-m", "initial")
	worktree := filepath.Join(home, "Projects/worktree")
	projectGit(t, source, "worktree", "add", "--quiet", "-b", "review", worktree)
	writeFile(t, filepath.Join(worktree, "node_modules/pkg/index.js"), "x")
	ageTree(t, home)
	e, ok := projectEntries(Run(context.Background(), projectOptions(home, filepath.Dir(worktree)), nil))[filepath.Join(worktree, "node_modules")]
	if !ok || !e.Removable {
		t.Fatalf("rebuildable content in a linked worktree should stay available: %+v", e)
	}
}

func TestProjectSafetyDoesNotRunFSMonitorHooks(t *testing.T) {
	home := testDir(t)
	project := filepath.Join(home, "Projects/web")
	makeProject(t, project, "package.json", "node_modules/pkg/index.js")
	projectGit(t, project, "init", "--quiet")
	called := filepath.Join(home, "hook-called")
	hook := filepath.Join(project, ".git/fsmonitor")
	writeFile(t, hook, "#!/bin/sh\ntouch '"+called+"'\n")
	if err := os.Chmod(hook, 0700); err != nil {
		t.Fatal(err)
	}
	projectGit(t, project, "config", "core.fsmonitor", hook)
	ageTree(t, home)
	e := projectEntries(Run(context.Background(), projectOptions(home, project), nil))[filepath.Join(project, "node_modules")]
	if !e.Removable {
		t.Fatalf("safe read-only Git query failed: %+v", e)
	}
	if _, err := os.Lstat(called); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("repository fsmonitor was executed: %v", err)
	}
}

func TestProjectSafetyHonorsCancellationAndBudgets(t *testing.T) {
	home := testDir(t)
	project := filepath.Join(home, "Projects/web")
	makeProject(t, project, "package.json", "src/app/main.js", "node_modules/pkg/index.js")
	ageTree(t, home)
	e := projectEntries(Run(context.Background(), projectOptions(home, project), nil))[filepath.Join(project, "node_modules")]
	if !e.Removable {
		t.Fatal("missing test artifact")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := e.policy.project.validate(ctx, e.Path); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation was ignored: %v", err)
	}
	old := maxProjectCheckNodes
	maxProjectCheckNodes = 1
	t.Cleanup(func() { maxProjectCheckNodes = old })
	if err := e.policy.project.validate(context.Background(), e.Path); !errors.Is(err, errProjectCheckSize) {
		t.Fatalf("safety budget should retain the artifact: %v", err)
	}
}

func TestProjectAncestorEvidenceChecksWholeProjectActivity(t *testing.T) {
	home := testDir(t)
	project := filepath.Join(home, "Projects/py")
	makeProject(t, project, "pyproject.toml", "pkg/__pycache__/module.pyc", "another/package/source.py")
	ageTree(t, home)
	now := time.Now()
	if err := os.Chtimes(filepath.Join(project, "another/package/source.py"), now, now); err != nil {
		t.Fatal(err)
	}
	if got := projectEntries(Run(context.Background(), projectOptions(home, project), nil)); len(got) != 0 {
		t.Fatalf("ancestor project source activity was missed: %+v", got)
	}
}
