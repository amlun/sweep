package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Codex desktop stores Chromium HTTP and code caches under Library/Caches/Codex.
// Only the verified Cache and Code Cache leaves are listed. The cache root,
// Default, Partitions, and each partition folder stay untouched.
var (
	maxCodexDesktopCacheTreeNodes = 50000
	errCodexDesktopCacheSkip      = errors.New("codex desktop cache candidate skipped")
	errCodexDesktopCacheTreeLimit = errors.New("Codex 桌面版缓存超过扫描节点上限，已跳过")
)

const (
	codexDesktopCacheImpact   = "下次启动时重建"
	codexDesktopCacheEvidence = "Codex 桌面版缓存"
	codexDesktopCacheChanged  = "缓存目录在准备期间变化，已保留"
	codexDesktopCacheMismatch = "缓存目录归属已变化，重新扫描"
)

type codexDesktopCachePolicy struct {
	root, path     string
	cutoff         time.Time
	protected      []string
	process        func(context.Context, []string) (bool, bool, error)
	openFile       func(context.Context, string) (bool, bool, error)
	runningBundles func(context.Context) (map[string]struct{}, bool, error)
	bundles        *bundleLookup
}

func codexDesktopCacheRoot(home string) string {
	return filepath.Join(home, "Library", "Caches", "Codex")
}

func isCodexDesktopCacheLeafName(name string) bool {
	return name == "Cache" || name == "Code Cache"
}

func validCodexDesktopCachePartitionName(name string) bool {
	return name != "" && name != "." && name != ".." && name == filepath.Base(name) && !strings.ContainsRune(name, filepath.Separator)
}

func realCodexDesktopCacheDir(path string) (os.FileInfo, bool) {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, false
	}
	return info, true
}

// Allowed leaves are exact Cache / Code Cache directories under Default,
// codex-browser-app, or a direct child of Default/Partitions.
func codexDesktopCacheLeafAllowed(root, path string) bool {
	if root == "" || path == "" || !within(root, path) {
		return false
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	switch len(parts) {
	case 2:
		return (parts[0] == "Default" || parts[0] == "codex-browser-app") && isCodexDesktopCacheLeafName(parts[1])
	case 4:
		return parts[0] == "Default" && parts[1] == "Partitions" && validCodexDesktopCachePartitionName(parts[2]) && isCodexDesktopCacheLeafName(parts[3])
	default:
		return false
	}
}

func scanAICodexDesktopCache(ctx context.Context, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if !filepath.IsAbs(o.Home) || filepath.Clean(o.Home) != o.Home {
		return nil
	}
	root := codexDesktopCacheRoot(o.Home)
	if err := securePath(root); err != nil {
		return nil
	}
	rootInfo, ok := realCodexDesktopCacheDir(root)
	if !ok || !ownedByCurrentUser(rootInfo) {
		return nil
	}
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	files := &openFileLookup{}
	bundles := o.bundles
	if bundles == nil {
		bundles = &bundleLookup{fn: o.RunningBundles}
	}
	base := codexDesktopCachePolicy{
		root: root, cutoff: o.Now.AddDate(0, 0, -max(7, o.CacheDays)),
		protected: append([]string(nil), o.ProtectedPaths...),
		process:   o.Process, openFile: o.OpenFile, runningBundles: o.RunningBundles, bundles: bundles,
	}
	for _, path := range listCodexDesktopCacheLeaves(ctx, root, r) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := addCodexDesktopCacheLeaf(ctx, base, rootInfo, path, files, tick, add, r); err != nil {
			if ctx.Err() != nil || errors.Is(err, errLimit) {
				return err
			}
			r.warnError(err)
		}
	}
	return nil
}

func listCodexDesktopCacheLeaves(ctx context.Context, root string, r *Result) []string {
	var leaves []string
	addLeaf := func(path string) {
		if _, ok := realCodexDesktopCacheDir(path); ok && codexDesktopCacheLeafAllowed(root, path) {
			if err := securePath(path); err == nil {
				leaves = append(leaves, path)
			}
		}
	}
	addProfileLeaves := func(profile string) {
		if _, ok := realCodexDesktopCacheDir(profile); !ok {
			return
		}
		if err := securePath(profile); err != nil {
			return
		}
		addLeaf(filepath.Join(profile, "Cache"))
		addLeaf(filepath.Join(profile, "Code Cache"))
	}
	addProfileLeaves(filepath.Join(root, "Default"))
	addProfileLeaves(filepath.Join(root, "codex-browser-app"))
	partitions := filepath.Join(root, "Default", "Partitions")
	if _, ok := realCodexDesktopCacheDir(filepath.Join(root, "Default")); !ok {
		return leaves
	}
	if _, ok := realCodexDesktopCacheDir(partitions); !ok {
		return leaves
	}
	if err := securePath(partitions); err != nil {
		return leaves
	}
	err := eachDir(ctx, partitions, func(de os.DirEntry) error {
		name := de.Name()
		if !validCodexDesktopCachePartitionName(name) || !de.IsDir() || de.Type()&os.ModeSymlink != 0 {
			return nil
		}
		addProfileLeaves(filepath.Join(partitions, name))
		return nil
	})
	if err != nil && ctx.Err() == nil && r != nil {
		r.warnError(err)
	}
	return leaves
}

func addCodexDesktopCacheLeaf(ctx context.Context, base codexDesktopCachePolicy, rootInfo os.FileInfo, path string, files *openFileLookup, tick func(int64), add func(Entry) error, r *Result) error {
	p := base
	p.path = path
	info, ok := realCodexDesktopCacheDir(path)
	if !ok || differentDevice(rootInfo, info) || !ownedByCurrentUser(info) {
		return nil
	}
	if err := securePath(path); err != nil {
		return nil
	}
	if err := codexDesktopCacheTreeSafe(ctx, path, rootInfo); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, errCodexDesktopCacheTreeLimit) && r != nil {
			r.warn(err.Error())
		}
		return nil
	}
	snap, err := snapshotOnDevice(ctx, path, nil, 0, rootInfo)
	if err != nil || snap.size <= 0 {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}
	tick(snap.size)
	rel, err := filepath.Rel(p.root, path)
	if err != nil {
		rel = filepath.Base(path)
	}
	e := Entry{Path: path, Root: p.root, Name: rel, Category: aiInventoryCategory(AICache), Size: snap.size, Modified: snap.newest, Directory: true, State: Complete,
		AI: &AIInfo{Tool: "Codex", Kind: AICache, Impact: codexDesktopCacheImpact, Evidence: codexDesktopCacheEvidence, Action: AIActionCleanup}}
	e.Allocated, e.AllocatedKnown = fileAllocation(info)
	hold := p.classify(ctx, info, snap.newest, files)
	if hold != nil {
		if _, ok := holdReason(hold); !ok {
			e.Note = hold.Error()
			return add(e)
		}
	}
	captured, err := Capture(ctx, p.root, path, e.Category)
	if err != nil || !unchanged(info, captured.info) || !captured.Directory {
		e.Note = codexDesktopCacheChanged
		return add(e)
	}
	captured.Name = rel
	captured.AI = e.AI
	captured.aiPolicy = &p
	captured.Allocated, captured.AllocatedKnown = e.Allocated, e.AllocatedKnown
	captured.Modified = snap.newest
	captured.State = Complete
	if hold != nil {
		reason, _ := holdReason(hold)
		captured.Removable = false
		captured.PolicyHold = reason
		captured.Note = reason
	}
	return add(captured)
}

func (p *codexDesktopCachePolicy) classify(ctx context.Context, info os.FileInfo, newest time.Time, files *openFileLookup) error {
	switch {
	case IsProtected(p.path, p.protected) || containsProtectedDescendant(p.path, p.protected):
		return errors.New("缓存目录已受保护")
	case identity(info) == "" || !info.IsDir() || !ownedByCurrentUser(info):
		return errors.New("无法确认缓存目录为独立目录，已保留")
	}
	var reasons []string
	if !newest.Before(p.cutoff) {
		reasons = append(reasons, retentionHoldText)
	}
	if err := codexOwner(ctx, p.process, p.bundles); err != nil {
		if reason, ok := holdReason(err); ok {
			reasons = append(reasons, reason)
		} else {
			return err
		}
	}
	reasons, err := appendAIOccupancy(ctx, p.openFile, files, p.path, fileInUseText, reasons)
	if err != nil {
		return err
	}
	if len(reasons) == 0 {
		return nil
	}
	return PolicyHold(strings.Join(reasons, "\n"))
}

func (p *codexDesktopCachePolicy) validate(ctx context.Context, e Entry) error {
	if e.Path != p.path || e.Root != p.root || e.AI == nil || e.AI.Tool != "Codex" || e.AI.Kind != AICache || e.AI.Action != AIActionCleanup {
		return errors.New(codexDesktopCacheMismatch)
	}
	if !codexDesktopCacheLeafAllowed(p.root, p.path) {
		return errors.New(codexDesktopCacheMismatch)
	}
	if err := securePath(p.root); err != nil {
		return errors.New(codexDesktopCacheMismatch)
	}
	rootInfo, ok := realCodexDesktopCacheDir(p.root)
	if !ok || !ownedByCurrentUser(rootInfo) {
		return errors.New(codexDesktopCacheMismatch)
	}
	if err := securePath(p.path); err != nil {
		return errors.New(codexDesktopCacheChanged)
	}
	info, ok := realCodexDesktopCacheDir(p.path)
	if !ok || !unchanged(e.info, info) {
		return errors.New(codexDesktopCacheChanged)
	}
	if !ownedByCurrentUser(info) || differentDevice(rootInfo, info) {
		return errors.New(codexDesktopCacheChanged)
	}
	if err := codexDesktopCacheTreeSafe(ctx, p.path, rootInfo); err != nil {
		return errors.New(codexDesktopCacheChanged)
	}
	snap, err := snapshotOnDevice(ctx, p.path, nil, 0, rootInfo)
	if err != nil || snap.fingerprint != e.fingerprint {
		return errors.New(codexDesktopCacheChanged)
	}
	// Recycle must not reuse the scan-time bundleLookup cache. Codex can start
	// after the scan under a process name that does not match the owner list.
	check := *p
	check.bundles = &bundleLookup{fn: p.runningBundles}
	h := holdScan{entry: e}
	if err := h.keep(check.classify(ctx, info, snap.newest, nil)); err != nil {
		return err
	}
	return h.err()
}

// Candidate folders and their parents stay on securePath. Internal cache
// symlinks are measured with Lstat and never followed.
func codexDesktopCacheTreeSafe(ctx context.Context, root string, rootInfo os.FileInfo) error {
	nodes := 0
	var walk func(string, int) error
	walk = func(path string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > 64 {
			return errCodexDesktopCacheSkip
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if rootInfo != nil && differentDevice(rootInfo, info) {
			return errCodexDesktopCacheSkip
		}
		if !ownedByCurrentUser(info) {
			return errCodexDesktopCacheSkip
		}
		if path == root && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()) {
			return errCodexDesktopCacheSkip
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		if !info.IsDir() {
			if info.Mode().IsRegular() {
				if hasMultipleLinks(info) {
					return errCodexDesktopCacheSkip
				}
				return nil
			}
			if harmlessSpecial(info.Mode()) {
				return nil
			}
			return errCodexDesktopCacheSkip
		}
		if filepath.Base(path) == ".git" || filepath.Base(path) == ".hg" {
			return errCodexDesktopCacheSkip
		}
		return eachDir(ctx, path, func(de os.DirEntry) error {
			nodes++
			if nodes > maxCodexDesktopCacheTreeNodes {
				return errCodexDesktopCacheTreeLimit
			}
			name := de.Name()
			if name == ".git" || name == ".hg" {
				return errCodexDesktopCacheSkip
			}
			return walk(filepath.Join(path, name), depth+1)
		})
	}
	return walk(root, 0)
}
