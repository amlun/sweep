package scan

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sessionFixture(t *testing.T, home, tool, id string) string {
	t.Helper()
	stamp := time.Now().AddDate(0, 0, -120).UTC().Format(time.RFC3339Nano)
	var path, data string
	switch tool {
	case "Claude Code":
		path = filepath.Join(home, ".claude/projects/-Users-demo-project-a", id+".jsonl")
		data = fmt.Sprintf(`{"type":"user","uuid":"message-a","sessionId":%q,"cwd":"/Users/demo/project-a","timestamp":%q,"message":{"content":"SECRET PROMPT"}}`+"\n", id, stamp)
	case "Gemini CLI":
		path = filepath.Join(home, ".gemini/tmp/project-hash/chats", "session-2026-01-01-"+id+".json")
		data = fmt.Sprintf(`{"sessionId":%q,"projectHash":"project-hash","startTime":%q,"lastUpdated":%q,"messages":[{"id":"message-a","type":"user","content":"SECRET PROMPT"}]}`, id, stamp, stamp)
	case "Codex":
		path = filepath.Join(home, ".codex/sessions/2026/01/01", "rollout-2026-01-01-"+id+".jsonl")
		data = fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"cwd":"/Users/demo/project-a","timestamp":%q}}`+"\n", id, stamp)
	}
	writeFile(t, path, data)
	old := time.Now().AddDate(0, 0, -120)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	return path
}

func sessionOptions(home string) Options {
	return Options{Mode: AI, Home: home, Process: idleOwners,
		OpenFile:       func(context.Context, string) (bool, bool, error) { return false, true, nil },
		RunningBundles: func(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil }}
}

func sessionRows(r Result) []Entry {
	var entries []Entry
	for _, e := range r.Entries {
		if e.AI != nil && e.AI.SessionID != "" {
			entries = append(entries, e)
		}
	}
	return entries
}

func TestAISessionsNormalWorkflowAndDeletion(t *testing.T) {
	home := testDir(t)
	claude := sessionFixture(t, home, "Claude Code", "claude-session")
	gemini := sessionFixture(t, home, "Gemini CLI", "gemini-session")
	codex := sessionFixture(t, home, "Codex", "codex-session")
	r := Run(context.Background(), sessionOptions(home), nil)
	rows := sessionRows(r)
	if r.Skipped != 0 || r.Canceled || len(rows) != 3 {
		t.Fatalf("session discovery failed: rows=%+v result=%+v", rows, r)
	}
	for _, e := range rows {
		if e.AI.IncludedIn == "" || e.AI.Evidence == "" || strings.Contains(e.Name+e.AI.Project+e.Note, "SECRET") {
			t.Fatalf("session labels exposed contents or lacked provenance: %+v", e)
		}
		if !e.Removable || e.AI.Action != AIActionSession || e.aiPolicy == nil {
			t.Fatalf("idle standalone session was not manageable: %+v", e)
		}
		trash := filepath.Join(testDir(t), filepath.Base(e.Path))
		report := Recycle(context.Background(), []Entry{e}, func(path string) error { return os.Rename(path, trash) })
		if report.Moved != 1 {
			t.Fatalf("session could not be recycled: %+v", report)
		}
	}
	for _, path := range []string{claude, gemini, codex} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("session source still present: %s err=%v", path, err)
		}
	}
}

func TestCodexLinkedSessionsNeedConfirmation(t *testing.T) {
	for _, scenario := range []string{"index", "database", "changed"} {
		t.Run(scenario, func(t *testing.T) {
			home := testDir(t)
			path := sessionFixture(t, home, "Codex", "codex-session")
			switch scenario {
			case "index", "changed":
				writeFile(t, filepath.Join(home, ".codex/session_index.jsonl"), "{\"id\":\"codex-session\"}\n")
			case "database":
				writeFile(t, filepath.Join(home, ".codex/state.sqlite"), "sqlite")
			}
			rows := sessionRows(Run(context.Background(), sessionOptions(home), nil))
			if len(rows) != 1 || rows[0].Removable || !rows[0].PolicyKept() || !strings.Contains(rows[0].PolicyHold, "索引") {
				t.Fatalf("linked Codex session was not a policy hold: %+v", rows)
			}
			report := Recycle(context.Background(), rows, func(string) error { t.Fatal("unconfirmed session recycled"); return nil })
			if report.Moved != 0 {
				t.Fatalf("unconfirmed session moved: %+v", report)
			}
			if scenario == "changed" {
				rows[0].Override = true
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				writeFile(t, path, strings.ReplaceAll(string(data), "project-a", "project-b"))
				report = Recycle(context.Background(), rows, func(string) error { t.Fatal("changed session recycled"); return nil })
				if report.Moved != 0 || len(report.Failed) != 1 {
					t.Fatalf("changed session was not rejected: %+v", report)
				}
				if _, err := os.Lstat(path); err != nil {
					t.Fatal(err)
				}
				return
			}
			rows[0].Override = true
			trash := filepath.Join(testDir(t), filepath.Base(path))
			report = Recycle(context.Background(), rows, func(candidate string) error { return os.Rename(candidate, trash) })
			if report.Moved != 1 {
				t.Fatalf("confirmed session was not recycled: %+v", report)
			}
			if _, err := os.Lstat(path); !os.IsNotExist(err) {
				t.Fatalf("confirmed session still present: %v", err)
			}
		})
	}
}

func TestCodexCacheSessionIndexNeedsConfirmation(t *testing.T) {
	const id = "codex-session"
	referenced := "{\"id\":\"" + id + "\"}\n"
	other := "{\"id\":\"other-session\"}\n"
	for _, scenario := range []struct {
		name  string
		root  string
		cache string
		hold  bool
	}{
		{name: "cache-only", cache: referenced, hold: true},
		{name: "root-misses-cache-hits", root: other, cache: "{\"sessionId\":\"" + id + "\"}\n", hold: true},
		{name: "cache-only-miss", cache: other, hold: false},
		{name: "neither-references", root: other, cache: other, hold: false},
		{name: "cache-unreadable", root: other, cache: "{not-json}\n", hold: true},
		{name: "cache-too-large", root: other, cache: strings.Repeat("x", maxAISessionBytes+1), hold: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			home := testDir(t)
			path := sessionFixture(t, home, "Codex", id)
			if scenario.root != "" {
				writeFile(t, filepath.Join(home, ".codex/session_index.jsonl"), scenario.root)
			}
			if scenario.cache != "" {
				writeFile(t, filepath.Join(home, ".codex/cache/session_index.jsonl"), scenario.cache)
			}
			rows := sessionRows(Run(context.Background(), sessionOptions(home), nil))
			if len(rows) != 1 {
				t.Fatalf("session row: %+v", rows)
			}
			if !scenario.hold {
				if !rows[0].Removable || rows[0].PolicyKept() {
					t.Fatalf("unreferenced session stayed held: %+v", rows[0])
				}
				return
			}
			if rows[0].Removable || !rows[0].PolicyKept() || !strings.Contains(rows[0].PolicyHold, "索引") {
				t.Fatalf("cache index did not hold the session: %+v", rows[0])
			}
			report := Recycle(context.Background(), rows, func(string) error { t.Fatal("unconfirmed session recycled"); return nil })
			if report.Moved != 0 {
				t.Fatalf("unconfirmed session moved: %+v", report)
			}
			if scenario.name != "cache-only" {
				return
			}
			rows[0].Override = true
			trash := filepath.Join(testDir(t), filepath.Base(path))
			report = Recycle(context.Background(), rows, func(candidate string) error { return os.Rename(candidate, trash) })
			if report.Moved != 1 {
				t.Fatalf("confirmed cache-indexed session was not recycled: %+v", report)
			}
		})
	}
}

func TestAISessionsKeepSidecarsRecentProtectedAndBusyData(t *testing.T) {
	for _, scenario := range []string{"claude-subagents", "claude-index", "claude-history", "claude-todos", "claude-legacy-todos", "claude-wrong-project", "gemini-subagents", "gemini-log", "gemini-output", "recent", "metadata-recent", "protected", "running", "unknown-owner", "open", "unknown-open", "longer-cache-days"} {
		t.Run(scenario, func(t *testing.T) {
			home := testDir(t)
			tool := "Claude Code"
			if strings.HasPrefix(scenario, "gemini") {
				tool = "Gemini CLI"
			}
			path := sessionFixture(t, home, tool, "session-one")
			opts := sessionOptions(home)
			switch scenario {
			case "claude-subagents":
				writeFile(t, filepath.Join(filepath.Dir(path), "session-one/subagents/agent-a.jsonl"), "private")
			case "claude-index":
				writeFile(t, filepath.Join(filepath.Dir(path), "sessions-index.json"), "{}")
			case "claude-history":
				writeFile(t, filepath.Join(home, ".claude/file-history/session-one/snapshot"), "private")
			case "claude-todos":
				writeFile(t, filepath.Join(home, ".claude/todos/session-one-agent-different-id.json"), "[]")
			case "claude-legacy-todos":
				writeFile(t, filepath.Join(home, ".claude/todos/session-one.json"), "[]")
			case "claude-wrong-project":
				changed := filepath.Join(filepath.Dir(filepath.Dir(path)), "wrong-project", filepath.Base(path))
				if err := os.MkdirAll(filepath.Dir(changed), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(path, changed); err != nil {
					t.Fatal(err)
				}
			case "gemini-subagents":
				writeFile(t, filepath.Join(home, ".gemini/tmp/project-hash/chats/session-one/agent.json"), "{}")
			case "gemini-log":
				writeFile(t, filepath.Join(home, ".gemini/tmp/project-hash/logs/session-session-one.jsonl"), "private")
			case "gemini-output":
				writeFile(t, filepath.Join(home, ".gemini/tmp/project-hash/tool-outputs/session-session-one/output"), "private")
			case "recent":
				if err := os.Chtimes(path, time.Now(), time.Now()); err != nil {
					t.Fatal(err)
				}
			case "metadata-recent":
				data, _ := os.ReadFile(path)
				var record map[string]any
				json.Unmarshal(data, &record)
				record["timestamp"] = time.Now().UTC().Format(time.RFC3339Nano)
				updated, _ := json.Marshal(record)
				writeFile(t, path, string(updated))
				old := time.Now().AddDate(0, 0, -120)
				if err := os.Chtimes(path, old, old); err != nil {
					t.Fatal(err)
				}
			case "protected":
				opts.ProtectedPaths = []string{path}
			case "running":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return true, true, nil }
			case "unknown-owner":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return false, false, nil }
			case "open":
				opts.OpenFile = func(context.Context, string) (bool, bool, error) { return true, true, nil }
			case "unknown-open":
				opts.OpenFile = func(context.Context, string) (bool, bool, error) { return false, false, nil }
			case "longer-cache-days":
				opts.CacheDays = 365
			}
			rows := sessionRows(Run(context.Background(), opts, nil))
			if len(rows) != 1 || rows[0].Removable || rows[0].Note == "" {
				t.Fatalf("%s session was not preserved: %+v", scenario, rows)
			}
		})
	}
}

func TestAISessionsRevalidateSidecarsIdentityAndOwner(t *testing.T) {
	for _, scenario := range []string{"sidecar", "todos", "owner", "open", "same-metadata-content", "changed-project"} {
		t.Run(scenario, func(t *testing.T) {
			home := testDir(t)
			path := sessionFixture(t, home, "Claude Code", "session-one")
			running, open := false, false
			opts := sessionOptions(home)
			opts.Process = func(context.Context, []string) (bool, bool, error) { return running, true, nil }
			opts.OpenFile = func(context.Context, string) (bool, bool, error) { return open, true, nil }
			rows := sessionRows(Run(context.Background(), opts, nil))
			if len(rows) != 1 || !rows[0].Removable {
				t.Fatalf("fixture not removable: %+v", rows)
			}
			switch scenario {
			case "sidecar":
				writeFile(t, filepath.Join(filepath.Dir(path), "session-one/subagents/agent.jsonl"), "private")
			case "todos":
				writeFile(t, filepath.Join(home, ".claude/todos/session-one-agent-other.json"), "[]")
			case "owner":
				running = true
			case "open":
				open = true
			default:
				info, _ := os.Stat(path)
				data, _ := os.ReadFile(path)
				if scenario == "changed-project" {
					data = bytesReplace(data, "project-a", "project-b")
				} else {
					data = bytesReplace(data, "SECRET", "PUBLIC")
				}
				writeFile(t, path, string(data))
				if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
					t.Fatal(err)
				}
			}
			report := Recycle(context.Background(), rows, func(string) error { t.Fatal("changed session recycled"); return nil })
			if report.Moved != 0 || len(report.Failed) != 1 {
				t.Fatalf("%s: %+v", scenario, report)
			}
		})
	}
}

func bytesReplace(data []byte, old, updated string) []byte {
	return []byte(strings.ReplaceAll(string(data), old, updated))
}

func TestAISessionsRejectUnknownFormatsAndScopeEscapes(t *testing.T) {
	home, outside := testDir(t), testDir(t)
	path := sessionFixture(t, home, "Claude Code", "session-one")
	data, _ := os.ReadFile(path)
	writeFile(t, filepath.Join(filepath.Dir(path), "other-id.jsonl"), string(data))
	writeFile(t, filepath.Join(filepath.Dir(path), "random.jsonl"), `{"secret":"not a session"}`)
	writeFile(t, filepath.Join(filepath.Dir(path), "malformed.jsonl"), string(data)+"invalid")
	writeFile(t, filepath.Join(outside, "private.jsonl"), string(data))
	if err := os.Symlink(filepath.Join(outside, "private.jsonl"), filepath.Join(filepath.Dir(path), "linked.jsonl")); err != nil {
		t.Fatal(err)
	}
	rows := sessionRows(Run(context.Background(), sessionOptions(home), nil))
	if len(rows) != 1 || rows[0].Path != path {
		t.Fatalf("unknown or linked data became session rows: %+v", rows)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := Run(ctx, sessionOptions(home), nil); !r.Canceled || len(r.Entries) != 0 {
		t.Fatalf("canceled session scan continued: %+v", r)
	}
}

func TestAISessionsRecheckOwnerDuringBatch(t *testing.T) {
	home := testDir(t)
	sessionFixture(t, home, "Claude Code", "session-one")
	sessionFixture(t, home, "Claude Code", "session-two")
	running := false
	opts := sessionOptions(home)
	opts.Process = func(context.Context, []string) (bool, bool, error) { return running, true, nil }
	rows := sessionRows(Run(context.Background(), opts, nil))
	if len(rows) != 2 || !rows[0].Removable || !rows[1].Removable {
		t.Fatalf("fixture not manageable: %+v", rows)
	}
	report := Recycle(context.Background(), rows, func(string) error { running = true; return nil })
	if report.Moved != 1 || report.Unprocessed != 1 || len(report.Failed) != 1 || !strings.Contains(report.Failed[0], "运行中") {
		t.Fatalf("batch reused owner state: %+v", report)
	}
}

func TestAISessionsKeepLargeAndMismatchedRecordsInInventory(t *testing.T) {
	home := testDir(t)
	path := sessionFixture(t, home, "Claude Code", "session-one")
	data, _ := os.ReadFile(path)
	writeFile(t, path, string(data)+strings.Repeat(" ", maxAISessionBytes))
	gemini := sessionFixture(t, home, "Gemini CLI", "gemini-one")
	gdata, _ := os.ReadFile(gemini)
	writeFile(t, gemini, strings.ReplaceAll(string(gdata), "project-hash", "other-project"))
	r := Run(context.Background(), sessionOptions(home), nil)
	if rows := sessionRows(r); len(rows) != 0 || len(r.Entries) != 2 {
		t.Fatalf("unverified records gained deletion authority or vanished from inventory: %+v", r)
	}
}

func TestAISessionLocalBudgetStillAllowsWorktreeDiscovery(t *testing.T) {
	home := testDir(t)
	_, workspace := makeAIWorktree(t, home, filepath.Join(home, ".codex/worktrees/hash"), "budget")
	sessionFixture(t, home, "Claude Code", "session-one")
	previous := maxAISessionParse
	maxAISessionParse = 1
	t.Cleanup(func() { maxAISessionParse = previous })
	r := Run(context.Background(), sessionOptions(home), nil)
	workspaces, _ := aiWorkspaceEntries(r)
	if !r.Truncated || len(workspaces) != 1 || workspaces[0].Path != workspace || len(sessionRows(r)) != 0 {
		t.Fatalf("local session budget prevented other detectors: %+v", r)
	}
}

func TestGeminiJSONLSessions(t *testing.T) {
	const header = `{"kind":"main","sessionId":"session-a","projectHash":"project-hash","startTime":"2024-01-01T00:00:00Z","lastUpdated":"2024-01-01T00:00:00Z"}` + "\n"
	const message = `{"id":"msg-a","timestamp":"2024-01-02T00:00:00Z","type":"user","content":[{"text":"SECRET"}]}` + "\n"
	const update = `{"$set":{"lastUpdated":"2024-01-03T00:00:00Z"}}` + "\n"
	for _, scenario := range []string{"old", "recent-update", "recent-message", "sidecar", "running", "open", "protected", "changed", "subagent", "missing-header", "malformed", "redirect", "unknown", "unknown-message", "wrong-directory", "legacy-mismatch"} {
		t.Run(scenario, func(t *testing.T) {
			home := testDir(t)
			o := sessionOptions(home)
			root := filepath.Join(home, ".gemini/tmp/ai-detection")
			path := filepath.Join(root, "chats/session-2026-12-03T03-40-d2c2730a.jsonl")
			data := header + message + update
			valid := true
			switch scenario {
			case "recent-update":
				data = strings.Replace(data, "2024-01-03T00:00:00Z", time.Now().UTC().Format(time.RFC3339), 1)
			case "recent-message":
				data = strings.Replace(data, "2024-01-02T00:00:00Z", time.Now().UTC().Format(time.RFC3339), 1)
			case "subagent":
				data = strings.Replace(data, "main", "subagent", 1)
				valid = false
			case "missing-header":
				data = message + update
				valid = false
			case "malformed":
				data += "{"
				valid = false
			case "redirect":
				data += `{"$set":{"sessionId":"other"}}`
				valid = false
			case "unknown":
				data += `{"other":1}`
				valid = false
			case "unknown-message":
				data = strings.Replace(data, "user", "unsupported", 1)
				valid = false
			case "wrong-directory":
				path = filepath.Join(root, "other-chats", filepath.Base(path))
				valid = false
			case "legacy-mismatch":
				path = strings.TrimSuffix(path, "l")
				data = strings.TrimSuffix(strings.TrimSpace(header), "}") + `,"messages":[]}`
				valid = false
			case "protected":
				o.ProtectedPaths = []string{path}
			}
			running, open := false, false
			o.Process = func(context.Context, []string) (bool, bool, error) { return running, true, nil }
			o.OpenFile = func(context.Context, string) (bool, bool, error) { return open, true, nil }
			write := func(data string) {
				writeFile(t, path, data)
				old := time.Now().AddDate(0, 0, -120).Truncate(time.Second)
				if err := os.Chtimes(path, old, old); err != nil {
					t.Fatal(err)
				}
			}
			write(data)
			rows := sessionRows(Run(t.Context(), o, nil))
			if !valid {
				if len(rows) != 0 {
					t.Fatalf("unexpected session: %+v", rows)
				}
				return
			}
			if len(rows) != 1 {
				t.Fatalf("sessions: %+v", rows)
			}
			e := rows[0]
			if e.AI.Kind != AISession || e.AI.IncludedIn != root || e.AI.Project != "project-hash" {
				t.Fatalf("wrong history: %+v", e)
			}
			if scenario == "protected" {
				if e.Removable || e.PolicyHold != "" {
					t.Fatal("protection bypassed")
				}
				return
			}
			if e.AI.Action != AIActionSession {
				t.Fatalf("wrong action: %+v", e)
			}
			if strings.HasPrefix(scenario, "recent") {
				if e.Removable || e.PolicyHold == "" {
					t.Fatal("missing retention hold")
				}
				return
			}
			if !e.Removable {
				t.Fatalf("unexpected hold: %+v", e)
			}
			switch scenario {
			case "sidecar":
				writeFile(t, filepath.Join(root, "logs/session-session-a.jsonl"), "log")
			case "running":
				running = true
			case "open":
				open = true
			case "changed":
				write(strings.Replace(data, "SECRET", "CHANGE", 1))
			}
			report := Recycle(t.Context(), rows, func(string) error { return nil })
			if (report.Moved == 1) != (scenario == "old") {
				t.Fatalf("unexpected recycle: %+v", report)
			}
		})
	}
}

func TestGeminiJSONLControlsAndHeader(t *testing.T) {
	const header = `{"kind":"main","sessionId":"session-a","projectHash":"abc","startTime":"2024-01-01T00:00:00Z","lastUpdated":"2024-01-01T00:00:00Z"}` + "\n"
	const message = `{"id":"m1","timestamp":"2024-01-02T00:00:00Z","type":"user","content":"hello"}` + "\n"
	const session = header + message
	withKind := func(fields string) string { return strings.Replace(session, `"kind":"main"`, fields, 1) }
	for _, tc := range []struct {
		name, data string
		listed     bool
	}{
		{"resume", session + `{"$set":{"sessionId":"session-a"}}`, true},
		{"scratchpad", session + `{"$set":{"memoryScratchpad":"x"}}`, true},
		{"summary", session + `{"$set":{"summary":"s"}}`, true},
		{"rewind", session + `{"$rewindTo":"m1"}`, true},
		{"patch", session + `{"$patch":{}}`, true},
		{"batch-patch", session + `{"$patch":{"updates":[{"id":"m1","content":"edited"}],"orderIds":["m1"]}}`, true},
		{"sub-then-main", withKind(`"kind":"subagent","Kind":"main"`), false},
		{"main-then-sub", withKind(`"kind":"main","Kind":"subagent"`), false},
		{"variant-only", withKind(`"Kind":"main"`), false},
		{"unicode-variant", withKind(`"kind":"main","Kind":"main"`), false},
		{"duplicate", withKind(`"kind":"subagent","kind":"main"`), false},
		{"bad-scratchpad", session + `{"$set":{"memoryScratchpad":null}}`, false},
		{"bad-rewind", session + `{"$rewindTo":123}`, false},
		{"bad-patch", session + `{"$patch":[]}`, false},
		{"mixed", session + `{"$patch":{},"$set":{"sessionId":"other"}}`, false},
		{"controls-only", header + `{"$patch":{}}` + "\n" + `{"$rewindTo":"m1"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := testDir(t)
			path := filepath.Join(home, ".gemini/tmp/project/chats/session-a.jsonl")
			writeFile(t, path, tc.data)
			rows := sessionRows(Run(t.Context(), sessionOptions(home), nil))
			if tc.listed {
				if len(rows) != 1 || rows[0].Path != path || rows[0].AI.Kind != AISession {
					t.Fatalf("expected session history, got %+v", rows)
				}
			} else if len(rows) != 0 {
				t.Fatalf("unexpected session: %+v", rows)
			}
		})
	}
}

func TestGeminiJSONLMessageContent(t *testing.T) {
	const header = `{"kind":"main","sessionId":"session-a","projectHash":"abc","startTime":"2024-01-01T00:00:00Z","lastUpdated":"2024-01-01T00:00:00Z"}` + "\n"
	const user = `{"id":"m1","timestamp":"2024-01-02T00:00:00Z","type":"user","content":`
	const tool = `{"id":"m2","timestamp":"2024-01-03T00:00:00Z","type":"gemini","content":"","toolCalls":[{"id":"call1","name":"read_file","args":{},"status":"success","timestamp":"2024-01-03T00:00:00Z"}]}`
	const real = user + `[{"text":"hello"}]}` + "\n"
	check := func(t *testing.T, records string, want bool) {
		t.Helper()
		home := testDir(t)
		path := filepath.Join(home, ".gemini/tmp/project/chats/session-a.jsonl")
		writeFile(t, path, header+records)
		old := time.Now().AddDate(0, 0, -120)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		result := Run(t.Context(), sessionOptions(home), nil)
		rows := sessionRows(result)
		if want {
			if len(rows) != 1 || rows[0].Path != path || rows[0].AI.Kind != AISession || !rows[0].Removable {
				t.Fatalf("expected old session, got %+v", rows)
			}
			return
		}
		if len(rows) != 0 {
			t.Fatalf("unexpected session: %+v", rows)
		}
		for _, e := range result.Entries {
			if e.Path == path && (e.Removable || e.PolicyHold != "") {
				t.Fatalf("unexpected cleanup candidate: %+v", e)
			}
		}
	}
	for _, content := range []string{
		`[false]`, `[]`, `""`, `[1]`, `[null]`, `[{}]`, `"  "`, `[""]`, `[["hello"]]`, `["hello",false]`,
		`{"text":false}`, `[{"text":" "}]`, `{"thought":true}`, `{"unknown":"hello"}`, `{"text":"hi","functionCall":{"name":"f"}}`,
		`{"inlineData":{"mimeType":"image/png"}}`, `{"fileData":{"fileUri":"gs://bucket/a"}}`,
		`{"functionCall":{"name":"f","args":[]}}`, `{"functionResponse":{"name":"f","response":null}}`,
		`{"executableCode":{"language":"PYTHON","code":""}}`, `{"codeExecutionResult":{"outcome":"unknown"}}`,
		`{"inlineData":{"mimeType":"image/png","data":"!!!"}}`,
		`[{"fileData":{"mimeType":"!!!","fileUri":"!!!"}}]`,
		`[{"fileData":{"mimeType":"text/plain","fileUri":"!!!"}}]`,
		`[{"inlineData":{"mimeType":"!!!","data":"YQ=="}}]`,
		`{"functionResponse":{"name":"f","response":{},"parts":[{"fileData":{"mimeType":"!!!","fileUri":"!!!"}}]}}`,
		`{"functionResponse":{"name":"f","response":{},"parts":[{"fileData":{"mimeType":"text/plain","fileUri":"!!!"}}]}}`,
		`{"functionResponse":{"name":"f","response":{},"parts":[{"inlineData":{"mimeType":"!!!","data":"YQ=="}}]}}`,
		`{"fileData":{"mimeType":"!!!","fileUri":"/a.txt"}}`,
		`{"inlineData":{"mimeType":"text","data":"YQ=="}}`,
		`{"inlineData":{"mimeType":"!!!/!!!","data":"YQ=="}}`,
		`{"inlineData":{"mimeType":"text/plain; bad","data":"YQ=="}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"bad uri"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"ftp://example.com/a.txt"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"https:///a"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"file://"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"gs://bucket/"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"https://example.com/a b"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"src/a\u0000.txt"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"C:"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"a??b"}}`,
		`{"inlineData":{"mimeType":"image/png","data":"YQ"}}`,
		`{"inlineData":{"mimeType":"image/png","data":"YQ==\n"}}`,
		`{"inlineData":{"mimeType":"image/png","data":"YQ==","displayName":1}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"gs://bucket/a","displayName":null}}`,
		`{"functionCall":{"name":"f","id":false}}`,
		`{"functionCall":{"name":"f","willContinue":1}}`,
		`{"functionCall":{"name":"f","partialArgs":{}}}`,
		`{"functionCall":{"name":"f","partialArgs":[false]}}`,
		`{"functionCall":{"name":"f","partialArgs":[{"jsonPath":1}]}}`,
		`{"functionCall":{"name":"f","partialArgs":[{"jsonPath":"$.a","nullValue":null}]}}`,
		`{"functionCall":{"name":"f","partialArgs":[{"jsonPath":"$.a","numberValue":"1"}]}}`,
		`{"functionCall":{"name":"f","partialArgs":[{"jsonPath":"$.a","stringValue":true}]}}`,
		`{"functionCall":{"name":"f","partialArgs":[{"jsonPath":"$.a","boolValue":1}]}}`,
		`{"functionCall":{"name":"f","partialArgs":[{"jsonPath":"$.a","willContinue":0}]}}`,
		`{"functionResponse":{"name":"f","response":{},"parts":[false]}}`,
		`{"functionResponse":{"name":"f","response":{},"parts":null}}`,
		`{"functionResponse":{"name":"f","response":{},"parts":[{}]}}`,
		`{"functionResponse":{"name":"f","response":{},"parts":[{"inlineData":{"mimeType":"image/png","data":"!!!"}}]}}`,
		`{"functionResponse":{"name":"f","response":{},"parts":[{"fileData":{"mimeType":"text/plain","fileUri":"a","displayName":1}}]}}`,
		`{"functionResponse":{"name":"f","response":{},"parts":[{"inlineData":{"mimeType":"image/png","data":"YQ=="},"fileData":{"mimeType":"text/plain","fileUri":"a"}}]}}`,
		`{"functionResponse":{"name":"f","response":{},"id":1}}`,
		`{"functionResponse":{"name":"f","response":{},"scheduling":1}}`,
		`{"functionResponse":{"name":"f","response":{},"scheduling":"OTHER"}}`,
		`{"functionResponse":{"name":"f","response":{},"willContinue":null}}`,
		`{"text":"hi","thought":1}`,
		`{"text":"hi","thoughtSignature":false}`,
		`{"text":"hi","videoMetadata":{"fps":"1"}}`,
		`{"text":"hi","videoMetadata":{"startOffset":0}}`,
		`{"text":"hi","videoMetadata":{"endOffset":false}}`,
		`{"text":"hi","mediaResolution":{"numTokens":"1"}}`,
		`{"text":"hi","mediaResolution":{"level":2}}`,
		`{"codeExecutionResult":{"outcome":"OUTCOME_OK","output":1}}`,
	} {
		t.Run(content, func(t *testing.T) { check(t, user+content+"}", false) })
	}
	for _, content := range []string{
		`"hello"`, `{"text":"hello","thought":true}`, `["hello",{"text":"world"}]`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"/Users/demo/a.txt"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"file:///Users/demo/a.txt"}}`,
		`{"fileData":{"mimeType":"image/png","fileUri":"https://example.com/image.png"}}`,
		`{"fileData":{"mimeType":"application/pdf","fileUri":"http://example.com/a.pdf"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"src/a.ts"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"C:\\Users\\a.txt"}}`,
		`{"fileData":{"mimeType":"text/plain","fileUri":"derp"}}`,
		`{"inlineData":{"mimeType":"application/pdf","data":"YQ=="}}`,
		`{"inlineData":{"mimeType":"Text/Plain; charset=utf-8","data":"YQ=="}}`,
		`{"inlineData":{"mimeType":"audio/wav","data":"YQ=="}}`,
		`{"inlineData":{"mimeType":"application/octet-stream","data":"YQ=="}}`,
		`{"functionResponse":{"name":"f","response":{},"parts":[{"fileData":{"mimeType":"text/plain","fileUri":"/Users/demo/a.txt"}}]}}`,
		`[{"inlineData":{"mimeType":"text/plain","data":"YQ=="}}]`, `{"fileData":{"mimeType":"text/plain","fileUri":"gs://bucket/a"}}`,
		`{"functionCall":{"name":"f","args":{}}}`, `{"functionResponse":{"name":"f","response":{"output":1}}}`,
		`{"executableCode":{"language":"PYTHON","code":"print(1)"}}`, `{"codeExecutionResult":{"outcome":"OUTCOME_OK"}}`,
		`{"text":"hi","thought":true,"thoughtSignature":"YWJj"}`,
		`{"inlineData":{"mimeType":"video/mp4","data":"YWJj","displayName":"clip"},"videoMetadata":{"fps":1.5,"startOffset":"1s","endOffset":"2s"},"mediaResolution":{"numTokens":20,"level":"MEDIA_RESOLUTION_HIGH"}}`,
		`{"functionCall":{"name":"f","id":"c","partialArgs":[{"jsonPath":"$.a","numberValue":2},{"jsonPath":"$.b","boolValue":false},{"jsonPath":"$.c","nullValue":"NULL_VALUE"},{"jsonPath":"$.d","stringValue":"s","willContinue":true}],"willContinue":true}}`,
		`{"functionResponse":{"name":"f","response":{},"parts":[{"inlineData":{"data":"YQ==","mimeType":"text/plain"}},{"fileData":{"fileUri":"gs://bucket/a","mimeType":"text/plain"}}],"scheduling":"WHEN_IDLE","id":"c","willContinue":false}}`,
	} {
		t.Run(content, func(t *testing.T) { check(t, user+content+"}", true) })
	}
	t.Run("info", func(t *testing.T) {
		check(t, real+`{"id":"m2","timestamp":"2024-01-03T00:00:00Z","type":"info","content":"saved"}`, true)
	})
	t.Run("tool-only", func(t *testing.T) { check(t, tool, false) })
	t.Run("with-tool", func(t *testing.T) { check(t, real+tool, true) })
	t.Run("with-invalid", func(t *testing.T) { check(t, real+strings.Replace(tool, `""`, `[false]`, 1), false) })
}
