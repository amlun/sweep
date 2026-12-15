package scan

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/amlun/sweep/internal/rules"
)

const (
	maxAIWorktreeDepth = 3
	maxAIWorktrees     = 256
	aiWorktreeGitTime  = 1500 * time.Millisecond
)

// Discovery has a separate metadata budget from the shared inventory budget.
// Git probe time is accumulated so malformed candidates cannot each consume
// another full timeout indefinitely.
var maxAIWorktreeDiscoveryNodes = 20000

var errAIWorktreeDiscoveryBudget = errors.New("Agent 工作目录发现达到上限，部分位置未检查")

type aiWorktreeIdentity struct {
	path, gitDir, commonDir string
	project                 string
	marker                  os.FileInfo
	markerDigest            [32]byte
	root, git, common       os.FileInfo
}

type aiWorktreeContainer struct{ path, tool string }

type aiWorktreeScan struct {
	ctx       context.Context
	o         Options
	r         *Result
	tick      func(int64)
	add       func(Entry) error
	rules     *rules.Set
	nodes     int
	worktrees int
	gitTime   time.Duration
	seenRoots map[string]bool
	seenTrees map[string]bool
	artifacts map[string]bool
}

// scanAIWorktrees only enters the named tool containers and fixed worktree
// containers under registered project roots. Git identity is required before
// a hidden worktree can become a project artifact scan root.
func scanAIWorktrees(ctx context.Context, o Options, paths map[string]string, r *Result, tick func(int64), add func(Entry) error) error {
	ctx = withAIMeasureBudget(ctx)
	set := o.Rules
	if set == nil {
		var err error
		set, err = rules.Builtin()
		if err != nil {
			return err
		}
	}
	w := &aiWorktreeScan{ctx: ctx, o: o, r: r, tick: tick, add: add, rules: set, seenRoots: map[string]bool{}, seenTrees: map[string]bool{}, artifacts: map[string]bool{}}
	for _, rule := range set.Projects(string(Deep)) {
		w.artifacts[rule.Artifact] = true
	}
	for _, tool := range []struct{ key, name string }{{"codex", "Codex"}, {"cursor", "Cursor"}, {"claude", "Claude Code"}} {
		if root := paths[tool.key]; root != "" {
			if err := w.container(aiWorktreeContainer{filepath.Join(root, "worktrees"), tool.name}); err != nil {
				return w.finish(err)
			}
		}
	}
	for i, root := range o.ProjectRoots {
		if err := ctx.Err(); err != nil {
			return err
		}
		if coveredRoot(o.ProjectRoots, i) {
			continue
		}
		if err := ValidProjectRoot(root, o.Home); err != nil {
			r.warn("项目目录不可用：" + root + "：" + err.Error())
			continue
		}
		info, err := os.Lstat(root)
		if err != nil {
			r.warnError(err)
			continue
		}
		if err := w.projectContainers(root, info, 0); err != nil {
			return w.finish(err)
		}
	}
	return nil
}

func (w *aiWorktreeScan) finish(err error) error {
	if errors.Is(err, errAIWorktreeDiscoveryBudget) {
		w.r.Truncated = true
		w.r.warn(err.Error())
		return nil
	}
	return err
}

func (w *aiWorktreeScan) visit() error {
	if err := w.ctx.Err(); err != nil {
		return err
	}
	if w.nodes >= maxAIWorktreeDiscoveryNodes || w.worktrees >= maxAIWorktrees || w.gitTime >= 8*time.Second {
		return errAIWorktreeDiscoveryBudget
	}
	if err := aiBudget(w.ctx).take(w.r); err != nil {
		return err
	}
	w.nodes++
	return nil
}

func (w *aiWorktreeScan) container(container aiWorktreeContainer) error {
	key := strings.ToLower(container.path)
	if w.seenRoots[key] {
		return nil
	}
	w.seenRoots[key] = true
	info, err := os.Lstat(container.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		w.r.warnError(err)
		return nil
	}
	if !info.IsDir() || securePath(container.path) != nil {
		w.r.warn("Agent 工作目录容器不可读取或包含链接：" + container.path)
		return nil
	}
	return w.discover(container, container.path, info, 0)
}

func (w *aiWorktreeScan) discover(container aiWorktreeContainer, dir string, device os.FileInfo, depth int) error {
	if err := w.visit(); err != nil {
		return err
	}
	w.o.locate(dir, "识别 Agent 工作目录")
	err := eachDir(w.ctx, dir, func(de os.DirEntry) error {
		if err := w.visit(); err != nil {
			return err
		}
		if !de.IsDir() || strings.EqualFold(filepath.Ext(de.Name()), ".app") || strings.EqualFold(de.Name(), ".git") {
			return nil
		}
		path := filepath.Join(dir, de.Name())
		info, err := os.Lstat(path)
		if err != nil {
			w.r.warnError(err)
			return nil
		}
		if !info.IsDir() || differentDevice(device, info) {
			return nil
		}
		marker, err := os.Lstat(filepath.Join(path, ".git"))
		if err == nil {
			if marker.Mode().IsRegular() {
				return w.workspace(container, path)
			}
			return nil // A clone or Git administration directory is not a worktree container.
		}
		if !errors.Is(err, os.ErrNotExist) {
			w.r.warnError(err)
			return nil
		}
		if strings.HasPrefix(de.Name(), ".") || depth+1 >= maxAIWorktreeDepth {
			return nil
		}
		return w.discover(container, path, device, depth+1)
	})
	if err != nil && w.ctx.Err() == nil && !errors.Is(err, errLimit) && !errors.Is(err, errAIMeasureBudget) && !errors.Is(err, errAIWorktreeDiscoveryBudget) {
		w.r.warnError(err)
		return nil
	}
	return err
}

// Registered parent directories may contain several repositories. Fixed hidden
// containers are checked at each visible project level without opening other
// hidden state or dependency trees.
func (w *aiWorktreeScan) projectContainers(dir string, device os.FileInfo, depth int) error {
	if err := w.visit(); err != nil {
		return err
	}
	for _, tool := range []struct{ dir, name string }{{".claude", "Claude Code"}, {".cursor", "Cursor"}, {".codex", "Codex"}} {
		if err := w.container(aiWorktreeContainer{filepath.Join(dir, tool.dir, "worktrees"), tool.name}); err != nil {
			return err
		}
	}
	if depth+1 >= maxProjectDepth {
		return nil
	}
	err := eachDir(w.ctx, dir, func(de os.DirEntry) error {
		if err := w.visit(); err != nil {
			return err
		}
		if !de.IsDir() || strings.HasPrefix(de.Name(), ".") || de.Name() == "node_modules" || w.artifacts[de.Name()] || strings.EqualFold(filepath.Ext(de.Name()), ".app") {
			return nil
		}
		path := filepath.Join(dir, de.Name())
		info, err := os.Lstat(path)
		if err != nil {
			w.r.warnError(err)
			return nil
		}
		if !info.IsDir() || differentDevice(device, info) {
			return nil
		}
		return w.projectContainers(path, device, depth+1)
	})
	if err != nil && w.ctx.Err() == nil && !errors.Is(err, errLimit) && !errors.Is(err, errAIMeasureBudget) && !errors.Is(err, errAIWorktreeDiscoveryBudget) {
		w.r.warnError(err)
		return nil
	}
	return err
}

func (w *aiWorktreeScan) workspace(container aiWorktreeContainer, path string) error {
	key := strings.ToLower(path)
	if w.seenTrees[key] {
		return nil
	}
	w.seenTrees[key] = true
	started := time.Now()
	identity, err := inspectAIWorktree(w.ctx, path)
	w.gitTime += time.Since(started)
	if err != nil {
		if w.ctx.Err() != nil {
			return w.ctx.Err()
		}
		w.r.warn("无法确认 Agent 工作目录：" + path + "：" + err.Error())
		return nil
	}
	w.worktrees++
	started = time.Now()
	if w.o.Mode == Deep {
		return walkProjects(w.ctx, w.o, w.rules, w.r, w.tick, func(e Entry) error {
			if e.policy != nil && e.policy.project != nil {
				e.policy.project.workspace = identity
			}
			return w.add(e)
		}, []string{path})
	}
	evidence := aiWorktreeStatus(w.ctx, identity)
	w.gitTime += time.Since(started)
	if err := w.ctx.Err(); err != nil {
		return err
	}
	e := Entry{Path: path, Root: container.path, Name: identity.project + " / " + filepath.Base(path), Category: "工作目录", Directory: true,
		AI: &AIInfo{Tool: container.tool, Project: identity.project, Kind: AIWorkspace, Impact: "保留项目源码、Git 状态和工作目录", Evidence: evidence}}
	e, err = measureAIEntry(w.ctx, e, w.o, w.r, w.tick)
	if w.ctx.Err() != nil {
		return w.ctx.Err()
	}
	if addErr := w.add(e); addErr != nil {
		return addErr
	}
	if errors.Is(err, errAIMeasureBudget) {
		return err
	}
	if err != nil || e.State != Complete {
		return nil
	}
	options := w.o
	options.Mode = Deep
	return walkProjects(w.ctx, options, w.rules, w.r, func(int64) {}, func(artifact Entry) error {
		artifact.AI = &AIInfo{Tool: container.tool, Project: identity.project, Kind: AIArtifact, IncludedIn: path, Impact: artifact.Note, Evidence: artifact.RuleName + "；已确认 Git worktree 归属"}
		if artifact.policy != nil && artifact.policy.project != nil {
			policy := *artifact.policy
			check := *policy.project
			check.workspace = identity
			policy.project = &check
			artifact.policy = &policy
		}
		return w.add(artifact)
	}, []string{path})
}

func inspectAIWorktree(ctx context.Context, path string) (*aiWorktreeIdentity, error) {
	if err := securePath(path); err != nil {
		return nil, err
	}
	root, err := os.Lstat(path)
	if err != nil || !root.IsDir() {
		return nil, errors.New("工作目录无法读取")
	}
	markerPath := filepath.Join(path, ".git")
	marker, data, err := readAIWorktreeFile(ctx, markerPath)
	if err != nil {
		return nil, err
	}
	line := strings.TrimSpace(string(data))
	if !strings.HasPrefix(line, "gitdir: ") || strings.ContainsAny(line, "\r\n") {
		return nil, errors.New("Git 工作目录标记无效")
	}
	declared := strings.TrimPrefix(line, "gitdir: ")
	if !filepath.IsAbs(declared) {
		declared = filepath.Join(path, declared)
	}
	output, err := aiWorktreeGit(ctx, path, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-dir", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	parts := strings.Split(strings.TrimSuffix(string(output), "\n"), "\n")
	if len(parts) != 3 || !strings.EqualFold(filepath.Clean(parts[0]), path) || !sameAIWorktreeFile(parts[0], root) || !filepath.IsAbs(parts[1]) || !filepath.IsAbs(parts[2]) {
		return nil, errors.New("Git 工作目录归属不匹配")
	}
	gitDir, commonDir := filepath.Clean(parts[1]), filepath.Clean(parts[2])
	if !strings.EqualFold(filepath.Clean(declared), gitDir) || !strings.EqualFold(filepath.Dir(gitDir), filepath.Join(commonDir, "worktrees")) {
		return nil, errors.New("未发现 Git linked worktree 证据")
	}
	if err := securePath(gitDir); err != nil {
		return nil, err
	}
	if err := securePath(commonDir); err != nil {
		return nil, err
	}
	git, err := os.Lstat(gitDir)
	if err != nil || !git.IsDir() || !sameAIWorktreeFile(filepath.Clean(declared), git) {
		return nil, errors.New("Git 工作目录元数据无法读取")
	}
	common, err := os.Lstat(commonDir)
	if err != nil || !common.IsDir() {
		return nil, errors.New("Git 公共目录无法读取")
	}
	worktreeContainer, err := os.Lstat(filepath.Join(commonDir, "worktrees"))
	if err != nil || !sameAIWorktreeFile(filepath.Dir(gitDir), worktreeContainer) {
		return nil, errors.New("Git linked worktree 容器不匹配")
	}
	_, backpointer, err := readAIWorktreeFile(ctx, filepath.Join(gitDir, "gitdir"))
	back := strings.TrimSpace(string(backpointer))
	if !filepath.IsAbs(back) {
		back = filepath.Join(gitDir, back)
	}
	if err != nil || !strings.EqualFold(filepath.Clean(back), markerPath) || !sameAIWorktreeFile(filepath.Clean(back), marker) {
		return nil, errors.New("Git 工作目录反向归属不匹配")
	}
	after, err := os.Lstat(markerPath)
	if err != nil || !unchanged(marker, after) {
		return nil, errors.New("Git 工作目录标记在识别期间变化")
	}
	project := filepath.Base(commonDir)
	if project == ".git" {
		project = filepath.Base(filepath.Dir(commonDir))
	} else {
		project = strings.TrimSuffix(project, ".git")
	}
	return &aiWorktreeIdentity{path: path, gitDir: gitDir, commonDir: commonDir, project: aiWorktreeLabel(project), marker: marker, markerDigest: sha256.Sum256(data), root: root, git: git, common: common}, nil
}

func sameAIWorktreeFile(path string, expected os.FileInfo) bool {
	current, err := os.Lstat(path)
	return err == nil && expected != nil && os.SameFile(expected, current)
}

func (identity *aiWorktreeIdentity) validate(ctx context.Context) error {
	current, err := inspectAIWorktree(ctx, identity.path)
	if err != nil {
		return fmt.Errorf("Agent 工作目录已变化，请重新扫描：%w", err)
	}
	if !unchanged(identity.marker, current.marker) || identity.markerDigest != current.markerDigest || identity.gitDir != current.gitDir || identity.commonDir != current.commonDir ||
		!os.SameFile(identity.root, current.root) || !os.SameFile(identity.git, current.git) || !os.SameFile(identity.common, current.common) {
		return errors.New("Agent 工作目录归属已变化，请重新扫描")
	}
	return nil
}

func readAIWorktreeFile(ctx context.Context, path string) (os.FileInfo, []byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := securePath(path); err != nil {
		return nil, nil, err
	}
	before, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > 16<<10 {
		return nil, nil, errors.New("Git 工作目录元数据格式无效")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !unchanged(before, opened) {
		return nil, nil, errors.New("Git 工作目录元数据已变化")
	}
	data, err := io.ReadAll(io.LimitReader(f, (16<<10)+1))
	if err != nil || len(data) > 16<<10 {
		return nil, nil, errors.New("Git 工作目录元数据无法完整读取")
	}
	after, err := f.Stat()
	if err != nil || !unchanged(opened, after) {
		return nil, nil, errors.New("Git 工作目录元数据读取期间变化")
	}
	return before, data, nil
}

func aiWorktreeGit(ctx context.Context, path string, args ...string) ([]byte, error) {
	bounded, cancel := context.WithTimeout(ctx, aiWorktreeGitTime)
	defer cancel()
	flags := []string{"--no-optional-locks", "--literal-pathspecs", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.untrackedCache=false", "-C", path}
	cmd := exec.CommandContext(bounded, "/usr/bin/git", append(flags, args...)...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0"}
	cmd.WaitDelay = 100 * time.Millisecond
	output := &projectGitOutput{}
	cmd.Stdout = output
	if err := cmd.Run(); err != nil {
		if bounded.Err() != nil {
			return nil, bounded.Err()
		}
		return nil, err
	}
	return slices.Clone(output.Bytes()), nil
}

func aiWorktreeStatus(ctx context.Context, identity *aiWorktreeIdentity) string {
	parts := []string{"已核对 .git 指向、Git worktree 元数据与反向归属"}
	// Even a read-only `git status` can execute repository-defined clean or
	// process filters while comparing files. Query only ref metadata here;
	// neither workspace deletion nor artifact safety relies on a clean status.
	output, err := aiWorktreeGit(ctx, identity.path, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		if _, err := aiWorktreeGit(ctx, identity.path, "rev-parse", "--verify", "HEAD"); err == nil {
			parts = append(parts, "分离 HEAD")
		} else {
			parts = append(parts, "分支暂不可用")
		}
	} else {
		parts = append(parts, "分支 "+aiWorktreeLabel(strings.TrimSpace(string(output))))
	}
	parts = append(parts, "未检查文件修改状态（避免执行仓库过滤器）")
	if _, err := os.Lstat(filepath.Join(identity.gitDir, "locked")); err == nil {
		parts = append(parts, "Git 已锁定")
	} else if !errors.Is(err, os.ErrNotExist) {
		parts = append(parts, "锁定状态暂不可用")
	}
	return strings.Join(parts, "；")
}

func aiWorktreeLabel(value string) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, value)
	runes := []rune(value)
	return string(runes[:min(160, len(runes))])
}
