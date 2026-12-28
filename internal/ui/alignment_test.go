package ui

import (
	"fmt"
	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
	"testing"
)

func TestKnownLocationsOnlyOfferViewing(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{960, 1120} {
			t.Run(fmt.Sprintf("%s-%d", appearance, width), func(t *testing.T) {
				a := newApp("/Users/demo")
				a.page = page(scan.Space)
				a.config.Appearance = appearance
				d := a.pages[a.page]
				d.scope = scan.KnownLocationsScope
				d.scopeRoot = d.scope
				d.scanned = true
				d.result.Entries = []scan.Entry{{Path: "/Users/demo/Library/Developer/CoreSimulator", Name: "iOS 模拟器", Directory: true, Size: 1000, State: scan.Complete, Note: "仅查看"}}
				d.selected = make([]bool, 1)
				d.filter()
				height := 680
				if width == 1120 {
					height = 760
				}
				v := native.NewTester(a.view, width, height)
				for _, label := range []string{"常见大占用", "iOS 模拟器", "分析", "打开所在文件"} {
					if r, ok := v.Find(label); !ok || r.Y+r.H > float32(height) {
						t.Fatalf("missing or clipped %s", label)
					}
				}
				if v.HasText("移入废纸篓…") || v.HasText("全选") || d.selectable != 0 {
					t.Fatal("view locations expose cleanup")
				}
			})
		}
	}
}
