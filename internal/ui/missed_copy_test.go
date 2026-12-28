package ui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/rules"
	"github.com/amlun/sweep/internal/scan"
)

func assertNoChineseCopy(t *testing.T, text string) {
	t.Helper()
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			t.Fatalf("untranslated UI copy: %q", text)
		}
	}
}

func TestCleanupOutcomeLanguages(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	failures := []string{
		"Editor：请先退出应用", "cache：文件仍在使用", "missing：no such file",
		"keep：受保护", "log：permission denied", "changed：文件已变化，重新扫描",
		"cancel：context canceled",
	}
	for _, lang := range []i18n.Lang{i18n.English, i18n.Chinese} {
		i18n.Set(lang)
		got := recycleOutcome(2, 2048, failures, true)
		if lang == i18n.English {
			assertNoChineseCopy(t, got)
			for _, want := range []string{"Moved 2 items to Trash (2.0 KB)", "Running 1", "In use 1", "Missing 1", "Protected 1", "Insufficient permissions 1", "Other 1", "stopped", "Scan again"} {
				if !strings.Contains(got, want) {
					t.Errorf("outcome %q missing %q", got, want)
				}
			}
		} else if got != "已移入废纸篓 2 项（2.0 KB） · 运行中 1 · 使用中 1 · 不存在 1 · 受保护 1 · 权限不足 1 · 其他 1 · 已停止 · 重新扫描" {
			t.Fatalf("Chinese outcome changed: %s", got)
		}
		if strings.Contains(got, " ·  · ") {
			t.Fatalf("duplicate outcome separator: %q", got)
		}
	}
}

func TestRemovableSummaryLanguages(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	for _, tc := range []struct {
		lang i18n.Lang
		want string
	}{{i18n.English, "Suggested 4 · Not suggested 1"}, {i18n.Chinese, "建议 4 项 · 不建议清理 1 项"}} {
		i18n.Set(tc.lang)
		if got := cleanupCountSummary(4, 0, 1); got != tc.want {
			t.Fatalf("%s summary = %q, want %q", tc.lang, got, tc.want)
		}
		if got := cleanupCountSummary(0, 2, 0); got != i18n.T("cleanup_confirm_d", 2) {
			t.Fatalf("confirmable count missing: %q", got)
		}
		if got := cleanupCountSummary(0, 0, 0); got != i18n.T("cleanup_suggested_d", 0) {
			t.Fatalf("empty summary = %q", got)
		}
	}
}

func TestRulesStatusLanguages(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	set, err := rules.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []i18n.Lang{i18n.English, i18n.Chinese} {
		i18n.Set(lang)
		for _, downloaded := range []bool{false, true} {
			got := ruleStatus(rules.Snapshot{Set: set, Downloaded: downloaded}, false)
			prefix, source := "Rules ", "Built-in"
			if downloaded {
				source = "Updated"
			}
			if lang == i18n.Chinese {
				prefix, source = "规则 ", "内置"
				if downloaded {
					source = "已更新"
				}
			}
			if got != prefix+set.Version()+" · "+source {
				t.Fatalf("unexpected rule status: %q", got)
			}
		}
		if got := ruleStatus(rules.Snapshot{Set: set}, true); got != i18n.T("reading_rules") {
			t.Fatal(got)
		}
		a := newApp("/Users/demo")
		a.ruleSwitched(rules.Snapshot{Set: set})
		if got := a.message; got != i18n.T("rules_switched_scan_again", set.Version()) {
			t.Fatal(got)
		}
	}
}

func TestOperationReportLanguages(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	for _, lang := range []i18n.Lang{i18n.English, i18n.Chinese} {
		i18n.Set(lang)
		targets := []operationTarget{{path: "/cache/a", name: "a"}, {path: "/cache/b", name: "b"}, {path: "/cache/c", name: "c"}}
		r := newOperationReview(page(scan.Deep), "清理结果", "已回收", targets, []string{"/cache/a"}, []string{"/cache/b：permission denied", "adapter unavailable"}, true)
		r.query = "permission"
		r.applyFilter(operationFailed)
		var copied string
		r.copyReport(func(text string) error { copied = text; return nil })
		for _, path := range []string{"/cache/a", "/cache/b", "/cache/c"} {
			if !strings.Contains(copied, path) {
				t.Fatalf("report omits %s", path)
			}
		}
		if lang == i18n.English {
			assertNoChineseCopy(t, copied+r.feedback)
			for _, want := range []string{"Cleanup results", "Path: /cache/a", "Note: ", "permission denied", "Trash", "1 failed", "1 not processed"} {
				if !strings.Contains(copied, want) {
					t.Errorf("report missing %q: %s", want, copied)
				}
			}
		} else {
			for _, want := range []string{"清理结果", "[已回收]", "路径：/cache/a", "说明：", "已回收 1 项 · 失败 1 项 · 未处理 1 项", "任务已停止，此项尚未完成"} {
				if !strings.Contains(copied, want) {
					t.Errorf("Chinese report missing %q: %s", want, copied)
				}
			}
		}
		r.copyReport(func(string) error { return errors.New("clipboard unavailable") })
		if r.feedback != i18n.T("copy_failed")+"clipboard unavailable" {
			t.Fatal(r.feedback)
		}
		r.page, r.title, r.completedLabel = page(scan.Trash), "废纸篓清理结果", "已删除"
		if lang == i18n.English {
			assertNoChineseCopy(t, r.textReport())
		}
		if !strings.Contains(r.textReport(), i18n.T("permanently_deleted_content_cannot_be_restored_unfinished_folder")) {
			t.Fatal("permanent deletion report lacks recovery warning")
		}
	}
}

func TestSoftwareStatusLanguages(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	for _, lang := range []i18n.Lang{i18n.English, i18n.Chinese} {
		i18n.Set(lang)
		s := softwareUpdateState{enabled: true, currentVersion: "1.0"}
		s.checked(nil, nil)
		want := "Current version 1.0 · Already up to date"
		if lang == i18n.Chinese {
			want = "当前版本 1.0 · 已是最新版本"
		}
		if got := s.settingsDetail(); got != want {
			t.Fatalf("status = %q, want %q", got, want)
		}
		for _, err := range []error{nil, context.Canceled, errors.New("network unavailable")} {
			s.checked(&softwareUpdate{version: "2.0"}, err)
			if lang == i18n.English {
				assertNoChineseCopy(t, s.settingsDetail())
			}
			for _, ready := range []bool{false, true} {
				s.installed(ready, err)
				if lang == i18n.English {
					assertNoChineseCopy(t, s.settingsDetail())
				}
			}
		}
		s.enabled = false
		if lang == i18n.English {
			assertNoChineseCopy(t, s.settingsDetail())
		}
	}
}

func TestRecycleConfirmationLanguages(t *testing.T) {
	previous := i18n.Current()
	t.Cleanup(func() { i18n.Set(previous) })
	entries := []scan.Entry{{Path: "/model.gguf", Size: 2048, AI: &scan.AIInfo{Tool: "LM Studio", Action: scan.AIActionModel, Impact: "需重新下载"}}}
	for _, lang := range []i18n.Lang{i18n.English, i18n.Chinese} {
		i18n.Set(lang)
		got := recycleConfirmation(entries)
		if lang == i18n.English {
			assertNoChineseCopy(t, got.Title+got.Message+got.Detail+strings.Join(got.Buttons, " "))
		} else if got.Detail != "" {
			t.Fatal("Chinese recycle confirmation still shows extra notes")
		}
	}
}
