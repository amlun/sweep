package ui

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestCompactConfirmationsAreNarrowAndOpaque(t *testing.T) {
	assertOpaque := func(t *testing.T, v *native.Tester, title string) {
		t.Helper()
		box, ok := v.Find(title)
		if !ok {
			t.Fatalf("missing dialog title %q", title)
		}
		if box.X < 330 {
			t.Fatalf("dialog %q is still wide: title=%+v", title, box)
		}
		img := v.Image()
		x, y := int(box.X-8), int(box.Y+4)
		r, g, b, _ := img.At(x, y).RGBA()
		if r < 0xf000 || g < 0xf000 || b < 0xf000 {
			t.Fatalf("dialog %q is still translucent at %d,%d: %04x %04x %04x", title, x, y, r, g, b)
		}
	}

	a, d := cleanupFixture()
	d.selected[0] = true
	d.recount()
	a.recycle()
	v := native.NewTester(a.view, 1120, 760)
	v.SetVibrancy(true)
	v.Frame()
	if v.HasText("展开完整清单") {
		t.Fatalf("recycle confirmation still offers an item list: %v", v.Texts())
	}
	assertOpaque(t, v, "确认移入废纸篓")
	a.cancel()

	a.page = page(scan.Trash)
	td := a.pages[a.page]
	td.scanned = true
	td.result.Entries = manyConfirmationEntries()[:3]
	td.selected = []bool{true, true, true}
	td.recount()
	a.emptyTrash(false)
	v = native.NewTester(a.view, 1120, 760)
	v.SetVibrancy(true)
	v.Frame()
	if v.HasText("Cache-00") || v.HasText("展开完整清单") {
		t.Fatalf("permanent delete confirmation still lists items: %v", v.Texts())
	}
	if !v.HasText("无法恢复") {
		t.Fatal("permanent delete confirmation lost the existing detail")
	}
	assertOpaque(t, v, "确认永久删除")
}

func manyConfirmationEntries() []scan.Entry {
	var entries []scan.Entry
	for i := 0; i < 40; i++ {
		entries = append(entries, scan.Entry{Name: fmt.Sprintf("Cache-%02d", i), Path: fmt.Sprintf("/Users/demo/Library/Caches/com.example.application/Cache-%02d", i), Size: 30_000_000, Removable: true})
	}
	return entries
}

func TestConfirmationDismissalNeverExecutes(t *testing.T) {
	for _, action := range []string{"cancel", "escape", "outside", "task", "enter"} {
		t.Run(action, func(t *testing.T) {
			a, _ := cleanupFixture()
			executed := make(chan bool, 1)
			a.openConfirmation(recycleConfirmation(manyConfirmationEntries()), "等待清理确认", func(context.Context) { executed <- true })
			s := a.confirmation
			v := native.NewTester(a.view, 1120, 760)
			if !v.Focused("取消") {
				t.Fatal("cancel must receive initial focus")
			}
			select {
			case <-executed:
				t.Fatal("opening executed deletion")
			default:
			}
			switch action {
			case "cancel":
				if err := v.Click("取消"); err != nil {
					t.Fatal(err)
				}
			case "escape":
				v.Key(0, native.KeyEscape)
			case "outside":
				v.ClickAt(4, 4)
			case "task":
				a.cancel()
			case "enter":
				v.Key(0, native.KeyEnter)
			}
			if a.confirmation != nil || a.busy || s.ctx.Err() == nil {
				t.Fatal("dismissal did not release waiting state")
			}
			select {
			case <-executed:
				t.Fatal("dismissal executed deletion")
			default:
			}
		})
	}
}

func TestConfirmationSnapshotsAndDisclosesEverySelectedItem(t *testing.T) {
	a, d := cleanupFixture()
	entries := manyConfirmationEntries()
	d.result.Entries = entries
	d.selected = make([]bool, len(entries))
	for i := range d.selected {
		d.selected[i] = true
	}
	d.recount()
	done := make(chan []scan.Entry, 1)
	a.recycleItems = func(_ context.Context, items []scan.Entry) scan.RecycleReport {
		done <- items
		return scan.RecycleReport{}
	}
	a.recycle()
	s := a.confirmation
	if s == nil || len(s.options.Items) != 40 {
		t.Fatal("selection missing from panel")
	}
	for i, e := range entries {
		if s.options.Items[i].path != e.Path {
			t.Fatal("truncated target list")
		}
	}
	clear(d.selected)
	d.result.Entries = nil
	v := native.NewTester(a.view, 1120, 760)
	if v.HasText("Cache-00") || v.HasText("Cache-39") || v.HasText("展开完整清单") {
		t.Fatal("recycle confirmation still lists selected items")
	}
	if !v.HasText("移入废纸篓 40 项") {
		t.Fatal("recycle confirmation lost the selected count")
	}
	if err := v.Click("移入废纸篓"); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-done:
		if len(got) != 40 || got[39].Path != s.options.Items[39].path {
			t.Fatal("snapshot changed")
		}
	case <-time.After(time.Second):
		t.Fatal("confirm did not execute")
	}
	if a.confirmation != nil {
		t.Fatal("confirmed panel remains open")
	}
}

func TestUninstallConfirmationSnapshotsOnlyProcessableTargets(t *testing.T) {
	plan := apps.Plan{Groups: []apps.Group{{Application: scan.Entry{Name: "Editor", Path: "/Applications/Editor.app"}, Targets: []apps.Target{
		{Entry: scan.Entry{Path: "/Applications/Editor.app"}, Selected: true},
		{Entry: scan.Entry{Path: "/Users/demo/Library/Caches/editor"}, Selected: true},
		{Entry: scan.Entry{Path: "/protected"}, Selected: true, Protected: true},
		{Entry: scan.Entry{Path: "/unselected"}},
	}}}}
	snapshot := snapshotUninstallPlan(plan)
	plan.Groups[0].Targets[0].Selected = false
	options := uninstallConfirmation(snapshot)
	if len(options.Items) != 2 || options.Items[0].group != "/Applications/Editor.app" || !snapshot.Groups[0].Targets[0].Selected {
		t.Fatal("uninstall snapshot or target disclosure changed")
	}
}

func TestConfirmationAndCompactResultsManyLayouts(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			t.Run(fmt.Sprintf("%s-%d", appearance, size[0]), func(t *testing.T) {
				a, _ := cleanupFixture()
				a.config.Appearance = appearance
				entries := manyConfirmationEntries()
				a.openConfirmation(recycleConfirmation(entries), "等待清理确认", func(context.Context) {})
				v := native.NewTester(a.view, size[0], size[1])
				for _, label := range []string{"取消", "移入废纸篓"} {
					r, ok := v.Find(label)
					if !ok || r.Y+r.H > float32(size[1]) || r.X+r.W > float32(size[0]) {
						t.Fatalf("clipped confirmation button %s: %+v", label, r)
					}
				}
				save := func(name string) {
					if os.Getenv("SWEEP_CONFIRM_SNAPSHOT_DIR") == "" || appearance != "light" || size[0] != 1120 {
						return
					}
					f, err := os.Create(filepath.Join(os.Getenv("SWEEP_CONFIRM_SNAPSHOT_DIR"), name))
					if err != nil {
						t.Fatal(err)
					}
					defer f.Close()
					if err := png.Encode(f, v.Image()); err != nil {
						t.Fatal(err)
					}
				}
				save("confirm-many.png")
				a.cancel()
				var removed []string
				for _, e := range entries {
					removed = append(removed, e.Path)
				}
				a.operation = newOperationReview(a.page, "清理结果", "已回收", operationTargets(entries), removed, nil, false)
				v = native.NewTester(a.view, size[0], size[1])
				// A compact viewport must show at least ten successful rows.
				if !v.HasText("Cache-09") {
					t.Fatal("successful rows are not compact")
				}
				save("operation-many-compact.png")
			})
		}
	}
}

func TestConfirmationRechecksWaitingGuards(t *testing.T) {
	for _, guard := range []string{"busy", "directory", "config", "stale", "canceled", "navigation"} {
		t.Run(guard, func(t *testing.T) {
			a, d := cleanupFixture()
			done := make(chan bool, 1)
			a.openConfirmation(recycleConfirmation(d.result.Entries), "等待清理确认", func(context.Context) { done <- true })
			s := a.confirmation
			switch guard {
			case "busy":
				a.busy = false
			case "directory":
				a.choosingDirectory = true
			case "config":
				a.configProblem = "unreadable"
			case "stale":
				d.stale = true
			case "canceled":
				s.cancel()
			case "navigation":
				a.page = homePage
			}
			a.finishConfirmation(s, true)
			select {
			case <-done:
				t.Fatal("guard allowed execution")
			default:
			}
			if a.confirmation != nil || a.busy || a.cancel != nil {
				t.Fatal("waiting state retained")
			}
		})
	}
}

func TestTrashAndUninstallOpenWithoutExecuting(t *testing.T) {
	for _, flow := range []string{"trash-selected", "trash-all", "uninstall"} {
		t.Run(flow, func(t *testing.T) {
			a, _ := cleanupFixture()
			if flow == "uninstall" {
				a.page = page(scan.Applications)
				a.uninstall = &uninstallState{plan: apps.Plan{Groups: []apps.Group{{Application: scan.Entry{Name: "Editor", Path: "/Applications/Editor.app"}, Targets: []apps.Target{{Entry: scan.Entry{Name: "Editor", Path: "/Applications/Editor.app"}, Selected: true}}}}}}
				a.confirmUninstall()
			} else {
				a.page = page(scan.Trash)
				d := a.pages[a.page]
				d.scanned = true
				d.result.Entries = manyConfirmationEntries()
				d.selected = make([]bool, 40)
				d.selected[0] = true
				d.recount()
				a.emptyTrash(flow == "trash-all")
			}
			s := a.confirmation
			if s == nil || !a.busy || len(s.options.Items) == 0 {
				t.Fatal("did not enter confirmation phase")
			}
			if flow == "trash-all" && len(s.options.Items) != 40 {
				t.Fatal("all scope lost")
			}
			a.cancel()
			if s.ctx.Err() == nil || a.busy || a.operation != nil {
				t.Fatal("cancel did not stop waiting flow")
			}
		})
	}
}

func TestConfirmationEnterRequiresDestructiveButtonFocus(t *testing.T) {
	a, _ := cleanupFixture()
	done := make(chan bool, 1)
	a.openConfirmation(recycleConfirmation(manyConfirmationEntries()), "等待清理确认", func(context.Context) { done <- true })
	v := native.NewTester(a.view, 1120, 760)
	v.Key(0, native.KeyTab)
	if !v.Focused("移入废纸篓") {
		t.Fatal("destructive action is not reachable by Tab")
	}
	v.Key(0, native.KeyEnter)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("focused action did not confirm")
	}
}
