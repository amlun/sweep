package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestCleanupRowsKeepRuleDescriptionsInTooltips(t *testing.T) {
	for _, mode := range []scan.Mode{scan.Smart, scan.Deep} {
		for _, appearance := range []string{"light", "dark"} {
			for _, size := range [][2]int{{960, 680}, {1120, 760}} {
				t.Run(fmt.Sprintf("%v-%s-%d", mode, appearance, size[0]), func(t *testing.T) {
					a, d := cleanupFixture()
					a.page = page(mode)
					a.pages[a.page] = d
					a.config.Appearance = appearance
					e := &d.result.Entries[0]
					e.Note = "保留近期修改内容及应用专属保护项；清理前重新确认文件状态与占用，符合规则后移入废纸篓"
					d.cleanup.expanded = map[string]bool{"应用缓存": true}
					v := native.NewTester(a.view, size[0], size[1])
					saveAIReviewSnapshot(t, v, fmt.Sprintf("cleanup-copy-%v-%s-%d", mode, appearance, size[0]))
					if v.HasText(e.Note) {
						t.Fatal("file row repeats the full rule description")
					}
					if !v.HasText(e.Name) || !v.HasText(displayPath(e.Path, a.home)) || !v.HasText("325 MB") {
						t.Fatal("concise row lost its file metadata")
					}
					info, ok := v.Access(e.Name)
					if !ok || !strings.Contains(info.Description, e.Note) || !strings.Contains(info.Description, e.RuleName) || !strings.Contains(info.Description, e.Path) {
						t.Fatal("full path or rule description is missing from the tooltip")
					}
					if err := v.Click("选择 Editor"); err != nil || d.count != 1 || !d.selected[0] {
						t.Fatal("copy changes altered file selection")
					}
				})
			}
		}
	}
}

func TestAIChildRowsShowMetadataAndKeepFullDetails(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			t.Run(fmt.Sprintf("%s-%d", appearance, size[0]), func(t *testing.T) {
				a, d := aiFixture()
				a.config.Appearance = appearance
				e := d.result.Entries[1]
				d.result.Entries[1].Modified = time.Date(2026, 11, 26, 15, 4, 0, 0, time.Local)
				d.result.Entries[2].Removable = false
				d.result.Entries[2].Note = "无法确认项目属主进程是否仍在运行，保留构建产物并在下次扫描时重新检查"
				held := d.result.Entries[2]
				v := native.NewTester(a.view, size[0], size[1])
				if err := v.Click("打开 site"); err != nil {
					t.Fatal(err)
				}
				saveAIReviewSnapshot(t, v, fmt.Sprintf("ai-copy-%s-%d", appearance, size[0]))
				if v.HasText(e.AI.Impact) || v.HasText(held.Note) {
					t.Fatal("AI file rows repeat long descriptions")
				}
				if !v.HasText("构建产物 · 修改于 2026-11-26") || !v.HasText("构建产物") {
					t.Fatal("AI row lost its purpose or modification date")
				}
				for label, detail := range map[string]string{"查看 node_modules": e.AI.Impact, "查看 .next": held.Note} {
					info, ok := v.Access(label)
					if !ok || info.Description != detail {
						t.Fatalf("metadata or full tooltip missing for %s: %+v", label, info)
					}
				}
				if _, ok := v.Access("选择产物 .next"); ok {
					t.Fatal("read-only item became selectable")
				}
				if err := v.Click("查看 .next"); err != nil || !v.HasText(held.Note) {
					t.Fatal("expanded details hide the reason for keeping the item")
				}
				if err := v.Click("查看 node_modules"); err != nil || !v.HasText(e.AI.Impact) {
					t.Fatal("expanded details hide the cleanup impact")
				}
				if err := v.Click("选择可重建产物"); err != nil || d.count != 1 || !d.selected[1] || d.selected[2] {
					t.Fatal("copy changes altered the cleanup scope")
				}
			})
		}
	}
}
