package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func aiDirectoryFixture(count int) (*app, *pageData) {
	a, d := aiFixture()
	parent := d.result.Entries[0]
	d.result.Entries = []scan.Entry{parent}
	for i := range count {
		name := fmt.Sprintf("artifact-%03d", i)
		d.result.Entries = append(d.result.Entries, scan.Entry{
			Path: parent.Path + "/" + name, Name: name, Size: 100, Directory: true, Removable: true,
			AI: &scan.AIInfo{Tool: parent.AI.Tool, Kind: scan.AIArtifact, IncludedIn: parent.Path, Evidence: "已确认的项目产物"},
		})
	}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	return a, d
}

func TestAIFolderInformationPushesContentDown(t *testing.T) {
	for _, scrolled := range []bool{false, true} {
		t.Run(fmt.Sprintf("scrolled-%t", scrolled), func(t *testing.T) {
			a, d := aiDirectoryFixture(80)
			v := native.NewTester(a.view, 960, 680)
			if err := v.Click("打开 site"); err != nil {
				t.Fatal(err)
			}
			first, ok := v.Find("查看 artifact-000")
			if !ok {
				t.Fatal("directory did not show its first item")
			}
			if scrolled {
				d.ai.folderList.ScrollTo(40, native.Start)
				v.Frame()
			}
			if err := v.Click("目录信息"); err != nil {
				t.Fatal(err)
			}
			info, ok := v.Find("保留原因")
			if !ok || info.H <= 0 || info.Y < first.Y || info.Y+info.H > 600 {
				t.Fatalf("expanded information is above the viewport: first=%+v info=%+v found=%t", first, info, ok)
			}
			child, ok := v.Find("查看 artifact-000")
			if !ok || child.Y <= first.Y || child.Y < info.Y+info.H {
				t.Fatalf("directory information did not push its items down: before=%+v after=%+v info=%+v found=%t", first, child, info, ok)
			}
		})
	}
}

func TestAIFolderListLabelsRecognizedItems(t *testing.T) {
	a, _ := aiDirectoryFixture(2)
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("打开 site"); err != nil {
		t.Fatal(err)
	}
	if !v.HasText("已识别内容") {
		t.Fatal("directory list implies it enumerates every file")
	}
	if info, ok := v.Access("已识别内容"); !ok || info.Description != "目录占用按整体统计；这里只列出已识别的会话、模型和项目产物，完整内容可在 Finder 中查看" {
		t.Fatal("directory list does not explain its inventory scope")
	}
}

func TestAIFolderChildrenRemainReachableAfterDetails(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			t.Run(fmt.Sprintf("%s-%d", appearance, size[0]), func(t *testing.T) {
				const count = 80
				a, d := aiDirectoryFixture(count)
				a.config.Appearance = appearance
				v := native.NewTester(a.view, size[0], size[1])
				if err := v.Click("打开 site"); err != nil {
					t.Fatal(err)
				}
				if err := v.Click("选择产物 artifact-000"); err != nil {
					t.Fatal(err)
				}
				for _, action := range []string{"目录信息", "查看 artifact-000", "目录信息"} {
					d.ai.folderList.ScrollTo(0, native.Start)
					v.Frame()
					if err := v.Click(action); err != nil {
						t.Fatal(err)
					}
					seen := make(map[string]bool)
					for range count {
						for _, node := range v.AccessAll() {
							if node.Role == native.RoleButton && !node.Offscreen && node.Bounds.H > 0 {
								seen[node.Name] = true
							}
						}
						v.Scroll(600, 400, 0, 200)
					}
					for i := range count {
						if !seen[fmt.Sprintf("查看 artifact-%03d", i)] {
							t.Fatalf("item %d is unreachable after %s", i, action)
						}
					}
					if !d.selected[1] || d.count != 1 || len(d.ai.children[0]) != count {
						t.Fatal("details changed the selection or dropped directory items")
					}
				}
				v.Advance(time.Second)
				if v.FramePending() || a.busy {
					t.Fatal("directory review keeps rendering or starts a scan")
				}
			})
		}
	}
}
