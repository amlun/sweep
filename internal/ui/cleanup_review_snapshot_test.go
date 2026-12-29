package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func cleanupReviewHome(t *testing.T) string {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func cleanupReviewFixture(t *testing.T) (*app, *pageData) {
	t.Helper()
	home := cleanupReviewHome(t)
	a := newApp(home)
	a.page = page(scan.Smart)
	d := a.pages[a.page]
	d.scanned = true
	hold := func(rel, name, category, reason string, size int) scan.Entry {
		t.Helper()
		path := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		captured, err := scan.Capture(context.Background(), home, path, category)
		if err != nil {
			t.Fatal(err)
		}
		captured.Name = name
		captured.Category = category
		captured = scan.HoldForPolicy(captured, reason)
		if !captured.PolicyKept() {
			t.Fatalf("%s is not a policy hold", name)
		}
		return captured
	}
	d.result.Entries = []scan.Entry{
		{Path: home + "/Library/Caches/com.example.editor", Name: "Editor", Category: "应用缓存", Size: 52_600, Removable: true, Directory: true},
		hold("Library/Caches/RecentCache", "RecentCache", "应用缓存", "仍在保留期限内，已保留", 8_000_000),
		hold("Library/Caches/RunningCache", "RunningCache", "应用缓存", "Editor 运行中，已保留", 4_000_000),
		{Path: home + "/Library/Logs/build.log", Name: "build.log", Category: "日志文件", Size: 1_800, Removable: true},
		{Path: home + "/Library/Logs/blocked.log", Name: "blocked.log", Category: "日志文件", Size: 64, Note: "文件仍在使用，已保留"},
		{Path: home + "/.npm/_cacache/old", Name: "npm", Category: "开发缓存", Size: 401_000, Removable: true, Directory: true},
		hold("Library/Developer/Xcode/DerivedData/DerivedData", "DerivedData", "开发缓存", "仍在保留期限内，已保留", 1_200_000),
		hold("Library/Developer/Xcode/DerivedData/ModuleCache", "ModuleCache", "开发缓存", "仍在保留期限内，已保留", 600_000),
	}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	return a, d
}

func cleanupOriginalLikeFixture(t *testing.T) (*app, *pageData) {
	t.Helper()
	a, d := cleanupReviewFixture(t)
	home := a.home
	root := filepath.Join(home, "Library/Developer/Xcode/DerivedData")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	names := []string{
		"KeepThis-bondxmwydtsglcqfxhsvarqukuw",
		"ModuleCache.noindex",
		"HeartnotePro-folaificpuqcpyhkzfziwsrdjtyx",
		"SDKExplicitPrecompiledModules",
		"PhotoDecision-esrfwdtawjkybfyewbeupuykdq",
		"DSHGO-cqmupyjgnxdffacyggaygadvijct",
	}
	for i, name := range names {
		path := filepath.Join(root, name)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "cache.bin"), make([]byte, 200_000+i*40_000), 0o600); err != nil {
			t.Fatal(err)
		}
		captured, err := scan.Capture(context.Background(), home, path, "开发缓存")
		if err != nil {
			t.Fatal(err)
		}
		captured.Name = name
		captured.Category = "开发缓存"
		if i == 2 || i == 4 {
			captured.Removable = true
		} else {
			captured = scan.HoldForPolicy(captured, "仍在保留期限内，已保留")
			if !captured.PolicyKept() {
				t.Fatalf("%s is not a policy hold", name)
			}
		}
		d.result.Entries = append(d.result.Entries, captured)
	}
	d.result.Entries = append(d.result.Entries,
		scan.Entry{Path: home + "/Library/Caches/com.example.browser", Name: "Browser", Category: "应用缓存", Size: 16_300_000, Removable: true, Directory: true},
		scan.Entry{Path: home + "/Library/Logs/old.log", Name: "old.log", Category: "日志文件", Size: 46_000, Removable: true},
	)
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	d.cleanup.dirty = true
	return a, d
}

func TestCleanupReviewMixedStateSnapshot(t *testing.T) {
	a, d := cleanupReviewFixture(t)
	v := native.NewTester(a.view, 1120, 760)
	for _, want := range []string{"建议清理", "暂不清理", "不建议清理"} {
		if !v.HasText(want) {
			t.Fatalf("unselected review missing %q in %v", want, v.Texts())
		}
	}
	if d.count != 0 || v.HasText("需确认") || v.HasText("不建议现在清理") || v.HasText("定位") || strings.Contains(strings.Join(v.Texts(), "\n"), "已保留  ") {
		t.Fatal("review selected items or kept the old retained size label")
	}
	if _, ok := v.Find("打开所在文件"); !ok {
		t.Fatal("reveal control lost its folder label")
	}
	saveAIReviewSnapshot(t, v, "cleanup-mixed-unselected-light-1120")
	for i, e := range d.result.Entries {
		if e.PolicyKept() {
			d.result.Entries[i].Override = true
			d.selected[i] = true
		}
	}
	d.recount()
	d.cleanup.dirty = true
	v = native.NewTester(a.view, 1120, 760)
	for _, want := range []string{"已选", "建议清理", "暂不清理", "不建议清理", "未到清理时间", "文件仍在使用"} {
		if !v.HasText(want) {
			t.Fatalf("missing %q in %v", want, v.Texts())
		}
	}
	if v.HasText("可清理") || strings.Contains(strings.Join(v.Texts(), "\n"), " / ") {
		t.Fatalf("selected summary still uses the old mixed labels: %v", v.Texts())
	}
	if !v.HasText(system.Bytes(d.bytes)) || d.bytes <= d.cleanup.candidateBytes {
		t.Fatalf("selected size should be the headline and exceed the suggested size: selected=%d suggested=%d texts=%v", d.bytes, d.cleanup.candidateBytes, v.Texts())
	}
	saveAIReviewSnapshot(t, v, "cleanup-mixed-selected-light-1120")
	a.config.Appearance = "dark"
	v = native.NewTester(a.view, 1120, 760)
	saveAIReviewSnapshot(t, v, "cleanup-mixed-selected-dark-1120")
	a.config.Appearance = "light"
	v = native.NewTester(a.view, 960, 680)
	for _, label := range []string{"搜索扫描结果", "移入废纸篓…", "选择建议清理"} {
		r, ok := v.Find(label)
		if !ok || r.X < 220 || r.X+r.W > 960-28 || r.Y+r.H > 680 {
			t.Fatalf("%s leaves the result area: %+v", label, r)
		}
	}
	saveAIReviewSnapshot(t, v, "cleanup-mixed-selected-light-960")

	a, d = cleanupOriginalLikeFixture(t)
	v = native.NewTester(a.view, 1120, 760)
	saveAIReviewSnapshot(t, v, "cleanup-original-like-unselected-light-1120")
	v.Scroll(560, 480, 0, 2000)
	v.Frame()
	last, lastOK := v.Find("blocked.log")
	footer, footerOK := v.Find("移入废纸篓…")
	if !lastOK || !footerOK || last.H < 15 || last.Y+last.H > footer.Y {
		t.Fatalf("last cleanup row stays clipped: last=%+v footer=%+v", last, footer)
	}
	saveAIReviewSnapshot(t, v, "cleanup-original-like-scrolled-light-1120")
	for i, e := range d.result.Entries {
		if e.PolicyKept() {
			d.result.Entries[i].Override = true
			d.selected[i] = true
		}
	}
	d.recount()
	d.cleanup.collapsed = map[string]bool{"0": true}
	d.cleanup.dirty = true
	v = native.NewTester(a.view, 1120, 760)
	if !v.HasText("已选") || !v.HasText("暂不清理") || !v.HasText("KeepThis-bondxmwydtsglcqfxhsvarqukuw") {
		t.Fatalf("original-like selection lost the redesigned sections: %v", v.Texts())
	}
	saveAIReviewSnapshot(t, v, "cleanup-original-like-selected-light-1120")
	if fmt.Sprint(d.count) == "" {
		t.Fatal("selection count missing")
	}
}
