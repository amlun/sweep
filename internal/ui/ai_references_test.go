package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestAIReferenceDetailsUseScanEvidence(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, complete := range []bool{true, false} {
			for _, size := range [][2]int{{1120, 760}, {960, 680}} {
				t.Run(fmt.Sprintf("%s-%t-%d", appearance, complete, size[0]), func(t *testing.T) {
					a, d := aiFixture()
					a.config.Appearance = appearance
					e := &d.result.Entries[4]
					e.AI.Project = "example/model"
					e.AI.References = &scan.AIModelReferences{Names: []string{"main", "refs/pr/12"}, ConfirmedBytes: 20, Complete: complete, Shared: true}
					v := native.NewTester(a.view, size[0], size[1])
					if err := v.Click("打开 example/model"); err != nil {
						t.Fatal(err)
					}
					for _, text := range []string{"模型来源", "引用状态", "引用名称", "main、refs/pr/12", "引用大小", "20 B", "共享数据保留；引用大小已计入上级，不计入可回收容量"} {
						if !v.HasText(text) {
							t.Fatalf("missing structured model evidence %q: %v", text, v.Texts())
						}
					}
					status := "本地引用已确认（布局与文件大小）"
					if !complete {
						status = "未完整确认；已确认大小仅为可核对的部分"
					}
					if !v.HasText(status) {
						t.Fatalf("missing reference status: %v", v.Texts())
					}
					if len(d.ai.candidates) != 0 || d.count != 0 {
						t.Fatal("model references became bulk selectable")
					}
				})
			}
		}
	}
}

func TestAIReferenceLongNamesRemainInDirectoryScroll(t *testing.T) {
	a, d := aiFixture()
	e := &d.result.Entries[4]
	refs := &scan.AIModelReferences{Complete: true, Shared: true}
	for i := range 64 {
		refs.Names = append(refs.Names, fmt.Sprintf("sha256:%064x", i))
	}
	e.AI.References = refs
	e.AI.Evidence = "引用详情末尾"
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("打开 example/model"); err != nil {
		t.Fatal(err)
	}
	full := strings.Join(refs.Names, "、")
	if !v.HasText(full) {
		t.Fatal("reference names were omitted")
	}
	for range 40 {
		if bounds, ok := v.Find("引用详情末尾"); ok && bounds.Y >= 0 && bounds.Y+bounds.H < 600 {
			return
		}
		v.Scroll(600, 400, 0, 200)
	}
	t.Fatal("long model references prevent reaching the end of the directory detail")
}
