package scan

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

var snapshotLayouts = []struct {
	key, tool, dir string
	name           *regexp.Regexp
	owners         []string
}{
	{"codex", "Codex", "shell_snapshots", regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}\.[0-9]{19}\.sh$`), []string{"codex"}},
	{"claude", "Claude Code", "shell-snapshots", regexp.MustCompile(`^snapshot-(bash|zsh|sh)-[0-9]{13}-[a-z0-9]{6}(-[a-zA-Z0-9_]+)?\.sh$`), []string{"claude", "Claude"}},
}

type aiSnapshotPolicy struct {
	root, path, tool string
	name             *regexp.Regexp
	cutoff           time.Time
	protected        []string
	owners           []string
	process          func(context.Context, []string) (bool, bool, error)
	openFile         func(context.Context, string) (bool, bool, error)
}

func scanAISnapshots(ctx context.Context, o Options, paths map[string]string, r *Result, tick func(int64), add func(Entry) error) error {
	files := &openFileLookup{}
	protected := append([]string(nil), o.ProtectedPaths...)
	for _, layout := range snapshotLayouts {
		root := filepath.Join(paths[layout.key], layout.dir)
		if err := securePath(root); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				r.warnError(err)
			}
			continue
		}
		dir, err := os.Lstat(root)
		if err != nil || !dir.IsDir() {
			continue
		}
		base := aiSnapshotPolicy{
			root: root, tool: layout.tool, name: layout.name, owners: layout.owners,
			cutoff: o.Now.AddDate(0, 0, -max(7, o.CacheDays)), protected: protected,
			process: o.Process, openFile: o.OpenFile,
		}
		// Share the owner probe only during discovery. Recycle probes each file again.
		owner := sync.OnceValue(func() error { return base.owner(ctx) })
		err = eachDir(ctx, root, func(de os.DirEntry) error {
			if err := aiBudget(ctx).take(r); err != nil {
				return err
			}
			p := base
			p.path = filepath.Join(root, de.Name())
			info, err := p.readHeader()
			if err != nil || differentDevice(dir, info) {
				return nil
			}
			tick(info.Size())
			e := Entry{Path: p.path, Root: root, Name: de.Name(), Category: "Agent 临时数据", Size: info.Size(), Modified: info.ModTime(), State: Complete,
				AI: &AIInfo{Tool: p.tool, Kind: AIArtifact, Evidence: "已验证 " + p.tool + " shell snapshot 文件名与文件头", Impact: "下次运行命令时由 " + p.tool + " 重新生成"}}
			e.Allocated, e.AllocatedKnown = fileAllocation(info)
			hold := p.check(ctx, info, owner, files)
			if hold != nil {
				if _, ok := holdReason(hold); !ok {
					e.Note = hold.Error()
					return add(e)
				}
			}
			captured, err := Capture(ctx, root, p.path, e.Category)
			if err != nil || !unchanged(info, captured.info) || hasMultipleLinks(captured.info) {
				e.Note = "命令行快照在准备期间变化，已保留"
				return add(e)
			}
			captured.AI, captured.aiPolicy, captured.State = e.AI, &p, Complete
			captured.Allocated, captured.AllocatedKnown = e.Allocated, e.AllocatedKnown
			if hold != nil {
				reason, _ := holdReason(hold)
				captured.Removable = false
				captured.PolicyHold = reason
				captured.Note = reason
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

func (p *aiSnapshotPolicy) readHeader() (os.FileInfo, error) {
	const header = "# Snapshot file\n"
	invalid := errors.New("命令行快照格式或归属无法确认，已保留")
	if filepath.Dir(p.path) != p.root || !p.name.MatchString(filepath.Base(p.path)) || securePath(p.path) != nil {
		return nil, invalid
	}
	info, err := os.Lstat(p.path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, invalid
	}
	f, err := os.Open(p.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !unchanged(info, opened) {
		return nil, invalid
	}
	var buf [len(header)]byte
	if _, err := io.ReadFull(f, buf[:]); err != nil || string(buf[:]) != header {
		return nil, invalid
	}
	return opened, nil
}

func (p *aiSnapshotPolicy) owner(ctx context.Context) error {
	hold, note, err := processHold(ctx, Options{Process: p.process}, p.owners)
	if err != nil || hold && strings.Contains(note, "无法确认") {
		return errors.New("无法确认工具运行状态，已保留")
	}
	if hold {
		return PolicyHold(note)
	}
	return nil
}

func (p *aiSnapshotPolicy) check(ctx context.Context, info os.FileInfo, owner func() error, files *openFileLookup) error {
	switch {
	case IsProtected(p.path, p.protected):
		return errors.New("命令行快照已受保护")
	case hasMultipleLinks(info) || identity(info) == "":
		return errors.New("无法确认命令行快照为独立文件，已保留")
	}
	var reasons []string
	if !info.ModTime().Before(p.cutoff) {
		reasons = append(reasons, "命令行快照仍在保留期限内，已保留")
	}
	if err := owner(); err != nil {
		if reason, ok := holdReason(err); ok {
			reasons = append(reasons, reason)
		} else {
			return err
		}
	}
	if busy, err := fileBusy(ctx, &cleanupPolicy{openFile: p.openFile}, files, p.path); err != nil || busy {
		return errors.New("命令行快照正在使用或占用状态未知，已保留")
	}
	if len(reasons) == 0 {
		return nil
	}
	return PolicyHold(strings.Join(reasons, "\n"))
}

func (p *aiSnapshotPolicy) validate(ctx context.Context, e Entry) error {
	if e.Path != p.path || e.Root != p.root || e.AI == nil || e.AI.Tool != p.tool || e.AI.Kind != AIArtifact {
		return errors.New("命令行快照归属已变化，请重新扫描")
	}
	info, err := p.readHeader()
	if err != nil || !unchanged(e.info, info) {
		return errors.New("命令行快照已变化，请重新扫描")
	}
	h := holdScan{entry: e}
	if err := h.keep(p.check(ctx, info, func() error { return p.owner(ctx) }, nil)); err != nil {
		return err
	}
	// The process and open-file probes can outlast a replacement or link change.
	current, err := p.readHeader()
	if err != nil || !unchanged(e.info, current) || hasMultipleLinks(current) {
		return errors.New("命令行快照已变化，请重新扫描")
	}
	return h.err()
}
