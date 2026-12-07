package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/amlun/sweep/internal/scan"

	native "github.com/egoist/mygo/ui"
)

func cleanupPermissionFixture(mode scan.Mode, entries bool) (*app, *pageData) {
	a := newApp("/Users/demo")
	a.page = page(mode)
	d := a.pages[a.page]
	d.scanned = true
	if entries {
		d.result.Entries = []scan.Entry{{Name: "旧缓存", Path: a.home + "/Library/Caches/example/old", Category: "应用缓存", Size: 100, Removable: true}}
		d.selected = make([]bool, len(d.result.Entries))
		d.filter()
	}
	return a, d
}

func TestCleanupScanPermissionHelpOnlyForPermissionFailures(t *testing.T) {
	for _, mode := range []scan.Mode{scan.Smart, scan.Deep} {
		for _, entries := range []bool{false, true} {
			for _, denied := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/entries=%t/permission=%t", mode, entries, denied), func(t *testing.T) {
					a, d := cleanupPermissionFixture(mode, entries)
					d.result.Skipped = 1
					d.result.PermissionDenied = denied
					d.result.Warnings = []string{"fixture: input/output error"}
					v := native.NewTester(a.view, 960, 680)
					if v.HasText("打开权限设置") != denied || v.HasText("完全磁盘访问权限") != denied {
						t.Fatalf("permission guidance does not follow scan result: %v", v.Texts())
					}
					if denied && !v.HasText("部分位置因权限限制未扫描") {
						t.Fatalf("permission failure is not explained: %v", v.Texts())
					}
					if !denied && v.HasText("macOS 权限") {
						t.Fatalf("unrelated failure attributed to permissions: %v", v.Texts())
					}
					if !v.HasText("1 处未完整读取") {
						t.Fatal("incomplete scan notice is missing")
					}
					_, detail := a.workflowNoticeText(d)
					if !strings.Contains(detail, d.result.Warnings[0]) {
						t.Fatal("permission notice lost warning detail")
					}
				})
			}
		}
	}
}

func TestCleanupScanPermissionHelpPreservesIncompleteStates(t *testing.T) {
	for _, mode := range []scan.Mode{scan.Smart, scan.Deep} {
		for _, entries := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/entries=%t", mode, entries), func(t *testing.T) {
				a, d := cleanupPermissionFixture(mode, entries)
				d.result.PermissionDenied = true
				d.result.Skipped = 2
				d.result.Canceled = true
				d.result.Truncated = true
				d.result.Warnings = []string{"fixture: operation not permitted", "fixture: device unavailable"}
				v := native.NewTester(a.view, 960, 680)
				for _, want := range []string{"打开权限设置", "请重新扫描后再清理", "结果已达上限", "2 处未完整读取"} {
					if !v.HasText(want) {
						t.Fatalf("permission help hid %q: %v", want, v.Texts())
					}
				}
				if !entries && !v.HasText("扫描已取消") {
					t.Fatal("permission help replaced cancellation state")
				}
				_, detail := a.workflowNoticeText(d)
				for _, warning := range d.result.Warnings {
					if !strings.Contains(detail, warning) {
						t.Fatalf("missing full warning %q in %q", warning, detail)
					}
				}
			})
		}
	}
}

func TestCleanupScanNonPermissionStatesDoNotRequestAccess(t *testing.T) {
	for _, mode := range []scan.Mode{scan.Smart, scan.Deep} {
		for _, state := range []string{"running", "unknown", "canceled", "warning"} {
			t.Run(fmt.Sprintf("%s/%s", mode, state), func(t *testing.T) {
				a, d := cleanupPermissionFixture(mode, false)
				switch state {
				case "running", "unknown":
					note := "应用正在运行，已保留"
					if state == "unknown" {
						note = "无法确认应用是否在运行，已保留"
					}
					d.result.Entries = []scan.Entry{{Name: "缓存", Path: a.home + "/cache", Category: "应用缓存", Note: note}}
					d.selected = make([]bool, 1)
					d.filter()
				case "canceled":
					d.result.Canceled = true
				case "warning":
					d.result.Warnings = []string{"/Users/demo/permission-notes: input/output error"}
				}
				v := native.NewTester(a.view, 960, 680)
				if v.HasText("打开权限设置") || v.HasText("完全磁盘访问权限") || v.HasText("macOS 权限") {
					t.Fatalf("%s requested unrelated access: %v", state, v.Texts())
				}
				if state == "canceled" && !v.HasText("扫描已取消") {
					t.Fatal("missing canceled scan state")
				}
				if state == "warning" {
					_, detail := a.workflowNoticeText(d)
					if !strings.Contains(detail, d.result.Warnings[0]) {
						t.Fatal("scan warning without a skipped count was discarded")
					}
				}
			})
		}
	}
}

func TestCleanupScanPermissionHelpFitsAndDisablesWhileBusy(t *testing.T) {
	for _, mode := range []scan.Mode{scan.Smart, scan.Deep} {
		for _, appearance := range []string{"light", "dark"} {
			for _, size := range [][2]int{{960, 680}, {1120, 760}} {
				for _, entries := range []bool{false, true} {
					t.Run(fmt.Sprintf("%s/%s/%dx%d/entries=%t", mode, appearance, size[0], size[1], entries), func(t *testing.T) {
						a, d := cleanupPermissionFixture(mode, entries)
						a.config.Appearance = appearance
						d.result.PermissionDenied = true
						d.result.Skipped = 1
						v := native.NewTester(a.view, size[0], size[1])
						state, ok := v.Access("打开权限设置")
						if !ok || state.Disabled || state.Role != native.RoleButton {
							t.Fatalf("permission action is not accessible: %+v", state)
						}
						if r := state.Bounds; r.X < 192 || r.Y < 0 || r.X+r.W > float32(size[0]) || r.Y+r.H > float32(size[1]) || r.W <= 0 || r.H <= 0 {
							t.Fatalf("permission action outside content: %+v", r)
						}
						if entries {
							if r, ok := v.Find("移入废纸篓…"); !ok || r.Y+r.H > float32(size[1]) {
								t.Fatal("permission notice pushed cleanup action out of view")
							}
							a.busy = true
							v.Frame()
							if state, ok := v.Access("打开权限设置"); !ok || !state.Disabled {
								t.Fatalf("permission action enabled during an operation: %+v", state)
							}
						}
					})
				}
			}
		}
	}
}
