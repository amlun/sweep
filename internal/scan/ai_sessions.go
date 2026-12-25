package scan

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

const maxAISessionBytes = 8 << 20

var maxAISessionParse int64 = 32 << 20

var errAISessionParseBudget = errors.New("会话元数据解析达到字节上限")

type aiSessionMetadata struct {
	ID, Project string
	Updated     time.Time
	Digest      [32]byte
}

type aiSessionPolicy struct {
	tool, root, path, projectRoot, toolRoot string
	meta                                    aiSessionMetadata
	cutoff                                  time.Time
	protected                               []string
	process                                 func(context.Context, []string) (bool, bool, error)
	openFile                                func(context.Context, string) (bool, bool, error)
	bundles                                 *bundleLookup
}

type aiSessionScan struct {
	ctx       context.Context
	o         Options
	r         *Result
	add       func(Entry) error
	parsed    int64
	processes map[string]error
	openFiles *openFileLookup
}

// Session discovery keeps parent inventory rows for complete space accounting.
// Child rows refer to those parents and are the only possible deletion targets.
func scanAISessions(ctx context.Context, o Options, paths map[string]string, r *Result, tick func(int64), add func(Entry) error) error {
	if o.Now.IsZero() {
		o.Now = time.Now()
	}
	o.bundles = &bundleLookup{fn: o.RunningBundles}
	s := &aiSessionScan{ctx: ctx, o: o, r: r, add: add, processes: map[string]error{}, openFiles: &openFileLookup{}}
	for _, tool := range []struct{ name, root, dir string }{
		{"Claude Code", paths["claude"], "projects"},
		{"Gemini CLI", paths["gemini"], "tmp"},
		{"Codex", paths["codex"], "sessions"},
		{"Codex", paths["codex"], "archived_sessions"},
	} {
		root := filepath.Join(tool.root, tool.dir)
		if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := securePath(root); err != nil {
			r.warnError(err)
			continue
		}
		if err := s.discover(tool.name, tool.root, root, root, "", 0); err != nil {
			if errors.Is(err, errAISessionParseBudget) {
				return nil // Other detectors still have their own budgets.
			}
			return err
		}
	}
	return nil
}

func (s *aiSessionScan) discover(tool, toolRoot, root, dir, projectRoot string, depth int) error {
	if depth > 4 {
		return nil
	}
	device, err := os.Lstat(root)
	if err != nil {
		return err
	}
	err = eachDir(s.ctx, dir, func(de os.DirEntry) error {
		if err := aiBudget(s.ctx).take(s.r); err != nil {
			return err
		}
		path := filepath.Join(dir, de.Name())
		if de.Type()&os.ModeSymlink != 0 {
			return nil
		}
		childInfo, err := os.Lstat(path)
		if err != nil {
			s.r.warnError(err)
			return nil
		}
		if differentDevice(device, childInfo) {
			s.r.warn("会话目录中的跨卷内容已保留：" + path)
			return nil
		}
		if de.IsDir() {
			nextProject := projectRoot
			switch tool {
			case "Claude Code":
				if depth != 0 {
					return nil // Same-ID subagent directories stay with their main session.
				}
				nextProject = path
			case "Gemini CLI":
				if depth == 0 {
					nextProject = path
				} else if depth != 1 || de.Name() != "chats" {
					return nil
				}
			case "Codex":
				if depth >= 3 || !aiDateComponent(de.Name()) {
					return nil
				}
			}
			return s.discover(tool, toolRoot, root, path, nextProject, depth+1)
		}
		matched := tool == "Claude Code" && depth == 1 && strings.HasSuffix(de.Name(), ".jsonl") ||
			tool == "Gemini CLI" && depth == 2 && strings.HasPrefix(de.Name(), "session-") && (strings.HasSuffix(de.Name(), ".json") || strings.HasSuffix(de.Name(), ".jsonl")) ||
			tool == "Codex" && strings.HasPrefix(de.Name(), "rollout-") && strings.HasSuffix(de.Name(), ".jsonl")
		if !matched {
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		if info.Size() > maxAISessionBytes || info.Size() < 1 {
			return nil // The complete parent inventory still accounts for this file.
		}
		if s.parsed > maxAISessionParse-info.Size() {
			s.r.Truncated = true
			s.r.warn("会话元数据未读完")
			return errAISessionParseBudget
		}
		s.parsed += info.Size()
		return s.session(tool, toolRoot, root, projectRoot, path)
	})
	if err != nil && s.ctx.Err() == nil && !errors.Is(err, errLimit) && !errors.Is(err, errAIMeasureBudget) && !errors.Is(err, errAISessionParseBudget) {
		s.r.warnError(err)
		return nil
	}
	return err
}

func aiDateComponent(name string) bool {
	if len(name) != 2 && len(name) != 4 {
		return false
	}
	for _, r := range name {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (s *aiSessionScan) session(tool, toolRoot, root, projectRoot, path string) error {
	meta, info, err := readAISession(s.ctx, tool, path)
	if err != nil {
		if s.ctx.Err() != nil {
			return s.ctx.Err()
		}
		return nil // Unknown formats stay in the inventory without deletion authority.
	}
	if tool == "Claude Code" && strings.TrimSuffix(filepath.Base(path), ".jsonl") != meta.ID {
		return nil
	}
	// JSONL projects can use a slug. Keep the hash for identity and the actual
	// project directory for sidecar checks and inventory accounting.
	if tool == "Gemini CLI" && filepath.Ext(path) == ".json" && meta.Project != filepath.Base(projectRoot) {
		return nil
	}
	parent := root
	if projectRoot != "" {
		parent = projectRoot
	}
	project := meta.Project
	if project == "" {
		project = filepath.Base(projectRoot)
	}
	policy := &aiSessionPolicy{tool: tool, root: root, path: path, projectRoot: projectRoot, toolRoot: toolRoot, meta: meta,
		cutoff: s.o.Now.AddDate(0, 0, -max(90, s.o.CacheDays)), protected: append([]string(nil), s.o.ProtectedPaths...),
		bundles: s.o.bundles, process: s.o.Process, openFile: s.o.OpenFile}
	e := Entry{Path: path, Root: root, Name: "会话 " + meta.ID, Category: "会话历史", Size: info.Size(), Modified: info.ModTime(), State: Complete,
		AI: &AIInfo{Tool: tool, Project: project, Kind: AISession, IncludedIn: parent, SessionID: meta.ID,
			Impact: "移除后无法继续", Evidence: "已验证会话"}}
	e.Allocated, e.AllocatedKnown = fileAllocation(info)
	if err := policy.safety(s.ctx); err != nil {
		e.Note = err.Error()
		return s.add(e)
	}
	if err := policy.busy(s.ctx, s.openFiles); err != nil {
		e.Note = err.Error()
		return s.add(e)
	}
	var reasons []string
	if err := policy.policyHolds(s.ctx); err != nil {
		if reason, ok := holdReason(err); ok {
			reasons = append(reasons, reason)
		} else {
			e.Note = err.Error()
			return s.add(e)
		}
	}
	ownerErr, ok := s.processes[tool]
	if !ok {
		ownerErr = policy.owner(s.ctx)
		s.processes[tool] = ownerErr
	}
	if ownerErr != nil {
		if reason, ok := holdReason(ownerErr); ok {
			reasons = append(reasons, reason)
		} else {
			e.Note = ownerErr.Error()
			return s.add(e)
		}
	}
	// Use the ordinary deletion snapshot only after semantic ownership checks.
	captured, err := Capture(s.ctx, root, path, e.Category)
	if err != nil || !unchanged(info, captured.info) {
		e.Note = "会话在准备期间变化，已保留"
		return s.add(e)
	}
	captured.AI, captured.Name = e.AI, e.Name
	captured.Allocated, captured.AllocatedKnown = e.Allocated, e.AllocatedKnown
	captured.AI.Action = AIActionSession
	captured.aiPolicy = policy
	captured.State = Complete
	if len(reasons) > 0 {
		captured.Removable = false
		captured.PolicyHold = strings.Join(reasons, "\n")
		captured.Note = captured.PolicyHold
		return s.add(captured)
	}
	captured.Note = "已超过保留期限"
	return s.add(captured)
}

func (p aiSessionPolicy) validate(ctx context.Context, e Entry) error {
	if e.Path != p.path || e.Root != p.root || e.AI == nil || e.AI.SessionID != p.meta.ID || e.AI.Action != AIActionSession {
		return errors.New("会话归属已变化，重新扫描")
	}
	if p.tool == "Codex" {
		p.bundles = &bundleLookup{fn: p.bundles.fn}
	}
	h := holdScan{entry: e}
	for _, err := range []error{p.safety(ctx), p.policyHolds(ctx), p.owner(ctx), p.busy(ctx, nil)} {
		if err := h.keep(err); err != nil {
			return err
		}
	}
	return h.err()
}

func (p *aiSessionPolicy) safety(ctx context.Context) error {
	if IsProtected(p.path, p.protected) {
		return errors.New("会话已受保护")
	}
	meta, _, err := readAISession(ctx, p.tool, p.path)
	if err != nil || meta.ID != p.meta.ID || meta.Project != p.meta.Project || meta.Digest != p.meta.Digest {
		return errors.New("会话内容或归属已变化，重新扫描")
	}
	if p.tool == "Claude Code" && !claudeSessionProjectMatches(p.projectRoot, meta.Project) {
		return errors.New("会话项目目录编码尚未验证，已保留")
	}
	if p.tool == "Claude Code" {
		if err := p.claudeTodos(ctx); err != nil {
			if _, ok := holdReason(err); !ok {
				return err
			}
		}
	}
	return nil
}

func (p *aiSessionPolicy) policyHolds(ctx context.Context) error {
	meta, info, err := readAISession(ctx, p.tool, p.path)
	if err != nil || meta.ID != p.meta.ID || meta.Digest != p.meta.Digest {
		return errors.New("会话内容或归属已变化，重新扫描")
	}
	var reasons []string
	if info.ModTime().After(p.cutoff) || meta.Updated.After(p.cutoff) {
		reasons = append(reasons, "会话仍在保留期限内，已保留")
	}
	if p.tool == "Claude Code" {
		if err := p.claudeTodos(ctx); err != nil {
			if reason, ok := holdReason(err); ok {
				reasons = append(reasons, reason)
			} else {
				return err
			}
		}
	}
	if p.tool == "Codex" {
		if err := p.codexLinkage(ctx); err != nil {
			if reason, ok := holdReason(err); ok {
				reasons = append(reasons, reason)
			} else {
				return err
			}
		}
	} else {
		for _, path := range p.sidecars() {
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				reasons = append(reasons, "有关联数据")
				break
			}
		}
	}
	if len(reasons) == 0 {
		return nil
	}
	return PolicyHold(strings.Join(reasons, "\n"))
}

// The SDK uses ASCII alphanumerics and '-' for short project paths. Long
// names have runtime-dependent hash suffixes; keep those histories read-only.
// https://github.com/anthropics/claude-agent-sdk-python/blob/main/src/claude_agent_sdk/_internal/sessions.py
func claudeSessionProjectMatches(projectRoot, cwd string) bool {
	if len(cwd) > 200 {
		return false
	}
	encoded := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, cwd)
	return encoded == filepath.Base(projectRoot)
}

func (p *aiSessionPolicy) claudeTodos(ctx context.Context) error {
	dir := filepath.Join(p.toolRoot, "todos")
	before, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !before.IsDir() || securePath(dir) != nil {
		return errors.New("会话待办关联无法确认，已保留")
	}
	count := 0
	err = eachDir(ctx, dir, func(de os.DirEntry) error {
		count++
		if count > 4096 {
			return errors.New("会话待办关联检查达到上限，已保留")
		}
		name := strings.ToLower(de.Name())
		id := strings.ToLower(p.meta.ID)
		if name == id+".json" || strings.HasPrefix(name, id+"-agent-") && strings.HasSuffix(name, ".json") {
			return PolicyHold("有关联待办")
		}
		return nil
	})
	if err != nil {
		return err
	}
	after, err := os.Lstat(dir)
	if err != nil || !unchanged(before, after) {
		return errors.New("会话待办目录已变化，已保留")
	}
	return nil
}

func (p *aiSessionPolicy) sidecars() []string {
	id := p.meta.ID
	if p.tool == "Claude Code" {
		return []string{filepath.Join(p.projectRoot, id), filepath.Join(p.projectRoot, "sessions-index.json"),
			filepath.Join(p.toolRoot, "file-history", id), filepath.Join(p.toolRoot, "tasks", id)}
	}
	return []string{filepath.Join(p.projectRoot, "logs", "session-"+id+".jsonl"), filepath.Join(p.projectRoot, "tool-outputs", "session-"+id), filepath.Join(p.projectRoot, id), filepath.Join(p.projectRoot, "chats", id)}
}

func (p *aiSessionPolicy) owner(ctx context.Context) error {
	probe := p.process
	if probe == nil {
		probe = defaultProcess
	}
	names := []string{"claude", "Claude"}
	switch p.tool {
	case "Gemini CLI":
		names = []string{"gemini"}
	case "Codex":
		return codexOwnerForAction(ctx, p.process, p.bundles, AIActionSession)
	}
	running, known, err := probe(ctx, names)
	if err != nil || !known {
		return errors.New("无法确认会话工具运行状态，已保留")
	}
	if running {
		return PolicyHold("会话工具运行中，已保留")
	}
	return nil
}

// codexLinkage keeps a session on a policy hold when a state database or either
// session index may still point at it. Sweep reads session_index.jsonl at the
// Codex root and in cache/. A session with no state database, and no reference
// from either fully read index, follows the normal session rules.
func (p *aiSessionPolicy) codexLinkage(ctx context.Context) error {
	const reason = "可能被索引引用"
	if err := ctx.Err(); err != nil {
		return err
	}
	if securePath(p.toolRoot) != nil {
		return PolicyHold(reason)
	}
	uncertain := false
	var indexes []string
	nodes := 0
	stop := errors.New("codex linkage stop")
	var walk func(string, int) error
	walk = func(dir string, depth int) error {
		if depth > 2 {
			return nil
		}
		return eachDir(ctx, dir, func(de os.DirEntry) error {
			nodes++
			if nodes > 2000 {
				uncertain = true
				return stop
			}
			name := de.Name()
			if depth == 0 && (name == "sessions" || name == "archived_sessions" || name == "shell_snapshots" || name == "tmp" || name == "log" || name == "worktrees" || name == "skills" || name == "plugins") {
				return nil
			}
			if de.Type()&os.ModeSymlink != 0 {
				uncertain = true
				return stop
			}
			lower := strings.ToLower(name)
			if strings.HasSuffix(lower, ".sqlite") || strings.HasSuffix(lower, ".sqlite3") || strings.HasSuffix(lower, ".db") {
				uncertain = true
				return stop
			}
			if name == "session_index.jsonl" && !de.IsDir() && (depth == 0 || depth == 1 && filepath.Base(dir) == "cache") {
				indexes = append(indexes, filepath.Join(dir, name))
			}
			if de.IsDir() {
				return walk(filepath.Join(dir, name), depth+1)
			}
			return nil
		})
	}
	if err := walk(p.toolRoot, 0); err != nil && !errors.Is(err, stop) && ctx.Err() == nil {
		return PolicyHold(reason)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if uncertain {
		return PolicyHold(reason)
	}
	for _, index := range indexes {
		if err := codexIndexReferences(ctx, index, p.meta.ID, reason); err != nil {
			return err
		}
	}
	return nil
}

func codexIndexReferences(ctx context.Context, path, id, reason string) error {
	if err := securePath(path); err != nil {
		return PolicyHold(reason)
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxAISessionBytes {
		return PolicyHold(reason)
	}
	f, err := os.Open(path)
	if err != nil {
		return PolicyHold(reason)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxAISessionBytes+1))
	if err != nil || len(data) > maxAISessionBytes {
		return PolicyHold(reason)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	for _, line := range bytes.Split(data, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var row struct {
			ID        string `json:"id"`
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			return PolicyHold(reason)
		}
		if row.ID == id || row.SessionID == id {
			return PolicyHold(reason)
		}
	}
	return nil
}

func (p *aiSessionPolicy) busy(ctx context.Context, files *openFileLookup) error {
	probe := p.openFile
	if probe == nil {
		if files == nil {
			files = &openFileLookup{}
		}
		probe = files.open
	}
	open, known, err := probe(ctx, p.path)
	if err != nil || !known {
		return errors.New("无法确认会话文件是否仍在使用，已保留")
	}
	if open {
		return errors.New("会话文件仍在使用，已保留")
	}
	return nil
}

// Only metadata fields are decoded. Message content is never retained or used
// as a label. A complete bounded read validates format before granting action.
func readAISession(ctx context.Context, tool, path string) (aiSessionMetadata, os.FileInfo, error) {
	var meta aiSessionMetadata
	if err := ctx.Err(); err != nil {
		return meta, nil, err
	}
	if err := securePath(path); err != nil {
		return meta, nil, err
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() < 1 || before.Size() > maxAISessionBytes {
		return meta, nil, errors.New("会话文件格式或大小未验证")
	}
	f, err := os.Open(path)
	if err != nil {
		return meta, nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !unchanged(before, opened) {
		return meta, nil, errors.New("会话文件在读取前变化")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxAISessionBytes+1))
	if err != nil || len(data) > maxAISessionBytes {
		return meta, nil, errors.New("会话文件读取失败或超过上限")
	}
	if err := ctx.Err(); err != nil {
		return meta, nil, err
	}
	if tool == "Gemini CLI" {
		var record struct {
			ID       string          `json:"sessionId"`
			Project  string          `json:"projectHash"`
			Start    string          `json:"startTime"`
			Updated  string          `json:"lastUpdated"`
			Messages json.RawMessage `json:"messages"`
		}
		invalid := errors.New("未知 Gemini 会话格式")
		jsonl := filepath.Ext(path) == ".jsonl"
		var records []byte
		if jsonl {
			var header []byte
			header, records, _ = bytes.Cut(data, []byte("\n"))
			var fields geminiObject
			// v2 rejects duplicate keys. Also reject case variants even when
			// an exact kind is present, so a subagent cannot appear as main.
			if jsonv2.Unmarshal(header, &fields) != nil || fields.text("kind") != "main" || fields["messages"] != nil {
				return meta, nil, invalid
			}
			for key := range fields {
				if key != "kind" && strings.EqualFold(key, "kind") {
					return meta, nil, invalid
				}
			}
			record.ID, record.Project = fields.text("sessionId"), fields.text("projectHash")
			record.Start, record.Updated = fields.text("startTime"), fields.text("lastUpdated")
		} else if json.Unmarshal(data, &record) != nil || len(record.Messages) == 0 || record.Messages[0] != '[' {
			return meta, nil, invalid
		}
		if !aiSessionID(record.ID) || !aiSessionID(record.Project) {
			return meta, nil, invalid
		}
		start, err := time.Parse(time.RFC3339Nano, record.Start)
		updated, updateErr := time.Parse(time.RFC3339Nano, record.Updated)
		if err != nil || updateErr != nil || updated.Before(start) {
			return meta, nil, errors.New("Gemini 会话时间未验证")
		}
		meta.ID, meta.Project, meta.Updated = record.ID, record.Project, updated
		if jsonl {
			if err := readGeminiRecords(ctx, records, start, &meta); err != nil {
				return meta, nil, err
			}
		}
	} else {
		reader := bufio.NewScanner(bytes.NewReader(data))
		reader.Buffer(make([]byte, 64<<10), maxAISessionBytes)
		recognized := false
		for reader.Scan() {
			if err := ctx.Err(); err != nil {
				return meta, nil, err
			}
			var record struct {
				Type      string `json:"type"`
				ID        string `json:"sessionId"`
				CWD       string `json:"cwd"`
				Timestamp string `json:"timestamp"`
				Payload   struct {
					ID        string `json:"id"`
					CWD       string `json:"cwd"`
					Timestamp string `json:"timestamp"`
				} `json:"payload"`
			}
			if len(bytes.TrimSpace(reader.Bytes())) == 0 {
				continue
			}
			if err := json.Unmarshal(reader.Bytes(), &record); err != nil {
				return meta, nil, errors.New("会话记录格式未验证")
			}
			if tool == "Codex" {
				if record.Type != "session_meta" || meta.ID != "" {
					continue
				}
				record.ID, record.CWD, record.Timestamp = record.Payload.ID, record.Payload.CWD, record.Payload.Timestamp
				recognized = true
			} else if record.ID != "" && (record.Type == "user" || record.Type == "assistant" || record.Type == "system") {
				recognized = true
			}
			if record.ID != "" {
				if !aiSessionID(record.ID) || meta.ID != "" && meta.ID != record.ID {
					return meta, nil, errors.New("会话标识不一致")
				}
				meta.ID = record.ID
			}
			if record.CWD != "" {
				if !filepath.IsAbs(record.CWD) || filepath.Clean(record.CWD) != record.CWD {
					return meta, nil, errors.New("会话项目路径未验证")
				}
				if meta.Project == "" {
					meta.Project = record.CWD
				} else if meta.Project != record.CWD {
					return meta, nil, errors.New("会话跨多个项目，归属无法完整确认")
				}
			}
			if record.Timestamp != "" {
				stamp, err := time.Parse(time.RFC3339Nano, record.Timestamp)
				if err != nil {
					return meta, nil, errors.New("会话时间未验证")
				}
				if stamp.After(meta.Updated) {
					meta.Updated = stamp
				}
			}
		}
		if reader.Err() != nil || !recognized || meta.ID == "" || meta.Project == "" || meta.Updated.IsZero() {
			return meta, nil, errors.New("会话元数据不完整")
		}
	}
	after, err := os.Lstat(path)
	if err != nil || !unchanged(before, after) {
		return meta, nil, errors.New("会话文件在读取期间变化")
	}
	meta.Digest = sha256.Sum256(data)
	return meta, before, nil
}

func aiSessionID(id string) bool {
	if id == "" || len(id) > 160 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return !strings.EqualFold(id, "chats") && !strings.EqualFold(id, "logs") && !strings.EqualFold(id, "tool-outputs")
}

type geminiObject map[string]jsontext.Value

func (obj geminiObject) text(key string) string {
	var value string
	if jsonv2.Unmarshal(obj[key], &value) != nil {
		return ""
	}
	return value
}

func (obj geminiObject) nonBlank(key string) bool {
	return strings.TrimSpace(obj.text(key)) != ""
}

// GenAI PartListUnion is a single string or Part, or a flat list of either.
func validGeminiContent(content jsontext.Value) bool {
	if content.Kind() != '[' {
		return validGeminiPart(content)
	}
	return geminiArray(content, false, validGeminiPart)
}

// Walk already parsed arrays one element at a time to bound memory use.
func geminiArray(value jsontext.Value, allowEmpty bool, valid func(jsontext.Value) bool) bool {
	if value.Kind() != '[' {
		return false
	}
	dec := jsontext.NewDecoder(bytes.NewReader(value))
	if _, err := dec.ReadToken(); err != nil {
		return false
	}
	if dec.PeekKind() == ']' {
		return allowEmpty
	}
	for dec.PeekKind() != ']' {
		item, err := dec.ReadValue()
		if err != nil || !valid(item) {
			return false
		}
	}
	return true
}

// An omitted optional field is valid, but an explicit null is not.
func (obj geminiObject) optional(key string, kind jsontext.Kind) bool {
	return obj[key] == nil || obj[key].Kind() == kind
}

func (obj geminiObject) optionalBool(key string) bool {
	return obj.optional(key, 't') || obj[key].Kind() == 'f'
}

func (obj geminiObject) optionalEnum(key string, values ...string) bool {
	return obj[key] == nil || slices.Contains(values, obj.text(key))
}

func validGeminiMetadata(part geminiObject) bool {
	if !part.optionalBool("thought") || !part.optional("thoughtSignature", '"') {
		return false
	}
	if raw := part["videoMetadata"]; raw != nil {
		var video geminiObject
		if jsonv2.Unmarshal(raw, &video) != nil || video == nil ||
			!video.optional("startOffset", '"') || !video.optional("endOffset", '"') || !video.optional("fps", '0') {
			return false
		}
	}
	if raw := part["mediaResolution"]; raw != nil {
		var resolution geminiObject
		if jsonv2.Unmarshal(raw, &resolution) != nil || resolution == nil || !resolution.optional("numTokens", '0') ||
			!resolution.optionalEnum("level", "MEDIA_RESOLUTION_UNSPECIFIED", "MEDIA_RESOLUTION_LOW", "MEDIA_RESOLUTION_MEDIUM", "MEDIA_RESOLUTION_HIGH") {
			return false
		}
	}
	return true
}

func validGeminiMedia(kind string, data geminiObject) bool {
	if !validGeminiMIME(data.text("mimeType")) || !data.optional("displayName", '"') {
		return false
	}
	if kind == "fileData" {
		return validGeminiFileURI(data.text("fileUri"))
	}
	// Gemini CLI writes Buffer.toString('base64'). Go's decoder otherwise ignores newlines.
	encoded := data.text("data")
	if encoded == "" || strings.ContainsAny(encoded, "\r\n") {
		return false
	}
	_, err := base64.StdEncoding.Strict().DecodeString(encoded)
	return err == nil
}

// ParseMediaType also accepts bare tokens and wildcards. Require concrete names.
var geminiMediaType = regexp.MustCompile(`^[a-z0-9][a-z0-9!#$&^_.+-]*/[a-z0-9][a-z0-9!#$&^_.+-]*$`)

func validGeminiMIME(value string) bool {
	mediaType, _, err := mime.ParseMediaType(value)
	return err == nil && geminiMediaType.MatchString(mediaType) && strings.IndexFunc(value, unicode.IsControl) < 0
}

func validGeminiFileURI(value string) bool {
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	hasName := func(s string) bool {
		return strings.IndexFunc(s, unicode.IsLetter) >= 0 || strings.IndexFunc(s, unicode.IsNumber) >= 0
	}
	if strings.Contains(value, "://") {
		u, err := url.Parse(value)
		if err != nil || strings.Contains(value, `\`) {
			return false
		}
		switch u.Scheme {
		case "http", "https":
			return hasName(u.Hostname())
		case "gs":
			return hasName(u.Hostname()) && hasName(u.Path)
		case "file":
			return hasName(u.Path)
		default:
			return false
		}
	}
	// ACP strips file://. Allow relative names, including ones without extensions.
	if len(value) >= 3 && value[1] == ':' && (value[2] == '\\' || value[2] == '/') &&
		(value[0] >= 'a' && value[0] <= 'z' || value[0] >= 'A' && value[0] <= 'Z') {
		value = value[2:]
	}
	return hasName(value) && !strings.ContainsAny(value, `:<>"|?*`) && !strings.HasSuffix(value, "/") && !strings.HasSuffix(value, `\`)
}

func validGeminiResponsePart(raw jsontext.Value) bool {
	var part, data geminiObject
	if jsonv2.Unmarshal(raw, &part) != nil {
		return false
	}
	kind := part.payload("inlineData", "fileData")
	return kind != "" && jsonv2.Unmarshal(part[kind], &data) == nil && validGeminiMedia(kind, data)
}

func validGeminiPartialArg(raw jsontext.Value) bool {
	var arg geminiObject
	return jsonv2.Unmarshal(raw, &arg) == nil && arg.nonBlank("jsonPath") &&
		arg.optionalEnum("nullValue", "NULL_VALUE") && arg.optional("numberValue", '0') &&
		arg.optional("stringValue", '"') && arg.optionalBool("boolValue") && arg.optionalBool("willContinue")
}

// A Part carries exactly one payload. Metadata alone is not content.
func (part geminiObject) payload(keys ...string) string {
	var payload string
	for _, key := range keys {
		if part[key] != nil {
			if payload != "" {
				return ""
			}
			payload = key
		}
	}
	return payload
}

func validGeminiPart(value jsontext.Value) bool {
	if value.Kind() == '"' {
		var text string
		return jsonv2.Unmarshal(value, &text) == nil && strings.TrimSpace(text) != ""
	}
	var part geminiObject
	if jsonv2.Unmarshal(value, &part) != nil || !validGeminiMetadata(part) {
		return false
	}
	payload := part.payload("text", "inlineData", "fileData", "functionCall", "functionResponse", "executableCode", "codeExecutionResult")
	if payload == "text" {
		return part.nonBlank("text")
	}
	var data geminiObject
	if payload == "" || jsonv2.Unmarshal(part[payload], &data) != nil {
		return false
	}
	switch payload {
	case "inlineData", "fileData":
		return validGeminiMedia(payload, data)
	case "functionCall", "functionResponse":
		if !data.nonBlank("name") || !data.optional("id", '"') || !data.optionalBool("willContinue") {
			return false
		}
		if payload == "functionCall" {
			return data.optional("args", '{') && (data["partialArgs"] == nil || geminiArray(data["partialArgs"], true, validGeminiPartialArg))
		}
		return data["response"].Kind() == '{' && data.optionalEnum("scheduling", "SCHEDULING_UNSPECIFIED", "SILENT", "WHEN_IDLE", "INTERRUPT") &&
			(data["parts"] == nil || geminiArray(data["parts"], true, validGeminiResponsePart))
	case "executableCode":
		return data.text("language") == "PYTHON" && data.nonBlank("code")
	case "codeExecutionResult":
		switch data.text("outcome") {
		case "OUTCOME_OK", "OUTCOME_FAILED", "OUTCOME_DEADLINE_EXCEEDED":
			return data.optional("output", '"')
		}
	}
	return false
}

// recordToolCalls can emit an empty Gemini message. Keep its timestamp,
// but require independent message content elsewhere in the session.
func geminiToolOnly(row geminiObject) bool {
	if row.text("type") != "gemini" || !bytes.Equal(row["content"], []byte(`""`)) {
		return false
	}
	var calls []geminiObject
	if jsonv2.Unmarshal(row["toolCalls"], &calls) != nil || len(calls) == 0 {
		return false
	}
	for _, call := range calls {
		if !call.nonBlank("id") || !call.nonBlank("name") || call["args"].Kind() != '{' {
			return false
		}
	}
	return true
}

// Only messages count toward recognition. Edits do not change session identity,
// and timestamps can extend retention but never shorten it.
func readGeminiRecords(ctx context.Context, data []byte, start time.Time, meta *aiSessionMetadata) error {
	invalid := errors.New("未知 Gemini 会话格式")
	messages := 0
	for line := range bytes.Lines(data) {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row geminiObject
		if jsonv2.Unmarshal(line, &row) != nil {
			return invalid
		}
		var timestamp string
		switch {
		case row["$rewindTo"] != nil:
			if len(row) != 1 || row.text("$rewindTo") == "" {
				return invalid
			}
			continue
		case row["$patch"] != nil:
			if len(row) != 1 || row["$patch"].Kind() != '{' {
				return invalid
			}
			continue
		case row["$set"] != nil:
			var set geminiObject
			if len(row) != 1 || jsonv2.Unmarshal(row["$set"], &set) != nil || len(set) == 0 {
				return invalid
			}
			for key, value := range set {
				switch key {
				case "sessionId":
					if set.text(key) != meta.ID {
						return invalid
					}
				case "lastUpdated":
					timestamp = set.text(key)
					if timestamp == "" {
						return invalid
					}
				case "summary", "memoryScratchpad":
					if value.Kind() != '"' {
						return invalid
					}
				case "directories":
					if value.Kind() != '[' {
						return invalid
					}
				default:
					return invalid
				}
			}
			if timestamp == "" {
				continue
			}
		default:
			switch row.text("type") {
			case "user", "gemini", "info", "error", "warning":
			default:
				return invalid
			}
			if !aiSessionID(row.text("id")) {
				return invalid
			}
			if validGeminiContent(row["content"]) {
				messages++
			} else if !geminiToolOnly(row) {
				return invalid
			}
			timestamp = row.text("timestamp")
		}
		stamp, err := time.Parse(time.RFC3339Nano, timestamp)
		if err != nil || stamp.Before(start) {
			return invalid
		}
		if stamp.After(meta.Updated) {
			meta.Updated = stamp
		}
	}
	if messages == 0 {
		return invalid
	}
	return nil
}
