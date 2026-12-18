package ui

import (
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
)

func TestSpaceBucketsSeparateKindAndAge(t *testing.T) {
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	entries := []scan.Entry{
		{Name: "photo.jpg", Size: 300, Modified: now.Add(-2 * time.Hour), State: scan.Complete},
		{Name: "clip.mp4", Size: 200, Modified: now.AddDate(0, -6, 0), State: scan.Complete},
		{Name: "notes.txt", Size: 50, Modified: now.AddDate(-2, 0, 0), State: scan.Complete},
		{Name: "Folder", Size: 10, Directory: true, State: scan.Complete},
		{Name: "secret", State: scan.Unavailable, Modified: now},
	}
	kinds, ages := spaceBuckets(entries, []int{0, 1, 2, 3, 4}, now)
	if len(kinds) != 4 || kinds[0].Label != "文件夹" || kinds[1].Label != "图片" || kinds[1].Bytes != 300 {
		t.Fatalf("kinds: %+v", kinds)
	}
	if len(ages) != 3 || ages[0].Label != "30 天内" || ages[0].Count != 1 || ages[2].Label != "一年以上" || ages[2].Bytes != 50 {
		t.Fatalf("ages: %+v", ages)
	}
	if !strings.Contains(spaceHeadline(100, 40, true, true), "逻辑 100 B · 占用 40 B +") {
		t.Fatal(spaceHeadline(100, 40, true, true))
	}
	if strings.Contains(spaceHeadline(100, 0, false, false), "占用") {
		t.Fatal("unknown allocation was shown as zero")
	}
}

func TestSpaceBucketsUseOnlyFilteredIndices(t *testing.T) {
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	entries := []scan.Entry{
		{Name: "recent.jpg", Size: 30, Modified: now.AddDate(0, 0, -30)},
		{Name: "excluded.mp4", Size: 900, Modified: now},
		{Name: "old.txt", Size: 20, Modified: now.AddDate(-2, 0, 0)},
		{Name: "unknown", Size: 1000, State: scan.Unavailable, Modified: now},
	}
	kinds, ages := spaceBuckets(entries, []int{3, 2, 0}, now)
	if len(kinds) != 2 || kinds[0].Label != "图片" || kinds[0].Bytes != 30 || kinds[1].Label != "文档" || kinds[1].Bytes != 20 {
		t.Fatalf("filtered or unreadable entries leaked into kind totals: %+v", kinds)
	}
	if len(ages) != 2 || ages[0].Label != "30 天内" || ages[0].Bytes != 30 || ages[1].Label != "一年以上" || ages[1].Bytes != 20 {
		t.Fatalf("filtered age totals or date boundary changed: %+v", ages)
	}
	if kinds, ages := spaceBuckets(entries, nil, now); len(kinds) != 0 || len(ages) != 0 {
		t.Fatal("empty search results fell back to the whole snapshot")
	}
}

func TestEnglishComposedSummaries(t *testing.T) {
	prev := i18n.Current()
	t.Cleanup(func() { i18n.Set(prev) })
	now := time.Date(2026, 12, 12, 9, 41, 0, 0, time.UTC)
	entries := []scan.Entry{
		{Name: "Movies", Directory: true, Size: 62_300_000_000, State: scan.Complete, Modified: now.Add(-48 * time.Hour)},
		{Name: "photo.jpg", Size: 42_100_000_000, State: scan.Complete, Modified: now.AddDate(0, -6, 0)},
		{Name: "clip.mp4", Size: 1_500_000_000, State: scan.Complete, Modified: now},
		{Name: "song.mp3", Size: 800_000_000, State: scan.Complete, Modified: now.AddDate(0, -2, 0)},
		{Name: "tool.dmg", Size: 280_000_000, State: scan.Complete, Modified: now.AddDate(-2, 0, 0)},
		{Name: "notes.txt", Size: 12_600_000_000, State: scan.Complete, Modified: now.AddDate(-2, 0, 0)},
		{Name: "misc", Size: 3_000_000_000, State: scan.Complete, Modified: now.Add(-time.Hour)},
	}
	visible := []int{0, 1, 2, 3, 4, 5, 6}
	kinds, ages := spaceBuckets(entries, visible, now)
	insight := joinBuckets(kinds, len(kinds)) + "  ·  " + joinBuckets(ages, len(ages))
	folders := &pageData{}
	folders.result.Entries = []scan.Entry{{Name: "Movies", Directory: true, Size: 204_000_000_000, State: scan.Complete, Modified: now}}
	folders.visible = []int{0}
	folders.result.AllocatedKnown = true
	folders.result.Allocated = 204_000_000_000
	headline, folderInsight := folders.spaceText(now)

	i18n.Set(i18n.Chinese)
	for _, raw := range []string{insight, headline, folderInsight} {
		if got := i18n.Text(raw); got != raw {
			t.Fatalf("Chinese summary changed: %q -> %q", raw, got)
		}
	}
	if !strings.Contains(folderInsight, "文件夹") || strings.Contains(folderInsight, "Folders") {
		t.Fatalf("folder summary = %q", folderInsight)
	}

	i18n.Set(i18n.English)
	for _, raw := range []string{insight, headline, folderInsight} {
		got := i18n.Text(raw)
		if containsHan(got) {
			t.Fatalf("English summary still has Chinese: %q -> %q", raw, got)
		}
	}
	en := i18n.Text(insight)
	for _, word := range []string{"Folders", "Images", "Videos", "Audio", "Installers", "Documents", "Other", "Within 30 days", "Within a year", "Over a year"} {
		if !strings.Contains(en, word) {
			t.Fatalf("missing %q in %q", word, en)
		}
	}
	if got := i18n.Text(folderInsight); !strings.Contains(got, "Folders") {
		t.Fatalf("folder summary = %q", got)
	}
	for _, kind := range []scan.AIKind{scan.AIWorkspace, scan.AIArtifact, scan.AISession, scan.AIModel, scan.AICache, scan.AILog, scan.AIRuntime, scan.AIOutput, ""} {
		raw := "Codex · " + aiKindLabel(kind)
		if got := i18n.Text(raw); containsHan(got) {
			t.Fatalf("AI subtitle %q -> %q", raw, got)
		}
		i18n.Set(i18n.Chinese)
		if got := i18n.Text(raw); got != raw {
			t.Fatalf("Chinese AI subtitle changed: %q -> %q", raw, got)
		}
		i18n.Set(i18n.English)
	}
	for _, raw := range []string{"Playwright · 运行环境", "Playwright · 浏览器运行环境"} {
		if got := i18n.Text(raw); containsHan(got) {
			t.Fatalf("%q -> %q", raw, got)
		}
		i18n.Set(i18n.Chinese)
		if got := i18n.Text(raw); got != raw {
			t.Fatalf("Chinese %q -> %q", raw, got)
		}
		i18n.Set(i18n.English)
	}
}

func containsHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func TestCleanupOutcomeGroupsSkipReasons(t *testing.T) {
	line := recycleOutcome(2, 2048, []string{
		"Editor：请先退出应用",
		"cache：lstat /tmp/cache: no such file or directory",
		"keep：条目已受保护",
		"log：open /tmp/log: permission denied",
		"old：文件已变化，请重新扫描",
	}, false)
	for _, part := range []string{"已移入废纸篓 2 项", "运行中 1", "不存在 1", "受保护 1", "权限不足 1", "其他 1", "请重新扫描"} {
		if !strings.Contains(line, part) {
			t.Fatalf("missing %q in %s", part, line)
		}
	}
	if strings.Contains(recycleOutcome(1, 10, nil, true), "运行中") || !strings.Contains(recycleOutcome(1, 10, nil, true), "已停止") {
		t.Fatal(recycleOutcome(1, 10, nil, true))
	}
	stopped := recycleOutcome(1, 10, []string{"/Users/demo/Library/Caches/editor：context canceled"}, true)
	if strings.Contains(stopped, "其他") || !strings.Contains(stopped, "已停止") {
		t.Fatalf("cancellation counted as a failure: %s", stopped)
	}
	misleadingPath := recycleOutcome(0, 0, []string{"/Users/demo/运行中的项目/permission-notes：文件已变化，请重新扫描"}, false)
	if !strings.Contains(misleadingPath, "其他 1") {
		t.Fatalf("path text decided the failure reason: %s", misleadingPath)
	}
	if uninstall := recycleOutcome(0, 0, []string{"Editor：无法确认应用运行状态：ps unavailable"}, false); !strings.Contains(uninstall, "运行中 1") {
		t.Fatalf("nested reason lost its running state: %s", uninstall)
	}
}
