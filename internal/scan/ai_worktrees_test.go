package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func makeAIWorktree(t *testing.T, home, container, name string) (string, string) {
	t.Helper()
	source := filepath.Join(home, "Repositories", "project-"+name)
	makeProject(t, source, "package.json", "src/app/main.js")
	writeFile(t, filepath.Join(source, ".gitignore"), "node_modules/\n")
	projectGit(t, source, "init", "--quiet")
	projectGit(t, source, "add", "package.json", "src/app/main.js", ".gitignore")
	projectGit(t, source, "commit", "--quiet", "-m", "initial")
	path := filepath.Join(container, name)
	projectGit(t, source, "worktree", "add", "--quiet", "-b", "feature-"+name, path)
	writeFile(t, filepath.Join(path, "node_modules/pkg/index.js"), "dependency")
	ageTree(t, home)
	return source, path
}

func aiWorktreeOptions(home string) Options {
	opts := projectOptions(home)
	opts.Mode = AI
	return opts
}

func aiWorkspaceEntries(result Result) (workspaces, artifacts []Entry) {
	for _, entry := range result.Entries {
		if entry.AI == nil {
			continue
		}
		switch entry.AI.Kind {
		case AIWorkspace:
			workspaces = append(workspaces, entry)
		case AIArtifact:
			artifacts = append(artifacts, entry)
		}
	}
	return
}

func TestAIWorktreeInventoriesParentAndRebuildableArtifacts(t *testing.T) {
	home := testDir(t)
	source, path := makeAIWorktree(t, home, filepath.Join(home, ".codex/worktrees/hash"), "site")
	result := Run(context.Background(), aiWorktreeOptions(home), nil)
	workspaces, artifacts := aiWorkspaceEntries(result)
	if len(workspaces) != 1 || len(artifacts) != 1 {
		t.Fatalf("expected workspace and one artifact: %+v", result)
	}
	parent, child := workspaces[0], artifacts[0]
	if parent.Path != path || parent.Removable || parent.AI.Project != filepath.Base(source) || parent.AI.Tool != "Codex" || parent.State != Complete {
		t.Fatalf("incorrect read-only workspace: %+v", parent)
	}
	if !strings.Contains(parent.AI.Evidence, "分支 feature-site") || !strings.Contains(parent.AI.Evidence, "已核对工作目录") {
		t.Fatalf("workspace evidence missing: %+v", parent.AI)
	}
	if child.Path != filepath.Join(path, "node_modules") || !child.Removable || child.AI.IncludedIn != parent.Path || child.policy.project.workspace == nil {
		t.Fatalf("artifact lost its workspace binding: %+v", child)
	}
	if result.Bytes != parent.Size || child.Size >= parent.Size {
		t.Fatalf("child measurement was counted twice: progress=%d parent=%d child=%d", result.Bytes, parent.Size, child.Size)
	}
	if err := Revalidate(context.Background(), child); err != nil {
		t.Fatalf("valid worktree artifact cannot be reviewed: %v", err)
	}
	if err := Revalidate(context.Background(), parent); err == nil {
		t.Fatal("workspace parent acquired deletion authority")
	}
}

func TestAIWorktreePreservesDirtySourceAndShowsLock(t *testing.T) {
	home := testDir(t)
	source, path := makeAIWorktree(t, home, filepath.Join(home, ".cursor/worktrees/project"), "dirty")
	writeFile(t, filepath.Join(path, "src/app/main.js"), "uncommitted source")
	writeFile(t, filepath.Join(path, "untracked.txt"), "unique work")
	projectGit(t, source, "worktree", "lock", path)
	ageTree(t, home)
	workspaces, artifacts := aiWorkspaceEntries(Run(context.Background(), aiWorktreeOptions(home), nil))
	if len(workspaces) != 1 || workspaces[0].Removable || !strings.Contains(workspaces[0].AI.Evidence, "未检查修改状态") || !strings.Contains(workspaces[0].AI.Evidence, "Git 已锁定") {
		t.Fatalf("dirty/locked workspace should be explained: %+v", workspaces)
	}
	if len(artifacts) != 1 || artifacts[0].Path != filepath.Join(path, "node_modules") {
		t.Fatalf("source was offered as an artifact: %+v", artifacts)
	}
	if data, err := os.ReadFile(filepath.Join(path, "untracked.txt")); err != nil || string(data) != "unique work" {
		t.Fatalf("scan changed untracked source: %q %v", data, err)
	}
}

func TestAIWorktreeFindsFixedContainersInRegisteredProjects(t *testing.T) {
	home := testDir(t)
	registered := filepath.Join(home, "Projects")
	_, path := makeAIWorktree(t, home, filepath.Join(registered, "visible/.claude/worktrees"), "task")
	_, hidden := makeAIWorktree(t, home, filepath.Join(registered, ".unrelated/repo/.claude/worktrees"), "hidden")
	ageTree(t, home)
	opts := aiWorktreeOptions(home)
	opts.ProjectRoots = []string{registered}
	workspaces, _ := aiWorkspaceEntries(Run(context.Background(), opts, nil))
	if len(workspaces) != 1 || workspaces[0].Path != path || workspaces[0].Path == hidden || workspaces[0].AI.Tool != "Claude Code" {
		t.Fatalf("fixed hidden container discovery escaped its boundary: %+v", workspaces)
	}
	opts.Mode = Deep
	if got := projectEntries(Run(context.Background(), opts, nil)); len(got) != 1 || !got[filepath.Join(path, "node_modules")].Removable {
		t.Fatalf("deep cleanup did not isolate verified worktree artifacts: %+v", got)
	}
}

func TestAIWorktreeRejectsFakeClonesLinksAndUnregisteredHiddenPaths(t *testing.T) {
	home := testDir(t)
	container := filepath.Join(home, ".codex/worktrees")
	_, outside := makeAIWorktree(t, home, filepath.Join(home, ".other/worktrees"), "outside")
	if err := os.MkdirAll(container, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(container, "linked")); err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(container, "clone")
	makeProject(t, clone, "package.json", "node_modules/pkg/index.js")
	projectGit(t, clone, "init", "--quiet")
	fake := filepath.Join(container, "fake")
	makeProject(t, fake, "package.json", "node_modules/pkg/index.js")
	writeFile(t, filepath.Join(fake, ".git"), "gitdir: "+filepath.Join(clone, ".git")+"\n")
	ageTree(t, home)
	workspaces, artifacts := aiWorkspaceEntries(Run(context.Background(), aiWorktreeOptions(home), nil))
	if len(workspaces) != 0 || len(artifacts) != 0 {
		t.Fatalf("unverified path acquired workspace authority: parents=%+v artifacts=%+v", workspaces, artifacts)
	}
	if err := os.Remove(filepath.Join(container, "linked")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(container); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), container); err != nil {
		t.Fatal(err)
	}
	workspaces, artifacts = aiWorkspaceEntries(Run(context.Background(), aiWorktreeOptions(home), nil))
	if len(workspaces) != 0 || len(artifacts) != 0 {
		t.Fatal("linked container was followed")
	}
}

func TestAIWorktreeRechecksItsMarkerBeforeRecyclingArtifacts(t *testing.T) {
	home := testDir(t)
	_, path := makeAIWorktree(t, home, filepath.Join(home, ".codex/worktrees/hash"), "changed")
	_, artifacts := aiWorkspaceEntries(Run(context.Background(), aiWorktreeOptions(home), nil))
	if len(artifacts) != 1 {
		t.Fatalf("need artifact: %+v", artifacts)
	}
	if err := os.Remove(filepath.Join(path, ".git")); err != nil {
		t.Fatal(err)
	}
	report := Recycle(context.Background(), artifacts, func(string) error { t.Fatal("recycled after worktree identity disappeared"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 || !strings.Contains(report.Failed[0], "工作目录已变化") {
		t.Fatalf("worktree identity was not rechecked: %+v", report)
	}
}

func TestAIWorktreeSupportsRelativeGitMetadata(t *testing.T) {
	home := testDir(t)
	_, path := makeAIWorktree(t, home, filepath.Join(home, ".codex/worktrees/hash"), "relative")
	identity, err := inspectAIWorktree(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	forward, err := filepath.Rel(path, identity.gitDir)
	if err != nil {
		t.Fatal(err)
	}
	backward, err := filepath.Rel(identity.gitDir, filepath.Join(path, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(path, ".git"), "gitdir: "+forward+"\n")
	writeFile(t, filepath.Join(identity.gitDir, "gitdir"), backward+"\n")
	ageTree(t, home)
	workspaces, artifacts := aiWorkspaceEntries(Run(context.Background(), aiWorktreeOptions(home), nil))
	if len(workspaces) != 1 || len(artifacts) != 1 || !artifacts[0].Removable {
		t.Fatalf("relative linked-worktree metadata not recognized: parents=%+v artifacts=%+v", workspaces, artifacts)
	}
}

func TestAIWorktreeHonorsProtectionCancellationAndLimits(t *testing.T) {
	home := testDir(t)
	_, path := makeAIWorktree(t, home, filepath.Join(home, ".codex/worktrees/hash"), "protected")
	opts := aiWorktreeOptions(home)
	opts.ProtectedPaths = []string{filepath.Join(path, "node_modules/pkg")}
	workspaces, artifacts := aiWorkspaceEntries(Run(context.Background(), opts, nil))
	if len(workspaces) != 1 || len(artifacts) != 0 {
		t.Fatalf("protected artifact was offered: parents=%+v artifacts=%+v", workspaces, artifacts)
	}
	opts.ProtectedPaths = nil
	opts.Limit = 1
	result := Run(context.Background(), opts, nil)
	workspaces, artifacts = aiWorkspaceEntries(result)
	if !result.Truncated || len(workspaces) != 1 || len(artifacts) != 0 {
		t.Fatalf("result limit was not respected: %+v", result)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var reviewed []Entry
	err := scanAIWorktrees(withAIMeasureBudget(ctx), aiWorktreeOptions(home), aiDefaultPaths(home), &Result{}, func(int64) {}, func(e Entry) error {
		reviewed = append(reviewed, e)
		cancel()
		return nil
	})
	if !errors.Is(err, context.Canceled) || len(reviewed) != 1 || reviewed[0].Removable {
		t.Fatalf("cancellation should stop before artifacts: err=%v entries=%+v", err, reviewed)
	}
	old := maxAIWorktreeDiscoveryNodes
	maxAIWorktreeDiscoveryNodes = 1
	t.Cleanup(func() { maxAIWorktreeDiscoveryNodes = old })
	result = Run(context.Background(), aiWorktreeOptions(home), nil)
	if !result.Truncated || len(result.Entries) != 0 {
		t.Fatalf("discovery budget was not bounded: %+v", result)
	}
}

func TestAIWorktreeSharesInventoryMeasurementBudget(t *testing.T) {
	home := testDir(t)
	makeAIWorktree(t, home, filepath.Join(home, ".codex/worktrees/hash"), "budget")
	old := maxAIMeasureNodes
	maxAIMeasureNodes = 6
	t.Cleanup(func() { maxAIMeasureNodes = old })
	result := Run(context.Background(), aiWorktreeOptions(home), nil)
	workspaces, artifacts := aiWorkspaceEntries(result)
	if !result.Truncated || len(workspaces) != 1 || workspaces[0].State != Partial || len(artifacts) != 0 {
		t.Fatalf("shared discovery/measurement budget was not retained as a partial workspace: %+v", result)
	}
}

func TestAIWorktreeRegisteredCodex(t *testing.T) {
	home := testDir(t)
	registered := filepath.Join(home, "registered")
	_, path := makeAIWorktree(t, home, filepath.Join(registered, ".codex/worktrees"), "task")
	opts := aiWorktreeOptions(home)
	opts.ProjectRoots = []string{registered}
	parents, items := aiWorkspaceEntries(Run(context.Background(), opts, nil))
	if len(parents) != 1 || parents[0].Path != path || parents[0].AI.Tool != "Codex" || parents[0].Removable || len(items) != 1 || !items[0].Removable || items[0].Path != filepath.Join(path, "node_modules") {
		t.Fatalf("unexpected Codex workspace or artifacts: %+v %+v", parents, items)
	}
}
