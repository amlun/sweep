package scan

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	projectCheckTimeout     = 4 * time.Second
	maxProjectActivityCache = 1024
)

// The same budget bounds source activity checks and nested-repository checks.
// A result that cannot be verified within the budget is retained.
var maxProjectCheckNodes = 200000

var (
	errProjectEvidence  = errors.New("项目近期有活动或已不符合规则，请重新扫描")
	errProjectActive    = errors.New("项目近期有活动或已不符合规则，已保留构建产物")
	errProjectTracked   = errors.New("构建目录含 Git 已跟踪文件，已保留")
	errProjectNestedGit = errors.New("构建目录含嵌套 Git 仓库或子模块，已保留")
	errProjectCheckSize = errors.New("项目安全检查达到数量或层级上限，已保留构建产物")
)

// validate checks the semantic evidence that an unchanged artifact snapshot
// alone cannot prove. Removal policies never contain the scan-only cache.
func (c projectCheck) validate(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !c.belongs(path) {
		return errProjectEvidence
	}
	if err := securePath(path); err != nil {
		return err
	}
	if c.workspace != nil {
		if err := c.workspace.validate(ctx); err != nil {
			return err
		}
	}
	bounded, cancel := context.WithTimeout(ctx, projectCheckTimeout)
	defer cancel()
	project := c.activityRoot(path)
	err, found := c.cache[project]
	if !found {
		err = c.sourceActivity(bounded, project)
		if c.cache != nil && len(c.cache) < maxProjectActivityCache {
			c.cache[project] = err
		}
	}
	if err != nil {
		return err
	}
	if err := walkProjectCheck(bounded, path, func(child string, info os.FileInfo) (bool, error) {
		if strings.EqualFold(info.Name(), ".git") {
			return false, errProjectNestedGit
		}
		return info.IsDir(), nil
	}); err != nil {
		return fmt.Errorf("构建目录检查未通过：%w", err)
	}
	return projectTrackedFiles(bounded, path)
}

func (c projectCheck) activityRoot(path string) string {
	project := filepath.Dir(path)
	if !c.rule.MarkerInAncestor {
		return project
	}
	for dir := project; ; dir = filepath.Dir(dir) {
		found := true
		for _, group := range c.rule.Markers {
			found = found && anyRegular(dir, group)
		}
		if found {
			return dir
		}
		if dir == c.root || !within(c.root, dir) {
			return project
		}
	}
}

// Source checks descend into regular project directories. Only confirmed
// artifacts and Git administration data are excluded, so a source directory
// that happens to be named build is still checked.
func (c projectCheck) sourceActivity(ctx context.Context, project string) error {
	return walkProjectCheck(ctx, project, func(path string, info os.FileInfo) (bool, error) {
		if strings.EqualFold(info.Name(), ".git") {
			return false, nil
		}
		if info.IsDir() {
			if rule, ok := c.rules[info.Name()]; ok {
				child := c
				child.rule = rule
				if child.belongs(path) {
					return false, nil
				}
			}
		}
		if info.ModTime().After(c.cutoff) {
			return false, errProjectActive
		}
		return info.IsDir(), nil
	})
}

// walkProjectCheck never follows symlinks or crosses a device boundary. The
// root's own mtime is ignored because recycling a sibling changes its parent.
func walkProjectCheck(ctx context.Context, root string, visit func(string, os.FileInfo) (bool, error)) error {
	rootInfo, err := os.Lstat(root)
	if err != nil {
		return err
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("项目目录已变化，已保留构建产物")
	}
	count := 0
	var walk func(string, os.FileInfo, int) error
	walk = func(dir string, before os.FileInfo, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > 128 {
			return errProjectCheckSize
		}
		err := eachDir(ctx, dir, func(de os.DirEntry) error {
			if count >= maxProjectCheckNodes {
				return errProjectCheckSize
			}
			count++
			path := filepath.Join(dir, de.Name())
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			if differentDevice(rootInfo, info) {
				return errors.New("项目检查遇到跨卷目录，已保留构建产物")
			}
			descend, err := visit(path, info)
			if err != nil || !descend || !info.IsDir() {
				return err
			}
			return walk(path, info, depth+1)
		})
		if err != nil {
			return err
		}
		after, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !unchanged(before, after) {
			return errors.New("项目目录在检查期间变化，已保留构建产物")
		}
		return nil
	}
	return walk(root, rootInfo, 0)
}

// Git is queried only when an ancestor has a .git marker. The environment and
// command options disable inherited Git overrides, optional index writes and
// executable fsmonitor/hooks. ls-files does not invoke filters or diff drivers.
func projectTrackedFiles(ctx context.Context, artifact string) error {
	project := filepath.Dir(artifact)
	found, err := projectHasGitAncestor(ctx, project)
	if err != nil {
		return fmt.Errorf("无法确认 Git 归属，已保留构建产物：%w", err)
	}
	if !found {
		return nil
	}
	bounded, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(bounded, "/usr/bin/git", "--no-optional-locks", "--literal-pathspecs", "-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.untrackedCache=false", "-C", project, "ls-files", "--cached", "-z", "--", filepath.Base(artifact))
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0"}
	cmd.WaitDelay = 100 * time.Millisecond
	output := &projectGitOutput{}
	cmd.Stdout = output
	err = cmd.Run()
	if output.Len() > 0 {
		return errProjectTracked
	}
	if err != nil {
		if bounded.Err() != nil {
			err = bounded.Err()
		}
		return fmt.Errorf("无法确认 Git 归属，已保留构建产物：%w", err)
	}
	return nil
}

func projectHasGitAncestor(ctx context.Context, path string) (bool, error) {
	for {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		info, err := os.Lstat(filepath.Join(path, ".git"))
		if err == nil {
			if !info.Mode().IsRegular() && !info.IsDir() {
				return false, errors.New("Git 标记类型无法确认")
			}
			return true, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false, nil
		}
		path = parent
	}
}

type projectGitOutput struct{ bytes.Buffer }

func (b *projectGitOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 64<<10 {
		return 0, errors.New("Git 文件清单超过上限")
	}
	return b.Buffer.Write(p)
}
