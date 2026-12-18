package ui

import (
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/journal"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestOperationSearchCombinesStatusReasonsAndNoticeFilter(t *testing.T) {
	a, _ := operationFixture()
	r := a.operation
	r.items = append(r.items, operationItem{operationTarget: operationTarget{name: "执行提示"}, status: operationNotice, detail: "adapter unavailable"})
	r.counts[operationNotice]++
	r.applyFilter("")
	v := native.NewTester(a.view, 960, 680)
	v.Key(native.Cmd, native.KeyF)
	v.Type("PERMISSION")
	if r.query != "PERMISSION" || len(r.visible) != 1 || r.items[r.visible[0]].name != "Browser" {
		t.Fatalf("keyboard search does not match full failure reasons: query=%q visible=%v", r.query, r.visible)
	}
	index := &r.searchText[0]
	if err := v.Click("失败 2"); err != nil {
		t.Fatal(err)
	}
	if len(r.visible) != 1 || r.filter != operationFailed || &r.searchText[0] != index {
		t.Fatal("status change lost search or rebuilt the immutable search index")
	}
	if err := v.Click("提示 1"); err != nil {
		t.Fatal(err)
	}
	if len(r.visible) != 0 || !v.HasText("没有匹配的执行结果") {
		t.Fatal("search and notice filter are not combined")
	}
	if err := v.Click("清除筛选"); err != nil {
		t.Fatal(err)
	}
	if r.query != "" || r.filter != "" || len(r.visible) != 6 {
		t.Fatal("reset did not restore every original outcome")
	}
	if err := v.Click("提示 1"); err != nil {
		t.Fatal(err)
	}
	if len(r.visible) != 1 || !v.HasText("adapter unavailable") {
		t.Fatal("unattributed execution notice cannot be reviewed on its own")
	}
}

func TestOperationReportCopiesAllOutcomesAndHandlesWriteFailure(t *testing.T) {
	a, _ := operationFixture()
	r := a.operation
	r.query = "permission"
	r.applyFilter(operationFailed)
	var copied string
	r.copyReport(func(report string) error { copied = report; return nil })
	for _, item := range r.items {
		if !strings.Contains(copied, item.path) || !strings.Contains(copied, item.detail) {
			t.Fatalf("filtered report omitted a complete target or reason: %+v", item)
		}
	}
	for _, text := range []string{r.title, r.summary(), r.recoveryText(), "报告已复制"} {
		if !strings.Contains(copied+r.feedback, text) {
			t.Fatalf("report or feedback omits %q", text)
		}
	}
	if r.query != "permission" || r.filter != operationFailed || len(r.visible) != 1 {
		t.Fatal("copy changed the review state")
	}
	r.copyReport(func(string) error { return errors.New("clipboard unavailable") })
	if r.feedback != "复制失败：clipboard unavailable" {
		t.Fatal("clipboard failure was reported as a successful copy")
	}
	dir := t.TempDir()
	logs, err := journal.Open(dir, a.home)
	if err != nil {
		t.Fatal(err)
	}
	a.logs = logs
	secret := "token=super-secret-value"
	r.items[0].detail = secret
	a.copyOperationReport(func(string) error { return errors.New("clipboard unavailable") })
	logged := readAppLog(t, dir)
	if !strings.Contains(logged, "error report.copy") || !strings.Contains(logged, "clipboard unavailable") || !strings.Contains(logged, "page=") {
		t.Fatalf("copy failure log = %s", logged)
	}
	if strings.Contains(logged, "super-secret") || strings.Contains(logged, r.items[0].path) || strings.Contains(logged, r.items[0].name) {
		t.Fatalf("copy log included the report: %s", logged)
	}
	r.page = page(scan.Trash)
	if report := r.textReport(); !strings.Contains(report, "已永久删除的内容无法恢复") || strings.Contains(report, "可在 Finder 废纸篓中恢复") {
		t.Fatal("permanent deletion report promises recovery")
	}
}

func TestOperationReviewLayoutsAndAccessibility(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			for _, contrast := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s-%d-contrast-%t", appearance, size[0], contrast), func(t *testing.T) {
					a, _ := operationFixture()
					a.config.Appearance = appearance
					r := a.operation
					r.at = time.Date(2026, 11, 27, 13, 0, 0, 0, time.Local)
					r.items = append(r.items, operationItem{operationTarget: operationTarget{name: "执行提示"}, status: operationNotice, detail: "无法确认应用归属，相关文件已保留"})
					r.counts[operationNotice]++
					r.applyFilter("")
					v := native.NewTesterWith(a.view, size[0], size[1], native.TesterOptions{Preferences: native.Preferences{HighContrast: contrast, ReduceTransparency: contrast, ReduceMotion: contrast}})
					for _, label := range []string{"复制报告", "返回列表", "成功 1", "失败 2", "未处理 2", "提示 1", "搜索执行结果"} {
						bounds, ok := v.Find(label)
						if !ok || bounds.W <= 0 || bounds.H <= 0 || bounds.X < 220 || bounds.X+bounds.W > float32(size[0])-28 || bounds.Y+bounds.H > float32(size[1])-22 {
							t.Fatalf("review control %q clipped: %+v", label, bounds)
						}
					}
					search, _ := v.Find("搜索执行结果")
					notice, _ := v.Find("提示 1")
					if notice.X+notice.W > search.X {
						t.Fatal("status tabs overlap search at the minimum window size")
					}
					if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
						if err := os.MkdirAll(dir, 0700); err != nil {
							t.Fatal(err)
						}
						file, err := os.Create(filepath.Join(dir, fmt.Sprintf("operation-review-%s-%d-contrast-%t.png", appearance, size[0], contrast)))
						if err != nil {
							t.Fatal(err)
						}
						err = png.Encode(file, v.Image())
						file.Close()
						if err != nil {
							t.Fatal(err)
						}
					}
					v.Advance(time.Second)
					if v.FramePending() || a.busy || a.cancel != nil {
						t.Fatal("static report keeps rendering or starts background work")
					}
				})
			}
		}
	}
}

func operationFixture() (*app, *pageData) {
	a, d := cleanupFixture()
	for i := range d.selected {
		d.selected[i] = true
	}
	d.recount()
	a.recycled(d, scan.RecycleReport{
		Moved: 1, Removed: []string{d.result.Entries[0].Path},
		Failed:      []string{d.result.Entries[1].Path + "：permission denied", d.result.Entries[2].Path + "：文件已变化，请重新扫描"},
		Unprocessed: 4, Canceled: true,
	})
	return a, d
}

func TestOperationResultsRetainEveryFailureAndUnprocessedTarget(t *testing.T) {
	a, d := operationFixture()
	r := a.operation
	if r == nil || !r.open || len(r.items) != 5 || r.counts[operationSucceeded] != 1 || r.counts[operationFailed] != 2 || r.counts[operationPending] != 2 {
		t.Fatalf("operation counts do not account for reviewed targets: %+v", r)
	}
	if len(d.result.Entries) != 4 || !d.stale {
		t.Fatal("results changed the underlying cleanup refresh")
	}
	v := native.NewTester(a.view, 960, 680)
	if !v.HasText("已回收 1 项 · 失败 2 项 · 未处理 2 项") {
		t.Fatalf("missing complete summary in %v", v.Texts())
	}
	if err := v.Click("失败 2"); err != nil {
		t.Fatal(err)
	}
	for _, reason := range []string{"permission denied", "文件已变化，请重新扫描"} {
		if !v.HasText(reason) {
			t.Fatalf("failure reason %q hidden by the first failure", reason)
		}
	}
	if len(r.visible) != 2 || v.HasText("npm") {
		t.Fatal("failure filter includes unprocessed items")
	}
	if err := v.Click("未处理 2"); err != nil {
		t.Fatal(err)
	}
	if len(r.visible) != 2 || !v.HasText("npm") || !v.HasText("任务已停止，此项尚未完成") {
		t.Fatal("cancel did not retain the unstarted reviewed targets")
	}
	if err := v.Click("返回列表"); err != nil {
		t.Fatal(err)
	}
	if r.open || !v.HasText("空间整理") {
		t.Fatal("closing execution results did not return to the refreshed list")
	}
	if err := v.Click("执行结果…"); err != nil {
		t.Fatal(err)
	}
	if !r.open || len(r.items) != 5 {
		t.Fatal("last operation cannot be reopened")
	}
	a.navigate(page(scan.Large))
	if r.open || a.page != page(scan.Large) {
		t.Fatal("navigation did not close the result presentation")
	}
}

func TestOperationFailureAliasesPreserveColonsAndAmbiguousNames(t *testing.T) {
	targets := []operationTarget{
		{path: "/Users/demo/a：context canceled/cache", name: "cache"},
		{path: "/Users/demo/b/cache", name: "cache"},
		{path: "/Users/demo/c/other", name: "other"},
	}
	r := newOperationReview(page(scan.Deep), "清理结果", "已回收", targets, nil, []string{
		targets[0].path + "：permission denied",
		"cache：无法确定具体项目",
		targets[2].path + "：context canceled",
		"missing trash adapter",
	}, true)
	if r.items[0].status != operationFailed || r.items[0].detail != "permission denied" || r.items[2].status != operationPending {
		t.Fatalf("a filename changed the outcome classification: %+v", r.items)
	}
	if r.counts[operationFailed] != 1 || r.counts[operationPending] != 2 || r.counts[operationNotice] != 2 {
		t.Fatalf("unknown reports were lost or inflated item totals: %v", r.counts)
	}
	for _, reason := range []string{"cache：无法确定具体项目", "missing trash adapter"} {
		found := false
		for _, item := range r.items {
			found = found || item.detail == reason
		}
		if !found {
			t.Fatalf("raw report discarded: %q", reason)
		}
	}
}

func TestOperationResultsShowWrappedPathAndCompleteFailureReason(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = page(scan.Deep)
	path := a.home + "/Projects/" + strings.Repeat("long-project-directory/", 6) + "node_modules"
	reason := strings.Repeat("无法验证目录归属，文件已经保留；", 12)
	a.operation = newOperationReview(a.page, "清理结果", "已回收", []operationTarget{{path: path, name: "node_modules"}}, nil, []string{path + "：" + reason}, false)
	v := native.NewTester(a.view, 960, 680)
	for _, content := range []string{displayPath(path, a.home), reason} {
		bounds, ok := v.Find(content)
		if !ok || bounds.H <= 24 || bounds.Y < 0 || bounds.Y+bounds.H > 630 {
			t.Fatalf("complete result text is clipped or not wrapped: %q %+v", content, bounds)
		}
	}
}

func TestUninstallResultsUseActualMovedTargetsAndKeepGroupWarnings(t *testing.T) {
	app := scan.Entry{Path: "/Applications/Editor.app", Name: "Editor"}
	cache := scan.Entry{Path: "/Users/demo/Library/Caches/editor", Name: "cache"}
	personal := scan.Entry{Path: "/Users/demo/Library/Application Support/editor", Name: "data"}
	plan := apps.Plan{Groups: []apps.Group{{Application: app, Targets: []apps.Target{
		{Entry: app, Selected: true}, {Entry: cache, Selected: true}, {Entry: personal, Selected: false, Personal: true},
	}}}}
	targets := uninstallOperationTargets(plan)
	r := newOperationReview(page(scan.Applications), "卸载结果", "已回收", targets, []string{app.Path}, []string{"Editor：应用归属已变化或无法确认，关联文件已保留"}, false)
	if len(targets) != 2 || r.counts[operationSucceeded] != 1 || r.counts[operationPending] != 1 || r.counts[operationNotice] != 1 {
		t.Fatalf("uninstall did not use actual selected/moved target paths: %+v", r)
	}
	if !strings.Contains(r.items[1].detail, "应用归属已变化") {
		t.Fatal("the retained related target lost its group reason")
	}
	for _, item := range r.items {
		if item.path == personal.Path {
			t.Fatal("unselected personal data counted as an attempted operation")
		}
	}
}

func TestTrashResultsIdentifyPartialDeletionAndUnstartedItems(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = page(scan.Trash)
	entries := []scan.Entry{{Path: a.home + "/.Trash/first", Name: "first"}, {Path: a.home + "/.Trash/partial", Name: "partial"}, {Path: a.home + "/.Trash/unstarted", Name: "unstarted"}}
	a.operation = newOperationReview(a.page, "废纸篓清理结果", "已删除", operationTargets(entries), []string{entries[0].Path}, []string{"partial：permission denied"}, true)
	v := native.NewTester(a.view, 960, 680)
	if !v.HasText("已删除 1 项 · 失败 1 项 · 未处理 1 项") || !v.HasText("已永久删除的内容无法恢复。未完成的目录可能已经删掉部分子项。") {
		t.Fatal("trash outcomes hide partial or irreversible deletion")
	}
	if _, ok := v.Access("在 Finder 中显示 " + entries[1].Path); !ok {
		t.Fatal("a failed target cannot be located in Finder")
	}
	if _, ok := v.Access("在 Finder 中显示 " + entries[0].Path); ok {
		t.Fatal("permanently removed path offers a stale reveal action")
	}
}

func TestOperationResultsStayVirtualAndFitSmallWindow(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		a := newApp("/Users/demo")
		a.page, a.config.Appearance = page(scan.Deep), appearance
		targets := make([]operationTarget, 20000)
		for i := range targets {
			targets[i] = operationTarget{path: fmt.Sprintf("/Users/demo/Projects/project-%05d/node_modules", i), name: fmt.Sprintf("project-%05d", i)}
		}
		a.operation = newOperationReview(a.page, "清理结果", "已回收", targets, nil, nil, true)
		v := native.NewTester(a.view, 960, 680)
		visibleReveals := 0
		for _, node := range v.AccessAll() {
			if strings.HasPrefix(node.Name, "在 Finder 中显示 ") {
				visibleReveals++
			}
		}
		if visibleReveals == 0 || visibleReveals > 30 {
			t.Fatalf("execution results do not render a bounded viewport: %d", visibleReveals)
		}
		for _, label := range []string{"返回列表", "未处理 20000", "已回收的内容可在 Finder 废纸篓中恢复"} {
			if bounds, ok := v.Find(label); !ok || bounds.X+bounds.W > 960 || bounds.Y+bounds.H > 680 {
				t.Fatalf("%s outside minimum window", label)
			}
		}
		v.Advance(time.Second)
		if v.FramePending() {
			t.Fatal("static execution results request continuous frames")
		}
		if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			file, err := os.Create(filepath.Join(dir, "operation-"+appearance+"-960.png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(file, v.Image())
			file.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}
