package scan

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runAIInventory(t *testing.T, home string, limit int) Result {
	t.Helper()
	r := Result{}
	err := scanAIInventory(withAIMeasureBudget(context.Background()), Options{Home: home, Limit: limit}, aiDefaultPaths(home), &r, func(int64) {}, func(e Entry) error {
		if len(r.Entries) >= limit {
			r.Truncated = true
			return errLimit
		}
		r.Entries = append(r.Entries, e)
		return nil
	})
	if err != nil && !errors.Is(err, errLimit) && !errors.Is(err, errAIMeasureBudget) {
		t.Fatal(err)
	}
	return r
}

func TestAIInventoryMeasuresOnlyKnownDataDirectories(t *testing.T) {
	home := testDir(t)
	known := map[string]string{
		".codex/sessions/2026/11/01/rollout.jsonl":           "session",
		".codex/archived_sessions/archived.jsonl":            "archived",
		".codex/log/codex.log":                               "log",
		".codex/tmp/task/output.txt":                         "output",
		".claude/projects/project-a/session.jsonl":           "claude-session",
		".claude/debug/debug.log":                            "debug",
		".claude/file-history/session-a/snapshot":            "history",
		".gemini/tmp/project-hash/chats/session.json":        "gemini-session",
		".gemini/tmp/project-hash/tool-outputs/output.txt":   "gemini-output",
		"Library/Application Support/Cursor/Cache/data":      "cursor-cache",
		"Library/Application Support/Cursor/Code Cache/v8":   "cursor-code",
		"Library/Application Support/Cursor/logs/log.txt":    "cursor-log",
		".cache/huggingface/hub/models--example/blobs/model": "hf-model",
		".ollama/models/blobs/model":                         "ollama-model",
		".lmstudio/models/publisher/model/model.gguf":        "lm-model",
		"Library/Caches/ms-playwright/chromium/browser":      "browser",
	}
	var wantBytes int64
	for relative, contents := range known {
		writeFile(t, filepath.Join(home, relative), contents)
		wantBytes += int64(len(contents))
	}
	for _, relative := range []string{
		".codex/auth.json", ".codex/config.toml", ".codex/skills/private/SKILL.md", ".codex/worktrees/task/source.go",
		".claude/settings.json", ".claude/skills/private/SKILL.md", ".claude/worktrees/task/source.go",
		".gemini/settings.json", ".cursor/mcp.json", "Library/Application Support/Cursor/User/settings.json",
		"Library/Application Support/Cursor/User/globalStorage/state.vscdb",
	} {
		writeFile(t, filepath.Join(home, relative), strings.Repeat("private", 100))
	}
	r := runAIInventory(t, home, 100)
	var bytes int64
	tools := make(map[string]bool)
	for _, e := range r.Entries {
		if e.Removable || e.info != nil || e.policy != nil || e.State != Complete || e.AI == nil || e.AI.Impact == "" || e.AI.Evidence == "" {
			t.Fatalf("inventory has an incomplete explanation or deletion authority: %+v", e)
		}
		tools[e.AI.Tool] = true
		bytes += e.Size
	}
	if bytes != wantBytes || r.Skipped != 0 {
		t.Fatalf("private directories were included or known data was missed: got=%d want=%d result=%+v", bytes, wantBytes, r)
	}
	for _, tool := range []string{"Codex", "Claude Code", "Gemini CLI", "Cursor", "Hugging Face", "Ollama", "LM Studio", "Playwright"} {
		if !tools[tool] {
			t.Fatalf("missing inventory for %s", tool)
		}
	}
	if report := Recycle(context.Background(), r.Entries, func(string) error { t.Fatal("inventory authorized cleanup"); return nil }); report.Moved != 0 {
		t.Fatalf("read-only inventory was recycled: %+v", report)
	}
}

func TestAIInventoryUsesExplicitStorageRoots(t *testing.T) {
	home, custom := testDir(t), testDir(t)
	writeFile(t, filepath.Join(home, ".codex/sessions/default.jsonl"), "default")
	writeFile(t, filepath.Join(custom, "sessions/custom.jsonl"), "custom-session")
	writeFile(t, filepath.Join(custom, "auth.json"), "private")
	paths := aiDefaultPaths(home)
	paths["codex"] = custom
	r := Result{}
	err := scanAIInventory(withAIMeasureBudget(context.Background()), Options{Home: home}, paths, &r, func(int64) {}, func(e Entry) error { r.Entries = append(r.Entries, e); return nil })
	if err != nil || len(r.Entries) != 1 || r.Entries[0].Path != filepath.Join(custom, "sessions") || r.Entries[0].Size != int64(len("custom-session")) {
		t.Fatalf("explicit storage root was not respected: result=%+v err=%v", r, err)
	}
}

func TestAIMeasurementDoesNotFollowLinksAndDeduplicatesAllocatedBlocks(t *testing.T) {
	root, outside := testDir(t), testDir(t)
	contents := strings.Repeat("model", 1024)
	writeFile(t, filepath.Join(root, "model"), contents)
	writeFile(t, filepath.Join(outside, "private"), strings.Repeat("secret", 1024))
	if err := os.Link(filepath.Join(root, "model"), filepath.Join(root, "hard-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	r := Result{}
	e, err := measureAIEntry(withAIMeasureBudget(context.Background()), Entry{Root: root, Path: root}, Options{}, &r, nil)
	if err != nil || e.State != Complete || e.Size != int64(len(contents)*2) || r.Skipped != 0 || !strings.Contains(e.Note, "符号链接") {
		t.Fatalf("link handling or logical measurement incorrect: entry=%+v result=%+v err=%v", e, r, err)
	}
	fi, err := os.Stat(filepath.Join(root, "model"))
	if err != nil {
		t.Fatal(err)
	}
	allocated, known := fileAllocation(fi)
	if known && (!e.AllocatedKnown || e.Allocated != allocated) {
		t.Fatalf("hard links counted twice in allocated blocks: got=%d want=%d", e.Allocated, allocated)
	}
	linked := filepath.Join(testDir(t), "linked-root")
	if err := os.Symlink(root, linked); err != nil {
		t.Fatal(err)
	}
	if e, err := measureAIEntry(withAIMeasureBudget(context.Background()), Entry{Root: linked, Path: linked}, Options{}, &Result{}, nil); err == nil || e.State != Unavailable || e.Size != 0 {
		t.Fatalf("linked root was followed: entry=%+v err=%v", e, err)
	}
}

func TestAIMeasurementSaturatesByteTotals(t *testing.T) {
	for _, test := range []struct {
		current, amount, want int64
		overflow              bool
	}{
		{0, 0, 0, false},
		{10, 20, 30, false},
		{math.MaxInt64 - 1, 1, math.MaxInt64, false},
		{math.MaxInt64 - 1, 2, math.MaxInt64, true},
		{math.MaxInt64, 1, math.MaxInt64, true},
		{10, -1, math.MaxInt64, true},
	} {
		if got, overflow := addAIBytes(test.current, test.amount); got != test.want || overflow != test.overflow {
			t.Fatalf("sum %d + %d = %d overflow=%v", test.current, test.amount, got, overflow)
		}
	}
	budget := &aiMeasureBudget{bytes: math.MaxInt64 - 2}
	var deltas []int64
	tick := func(delta int64) { deltas = append(deltas, delta) }
	if budget.file(1, tick) || !budget.file(3, tick) || !budget.file(1, tick) || budget.bytes != math.MaxInt64 {
		t.Fatalf("aggregate progress overflowed: bytes=%d deltas=%v", budget.bytes, deltas)
	}
	if len(deltas) != 3 || deltas[0] != 1 || deltas[1] != 1 || deltas[2] != 0 {
		t.Fatalf("unsafe progress deltas: %v", deltas)
	}
}

func TestAIMeasurementSharesBudgetAcrossTargets(t *testing.T) {
	previous := maxAIMeasureNodes
	maxAIMeasureNodes = 4
	t.Cleanup(func() { maxAIMeasureNodes = previous })
	ctx := withAIMeasureBudget(context.Background())
	r := Result{}
	for i, name := range []string{"one", "two"} {
		root := filepath.Join(testDir(t), name)
		writeFile(t, filepath.Join(root, "a"), "a")
		writeFile(t, filepath.Join(root, "b"), "b")
		e, err := measureAIEntry(ctx, Entry{Root: root, Path: root}, Options{}, &r, nil)
		if i == 0 && (err != nil || e.State != Complete || e.Size != 2) {
			t.Fatalf("first target should fit: %+v err=%v", e, err)
		}
		if i == 1 && (!errors.Is(err, errAIMeasureBudget) || e.State != Partial || !r.Truncated) {
			t.Fatalf("second target received a new budget: %+v result=%+v err=%v", e, r, err)
		}
	}
	if aiBudget(ctx).nodes != 4 || r.Skipped != 1 {
		t.Fatalf("budget was not bounded or reported once: nodes=%d skipped=%d", aiBudget(ctx).nodes, r.Skipped)
	}
}

func TestAIInventoryBoundsProjectDiscoveryAndResults(t *testing.T) {
	home := testDir(t)
	for _, name := range []string{"one", "two", "three", "four"} {
		writeFile(t, filepath.Join(home, ".claude/projects", name, "session.jsonl"), "session")
	}
	if r := runAIInventory(t, home, 2); len(r.Entries) != 2 || !r.Truncated {
		t.Fatalf("result limit ignored: %+v", r)
	}
	previous := maxAIMeasureNodes
	maxAIMeasureNodes = 4
	t.Cleanup(func() { maxAIMeasureNodes = previous })
	if r := runAIInventory(t, home, 100); !r.Truncated || len(r.Entries) > 2 {
		t.Fatalf("project discovery escaped the shared node budget: %+v", r)
	}
}

func TestAIMeasurementCancellationAndInvalidScopes(t *testing.T) {
	root, outside := testDir(t), testDir(t)
	for _, name := range []string{"one", "two", "three"} {
		writeFile(t, filepath.Join(root, name), "file")
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := Result{}
	e, err := measureAIEntry(withAIMeasureBudget(ctx), Entry{Root: root, Path: root}, Options{}, &r, func(int64) { cancel() })
	if !errors.Is(err, context.Canceled) || e.State != Partial || e.Size != 4 {
		t.Fatalf("canceled measurement continued: entry=%+v result=%+v err=%v", e, r, err)
	}
	for _, path := range []string{outside, filepath.Dir(root), root + "/../other"} {
		if e, err := measureAIEntry(withAIMeasureBudget(context.Background()), Entry{Root: root, Path: path}, Options{}, &Result{}, nil); err == nil || e.Size != 0 || e.Removable {
			t.Fatalf("out-of-scope path measured: entry=%+v err=%v", e, err)
		}
	}
	empty := testDir(t)
	if e, err := measureAIEntry(withAIMeasureBudget(context.Background()), Entry{Root: empty, Path: empty}, Options{}, &Result{}, nil); err != nil || e.State != Complete || e.Size != 0 || !e.AllocatedKnown {
		t.Fatalf("empty directory was confused with unavailable data: entry=%+v err=%v", e, err)
	}
}
