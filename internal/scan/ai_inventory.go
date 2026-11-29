package scan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
)

// This shared budget includes discovery and measurement, across all known
// tool roots and worktrees. It also bounds the hard-link identity sets.
var maxAIMeasureNodes = 200000

var errAIMeasureBudget = errors.New("AI 工具目录已达到扫描数量上限")

type aiMeasureBudgetKey struct{}

type aiMeasureBudget struct {
	nodes    int
	bytes    int64
	reported bool
}

func withAIMeasureBudget(ctx context.Context) context.Context {
	if _, ok := ctx.Value(aiMeasureBudgetKey{}).(*aiMeasureBudget); ok {
		return ctx
	}
	return context.WithValue(ctx, aiMeasureBudgetKey{}, &aiMeasureBudget{})
}

func aiBudget(ctx context.Context) *aiMeasureBudget {
	if budget, ok := ctx.Value(aiMeasureBudgetKey{}).(*aiMeasureBudget); ok {
		return budget
	}
	return &aiMeasureBudget{}
}

func (b *aiMeasureBudget) take(r *Result) error {
	if b.nodes >= maxAIMeasureNodes {
		r.Truncated = true
		if !b.reported {
			r.warn(errAIMeasureBudget.Error())
			b.reported = true
		}
		return errAIMeasureBudget
	}
	b.nodes++
	return nil
}

func addAIBytes(current, amount int64) (int64, bool) {
	if amount < 0 || current > math.MaxInt64-amount {
		return math.MaxInt64, true
	}
	return current + amount, false
}

// The progress callback adds deltas to Result.Bytes. Clamp its aggregate
// across every inventory row, including separate worktree measurements.
func (b *aiMeasureBudget) file(size int64, tick func(int64)) bool {
	next, overflow := addAIBytes(b.bytes, size)
	if tick != nil {
		tick(next - b.bytes)
	}
	b.bytes = next
	return overflow
}

type aiInventoryTarget struct {
	tool, root, path, name string
	kind                   AIKind
	impact, evidence       string
}

// scanAIInventory only enumerates fixed data directories. Configuration,
// credentials, skills and the tool home itself are never inventory targets.
func scanAIInventory(ctx context.Context, o Options, paths map[string]string, r *Result, tick func(int64), add func(Entry) error) error {
	ctx = withAIMeasureBudget(ctx)
	cursorSupport := filepath.Join(o.Home, "Library/Application Support/Cursor")
	targets := []aiInventoryTarget{
		{"Codex", paths["codex"], "sessions", "会话记录", AISession, "包含会话历史，移除后无法继续这些本地会话", "Codex sessions 会话目录"},
		{"Codex", paths["codex"], "archived_sessions", "已归档会话", AISession, "包含已归档的会话历史", "Codex archived_sessions 目录"},
		{"Codex", paths["codex"], "log", "运行日志", AILog, "包含排查问题所需的运行日志", "Codex log 目录"},
		{"Codex", paths["codex"], "tmp", "临时输出", AIOutput, "可能包含运行中任务的临时输出", "Codex tmp 目录"},
		{"Claude Code", paths["claude"], "debug", "调试日志", AILog, "包含排查问题所需的调试日志", "Claude Code debug 目录"},
		{"Claude Code", paths["claude"], "file-history", "文件历史快照", AIOutput, "包含代码文件的历史快照，可能用于恢复修改", "Claude Code file-history 目录"},
		{"Cursor", cursorSupport, "Cache", "应用缓存", AICache, "清理后应用需要重新生成缓存", "Cursor Application Support/Cache 目录"},
		{"Cursor", cursorSupport, "Code Cache", "代码缓存", AICache, "清理后应用需要重新生成代码缓存", "Cursor Application Support/Code Cache 目录"},
		{"Cursor", cursorSupport, "CachedData", "运行缓存", AICache, "清理后应用需要重新生成运行缓存", "Cursor Application Support/CachedData 目录"},
		{"Cursor", cursorSupport, "GPUCache", "图形缓存", AICache, "清理后应用需要重新生成图形缓存", "Cursor Application Support/GPUCache 目录"},
		{"Cursor", cursorSupport, "CachedExtensionVSIXs", "扩展下载缓存", AICache, "清理后安装扩展可能需要重新下载", "Cursor Application Support/CachedExtensionVSIXs 目录"},
		{"Cursor", cursorSupport, "logs", "运行日志", AILog, "包含排查问题所需的运行日志", "Cursor Application Support/logs 目录"},
		{"Hugging Face", paths["huggingface"], "", "模型与数据缓存", AIModel, "模型版本可能共享数据块，需要按引用关系审阅", "Hugging Face Hub 缓存根目录"},
		{"Ollama", paths["ollama"], "", "本地模型", AIModel, "包含已下载的模型，移除后可能需要重新下载", "Ollama models 根目录"},
		{"LM Studio", paths["lmstudio"], "", "本地模型", AIModel, "包含已下载的模型，移除后可能需要重新下载", "LM Studio models 根目录"},
		{"Playwright", paths["playwright"], "", "浏览器运行环境", AIRuntime, "项目可能依赖指定浏览器版本，移除后需要重新安装", "Playwright 浏览器安装目录"},
	}
	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry := Entry{Root: target.root, Path: filepath.Join(target.root, target.path), Name: target.name,
			Category: aiInventoryCategory(target.kind), AI: &AIInfo{Tool: target.tool, Kind: target.kind, Impact: target.impact, Evidence: target.evidence}}
		if err := addAIInventoryEntry(ctx, entry, o, r, tick, add); err != nil {
			return err
		}
	}
	for _, project := range []struct {
		tool, root, name, evidence string
	}{
		{"Claude Code", paths["claude"], "projects", "Claude Code projects 下的项目会话数据"},
		{"Gemini CLI", paths["gemini"], "tmp", "Gemini CLI tmp 下的项目会话与工具输出"},
	} {
		if err := scanAIProjectData(ctx, o, project.tool, filepath.Join(project.root, project.name), project.evidence, r, tick, add); err != nil {
			return err
		}
	}
	return nil
}

func aiInventoryCategory(kind AIKind) string {
	switch kind {
	case AISession:
		return "会话历史"
	case AIModel:
		return "本地模型"
	case AILog:
		return "运行日志"
	case AIRuntime:
		return "浏览器环境"
	case AIOutput:
		return "任务输出"
	default:
		return "工具缓存"
	}
}

func scanAIProjectData(ctx context.Context, o Options, tool, root, evidence string, r *Result, tick func(int64), add func(Entry) error) error {
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := securePath(root); err != nil {
		r.warnError(err)
		return nil
	}
	budget := aiBudget(ctx)
	err := eachDir(ctx, root, func(de os.DirEntry) error {
		if err := budget.take(r); err != nil {
			return err
		}
		if !de.IsDir() {
			return nil
		}
		entry := Entry{Root: root, Path: filepath.Join(root, de.Name()), Name: de.Name(), Category: "会话历史",
			AI: &AIInfo{Tool: tool, Project: de.Name(), Kind: AISession, Impact: "包含项目会话与工具输出，移除后可能无法恢复或继续任务", Evidence: evidence}}
		return addAIInventoryEntry(ctx, entry, o, r, tick, add)
	})
	if err != nil && !errors.Is(err, errLimit) && !errors.Is(err, errAIMeasureBudget) && ctx.Err() == nil {
		r.warnError(err)
		return nil
	}
	return err
}

func addAIInventoryEntry(ctx context.Context, e Entry, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if _, err := os.Lstat(e.Path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	measured, err := measureAIEntry(ctx, e, o, r, tick)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if addErr := add(measured); addErr != nil {
		return addErr
	}
	if errors.Is(err, errAIMeasureBudget) {
		return err
	}
	return nil
}

// measureAIEntry is a bounded, read-only measurement. Logical bytes count file
// paths; allocated bytes deduplicate hard links within this entry. Allocation
// cannot establish exclusive ownership of APFS clones or cross-entry sharing.
// Partial entries retain measured bytes and warnings. No deletion snapshot is
// captured and Removable is always false.
func measureAIEntry(ctx context.Context, e Entry, o Options, r *Result, tick func(int64)) (Entry, error) {
	e.Removable = false
	e.State = Unavailable
	e.Size, e.Allocated, e.AllocatedKnown = 0, 0, false
	if err := ctx.Err(); err != nil {
		return e, err
	}
	if !filepath.IsAbs(e.Root) || filepath.Clean(e.Root) != e.Root || e.Root == string(filepath.Separator) || e.Path != e.Root && !within(e.Root, e.Path) {
		err := errors.New("AI 目录超出已识别工具的存储范围")
		r.warnError(err)
		e.Note = err.Error()
		return e, err
	}
	if err := securePath(e.Path); err != nil {
		r.warnError(err)
		e.Note = err.Error()
		return e, err
	}
	rootInfo, err := os.Lstat(e.Root)
	if err != nil || !rootInfo.IsDir() {
		if err == nil {
			err = errors.New("AI 工具存储位置不是目录")
		}
		r.warnError(err)
		e.Note = err.Error()
		return e, err
	}
	info, err := os.Lstat(e.Path)
	if err != nil {
		r.warnError(err)
		e.Note = err.Error()
		return e, err
	}
	e.Directory, e.Modified = info.IsDir(), info.ModTime()
	if differentDevice(rootInfo, info) {
		err = errors.New("跨卷内容已保留，未计入 AI 工具占用")
		r.warnError(err)
		e.Note = err.Error()
		return e, err
	}
	o.locate(e.Path, "计量 AI 工具数据")
	budget := aiBudget(ctx)
	if err = budget.take(r); err != nil {
		e.Note = err.Error()
		return e, err
	}
	if info.Mode().IsRegular() {
		e.Size = max(0, info.Size())
		e.Allocated, e.AllocatedKnown = fileAllocation(info)
		if e.Allocated < 0 {
			e.Allocated, e.AllocatedKnown = 0, false
		}
		e.State = Complete
		if budget.file(e.Size, tick) || info.Size() < 0 {
			e.State = Partial
			e.Note = "累计容量超过可表示范围，显示已达上限"
			r.warn(e.Note)
		}
		return e, nil
	}
	if !info.IsDir() {
		err = errors.New("AI 目录含不支持的文件类型，已保留")
		r.warnError(err)
		e.Note = err.Error()
		return e, err
	}
	dir, err := os.OpenRoot(e.Path)
	if err != nil {
		r.warnError(err)
		e.Note = err.Error()
		return e, err
	}
	defer dir.Close()
	before := r.Skipped
	measurement := aiTreeMeasurement{budget: budget, root: info, seen: make(map[string]struct{}), known: true, r: r, tick: tick}
	err = measurement.walk(ctx, dir, info, 0)
	e.Size, e.Allocated, e.AllocatedKnown = measurement.logical, measurement.allocated, measurement.known && measurement.readable
	e.State = Complete
	if r.Skipped > before || err != nil {
		e.State = Partial
		e.Note = "部分内容未计入；链接不跟随，跨卷及不可读取的内容已保留"
	}
	if measurement.links > 0 {
		if e.Note != "" {
			e.Note += "；"
		}
		e.Note += fmt.Sprintf("%d 个符号链接的目标未跟随，所指内容未计入本项", measurement.links)
	}
	if measurement.overflow {
		e.State = Partial
		e.Note = "累计容量超过可表示范围，显示已达上限"
	}
	if !measurement.readable {
		e.State = Unavailable
		e.Note = "该目录暂时无法完整读取"
	}
	return e, err
}

type aiTreeMeasurement struct {
	budget             *aiMeasureBudget
	root               os.FileInfo
	seen               map[string]struct{}
	logical, allocated int64
	links              int
	overflow           bool
	known, readable    bool
	r                  *Result
	tick               func(int64)
}

func (m *aiTreeMeasurement) walk(ctx context.Context, dir *os.Root, before os.FileInfo, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if depth > 128 {
		m.r.warn("AI 目录层级超过限制，较深内容未计入")
		return nil
	}
	opened, err := dir.Stat(".")
	if err != nil || !unchanged(before, opened) {
		if err == nil {
			err = errors.New("AI 目录在计量前变化")
		}
		m.r.warnError(err)
		return nil
	}
	f, err := dir.Open(".")
	if err != nil {
		m.r.warnError(err)
		return nil
	}
	defer f.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch, readErr := f.ReadDir(128)
		if len(batch) > 0 {
			m.readable = true
		}
		for _, de := range batch {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := m.budget.take(m.r); err != nil {
				return err
			}
			info, err := dir.Lstat(de.Name())
			if err != nil {
				m.r.warnError(err)
				continue
			}
			if info.Mode()&os.ModeSymlink != 0 {
				m.links++
				continue
			}
			if differentDevice(m.root, info) {
				m.r.warn("AI 数据中的跨卷内容未计入：" + de.Name())
				continue
			}
			if info.IsDir() {
				child, err := dir.OpenRoot(de.Name())
				if err != nil {
					m.r.warnError(err)
					continue
				}
				err = m.walk(ctx, child, info, depth+1)
				child.Close()
				if err != nil {
					return err
				}
				continue
			}
			if !info.Mode().IsRegular() {
				m.r.warn("AI 数据中的特殊文件未计入：" + de.Name())
				continue
			}
			size := max(0, info.Size())
			logical, overflow := addAIBytes(m.logical, size)
			m.logical = logical
			if m.budget.file(size, m.tick) || overflow || info.Size() < 0 {
				m.warnOverflow()
			}
			allocated, known := fileAllocation(info)
			m.known = m.known && known
			if hasMultipleLinks(info) {
				id := identity(info)
				if _, seen := m.seen[id]; id != "" && seen {
					continue
				}
				if id != "" {
					m.seen[id] = struct{}{}
				}
			}
			m.allocated, overflow = addAIBytes(m.allocated, allocated)
			if overflow {
				m.known = false
				m.warnOverflow()
			}
		}
		if readErr == io.EOF {
			m.readable = true
			break
		}
		if readErr != nil {
			m.r.warnError(readErr)
			return nil
		}
	}
	after, err := dir.Stat(".")
	if err != nil {
		m.r.warnError(err)
	} else if !unchanged(before, after) {
		m.r.warn(fmt.Sprintf("AI 目录在计量期间变化：%s", before.Name()))
	}
	return nil
}

func (m *aiTreeMeasurement) warnOverflow() {
	if !m.overflow {
		m.r.warn("AI 数据累计容量超过可表示范围，显示已达上限")
		m.overflow = true
	}
}
