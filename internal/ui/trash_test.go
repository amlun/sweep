package ui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestTrashConfirmationIsExplicitAndDefaultsToCancel(t *testing.T) {
	entries := []scan.Entry{{Name: "old", Path: "/Users/demo/.Trash/old", Size: 100}}
	for _, all := range []bool{false, true} {
		options := trashConfirmation(entries, all)
		if options.DefaultButton != 0 || options.CancelButton != 0 || options.Buttons[0] != "取消" || options.Buttons[1] != "永久删除" || len(options.DestructiveButtons) != 1 || options.DestructiveButtons[0] != 1 {
			t.Fatal("unsafe confirmation defaults")
		}
		if !strings.Contains(options.Detail, "无法恢复") || (len(options.Items) != 1 || options.Items[0].path != entries[0].Path) || !strings.Contains(options.Message, "1 项") {
			t.Fatal("missing deletion disclosure", options)
		}
		if all && !strings.Contains(options.Message, "本次扫描的全部") {
			t.Fatal("all scope not explicit")
		}
	}
}

func TestEmptyAllRequiresCompleteUnfilteredScan(t *testing.T) {
	base := pageData{scanned: true, result: scan.Result{Entries: []scan.Entry{{Name: "old"}}}}
	if !canEmptyAll(&base) {
		t.Fatal("complete scan cannot be cleared")
	}
	for _, kind := range []string{"query", "category", "skipped", "canceled", "stale", "truncated", "unscanned", "empty"} {
		d := base
		switch kind {
		case "query":
			d.query = "old"
		case "category":
			d.category = "filter"
		case "skipped":
			d.result.Skipped = 1
		case "canceled":
			d.result.Canceled = true
		case "stale":
			d.stale = true
		case "truncated":
			d.result.Truncated = true
		case "unscanned":
			d.scanned = false
		case "empty":
			d.result.Entries = nil
		}
		if canEmptyAll(&d) {
			t.Fatalf("unsafe all cleanup enabled for %s", kind)
		}
	}
}

func TestTrashPermissionHelpOnlyForPermissionFailures(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = page(scan.Trash)
	d := a.pages[a.page]
	d.scanned = true
	d.result = scan.Result{Skipped: 1, PermissionDenied: true, Warnings: []string{"open .Trash: operation not permitted"}}
	v := native.NewTester(a.view, 960, 680)
	if !v.HasText("需要废纸篓访问权限") || !v.HasText("打开权限设置") {
		t.Fatal("missing actionable permission help")
	}
	if r, ok := v.Find("打开权限设置"); !ok || r.X+r.W > 960 || r.Y+r.H > 680 {
		t.Fatal("permission action outside window")
	}
	d.result.PermissionDenied = false
	v.Frame()
	if v.HasText("打开权限设置") {
		t.Fatal("unrelated error requested full disk access")
	}
}

func TestTrashPageSnapshotsAndSelection(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{960, 1120} {
			a := newApp("/Users/demo")
			a.page = page(scan.Trash)
			a.config.Appearance = appearance
			d := a.pages[a.page]
			d.scanned = true
			d.result.Entries = []scan.Entry{{Name: "旧安装包.dmg", Path: "/Users/demo/.Trash/旧安装包.dmg", Category: "废纸篓", Size: 460000000, Removable: true}, {Name: "旧项目", Path: "/Users/demo/.Trash/旧项目", Category: "废纸篓", Size: 1200000000, Directory: true, Removable: true}}
			d.selected = make([]bool, 2)
			d.filter()
			v := native.NewTester(a.view, width, 680)
			if !v.HasText("当前用户废纸篓") || v.HasText("移入废纸篓…") {
				t.Fatal("trash action appears recoverable")
			}
			if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" && appearance == "light" && width == 1120 {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(filepath.Join(dir, "trash-unselected-light-1120.png"))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, v.Image())
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := v.Click("全选"); err != nil {
				t.Fatal(err)
			}
			if d.count != 2 || d.bytes != 1660000000 {
				t.Fatal("trash selection failed")
			}
			for _, label := range []string{"废纸篓", "状态监控", "设置", "永久删除所选…", "清理全部…"} {
				r, ok := v.Find(label)
				if !ok || r.Y+r.H > 680 || r.X+r.W > float32(width) {
					t.Fatalf("%s outside window: %+v", label, r)
				}
			}
			if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("trash-%s-%d.png", appearance, width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, v.Image())
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := v.Click("取消选择"); err != nil {
				t.Fatal(err)
			}
			if d.count != 0 {
				t.Fatal("trash selection not cleared")
			}
			d.result = scan.Result{}
			d.selected = nil
			d.filter()
			v.Frame()
			if !v.HasText("废纸篓为空") {
				t.Fatal("missing trash empty state")
			}
		}
	}
}
