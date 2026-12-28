package ui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func TestNavigationAndIdleRendering(t *testing.T) {
	a := newApp("/Users/demo")
	a.disk = system.Disk{Total: 500_000_000_000, Available: 125_000_000_000}
	v := native.NewTester(a.view, 1120, 760)
	if !v.HasText("腾出空间") {
		t.Fatal("missing home heading")
	}
	for _, target := range []string{"日常清理", "大型文件", "设置", "概览"} {
		if err := v.Click(target); err != nil {
			t.Fatalf("navigate %s: %v", target, err)
		}
	}
	v.Advance(1000000000)
	if v.FramePending() {
		t.Fatal("idle UI should not continuously request frames")
	}
}

func TestSmartAndDeepCleanupUseDistinctNativeIcons(t *testing.T) {
	var smart, deep string
	for _, destination := range destinations {
		switch destination.id {
		case page(scan.Smart):
			smart = destination.symbol
		case page(scan.Deep):
			deep = destination.symbol
		}
	}
	if smart == "" || deep == "" || smart == deep || icons[smart] == nil || icons[deep] == nil {
		t.Fatalf("cleanup destinations must have distinct native icons: smart=%q deep=%q", smart, deep)
	}
	a := newApp("/Users/demo")
	v := native.NewTester(a.view, 960, 680)
	for _, label := range []string{"日常清理", "空间整理"} {
		if _, ok := v.Find(label); !ok {
			t.Fatalf("cleanup destination missing from sidebar: %s", label)
		}
	}
}

func TestCleanupPageDescriptionsSetDifferentExpectations(t *testing.T) {
	smart := initialDescription(page(scan.Smart))
	deep := initialDescription(page(scan.Deep))
	if !strings.Contains(smart, "常用缓存") {
		t.Fatalf("daily cleanup description does not explain its scope: %q", smart)
	}
	for _, detail := range []string{"开发缓存", "项目产物", "安装包"} {
		if !strings.Contains(deep, detail) {
			t.Fatalf("space review description is missing %q: %q", detail, deep)
		}
	}
}

func TestFilteredSelectionOnlySelectsVisibleItems(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = page(scan.Smart)
	d := a.pages[a.page]
	d.scanned = true
	d.result.Entries = []scan.Entry{
		{Path: "/Users/demo/Library/Caches/Alpha", Name: "Alpha", Category: "应用缓存", Size: 100, Removable: true},
		{Path: "/Users/demo/Library/Logs/Beta", Name: "Beta", Category: "日志文件", Size: 200, Removable: true},
	}
	d.selected = make([]bool, 2)
	d.category = "日志文件"
	d.filter()
	v := native.NewTester(a.view, 1120, 760)
	if err := v.Click("全选"); err != nil {
		t.Fatal(err)
	}
	if d.count != 1 || d.bytes != 200 || d.selected[0] || !d.selected[1] {
		t.Fatalf("selection escaped filter: %+v", d)
	}
	if err := v.Click("取消选择"); err != nil {
		t.Fatal(err)
	}
	if d.count != 0 {
		t.Fatal("selection not cleared")
	}
}

func TestDesignSnapshots(t *testing.T) {
	dir := os.Getenv("SWEEP_SNAPSHOT_DIR")
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{960, 1120} {
			height := 760
			if width == 960 {
				height = 680
			}
			a := newApp("/Users/demo")
			a.config.Appearance = appearance
			a.disk = system.Disk{Total: 500_000_000_000, Available: 125_000_000_000}
			v := native.NewTester(a.view, width, height)
			v.Advance(time.Second)
			if !v.HasText("开始扫描") || !v.HasText("本机存储") {
				t.Fatal("missing primary action")
			}
			if dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(dir, fmt.Sprintf("overview-%s-%d.png", appearance, width))
				f, err := os.Create(path)
				if err != nil {
					t.Fatal(err)
				}
				err = png.Encode(f, v.Image())
				f.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, state := range []string{"settings", "results", "empty"} {
				a.page = settingsPage
				if state != "settings" {
					a.page = page(scan.Smart)
					d := a.pages[a.page]
					d.scanned = state == "results"
					d.result.Entries = []scan.Entry{
						{Path: "/Users/demo/Library/Caches/com.example.editor", Name: "com.example.editor", Category: "应用缓存", Size: 325000000, Removable: true, Directory: true},
						{Path: "/Users/demo/Library/Logs/build.log", Name: "build.log", Category: "日志文件", Size: 18000000, Removable: true},
					}
					d.selected = make([]bool, 2)
					d.filter()
				}
				v.Frame()
				v.Advance(time.Second)
				if state == "empty" && !v.HasText("常用缓存、日志和构建缓存") {
					t.Fatal("daily cleanup description is missing")
				}
				if state == "results" {
					if r, ok := v.Find("移入废纸篓…"); !ok || r.Y+r.H > float32(height) {
						t.Fatal("result action outside window")
					}
					if !v.HasText("可清理") || !v.HasText("常用缓存、日志和构建缓存") {
						t.Fatal("daily cleanup results lost their summary labels")
					}
				}
				if dir != "" {
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%s-%d.png", state, appearance, width)))
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(f, v.Image())
					f.Close()
					if err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	if dir == "" {
		return
	}
	write := func(name string, a *app) {
		t.Helper()
		a.config.Appearance = "dark"
		v := native.NewTester(a.view, 1120, 760)
		v.Advance(time.Second)
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, v.Image()); err != nil {
			f.Close()
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}

	ai, _ := aiFixture()
	write("ai-development-dark-1120.png", ai)

	deep := newApp("/Users/demo")
	deep.page = page(scan.Deep)
	deepData := deep.pages[deep.page]
	deepData.scanned = true
	deepData.result.Entries = []scan.Entry{
		{Path: "/Users/demo/Library/Caches/go-build", Name: "go-build", Category: "开发缓存", Size: 840_000_000, Removable: true, Directory: true},
		{Path: "/Users/demo/Projects/demo/target", Name: "target", Category: "项目产物", Size: 1_400_000_000, Removable: true, Directory: true},
		{Path: "/Users/demo/Downloads/tool.dmg", Name: "tool.dmg", Category: "安装包", Size: 280_000_000, Removable: true},
	}
	deepData.selected = make([]bool, len(deepData.result.Entries))
	deepData.filter()
	write("space-organize-dark-1120.png", deep)

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		folder string
		name   string
		size   int64
	}{
		{"Projects", "Source trees", 8_600_000},
		{"Downloads", "Installers", 4_200_000},
		{"Movies", "Exports", 12_800_000},
		{"Pictures", "Originals", 6_100_000},
		{"Library", "Application caches", 3_700_000},
	} {
		path := filepath.Join(root, item.folder, item.name, "sample.bin")
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		chunk := make([]byte, 64*1024)
		for i := range chunk {
			chunk[i] = byte((i*31 + 17) % 251)
		}
		for written := int64(0); written < item.size; {
			n := int64(len(chunk))
			if item.size-written < n {
				n = item.size - written
			}
			if _, err := f.Write(chunk[:n]); err != nil {
				f.Close()
				t.Fatal(err)
			}
			written += n
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	space := newApp(root)
	space.page = page(scan.Space)
	spaceData := space.pages[space.page]
	spaceData.scope, spaceData.scopeRoot = root, root
	spaceResult := scan.Run(t.Context(), scan.Options{Mode: scan.Space, Scope: root}, nil)
	if !space.acceptSpaceResult(spaceData, spaceResult, time.Now()) {
		t.Fatal("website space snapshot could not be built")
	}
	spaceView := native.NewTester(space.view, 1120, 760)
	if !spaceView.HasText("个人目录") {
		t.Fatal("space analysis home heading is unclear")
	}
	write("space-analysis-dark-1120.png", space)
}
