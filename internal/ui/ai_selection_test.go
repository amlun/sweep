package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestAIScannedSessionCanBeReviewedSelectedAndRecycled(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", filepath.Join(home, ".codex"))
	root := filepath.Join(home, ".claude/projects/-Users-demo-project-a")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().AddDate(0, 0, -120)
	for _, id := range []string{"old-session", "recent-session"} {
		data := fmt.Sprintf(`{"type":"user","uuid":"message-a","sessionId":%q,"cwd":"/Users/demo/project-a","timestamp":%q,"message":{"content":"fixture"}}`+"\n", id, old.UTC().Format(time.RFC3339Nano))
		path := filepath.Join(root, id+".jsonl")
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if id == "old-session" {
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	a := newApp(home)
	a.page = page(scan.AI)
	d := a.pages[a.page]
	d.scanned = true
	d.result = scan.Run(context.Background(), scan.Options{
		Mode: scan.AI, Home: home,
		Process:        func(context.Context, []string) (bool, bool, error) { return false, true, nil },
		OpenFile:       func(context.Context, string) (bool, bool, error) { return false, true, nil },
		RunningBundles: func(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil },
	}, nil)
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("筛选清理状态"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("可清理"); err != nil {
		t.Fatal(err)
	}
	if len(d.visible) != 2 || d.count != 0 || d.ai.recycleCount != 2 {
		t.Fatalf("scanned candidates were hidden or preselected: visible=%v count=%d candidates=%d", d.visible, d.count, d.ai.recycleCount)
	}
	i := -1
	for _, index := range d.visible {
		e := d.result.Entries[index]
		if e.AI == nil {
			continue
		}
		if e.AI.SessionID == "old-session" {
			i = index
			if !e.Removable {
				t.Fatal("old session was not directly removable")
			}
		}
		if e.AI.SessionID == "recent-session" && !e.PolicyKept() {
			t.Fatal("recent session was not kept for confirmation")
		}
	}
	if i < 0 {
		t.Fatal("old session was not offered")
	}
	parent := d.result.Entries[d.ai.listEntries[0]]
	if err := v.Click("打开 " + parent.Name); err != nil {
		t.Fatal(err)
	}
	if err := v.Click(aiSelectionLabel(d.result.Entries[i])); err != nil {
		t.Fatal(err)
	}
	if d.count != 1 || !d.selected[i] {
		t.Fatal("folder detail did not select the scanned session")
	}
	if err := v.Click(aiSelectionLabel(d.result.Entries[i])); err != nil {
		t.Fatal(err)
	}
	if d.count != 0 {
		t.Fatal("folder detail did not deselect its session")
	}
	if err := v.Click(aiSelectionLabel(d.result.Entries[i])); err != nil {
		t.Fatal(err)
	}
	if d.count != 1 || !d.selected[i] {
		t.Fatal("folder child checkbox did not retain an explicit session selection")
	}
	if err := v.Click("返回 AI 与开发"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("筛选清理状态"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("仅查看"); err != nil {
		t.Fatal(err)
	}
	if d.count != 1 || d.ai.hiddenSelected != 1 || !v.HasText("筛选外 1 项") {
		t.Fatal("readonly filter lost an existing selection")
	}
	if _, ok := v.Access("选择此项"); ok {
		t.Fatal("readonly inventory offered a detail selection action")
	}
	for _, index := range d.visible {
		if aiCanRecycle(d.result.Entries[index]) {
			t.Fatal("readonly filter includes a recyclable candidate")
		}
	}
	// No system dialog or real trash: exercise the snapshot validation with a
	// temporary destination after the explicit selection above.
	destination := filepath.Join(t.TempDir(), "session.jsonl")
	report := scan.Recycle(context.Background(), []scan.Entry{d.result.Entries[i]}, func(path string) error {
		return os.Rename(path, destination)
	})
	if report.Moved != 1 || len(report.Failed) != 0 {
		t.Fatalf("selected scan snapshot could not be recycled: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(root, "recent-session.jsonl")); err != nil {
		t.Fatalf("recent session was changed: %v", err)
	}
}

func TestAICodexDesktopCacheStartsUnselected(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "Library/Caches/Codex/Default/Cache/Cache_Data/entry")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("http-cache"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().AddDate(0, 0, -30)
	if err := filepath.Walk(filepath.Join(home, "Library/Caches/Codex"), func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, old, old)
	}); err != nil {
		t.Fatal(err)
	}
	a := newApp(home)
	a.page = page(scan.AI)
	d := a.pages[a.page]
	d.scanned = true
	d.result = scan.Run(context.Background(), scan.Options{
		Mode: scan.AI, Home: home,
		Process:        func(context.Context, []string) (bool, bool, error) { return false, true, nil },
		OpenFile:       func(context.Context, string) (bool, bool, error) { return false, true, nil },
		RunningBundles: func(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil },
	}, nil)
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	leaf := filepath.Join(home, "Library/Caches/Codex/Default/Cache")
	index := -1
	for i, e := range d.result.Entries {
		if e.Path == leaf {
			index = i
			if !e.Removable || e.AI == nil || e.AI.Kind != scan.AICache || e.AI.Action != scan.AIActionCleanup {
				t.Fatalf("cache leaf was not a cleanup candidate: %+v", e)
			}
			if !aiCanRecycle(e) || aiRebuildable(e) {
				t.Fatalf("cache leaf recycle flags were wrong: %+v", e)
			}
		}
	}
	if index < 0 {
		t.Fatalf("cache leaf was not listed: %+v", d.result.Entries)
	}
	if d.count != 0 || d.selected[index] {
		t.Fatal("cache leaf began selected")
	}
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("筛选清理状态"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("可清理"); err != nil {
		t.Fatal(err)
	}
	if d.count != 0 {
		t.Fatal("filtering cleanable cache leaves selected them")
	}
	if err := v.Click(aiSelectionLabel(d.result.Entries[index])); err != nil {
		t.Fatal(err)
	}
	if d.count != 1 || !d.selected[index] {
		t.Fatal("cache leaf could not be selected after review")
	}
}

func TestAIDetailSelectionRespectsWorkflowGuards(t *testing.T) {
	for _, guard := range []string{"busy", "stale", "canceled", "configuration"} {
		t.Run(guard, func(t *testing.T) {
			a, d := aiFixture()
			d.ai.availability = "可清理"
			d.ai.folderPath = d.result.Entries[0].Path
			d.ai.folderTool = d.result.Entries[0].AI.Tool
			d.filter()
			switch guard {
			case "busy":
				a.busy = true
			case "stale":
				d.stale = true
			case "canceled":
				d.result.Canceled = true
			case "configuration":
				a.configProblem = "fixture"
			}
			v := native.NewTester(a.view, 960, 680)
			state, ok := v.Access(aiSelectionLabel(d.result.Entries[1]))
			if !ok || !state.Disabled || d.count != 0 {
				t.Fatal("detail selection bypassed a workflow guard")
			}
		})
	}
}
