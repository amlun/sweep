package ui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestSettingsSectionNavigationAndControls(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			for _, contrast := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s-%d-contrast-%t", appearance, size[0], contrast), func(t *testing.T) {
					a := newApp("/Users/demo")
					a.page = settingsPage
					a.config.Appearance = appearance
					a.config.ProjectRoots = []string{"/Users/demo/Projects", "/Users/demo/Work/long-project-directory"}
					a.config.ProtectedPaths = []string{"/Users/demo/Documents/keep", "/Users/demo/Work/important-project"}
					a.config.AIPaths = map[string]string{"ollama": "/Users/demo/Models/Ollama"}
					a.aiStorageTool = "Ollama"
					v := native.NewTesterWith(a.view, size[0], size[1], native.TesterOptions{Preferences: native.Preferences{HighContrast: contrast, ReduceTransparency: contrast, ReduceMotion: contrast}})
					v.SetVibrancy(true)
					v.Frame()
					check := func(label string) native.Rect {
						t.Helper()
						r, ok := v.Find(label)
						if !ok || r.W <= 0 || r.H <= 0 || r.X < 192 || r.Y < 0 || r.X+r.W > float32(size[0]) || r.Y+r.H > float32(size[1]) {
							t.Fatalf("settings control %q is clipped: %+v", label, r)
						}
						return r
					}
					nav := check("设置分区导航")
					for _, section := range []struct{ title, control string }{{"存储目录", "添加目录…"}, {"保护清单", "解除保护 /Users/demo/Documents/keep"}, {"清理规则", "更新后需重新扫描"}, {"通用", "跟随系统"}, {"扫描条件", "500 MB"}} {
						if err := v.Click("定位到" + section.title); err != nil {
							t.Fatal(err)
						}
						check(section.control)
						if !v.Focused(section.title + "设置分区") {
							t.Fatal("section navigation did not transfer keyboard focus")
						}
						if r := check("设置分区导航"); r != nav || a.settingsJump != "" {
							t.Fatal("section navigation moved or retained a repeated scroll request")
						}
						if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
							if err := os.MkdirAll(dir, 0700); err != nil {
								t.Fatal(err)
							}
							f, err := os.Create(filepath.Join(dir, fmt.Sprintf("settings-%s-%s-%d-contrast-%t.png", section.title, appearance, size[0], contrast)))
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
					d := a.pages[page(scan.Large)]
					d.scanned = true
					if err := v.Click("500 MB"); err != nil {
						t.Fatal(err)
					}
					if a.config.MinSizeMB != 500 || !d.needsRescan() {
						t.Fatal("size control lost its existing setting and rescan behavior")
					}
					v.Advance(time.Second)
					if v.FramePending() {
						t.Fatal("settings navigation keeps requesting idle frames")
					}
				})
			}
		}
	}
}

func TestSettingsJumpContinuesTabOrderInDestination(t *testing.T) {
	store, _ := ruleUpdateFixture(t)
	for _, keyboard := range []bool{false, true} {
		for _, section := range []struct{ title, firstControl string }{
			{"通用", "跟随系统"}, {"扫描条件", "50 MB"}, {"存储目录", "14 天"},
			{"保护清单", "解除保护 /Users/demo/keep"}, {"清理规则", "检查更新"},
		} {
			t.Run(fmt.Sprintf("%s-keyboard-%t", section.title, keyboard), func(t *testing.T) {
				a := newApp("/Users/demo")
				a.page = settingsPage
				a.config.ProtectedPaths = []string{"/Users/demo/keep"}
				a.ruleStore = store
				a.ruleURL = "https://example.invalid/signed-rules.json"
				v := native.NewTester(a.view, 960, 680)
				label := "定位到" + section.title
				if keyboard {
					for i := 0; i < 60 && !v.Focused(label); i++ {
						v.Key(0, native.KeyTab)
					}
					if !v.Focused(label) {
						t.Fatal("section navigation is not keyboard reachable")
					}
					v.Key(0, native.KeyEnter)
				} else if err := v.Click(label); err != nil {
					t.Fatal(err)
				}
				if !v.Focused(section.title + "设置分区") {
					t.Fatal("jump left focus in the navigation")
				}
				v.Key(0, native.KeyTab)
				if !v.Focused(section.firstControl) {
					t.Fatalf("Tab did not enter the destination: want %q", section.firstControl)
				}
				if a.busy {
					t.Fatal("focus navigation activated a setting or rule operation")
				}
				v.Advance(time.Second)
				if v.FramePending() {
					t.Fatal("focus jump kept requesting frames")
				}
			})
		}
	}
}

// scrollUntilVisible scrolls the settings content until label is fully inside
// the 960x680 window with a non-zero size, then returns its bounds.
func scrollUntilVisible(t *testing.T, v *native.Tester, label string) native.Rect {
	t.Helper()
	const width, height = 960, 680
	var bounds native.Rect
	for range 60 {
		var ok bool
		bounds, ok = v.Find(label)
		if !ok {
			t.Fatalf("%s not found in settings", label)
		}
		visible := bounds.W > 0 && bounds.H > 0 && bounds.X >= 204 && bounds.Y >= 0 && bounds.X+bounds.W <= width && bounds.Y+bounds.H <= height
		if visible {
			return bounds
		}
		dy := float32(80)
		if bounds.Y < height/2 {
			dy = -dy
		}
		v.Scroll(600, 400, 0, dy)
		if moved, _ := v.Find(label); moved == bounds {
			break
		}
	}
	t.Fatalf("%s cannot be scrolled fully into the window: %+v", label, bounds)
	return bounds
}
