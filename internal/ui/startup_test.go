package ui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/startup"
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func startupFixture() (*app, *pageData) {
	a := newApp("/Users/demo")
	a.page = page(scan.Startup)
	d := a.pages[a.page]
	d.scanned = true
	d.result.Entries = []scan.Entry{
		{Path: "/Library/LaunchDaemons/com.example.backup.plist", Name: "com.example.backup.plist", Size: 987654, Note: "定时备份"},
		{Path: "/Users/demo/Library/LaunchAgents/com.example.Zebra.plist", Name: "com.example.Zebra.plist", Size: 876543},
		{Path: "/Library/LaunchAgents/com.example.helper.plist", Name: "com.example.helper.plist", Size: 765432},
		{Path: "/Users/demo/Library/LaunchAgents/com.example.alpha.plist", Name: "com.example.alpha.plist", Size: 654321},
	}
	for i := range d.result.Entries {
		d.result.Entries[i].Root = filepath.Dir(d.result.Entries[i].Path)
		// Even an unexpected removable flag must not expose selection controls.
		d.result.Entries[i].Removable = true
	}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	a.startupItems = make(map[string]startup.Item)
	for _, e := range d.result.Entries {
		a.startupItems[e.Path] = startup.Item{Label: strings.TrimSuffix(e.Name, ".plist"), Known: true, Enabled: true, Mutable: filepath.Dir(e.Path) == filepath.Join(a.home, "Library/LaunchAgents")}
	}
	return a, d
}

func TestStartupLocationsAndGrouping(t *testing.T) {
	home := "/Users/demo"
	for _, tc := range []struct {
		path, root, directory, label string
		order                        int
	}{
		{home + "/Library/LaunchAgents/a.plist", "", home + "/Library/LaunchAgents", "用户启动项", 0},
		{"/Library/LaunchAgents/a.plist", "", "/Library/LaunchAgents", "系统启动项", 1},
		{"/Library/LaunchDaemons/a.plist", "", "/Library/LaunchDaemons", "系统守护进程", 2},
		{"/other/LaunchAgents/a.plist", "/Library/LaunchAgents", "/other/LaunchAgents", "/other/LaunchAgents", 3},
		{"", "/Library/LaunchAgents", "/Library/LaunchAgents", "系统启动项", 1},
	} {
		dir, label, order := startupLocation(home, scan.Entry{Path: tc.path, Root: tc.root})
		if dir != tc.directory || label != tc.label || order != tc.order {
			t.Fatalf("classification %q: %q %q %d", tc.path, dir, label, order)
		}
	}
	a, d := startupFixture()
	d.result.Entries = append(d.result.Entries, scan.Entry{Path: "/other/example.plist", Name: "example.plist"})
	d.filter()
	d.prepareStartup(a.home)
	var labels []string
	var indices []int
	for _, row := range d.startupRows {
		if row.entry < 0 {
			labels = append(labels, row.label)
		} else {
			indices = append(indices, row.entry)
		}
	}
	if !reflect.DeepEqual(labels, []string{"用户启动项", "系统启动项", "系统守护进程", "/other"}) || !reflect.DeepEqual(indices, []int{3, 1, 2, 0, 4}) {
		t.Fatalf("group order: %v %v", labels, indices)
	}
	// Search applies before grouping and updates section counts.
	d.query = "com.example"
	d.filter()
	d.prepareStartup(a.home)
	if len(d.startupRows) != 7 || d.startupRows[0].count != 2 {
		t.Fatalf("filtered groups: %+v", d.startupRows)
	}
	d.query = "LaunchAgents"
	d.filter()
	d.prepareStartup(a.home)
	if len(d.startupRows) != 5 || d.startupRows[0].label != "用户启动项" || d.startupRows[0].count != 2 || d.startupRows[3].label != "系统启动项" || d.startupRows[3].count != 1 {
		t.Fatalf("search across groups: %+v", d.startupRows)
	}
	d.query = "helper"
	d.filter()
	d.prepareStartup(a.home)
	if len(d.startupRows) != 2 || d.startupRows[0].label != "系统启动项" || d.startupRows[0].count != 1 || d.startupRows[1].entry != 2 {
		t.Fatalf("single group search: %+v", d.startupRows)
	}
}

func TestDesignSnapshotsStartup(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, glass := range []bool{false, true} {
			for _, size := range [][2]int{{960, 680}, {1120, 760}} {
				t.Run(fmt.Sprintf("%s-glass-%t-%d", appearance, glass, size[0]), func(t *testing.T) {
					a, d := startupFixture()
					a.config.Appearance = appearance
					v := native.NewTester(a.view, size[0], size[1])
					v.SetVibrancy(glass)
					v.Frame()
					labels := []string{"用户启动项", "系统启动项", "系统守护进程", "2 项", "1 项", "打开所在文件", "管理登录项…", "定时备份", "只读"}
					for _, e := range d.result.Entries {
						title := strings.TrimSuffix(e.Name, ".plist")
						labels = append(labels, title, displayPath(e.Path, a.home), "启用 "+title)
					}
					for _, label := range labels {
						r, ok := v.Find(label)
						if !ok || r.W <= 0 || r.H <= 0 || r.X < 192 || r.Y < 0 || r.X+r.W > float32(size[0]) || r.Y+r.H > float32(size[1]) {
							t.Fatalf("startup content %q clipped: %+v", label, r)
						}
					}
					for _, text := range v.Texts() {
						if strings.HasPrefix(text, "选择 ") || text == "全选" || text == "取消选择" || text == "移入废纸篓…" {
							t.Fatalf("startup exposes selection: %q", text)
						}
						for _, e := range d.result.Entries {
							if text == system.Bytes(e.Size) {
								t.Fatalf("startup shows file size: %q", text)
							}
						}
					}
					keys := make(map[any]bool)
					for i := range d.startupRows {
						key := d.list.Key(i)
						if keys[key] {
							t.Fatalf("duplicate key: %v", key)
						}
						keys[key] = true
					}
					if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
						if err := os.MkdirAll(dir, 0700); err != nil {
							t.Fatal(err)
						}
						f, err := os.Create(filepath.Join(dir, fmt.Sprintf("startup-%s-glass-%t-%d.png", appearance, glass, size[0])))
						if err != nil {
							t.Fatal(err)
						}
						err = png.Encode(f, v.Image())
						closeErr := f.Close()
						if err != nil {
							t.Fatal(err)
						}
						if closeErr != nil {
							t.Fatal(closeErr)
						}
					}
					d.query = "no-such-startup-item"
					d.filter()
					v.Frame()
					if !v.HasText("没有匹配项目") || !v.HasText("清除搜索") || !v.HasText("管理登录项…") {
						t.Fatal("missing empty search controls")
					}
					if err := v.Click("清除搜索"); err != nil {
						t.Fatal(err)
					}
					if !v.HasText("用户启动项") {
						t.Fatal("clear search did not restore sections")
					}
					d.scanned = false
					v.Frame()
					if !v.HasText("准备扫描") {
						t.Fatal("unscanned empty state changed")
					}
				})
			}
		}
	}
}

func TestStartupUnknownStateHidesSwitch(t *testing.T) {
	a, d := startupFixture()
	a.startupItems = nil
	v := native.NewTester(a.view, 960, 680)
	for _, e := range d.result.Entries {
		if _, ok := v.Find("启用 " + strings.TrimSuffix(e.Name, ".plist")); ok {
			t.Fatal("unknown state shows switch")
		}
	}
	if _, ok := v.Find("打开所在文件"); !ok || !v.HasText("管理登录项…") || v.HasText("定位") {
		t.Fatal("missing actions")
	}
}

func TestStartupSystemSwitchUnavailable(t *testing.T) {
	a, d := startupFixture()
	v := native.NewTester(a.view, 960, 680)
	v.Frame()
	user := "启用 com.example.alpha"
	system := "启用 com.example.helper"
	if !v.HasText(user) || !v.HasText(system) {
		t.Fatal("missing switches")
	}
	if err := v.Click(system); err == nil {
		if a.startupPending {
			t.Fatal("system switch started a mutation")
		}
	}
	if a.startupItems[d.result.Entries[2].Path].Mutable {
		t.Fatal("system agent marked mutable")
	}
	if !a.startupItems[d.result.Entries[3].Path].Mutable {
		t.Fatal("user agent not mutable")
	}
}
