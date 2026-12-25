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

// Chromium/Electron startup copies use "." + bundle id + "." + 6 random
// [A-Za-z0-9] characters. Only that exact shape is listed.
var (
	codexDesktopTempName     = regexp.MustCompile(`^\.com\.openai\.codex\.[A-Za-z0-9]{6}$`)
	darwinUserTempDirPattern = regexp.MustCompile(`^/private/var/folders/[^/]+/[^/]+/T$`)
)

const (
	codexDesktopTempBundle   = "com.openai.codex"
	codexDesktopTempImpact   = "下次启动时重建"
	codexDesktopTempEvidence = "启动临时副本"
	codexDesktopTempChanged  = "临时副本在准备期间变化，已保留"
	codexDesktopTempOwner    = "Codex 状态未知，已保留"
	codexDesktopTempMismatch = "临时副本归属已变化，重新扫描"
)

var (
	codexDesktopTempOwners = []string{"codex", "Codex", "ChatGPT"}
	// Tests replace this so they never read the real Darwin user temp dir.
	codexDesktopTempDirHook func(context.Context) string
)

type codexDesktopTempPolicy struct {
	root, path     string
	cutoff         time.Time
	protected      []string
	process        func(context.Context, []string) (bool, bool, error)
	openFile       func(context.Context, string) (bool, bool, error)
	runningBundles func(context.Context) (map[string]struct{}, bool, error)
	bundles        *bundleLookup
}

func currentCodexDesktopTempDir(ctx context.Context) string {
	if ctx.Err() != nil {
		return ""
	}
	if codexDesktopTempDirHook != nil {
		return codexDesktopTempDirHook(ctx)
	}
	if goTestBinary() {
		return ""
	}
	return resolveCodexDesktopTempDir(ctx)
}

func goTestBinary() bool {
	base := filepath.Base(os.Args[0])
	return strings.HasSuffix(base, ".test") || strings.HasSuffix(base, ".test.exe")
}

func darwinUserTempDirShape(path string) bool {
	return darwinUserTempDirPattern.MatchString(path)
}

// acceptDarwinUserTempDir keeps only a clean absolute Darwin user temp root
// whose resolved path is exactly /private/var/folders/<xx>/<yy>/T.
func acceptDarwinUserTempDir(raw string) string {
	path := strings.TrimSpace(raw)
	path = strings.TrimRight(path, "/")
	if path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return ""
	}
	if filepath.Base(path) != "T" {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return ""
	}
	resolved = filepath.Clean(resolved)
	if !filepath.IsAbs(resolved) || !darwinUserTempDirShape(resolved) {
		return ""
	}
	return resolved
}

func scanAICodexDesktopTemp(ctx context.Context, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	root := currentCodexDesktopTempDir(ctx)
	if root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil
	}
	if err := securePath(root); err != nil {
		return nil
	}
	dirInfo, err := os.Lstat(root)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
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
	base := codexDesktopTempPolicy{
		root: root, cutoff: o.Now.AddDate(0, 0, -max(7, o.CacheDays)),
		protected: append([]string(nil), o.ProtectedPaths...),
		process:   o.Process, openFile: o.OpenFile, runningBundles: o.RunningBundles, bundles: bundles,
	}
	err = eachDir(ctx, root, func(de os.DirEntry) error {
		name := de.Name()
		if !codexDesktopTempName.MatchString(name) || name != filepath.Base(name) {
			return nil
		}
		if de.IsDir() || de.Type()&os.ModeSymlink != 0 {
			return nil
		}
		p := base
		p.path = filepath.Join(root, name)
		info, err := os.Lstat(p.path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || differentDevice(dirInfo, info) {
			return nil
		}
		if !info.Mode().IsRegular() || hasMultipleLinks(info) || !ownedByCurrentUser(info) {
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
		e := Entry{Path: p.path, Root: root, Name: name, Category: aiInventoryCategory(AIOutput), Size: snap.size, Modified: info.ModTime(), State: Complete,
			AI: &AIInfo{Tool: "Codex", Kind: AIOutput, Impact: codexDesktopTempImpact, Evidence: codexDesktopTempEvidence, Action: AIActionCleanup}}
		e.Allocated, e.AllocatedKnown = fileAllocation(info)
		hold := p.classify(ctx, info, snap.newest, files)
		if hold != nil {
			if _, ok := holdReason(hold); !ok {
				e.Note = hold.Error()
				return add(e)
			}
		}
		captured, err := Capture(ctx, root, p.path, e.Category)
		if err != nil || !unchanged(info, captured.info) || hasMultipleLinks(captured.info) {
			e.Note = codexDesktopTempChanged
			return add(e)
		}
		captured.AI = e.AI
		captured.aiPolicy = &p
		captured.Allocated, captured.AllocatedKnown = e.Allocated, e.AllocatedKnown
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

func (p *codexDesktopTempPolicy) classify(ctx context.Context, info os.FileInfo, newest time.Time, files *openFileLookup) error {
	switch {
	case IsProtected(p.path, p.protected) || containsProtectedDescendant(p.path, p.protected):
		return errors.New("临时副本已受保护")
	case identity(info) == "" || hasMultipleLinks(info) || !ownedByCurrentUser(info):
		return errors.New("无法确认临时副本为独立文件，已保留")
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

func codexOwner(ctx context.Context, process func(context.Context, []string) (bool, bool, error), bundles *bundleLookup) error {
	return codexOwnerForAction(ctx, process, bundles, AIActionCleanup)
}

func codexOwnerForAction(ctx context.Context, process func(context.Context, []string) (bool, bool, error), bundles *bundleLookup, action AIAction) error {
	if process == nil {
		process = defaultProcess
	}
	running, processKnown, err := process(ctx, codexDesktopTempOwners)
	ids, bundleKnown, bundleErr := bundles.get(ctx)
	if err != nil {
		return err
	}
	if bundleErr != nil {
		return bundleErr
	}
	var reasons []string
	if !processKnown || !bundleKnown {
		if action == AIActionSession {
			return errors.New(codexDesktopTempOwner)
		}
		reasons = append(reasons, codexDesktopTempOwner)
	}
	if running {
		reasons = append(reasons, strings.Join(codexDesktopTempOwners, "、")+" 运行中，已保留")
	}
	for id := range ids {
		if strings.EqualFold(id, codexDesktopTempBundle) {
			reasons = append(reasons, codexDesktopTempBundle+" 运行中，已保留")
			break
		}
	}
	if len(reasons) == 0 {
		return nil
	}
	return PolicyHold(strings.Join(reasons, "\n"))
}

func (p *codexDesktopTempPolicy) validate(ctx context.Context, e Entry) error {
	if e.Path != p.path || e.Root != p.root || e.AI == nil || e.AI.Tool != "Codex" || e.AI.Kind != AIOutput || e.AI.Action != AIActionCleanup {
		return errors.New(codexDesktopTempMismatch)
	}
	current := currentCodexDesktopTempDir(ctx)
	if current == "" || current != p.root {
		return errors.New(codexDesktopTempMismatch)
	}
	info, err := os.Lstat(p.path)
	if err != nil || !unchanged(e.info, info) || info.IsDir() || !info.Mode().IsRegular() || !codexDesktopTempName.MatchString(filepath.Base(p.path)) {
		return errors.New(codexDesktopTempChanged)
	}
	if hasMultipleLinks(info) || !ownedByCurrentUser(info) {
		return errors.New(codexDesktopTempChanged)
	}
	snap, err := snapshotOnDevice(ctx, p.path, nil, 0, info)
	if err != nil || snap.fingerprint != e.fingerprint {
		return errors.New(codexDesktopTempChanged)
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
