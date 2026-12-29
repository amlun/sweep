package ui

import (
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

func TestApplicationCacheAndUninstallReview(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{960, 1120} {
			a := newApp("/Users/demo")
			a.config.Appearance = appearance
			a.page = page(scan.Applications)
			d := a.pages[a.page]
			d.scanned, d.cached = true, true
			d.scannedAt = time.Date(2026, 11, 12, 10, 30, 0, 0, time.Local)
			d.result.Entries = []scan.Entry{{Path: "/Applications/Editor.app", Name: "编辑器", BundleID: "com.example.editor", Version: "1.2.3", Size: 123000000, Removable: true, Directory: true, Category: "应用程序"}}
			a.appRunning = map[string]bool{d.result.Entries[0].Path: true}
			d.selected = make([]bool, 1)
			d.query = "编辑器"
			d.filter()
			if len(d.visible) != 1 {
				t.Fatal("display name search failed")
			}
			v := native.NewTester(a.view, width, 680)
			if !v.HasText("缓存于 11-12 10:30") || !v.HasText("刷新列表") || !v.HasText("卸载…") {
				t.Fatal("missing cached application actions")
			}
			if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("applications-%s-%d.png", appearance, width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, v.Image())
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			assertStableName := func() {
				t.Helper()
				runningRect, ok := v.Find("编辑器")
				if !ok {
					t.Fatal("application name missing")
				}
				a.appRunning = nil
				v.Frame()
				idleRect, ok := v.Find("编辑器")
				if !ok || idleRect.X != runningRect.X {
					t.Fatal("running dot shifts application name")
				}
				a.appRunning = map[string]bool{d.result.Entries[0].Path: true}
				v.Frame()
			}
			assertStableName()
			if err := v.Click("全选"); err != nil {
				t.Fatal(err)
			}
			if d.count != 1 {
				t.Fatal("cached application cannot be selected")
			}
			app := d.result.Entries[0]
			a.uninstall = &uninstallState{plan: apps.Plan{Groups: []apps.Group{{Application: app, Targets: []apps.Target{
				{Entry: app, Selected: true},
				{Entry: scan.Entry{Path: "/Users/demo/Library/Caches/com.example.editor", Category: "应用缓存", Size: 24000000}, Selected: true},
				{Entry: scan.Entry{Path: "/Users/demo/Library/Application Support/com.example.editor", Category: "支持文件 · 可能含个人数据", Size: 8000000}, Personal: true},
			}}}}, rows: []uninstallRow{{group: 0, heading: true}, {group: 0, target: 0}, {group: 0, target: 1}, {group: 0, target: 2}}}
			v.Frame()
			assertStableName()
			if r, ok := v.Find("支持文件 · 可能含个人数据 · ~/Library/Application Support/com.example.editor"); !ok || r.W <= 0 || r.H <= 0 || r.Y+r.H > 680 {
				t.Fatal("related support file is not visible")
			}
			if a.uninstall.plan.Groups[0].Targets[2].Selected {
				t.Fatal("personal data was selected by default")
			}
			if r, ok := v.Find("确认卸载…"); !ok || r.Y+r.H > 680 {
				t.Fatal("uninstall action outside window")
			}
			if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("uninstall-%s-%d.png", appearance, width)))
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, v.Image())
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := v.Click("返回"); err != nil {
				t.Fatal(err)
			}
			if a.uninstall != nil || !d.selected[0] {
				t.Fatal("return lost application selection")
			}
		}
	}
}

func TestUninstallReviewShowsEveryGroupWarning(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = page(scan.Applications)
	app := scan.Entry{Path: "/Applications/Editor.app", Name: "编辑器", Size: 123_000_000, Removable: true, Directory: true, Category: "应用程序"}
	warnings := []string{
		"无法确认唯一副本，关联文件保留：副本路径过长",
		"注销或重启后停止",
		"Homebrew cask：editor，不改安装记录",
		"还有系统级启动项",
		"还有系统级辅助工具",
	}
	a.uninstall = &uninstallState{plan: apps.Plan{Groups: []apps.Group{{
		Application: app,
		Targets:     []apps.Target{{Entry: app, Selected: true}},
		Warnings:    warnings,
	}}}, rows: []uninstallRow{{group: 0, heading: true}, {group: 0, target: 0}}}
	v := native.NewTester(a.view, 960, 680)
	for _, warning := range warnings {
		if !v.HasText(warning) {
			t.Fatalf("uninstall warning %q is not visible: %v", warning, v.Texts())
		}
	}
}
