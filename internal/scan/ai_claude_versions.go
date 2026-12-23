package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Claude Code native installs keep versioned binaries under
// ~/.local/share/claude/versions and point ~/.local/bin/claude at the active
// child. Only leftover version children are listed; the active binary, the
// newest non-active fallback, and the versions folder itself stay untouched.
var claudeVersionName = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)+(?:-[A-Za-z0-9._-]+)?$`)

// Version trees stay independent of the shared AI measurement budget so a
// crowded versions folder cannot starve later model or worktree scans.
var (
	maxClaudeVersionTreeNodes = 50000
	maxClaudeVersionScanNodes = 200000
)

var (
	errClaudeVersionSkip      = errors.New("claude version candidate skipped")
	errClaudeVersionTreeLimit = errors.New("旧版本超过扫描节点上限，已跳过")
	errClaudeVersionBudget    = errors.New("Claude Code 旧版本扫描已达到数量上限")
)

const (
	claudeVersionImpact   = "Claude Code 留下的旧版本。需要时会重新下载"
	claudeVersionEvidence = "Claude Code 版本目录中的旧版本"
	claudeVersionChanged  = "旧版本在准备期间变化，已保留"
	claudeVersionBusy     = "旧版本正在使用或占用状态未知，已保留"
	claudeVersionOwner    = "无法确认 Claude Code 运行状态，已保留"
	claudeVersionMismatch = "旧版本归属已变化，请重新扫描"
)

var claudeVersionOwners = []string{"claude", "Claude"}

type claudeVersionBudget struct {
	nodes    int
	reported bool
}

func (b *claudeVersionBudget) take(r *Result) error {
	if b.nodes >= maxClaudeVersionScanNodes {
		if r != nil && !b.reported {
			r.warn(errClaudeVersionBudget.Error())
			b.reported = true
		}
		return errClaudeVersionBudget
	}
	b.nodes++
	return nil
}

type claudeVersionPolicy struct {
	home, root, path, active string
	cutoff                   time.Time
	protected                []string
	process                  func(context.Context, []string) (bool, bool, error)
	openFile                 func(context.Context, string) (bool, bool, error)
}

type claudeVersionItem struct {
	name      string
	path      string
	info      os.FileInfo
	newest    time.Time
	directory bool
	size      int64
}

func claudeVersionsRoot(home string) string {
	return filepath.Join(home, ".local", "share", "claude", "versions")
}

func claudeLauncherPath(home string) string {
	return filepath.Join(home, ".local", "bin", "claude")
}

func scanAIClaudeVersions(ctx context.Context, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if !filepath.IsAbs(o.Home) || filepath.Clean(o.Home) != o.Home {
		return nil
	}
	root := claudeVersionsRoot(o.Home)
	budget := &claudeVersionBudget{}
	dirInfo, active, items, ok := claudeVersionLayout(ctx, o.Home, root, budget, r)
	if !ok {
		return ctx.Err()
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	keep := claudeVersionKeepSet(active, items)
	files := &openFileLookup{}
	base := claudeVersionPolicy{
		home: o.Home, root: root, active: active, cutoff: o.Now.AddDate(0, 0, -max(7, o.CacheDays)),
		protected: append([]string(nil), o.ProtectedPaths...),
		process:   o.Process, openFile: o.OpenFile,
	}
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return err
		}
		if keep[item.name] {
			continue
		}
		if item.size <= 0 || IsProtected(item.path, o.ProtectedPaths) || containsProtectedDescendant(item.path, o.ProtectedPaths) {
			continue
		}
		if item.directory {
			if err := claudeVersionTreeSafe(ctx, item.path, dirInfo, nil, r); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if errors.Is(err, errClaudeVersionTreeLimit) {
					r.warn(err.Error())
				}
				continue
			}
		} else if !item.info.Mode().IsRegular() || hasMultipleLinks(item.info) {
			continue
		}
		p := base
		p.path = item.path
		tick(item.size)
		e := Entry{Path: item.path, Root: root, Name: item.name, Category: "运行环境", Size: item.size, Modified: item.newest, Directory: item.directory, State: Complete,
			AI: &AIInfo{Tool: "Claude Code", Kind: AIRuntime, Impact: claudeVersionImpact, Evidence: claudeVersionEvidence, Action: AIActionCleanup}}
		e.Allocated, e.AllocatedKnown = fileAllocation(item.info)
		hold := p.classify(ctx, item.info, item.newest, files)
		if hold != nil {
			if _, ok := holdReason(hold); !ok {
				e.Note = hold.Error()
				if err := add(e); err != nil {
					return err
				}
				continue
			}
		}
		captured, err := Capture(ctx, root, item.path, e.Category)
		if err != nil || !unchanged(item.info, captured.info) || captured.Directory != item.directory || !item.directory && hasMultipleLinks(captured.info) {
			e.Note = claudeVersionChanged
			if err := add(e); err != nil {
				return err
			}
			continue
		}
		captured.AI = e.AI
		captured.aiPolicy = &p
		captured.Allocated, captured.AllocatedKnown = e.Allocated, e.AllocatedKnown
		captured.Modified = item.newest
		captured.State = Complete
		if hold != nil {
			reason, _ := holdReason(hold)
			captured.Removable = false
			captured.PolicyHold = reason
			captured.Note = reason
		}
		if err := add(captured); err != nil {
			return err
		}
	}
	return nil
}

func claudeVersionLayout(ctx context.Context, home, root string, budget *claudeVersionBudget, r *Result) (os.FileInfo, string, []claudeVersionItem, bool) {
	for _, path := range []string{
		filepath.Join(home, ".local"),
		filepath.Join(home, ".local", "share"),
		filepath.Join(home, ".local", "share", "claude"),
		root,
		filepath.Join(home, ".local", "bin"),
	} {
		if err := securePath(path); err != nil {
			return nil, "", nil, false
		}
	}
	dirInfo, err := os.Lstat(root)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 || !ownedByCurrentUser(dirInfo) {
		return nil, "", nil, false
	}
	active, ok := claudeActiveVersion(home, root)
	if !ok {
		return nil, "", nil, false
	}
	items, err := claudeVersionItems(ctx, root, dirInfo, budget, r)
	if err != nil {
		return nil, "", nil, false
	}
	foundActive := false
	for _, item := range items {
		if item.name == active {
			foundActive = true
			break
		}
	}
	if !foundActive {
		return nil, "", nil, false
	}
	return dirInfo, active, items, true
}

func claudeActiveVersion(home, root string) (string, bool) {
	launcher := claudeLauncherPath(home)
	info, err := os.Lstat(launcher)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(launcher)
	if err != nil {
		return "", false
	}
	resolved = filepath.Clean(resolved)
	versions, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false
	}
	versions = filepath.Clean(versions)
	if filepath.Dir(resolved) != versions {
		return "", false
	}
	name := filepath.Base(resolved)
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
		return "", false
	}
	target, err := os.Lstat(filepath.Join(root, name))
	if err != nil || target.Mode()&os.ModeSymlink != 0 {
		return "", false
	}
	return name, true
}

func claudeVersionItems(ctx context.Context, root string, dirInfo os.FileInfo, budget *claudeVersionBudget, r *Result) ([]claudeVersionItem, error) {
	var items []claudeVersionItem
	err := eachDir(ctx, root, func(de os.DirEntry) error {
		if budget != nil {
			if err := budget.take(r); err != nil {
				return err
			}
		}
		name := de.Name()
		if !claudeVersionName.MatchString(name) || name != filepath.Base(name) {
			return nil
		}
		if de.Type()&os.ModeSymlink != 0 {
			return nil
		}
		path := filepath.Join(root, name)
		info, err := os.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || differentDevice(dirInfo, info) || !ownedByCurrentUser(info) {
			return nil
		}
		directory := info.IsDir()
		if !directory && !info.Mode().IsRegular() {
			return nil
		}
		if directory {
			if err := claudeVersionTreeSafe(ctx, path, dirInfo, budget, r); err != nil {
				if ctx.Err() != nil || errors.Is(err, errClaudeVersionBudget) {
					return err
				}
				if errors.Is(err, errClaudeVersionTreeLimit) && r != nil {
					r.warn(err.Error())
				}
				return errClaudeVersionSkip
			}
		}
		snap, err := snapshotOnDevice(ctx, path, nil, 0, dirInfo)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errClaudeVersionSkip
		}
		items = append(items, claudeVersionItem{
			name: name, path: path, info: info, newest: snap.newest, directory: directory, size: snap.size,
		})
		return nil
	})
	if errors.Is(err, errClaudeVersionSkip) {
		return nil, err
	}
	return items, err
}

func claudeVersionKeepSet(active string, items []claudeVersionItem) map[string]bool {
	keep := map[string]bool{active: true}
	var latest *claudeVersionItem
	for i := range items {
		item := &items[i]
		if item.name == active {
			continue
		}
		if latest == nil || item.newest.After(latest.newest) || item.newest.Equal(latest.newest) && item.name > latest.name {
			latest = item
		}
	}
	if latest != nil {
		keep[latest.name] = true
	}
	return keep
}

func (p *claudeVersionPolicy) classify(ctx context.Context, info os.FileInfo, newest time.Time, files *openFileLookup) error {
	switch {
	case IsProtected(p.path, p.protected) || containsProtectedDescendant(p.path, p.protected):
		return errors.New("旧版本已受保护")
	case identity(info) == "" || !ownedByCurrentUser(info) || !info.IsDir() && hasMultipleLinks(info):
		return errors.New("无法确认旧版本为独立文件，已保留")
	}
	var reasons []string
	if !newest.Before(p.cutoff) {
		reasons = append(reasons, retentionHoldText)
	}
	if err := p.owner(ctx); err != nil {
		if reason, ok := holdReason(err); ok {
			reasons = append(reasons, reason)
		} else {
			return err
		}
	}
	busy, err := fileBusy(ctx, &cleanupPolicy{openFile: p.openFile}, files, p.path)
	if err != nil || busy {
		return errors.New(claudeVersionBusy)
	}
	if len(reasons) == 0 {
		return nil
	}
	return PolicyHold(strings.Join(reasons, "\n"))
}

func (p *claudeVersionPolicy) owner(ctx context.Context) error {
	hold, note, err := processHold(ctx, Options{Process: p.process}, claudeVersionOwners)
	if err != nil || hold && strings.Contains(note, "无法确认") {
		return errors.New(claudeVersionOwner)
	}
	if hold {
		return PolicyHold(note)
	}
	return nil
}

func (p *claudeVersionPolicy) validate(ctx context.Context, e Entry) error {
	if e.Path != p.path || e.Root != p.root || e.AI == nil || e.AI.Tool != "Claude Code" || e.AI.Kind != AIRuntime || e.AI.Action != AIActionCleanup {
		return errors.New(claudeVersionMismatch)
	}
	_, active, items, ok := claudeVersionLayout(ctx, p.home, p.root, nil, nil)
	if !ok {
		return errors.New(claudeVersionMismatch)
	}
	keep := claudeVersionKeepSet(active, items)
	name := filepath.Base(p.path)
	if filepath.Dir(p.path) != p.root || keep[name] || !claudeVersionName.MatchString(name) {
		return errors.New(claudeVersionMismatch)
	}
	rootInfo, err := os.Lstat(p.root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 || !ownedByCurrentUser(rootInfo) {
		return errors.New(claudeVersionMismatch)
	}
	info, err := os.Lstat(p.path)
	if err != nil || !unchanged(e.info, info) || info.Mode()&os.ModeSymlink != 0 || info.IsDir() != e.Directory {
		return errors.New(claudeVersionChanged)
	}
	if !ownedByCurrentUser(info) || differentDevice(rootInfo, info) || !info.IsDir() && (!info.Mode().IsRegular() || hasMultipleLinks(info)) {
		return errors.New(claudeVersionChanged)
	}
	if info.IsDir() {
		if err := claudeVersionTreeSafe(ctx, p.path, rootInfo, nil, nil); err != nil {
			return errors.New(claudeVersionChanged)
		}
	}
	snap, err := snapshotOnDevice(ctx, p.path, nil, 0, rootInfo)
	if err != nil || snap.fingerprint != e.fingerprint {
		return errors.New(claudeVersionChanged)
	}
	h := holdScan{entry: e}
	if err := h.keep(p.classify(ctx, info, snap.newest, nil)); err != nil {
		return err
	}
	return h.err()
}

// Candidate files stay on securePath. Directory versions may contain internal
// symlinks; those are measured with Lstat and never followed.
func claudeVersionTreeSafe(ctx context.Context, root string, rootInfo os.FileInfo, budget *claudeVersionBudget, r *Result) error {
	nodes := 0
	var walk func(string, int) error
	walk = func(path string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > 64 {
			return errClaudeVersionSkip
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if rootInfo != nil && differentDevice(rootInfo, info) {
			return errClaudeVersionSkip
		}
		if !ownedByCurrentUser(info) {
			return errClaudeVersionSkip
		}
		if path == root && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()) {
			return errClaudeVersionSkip
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		if !info.IsDir() {
			if info.Mode().IsRegular() {
				if hasMultipleLinks(info) {
					return errClaudeVersionSkip
				}
				return nil
			}
			if harmlessSpecial(info.Mode()) {
				return nil
			}
			return errClaudeVersionSkip
		}
		if filepath.Base(path) == ".git" || filepath.Base(path) == ".hg" {
			return errClaudeVersionSkip
		}
		return eachDir(ctx, path, func(de os.DirEntry) error {
			nodes++
			if nodes > maxClaudeVersionTreeNodes {
				return errClaudeVersionTreeLimit
			}
			if budget != nil {
				if err := budget.take(r); err != nil {
					return err
				}
			}
			name := de.Name()
			if name == ".git" || name == ".hg" {
				return errClaudeVersionSkip
			}
			return walk(filepath.Join(path, name), depth+1)
		})
	}
	return walk(root, 0)
}
