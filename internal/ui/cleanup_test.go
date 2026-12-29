package ui

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"

	native "github.com/egoist/mygo/ui"
)

func cleanupFixture() (*app, *pageData) {
	a := newApp("/Users/demo")
	a.page = page(scan.Deep)
	d := a.pages[a.page]
	d.scanned = true
	d.result.Entries = []scan.Entry{
		{Path: a.home + "/Library/Caches/com.example.editor", Name: "Editor", Category: "应用缓存", Size: 325_000_000, Removable: true, Directory: true, RuleName: "用户应用缓存", RuleVersion: "2026.11.13.1"},
		{Path: a.home + "/Library/Caches/com.example.browser", Name: "Browser", Category: "应用缓存", Size: 615_000_000, Removable: true, Directory: true},
		{Path: a.home + "/Library/Logs/build.log", Name: "build.log", Category: "日志文件", Size: 18_000_000, Removable: true},
		{Path: a.home + "/.npm/_cacache/old", Name: "npm", Category: "开发缓存", Size: 340_000_000, Removable: true, Directory: true},
		{Path: a.home + "/Downloads/Editor.dmg", Name: "Editor.dmg", Category: "安装包", Size: 120_000_000, Removable: true},
	}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	return a, d
}

func TestRecycleRefreshesTheCurrentResults(t *testing.T) {
	a, d := cleanupFixture()
	smart := a.pages[page(scan.Smart)]
	smart.scanned = true
	editor, browser := d.result.Entries[0].Path, d.result.Entries[1].Path
	d.selected[0], d.selected[1] = true, true
	d.recount()
	a.recycled(d, scan.RecycleReport{Moved: 1, Removed: []string{editor}, Bytes: 325_000_000, Failed: []string{browser + "：Browser 运行中，已保留"}})
	for _, e := range d.result.Entries {
		if e.Path == editor {
			t.Fatal("moved entry is still listed")
		}
	}
	// Running failures stay retryable: page stays fresh and the failed item keeps selection.
	if len(d.result.Entries) != 4 || d.needsRescan() || d.count != 1 || !d.selected[0] || !smart.stale {
		t.Fatalf("current results not refreshed in place: entries=%d stale=%v count=%d selected=%v smartStale=%v", len(d.result.Entries), d.stale, d.count, d.selected, smart.stale)
	}
	if strings.Count(a.message, "重新扫描") > 0 || !strings.Contains(a.message, "已移入废纸篓 1 项") || !strings.Contains(a.message, "运行中 1") {
		t.Fatalf("outcome message: %q", a.message)
	}
}

func TestRecycleMarksStaleWhenSnapshotMustRefresh(t *testing.T) {
	a, d := cleanupFixture()
	editor, browser := d.result.Entries[0].Path, d.result.Entries[1].Path
	d.selected[0], d.selected[1] = true, true
	d.recount()
	a.recycled(d, scan.RecycleReport{Moved: 1, Removed: []string{editor}, Bytes: 325_000_000, Failed: []string{browser + "：文件已变化，重新扫描"}})
	if !d.needsRescan() || d.count != 0 || strings.Count(a.message, "重新扫描") == 0 {
		t.Fatalf("changed snapshots should block cleanup until rescan: stale=%v count=%d msg=%q", d.stale, d.count, a.message)
	}
}

func TestCleanupCountsSeparateKeptEntries(t *testing.T) {
	a, d := cleanupFixture()
	d.result.Entries = append(d.result.Entries,
		scan.Entry{Path: a.home + "/Library/Caches/go-build", Name: "go-build", Category: "开发缓存", Size: 8_300, Directory: true, Note: "go 运行中，已保留"},
		scan.Entry{Path: a.home + "/.cache/uv", Name: "uv", Category: "日志文件", Size: 96, Directory: true, Note: "无法确认 uv 是否在运行，已保留"},
	)
	d.result.Entries = append(d.result.Entries, scan.Entry{Path: a.home + "/.cargo/registry/cache", Name: "cache", Category: "构建产物", Size: 64, Directory: true, Note: "cargo 运行中，已保留"})
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	d.cleanup.dirty = true
	v := native.NewTester(a.view, 960, 680)
	for _, want := range []string{"建议清理", "建议 5 项 · 不建议清理 3 项", "不建议清理", "cargo 运行中"} {
		if !v.HasText(want) {
			t.Fatalf("missing %q in %v", want, v.Texts())
		}
	}
	if v.HasText("可清理 5 项 · 保留 3 项") || v.HasText(" / ") || v.HasText("建议清理 · 1 项") {
		t.Fatalf("list still repeats the old nested labels: %v", v.Texts())
	}
	if v.HasText("8 个项目") {
		t.Fatal("footer repeated a count that mixes kept and cleanable entries")
	}
	if !v.HasText("cargo 运行中") || v.HasText("64 B") {
		t.Fatalf("kept entry hides its reason or shows a directory node size: %v", v.Texts())
	}
	d.result.Entries = d.result.Entries[5:]
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	d.cleanup.dirty = true
	v = native.NewTester(a.view, 960, 680)
	if state, ok := v.Access("全选"); !ok || !state.Disabled {
		t.Fatalf("select-all offered with nothing cleanable: %+v", state)
	}
}

func TestCleanupGroupSelectionAndDisclosure(t *testing.T) {
	a, d := cleanupFixture()
	v := native.NewTester(a.view, 960, 680)
	if d.count != 0 || !v.HasText("Editor") || !v.HasText("Browser") {
		t.Fatal("cleanup should start expanded and unselected")
	}
	if err := v.Click("选择建议清理"); err != nil {
		t.Fatal(err)
	}
	if d.count != 5 || d.bytes != 1_418_000_000 {
		t.Fatalf("suggested section did not select its items: count=%d bytes=%d", d.count, d.bytes)
	}
	if !v.HasText("Editor") || !v.HasText("Browser") {
		t.Fatal("expanded section did not show its entries")
	}
	if err := v.Click("选择 Editor"); err != nil {
		t.Fatal(err)
	}
	state, ok := v.Access("选择建议清理")
	if !ok || !state.Mixed || d.count != 4 || d.bytes != 1_093_000_000 {
		t.Fatalf("section did not become partly selected: %+v count=%d bytes=%d", state, d.count, d.bytes)
	}
	if err := v.Click("选择建议清理"); err != nil {
		t.Fatal(err)
	}
	state, _ = v.Access("选择建议清理")
	if !state.Checked || state.Mixed || d.count != 5 {
		t.Fatal("clicking mixed section did not select all suggested items")
	}
	if err := v.Click("展开建议清理"); err != nil {
		t.Fatal(err)
	}
	if d.count != 5 || v.HasText("Browser") {
		t.Fatal("collapsing changed selection or left child rows visible")
	}
	d.stale = true
	v.Frame()
	if state, _ := v.Access("选择建议清理"); !state.Disabled {
		t.Fatal("stale section still accepts cleanup selections")
	}
}

func TestCleanupSearchKeepsSelectionScopeAndExpansion(t *testing.T) {
	a, d := cleanupFixture()
	v := native.NewTester(a.view, 1120, 760)
	if err := v.Click("选择 build.log"); err != nil {
		t.Fatal(err)
	}
	if err := v.Click("搜索扫描结果"); err != nil {
		t.Fatal(err)
	}
	v.Type("Browser")
	if !v.HasText("Browser") || !v.HasText("已选 1 项 · 筛选外 1 项") {
		t.Fatal("search did not reveal matches and account for hidden selection")
	}
	if err := v.Click("选择建议清理"); err != nil {
		t.Fatal(err)
	}
	if d.selected[0] || !d.selected[1] || !d.selected[2] || d.count != 2 {
		t.Fatal("filtered section selection included a hidden sibling or lost prior selection")
	}
	if err := v.Click("展开建议清理"); err != nil {
		t.Fatal(err)
	}
	if v.HasText("Browser") {
		t.Fatal("cannot collapse search results")
	}
	d.query = ""
	d.filter()
	v.Frame()
	if !v.HasText("Browser") || d.count != 2 {
		t.Fatal("clearing search hid default expanded entries or changed selection")
	}
	d.query = "no-such-result"
	d.filter()
	v.Frame()
	if !v.HasText("没有匹配项目") || !v.HasText("清除搜索") || !v.HasText("已选 2 项 · 筛选外 2 项") {
		t.Fatal("empty filter hid selected candidates without explaining them")
	}
	if err := v.Click("清除搜索"); err != nil {
		t.Fatal(err)
	}
	if d.query != "" || !v.HasText("Browser") || d.count != 2 {
		t.Fatal("clearing search did not restore cleanup results or keep selection")
	}
}

func TestCleanupGroupingHandlesCustomCategoriesAndReadOnlyEntries(t *testing.T) {
	a, d := cleanupFixture()
	d.result.Entries = append(d.result.Entries,
		scan.Entry{Path: a.home + "/custom", Name: "Custom", Category: "自定义缓存", Size: 10, Removable: true},
		scan.Entry{Path: a.home + "/keep", Name: "Keep", Category: "自定义缓存", Size: 50},
		scan.Entry{Path: a.home + "/unknown", Name: "Unknown", Size: 20, Removable: true})
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	d.prepareCleanup()
	for _, group := range d.cleanup.groups {
		a.selectCleanupGroup(d, group, true)
	}
	d.prepareCleanup()
	if d.selected[6] || d.count != 7 || d.bytes != 1_418_000_030 || d.cleanup.candidateBytes != d.bytes {
		t.Fatalf("read-only candidate was selectable or counts disagree: count=%d bytes=%d", d.count, d.bytes)
	}
}

func TestCleanupLargeGroupRemainsVirtualAndIdle(t *testing.T) {
	a, d := cleanupFixture()
	d.result.Entries = make([]scan.Entry, 20000)
	for i := range d.result.Entries {
		d.result.Entries[i] = scan.Entry{Path: fmt.Sprintf("%s/Library/Caches/%05d", a.home, i), Name: fmt.Sprintf("cache-%05d", i), Category: "应用缓存", Removable: true, Size: 100}
	}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	v := native.NewTester(a.view, 960, 680)
	visibleChecks := 0
	for _, node := range v.AccessAll() {
		if strings.HasPrefix(node.Name, "选择 cache-") {
			visibleChecks++
		}
	}
	if visibleChecks == 0 || visibleChecks > 60 {
		t.Fatalf("large group is not rendering a bounded viewport: %d checks", visibleChecks)
	}
	v.Advance(time.Second)
	if v.FramePending() {
		t.Fatal("idle results continuously request frames")
	}
}

func TestCleanupReviewSnapshots(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{960, 1120} {
			for _, expanded := range []bool{false, true} {
				a, d := cleanupFixture()
				a.config.Appearance = appearance
				d.selected[0] = true
				d.selected[3] = true
				d.recount()
				if !expanded {
					d.cleanup.collapsed = map[string]bool{"0": true}
				}
				v := native.NewTester(a.view, width, 680)
				for _, label := range []string{"搜索扫描结果", "移入废纸篓…", "选择建议清理"} {
					r, ok := v.Find(label)
					if !ok || r.X < 220 || r.X+r.W > float32(width)-28 || r.Y+r.H > 680 {
						t.Fatalf("%s leaves the result area: %+v", label, r)
					}
				}
				if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("cleanup-%s-%d-expanded-%t.png", appearance, width, expanded)))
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
}

func TestCursorCompileCachesStartUnchecked(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"Library/Caches/cursor-compile-cache", "Library/Application Support/Cursor/molten/compile-cache"} {
		root := filepath.Join(home, dir)
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "entry"), []byte("cache"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, mode := range []scan.Mode{scan.Smart, scan.Deep} {
		a := newApp(home)
		a.page = page(mode)
		d := a.pages[a.page]
		d.scanned = true
		d.result = scan.Run(t.Context(), scan.Options{
			Mode: mode, Home: home, Now: time.Now().AddDate(0, 0, 30),
			Process:  func(context.Context, []string) (bool, bool, error) { return false, true, nil },
			OpenFile: func(context.Context, string) (bool, bool, error) { return false, true, nil },
		}, nil)
		d.selected = make([]bool, len(d.result.Entries))
		d.filter()
		v := native.NewTester(a.view, 960, 680)
		for _, name := range []string{"cursor-compile-cache", "compile-cache"} {
			if state, ok := v.Access("选择 " + name); !ok || state.Checked || d.count != 0 {
				t.Fatalf("%s: expected unchecked %s: %+v", mode, name, state)
			}
		}
	}
}

func TestCleanupSectionControlsUseTheCurrentLanguage(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	i18n.Set(i18n.English)
	a, _ := cleanupFixture()
	v := native.NewTester(a.view, 960, 680)
	for _, label := range []string{"Select Suggested", "Expand Suggested"} {
		if _, ok := v.Find(label); !ok {
			t.Fatalf("English section control %q missing in %v", label, v.Texts())
		}
	}
	if _, ok := v.Find("选择Suggested"); ok {
		t.Fatal("English section control kept a Chinese prefix")
	}
}
