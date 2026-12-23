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

// Direct children of known agent scratch directories. The parent inventory row
// stays view-only. Configuration, credentials, skills, and worktree source are
// outside these directories and are never candidates.
var agentJunkLayouts = []struct {
	key, tool, dir string
	kind           AIKind
	files, dirs    bool
	name           *regexp.Regexp
	impact         string
	evidence       string
}{
	{"codex", "Codex", "log", AILog, true, false, agentLogName, "运行日志", agentJunkEvidenceLog},
	{"claude", "Claude Code", "debug", AILog, true, false, agentLogName, "运行日志", agentJunkEvidenceLog},
	{"claude", "Claude Code", "file-history", AIOutput, false, true, agentTempName, "无法恢复这些修改", agentJunkEvidenceHistory},
}

var (
	agentLogName  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}\.log$`)
	agentTempName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}$`)
	errAgentSkip  = errors.New("agent junk candidate skipped")
)

const (
	agentJunkEvidenceLog     = "已验证的独立日志文件"
	agentJunkEvidenceOutput  = "已验证的任务临时数据"
	agentJunkEvidenceHistory = "已验证的文件历史目录"
	agentJunkChanged         = "临时数据在准备期间变化，已保留"
	agentJunkBusy            = "临时数据正在使用或占用状态未知，已保留"
	agentJunkUnknownOwner    = "无法确认工具运行状态，已保留"
	agentJunkChangedOwner    = "临时数据归属已变化，重新扫描"
)

type aiAgentPolicy struct {
	root, path, tool, impact string
	kind                     AIKind
	directory                bool
	name                     *regexp.Regexp
	cutoff                   time.Time
	protected                []string
	process                  func(context.Context, []string) (bool, bool, error)
	openFile                 func(context.Context, string) (bool, bool, error)
	bundles                  *bundleLookup
}

func scanAIAgentJunk(ctx context.Context, o Options, paths map[string]string, r *Result, tick func(int64), add func(Entry) error) error {
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	files := &openFileLookup{}
	protected := append([]string(nil), o.ProtectedPaths...)
	for _, layout := range agentJunkLayouts {
		root := filepath.Join(paths[layout.key], layout.dir)
		if err := securePath(root); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				r.warnError(err)
			}
			continue
		}
		dirInfo, err := os.Lstat(root)
		if err != nil || !dirInfo.IsDir() {
			continue
		}
		base := aiAgentPolicy{
			root: root, tool: layout.tool, impact: layout.impact, kind: layout.kind, name: layout.name,
			cutoff: o.Now.AddDate(0, 0, -max(7, o.CacheDays)), protected: protected,
			bundles: &bundleLookup{fn: o.RunningBundles}, process: o.Process, openFile: o.OpenFile,
		}
		err = eachDir(ctx, root, func(de os.DirEntry) error {
			if err := aiBudget(ctx).take(r); err != nil {
				return err
			}
			name := de.Name()
			if !layout.name.MatchString(name) || name != filepath.Base(name) {
				return nil
			}
			directory := de.IsDir()
			if directory && !layout.dirs || !directory && !layout.files {
				return nil
			}
			if de.Type()&os.ModeSymlink != 0 {
				return nil
			}
			p := base
			p.path = filepath.Join(root, name)
			p.directory = directory
			info, err := os.Lstat(p.path)
			if err != nil || info.Mode()&os.ModeSymlink != 0 || differentDevice(dirInfo, info) || info.IsDir() != directory {
				return nil
			}
			if directory && !info.IsDir() || !directory && !info.Mode().IsRegular() {
				return nil
			}
			if err := agentTreeSafe(ctx, p.path, dirInfo); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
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
			evidence := layout.evidence
			e := Entry{Path: p.path, Root: root, Name: name, Category: aiInventoryCategory(layout.kind), Size: snap.size, Modified: info.ModTime(), Directory: directory, State: Complete,
				AI: &AIInfo{Tool: p.tool, Kind: layout.kind, IncludedIn: root, Impact: layout.impact, Evidence: evidence, Action: AIActionCleanup}}
			e.Allocated, e.AllocatedKnown = fileAllocation(info)
			hold := p.classify(ctx, info, snap.newest, files)
			if hold != nil {
				if _, ok := holdReason(hold); !ok {
					e.Note = hold.Error()
					return add(e)
				}
			}
			captured, err := Capture(ctx, root, p.path, e.Category)
			if err != nil || !unchanged(info, captured.info) || !info.IsDir() && hasMultipleLinks(captured.info) {
				e.Note = agentJunkChanged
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
			if ctx.Err() != nil || errors.Is(err, errLimit) || errors.Is(err, errAIMeasureBudget) {
				return err
			}
			r.warnError(err)
		}
	}
	return nil
}

func (p *aiAgentPolicy) classify(ctx context.Context, info os.FileInfo, newest time.Time, files *openFileLookup) error {
	switch {
	case IsProtected(p.path, p.protected) || containsProtectedDescendant(p.path, p.protected):
		return errors.New("临时数据已受保护")
	case identity(info) == "" || !info.IsDir() && hasMultipleLinks(info):
		return errors.New("无法确认临时数据为独立文件，已保留")
	}
	var reasons []string
	if !newest.Before(p.cutoff) {
		reasons = append(reasons, retentionHoldText)
	}
	if err := agentOwner(ctx, p.tool, p.process, p.bundles); err != nil {
		if reason, ok := holdReason(err); ok {
			reasons = append(reasons, reason)
		} else {
			return err
		}
	}
	busy, err := fileBusy(ctx, &cleanupPolicy{openFile: p.openFile}, files, p.path)
	if err != nil || busy {
		return errors.New(agentJunkBusy)
	}
	if len(reasons) == 0 {
		return nil
	}
	return PolicyHold(strings.Join(reasons, "\n"))
}

func agentOwner(ctx context.Context, tool string, process func(context.Context, []string) (bool, bool, error), bundles *bundleLookup) error {
	switch tool {
	case "Codex":
		return codexOwner(ctx, process, bundles)
	case "Claude Code":
		hold, note, err := processHold(ctx, Options{Process: process}, []string{"claude", "Claude"})
		if err != nil || hold && strings.Contains(note, "无法确认") {
			return errors.New(agentJunkUnknownOwner)
		}
		if hold {
			return PolicyHold(note)
		}
		return nil
	default:
		return errors.New(agentJunkUnknownOwner)
	}
}

func (p aiAgentPolicy) validate(ctx context.Context, e Entry) error {
	if e.Path != p.path || e.Root != p.root || e.AI == nil || e.AI.Tool != p.tool || e.AI.Kind != p.kind || e.AI.Action != AIActionCleanup {
		return errors.New(agentJunkChangedOwner)
	}
	info, err := os.Lstat(p.path)
	if err != nil || !unchanged(e.info, info) || info.IsDir() != p.directory || !p.name.MatchString(filepath.Base(p.path)) {
		return errors.New(agentJunkChanged)
	}
	if err := agentTreeSafe(ctx, p.path, info); err != nil {
		return errors.New(agentJunkChanged)
	}
	snap, err := snapshotOnDevice(ctx, p.path, nil, 0, info)
	if err != nil || snap.fingerprint != e.fingerprint {
		return errors.New(agentJunkChanged)
	}
	if p.tool == "Codex" {
		p.bundles = &bundleLookup{fn: p.bundles.fn}
	}
	h := holdScan{entry: e}
	if err := h.keep(p.classify(ctx, info, snap.newest, nil)); err != nil {
		return err
	}
	return h.err()
}

func agentTreeSafe(ctx context.Context, root string, rootInfo os.FileInfo) error {
	const maxNodes = 8000
	nodes := 0
	var walk func(string, int) error
	walk = func(dir string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > 64 {
			return errAgentSkip
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() && hasMultipleLinks(info) {
			return errAgentSkip
		}
		if rootInfo != nil && differentDevice(rootInfo, info) {
			return errAgentSkip
		}
		if !info.IsDir() {
			if info.Mode().IsRegular() || harmlessSpecial(info.Mode()) {
				return nil
			}
			return errAgentSkip
		}
		if filepath.Base(dir) == ".git" || filepath.Base(dir) == ".hg" {
			return errAgentSkip
		}
		return eachDir(ctx, dir, func(de os.DirEntry) error {
			nodes++
			if nodes > maxNodes {
				return errAgentSkip
			}
			name := de.Name()
			if name == ".git" || name == ".hg" {
				return errAgentSkip
			}
			return walk(filepath.Join(dir, name), depth+1)
		})
	}
	err := walk(root, 0)
	if errors.Is(err, errAgentSkip) {
		return err
	}
	return err
}
