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

// Codex desktop's primary-runtime installer leaves temporary directories named
// codex-runtime-install-<suffix> beside the installed runtime. Only that shape
// is listed; the installed runtime and the parent folder stay untouched.
var codexRuntimeInstallName = regexp.MustCompile(`^codex-runtime-install-[A-Za-z0-9._-]+$`)

// Extracted macOS runtimes can exceed 10,800 nodes and contain internal
// symlinks. These limits stay independent of the shared AI measurement budget.
var (
	maxCodexRuntimeInstallTreeNodes = 50000
	maxCodexRuntimeInstallScanNodes = 200000
)

var (
	errCodexRuntimeInstallSkip      = errors.New("codex runtime install candidate skipped")
	errCodexRuntimeInstallTreeLimit = errors.New("临时安装目录超过扫描节点上限，已跳过")
	errCodexRuntimeInstallBudget    = errors.New("Codex 运行环境安装残留扫描已达到数量上限")
)

const (
	codexRuntimeInstallImpact   = "Codex 桌面版安装运行环境时留下的临时目录，需要时会重新下载"
	codexRuntimeInstallEvidence = "Codex 桌面版运行环境安装留下的临时目录"
	codexRuntimeInstallChanged  = "临时安装目录在准备期间变化，已保留"
	codexRuntimeInstallBusy     = "临时安装目录正在使用或占用状态未知，已保留"
	codexRuntimeInstallOwner    = "无法确认 Codex 运行状态，已保留"
	codexRuntimeInstallMismatch = "临时安装目录归属已变化，请重新扫描"
)

type codexRuntimeInstallBudget struct {
	nodes    int
	reported bool
}

func (b *codexRuntimeInstallBudget) take(r *Result) error {
	if b.nodes >= maxCodexRuntimeInstallScanNodes {
		if r != nil && !b.reported {
			r.warn(errCodexRuntimeInstallBudget.Error())
			b.reported = true
		}
		return errCodexRuntimeInstallBudget
	}
	b.nodes++
	return nil
}

type codexRuntimeInstallPolicy struct {
	root, path     string
	cutoff         time.Time
	protected      []string
	process        func(context.Context, []string) (bool, bool, error)
	openFile       func(context.Context, string) (bool, bool, error)
	runningBundles func(context.Context) (map[string]struct{}, bool, error)
	bundles        *bundleLookup
}

func codexRuntimeInstallRoot(home string) string {
	return filepath.Join(home, ".cache", "codex-runtimes")
}

func scanAICodexRuntimeInstall(ctx context.Context, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if !filepath.IsAbs(o.Home) || filepath.Clean(o.Home) != o.Home {
		return nil
	}
	root := codexRuntimeInstallRoot(o.Home)
	if err := securePath(root); err != nil {
		return nil
	}
	dirInfo, err := os.Lstat(root)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 || !ownedByCurrentUser(dirInfo) {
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
	base := codexRuntimeInstallPolicy{
		root: root, cutoff: o.Now.AddDate(0, 0, -max(7, o.CacheDays)),
		protected: append([]string(nil), o.ProtectedPaths...),
		process:   o.Process, openFile: o.OpenFile, runningBundles: o.RunningBundles, bundles: bundles,
	}
	budget := &codexRuntimeInstallBudget{}
	err = eachDir(ctx, root, func(de os.DirEntry) error {
		name := de.Name()
		if !codexRuntimeInstallName.MatchString(name) || name != filepath.Base(name) {
			return nil
		}
		if !de.IsDir() || de.Type()&os.ModeSymlink != 0 {
			return nil
		}
		p := base
		p.path = filepath.Join(root, name)
		info, err := os.Lstat(p.path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || differentDevice(dirInfo, info) {
			return nil
		}
		if !ownedByCurrentUser(info) {
			return nil
		}
		if err := codexRuntimeInstallTreeSafe(ctx, p.path, dirInfo, budget, r); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, errCodexRuntimeInstallTreeLimit) {
				r.warn(err.Error())
			}
			return nil
		}
		snap, err := snapshotOnDevice(ctx, p.path, nil, 0, dirInfo)
		if err != nil || snap.size <= 0 {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return nil
		}
		tick(snap.size)
		e := Entry{Path: p.path, Root: root, Name: name, Category: aiInventoryCategory(AIOutput), Size: snap.size, Modified: snap.newest, Directory: true, State: Complete,
			AI: &AIInfo{Tool: "Codex", Kind: AIOutput, Impact: codexRuntimeInstallImpact, Evidence: codexRuntimeInstallEvidence, Action: AIActionCleanup}}
		e.Allocated, e.AllocatedKnown = fileAllocation(info)
		hold := p.classify(ctx, info, snap.newest, files)
		if hold != nil {
			if _, ok := holdReason(hold); !ok {
				e.Note = hold.Error()
				return add(e)
			}
		}
		captured, err := Capture(ctx, root, p.path, e.Category)
		if err != nil || !unchanged(info, captured.info) || !captured.Directory {
			e.Note = codexRuntimeInstallChanged
			return add(e)
		}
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
			return add(captured)
		}
		return add(captured)
	})
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, errLimit) {
			return err
		}
		r.warnError(err)
	}
	return nil
}

func (p *codexRuntimeInstallPolicy) classify(ctx context.Context, info os.FileInfo, newest time.Time, files *openFileLookup) error {
	switch {
	case IsProtected(p.path, p.protected) || containsProtectedDescendant(p.path, p.protected):
		return errors.New("临时安装目录已受保护")
	case identity(info) == "" || !info.IsDir() || !ownedByCurrentUser(info):
		return errors.New("无法确认临时安装目录为独立目录，已保留")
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
		return errors.New(codexRuntimeInstallBusy)
	}
	if len(reasons) == 0 {
		return nil
	}
	return PolicyHold(strings.Join(reasons, "\n"))
}

func (p *codexRuntimeInstallPolicy) owner(ctx context.Context) error {
	hold, note, err := processHold(ctx, Options{Process: p.process}, codexDesktopTempOwners)
	if err != nil || hold && strings.Contains(note, "无法确认") {
		return errors.New(codexRuntimeInstallOwner)
	}
	ids, known, bundleErr := p.bundles.get(ctx)
	if bundleErr != nil || !known {
		return errors.New(codexRuntimeInstallOwner)
	}
	for id := range ids {
		if strings.EqualFold(id, codexDesktopTempBundle) {
			if hold {
				return PolicyHold(note + "\n" + codexDesktopTempBundle + " 正在运行，已保留")
			}
			return PolicyHold(codexDesktopTempBundle + " 正在运行，已保留")
		}
	}
	if hold {
		return PolicyHold(note)
	}
	return nil
}

func (p *codexRuntimeInstallPolicy) validate(ctx context.Context, e Entry) error {
	if e.Path != p.path || e.Root != p.root || e.AI == nil || e.AI.Tool != "Codex" || e.AI.Kind != AIOutput || e.AI.Action != AIActionCleanup {
		return errors.New(codexRuntimeInstallMismatch)
	}
	if err := securePath(p.root); err != nil {
		return errors.New(codexRuntimeInstallMismatch)
	}
	rootInfo, err := os.Lstat(p.root)
	if err != nil || !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 || !ownedByCurrentUser(rootInfo) {
		return errors.New(codexRuntimeInstallMismatch)
	}
	if filepath.Dir(p.path) != p.root || !codexRuntimeInstallName.MatchString(filepath.Base(p.path)) {
		return errors.New(codexRuntimeInstallMismatch)
	}
	info, err := os.Lstat(p.path)
	if err != nil || !unchanged(e.info, info) || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New(codexRuntimeInstallChanged)
	}
	if !ownedByCurrentUser(info) || differentDevice(rootInfo, info) {
		return errors.New(codexRuntimeInstallChanged)
	}
	if err := codexRuntimeInstallTreeSafe(ctx, p.path, rootInfo, nil, nil); err != nil {
		return errors.New(codexRuntimeInstallChanged)
	}
	snap, err := snapshotOnDevice(ctx, p.path, nil, 0, rootInfo)
	if err != nil || snap.fingerprint != e.fingerprint {
		return errors.New(codexRuntimeInstallChanged)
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

// Candidate folders and their parents stay on securePath. Internal runtime
// symlinks are measured with Lstat and never followed.
func codexRuntimeInstallTreeSafe(ctx context.Context, root string, rootInfo os.FileInfo, budget *codexRuntimeInstallBudget, r *Result) error {
	nodes := 0
	var walk func(string, int) error
	walk = func(path string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > 64 {
			return errCodexRuntimeInstallSkip
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if rootInfo != nil && differentDevice(rootInfo, info) {
			return errCodexRuntimeInstallSkip
		}
		if !ownedByCurrentUser(info) {
			return errCodexRuntimeInstallSkip
		}
		if path == root && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()) {
			return errCodexRuntimeInstallSkip
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		if !info.IsDir() {
			if info.Mode().IsRegular() {
				if hasMultipleLinks(info) {
					return errCodexRuntimeInstallSkip
				}
				return nil
			}
			if harmlessSpecial(info.Mode()) {
				return nil
			}
			return errCodexRuntimeInstallSkip
		}
		if filepath.Base(path) == ".git" || filepath.Base(path) == ".hg" {
			return errCodexRuntimeInstallSkip
		}
		return eachDir(ctx, path, func(de os.DirEntry) error {
			nodes++
			if nodes > maxCodexRuntimeInstallTreeNodes {
				return errCodexRuntimeInstallTreeLimit
			}
			if budget != nil {
				if err := budget.take(r); err != nil {
					return err
				}
			}
			name := de.Name()
			if name == ".git" || name == ".hg" {
				return errCodexRuntimeInstallSkip
			}
			return walk(filepath.Join(path, name), depth+1)
		})
	}
	return walk(root, 0)
}
