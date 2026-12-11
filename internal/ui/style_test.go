package ui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	native "github.com/egoist/mygo/ui"
)

func TestGlassMonitorAndAIKeepControlsReachable(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			for _, screen := range []string{"monitor", "ai"} {
				t.Run(fmt.Sprintf("%s-%s-%d", screen, appearance, size[0]), func(t *testing.T) {
					a := monitorChartsFixture()
					labels := []string{"暂停", "选择网络接口", "电池电量图", "91000"}
					if screen == "ai" {
						var d *pageData
						a, d = aiManagementFixture()
						d.ai.availability, d.ai.purpose = "可清理", "会话历史"
						d.filter()
						labels = []string{"选择会话 会话记录", "在 Finder 中显示", "移入废纸篓…", "返回 AI 与开发"}
					}
					a.config.Appearance = appearance
					v := native.NewTester(a.view, size[0], size[1])
					v.SetVibrancy(true)
					v.Frame()
					if screen == "ai" {
						if err := v.Click("查看 会话记录"); err != nil {
							t.Fatal(err)
						}
					}
					for _, label := range labels {
						r, ok := v.Find(label)
						if !ok || r.W <= 0 || r.H <= 0 || r.X < 192 || r.Y < 0 || r.X+r.W > float32(size[0]) || r.Y+r.H > float32(size[1]) {
							t.Fatalf("glass control %q is clipped: %+v", label, r)
						}
					}
					if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
						if err := os.MkdirAll(dir, 0700); err != nil {
							t.Fatal(err)
						}
						f, err := os.Create(filepath.Join(dir, fmt.Sprintf("glass-%s-%s-%d.png", screen, appearance, size[0])))
						if err != nil {
							t.Fatal(err)
						}
						err = png.Encode(f, v.Image())
						f.Close()
						if err != nil {
							t.Fatal(err)
						}
					}
					v.Advance(time.Second)
					if v.FramePending() {
						t.Fatal("static glass page keeps requesting frames")
					}
				})
			}
		}
	}
}

func TestGlassAccessibilityFallbackIsOpaqueAndStatic(t *testing.T) {
	for _, dark := range []bool{false, true} {
		muted, divider, border := native.Hex("#52525A"), native.Hex("#C8C8D0"), native.Hex("#e1e7eb")
		if dark {
			muted, divider, border = native.Hex("#C4C4CC"), native.Hex("#4A4A52"), native.Hex("#383f47")
		}
		opaque := surfacePalette(dark, false, native.Preferences{})
		if opaque.muted != muted || opaque.sidebarDivider != divider || opaque.border != border {
			t.Fatal("secondary text or sidebar divider changed the approved color hierarchy")
		}
		glass := surfacePalette(dark, true, native.Preferences{})
		if glass.muted != muted || glass.sidebarDivider != divider.Alpha(.90) || glass.border != border.Alpha(.90) {
			t.Fatal("glass changed text opacity or divider and card border handling")
		}
		for _, surface := range []struct {
			color native.Color
			alpha float32
		}{{glass.canvas, .78}, {glass.side, .58}, {glass.card, .84}, {glass.cardBottom, .80}, {glass.soft, .74}} {
			if surface.color.A != native.Hex("#ffffff").Alpha(surface.alpha).A || surface.color.A == 255 {
				t.Fatal("glass surface opacity changed or lost translucency")
			}
		}
		if glass.text.A != 255 || glass.control.A != 255 {
			t.Fatal("glass surfaces lost translucency or control legibility")
		}
		for _, preferences := range []native.Preferences{{ReduceTransparency: true}, {HighContrast: true}} {
			fallback := surfacePalette(dark, true, preferences)
			if fallback.canvas.A != 255 || fallback.side.A != 255 || fallback.card.A != 255 || fallback.cardBottom.A != 255 || fallback.soft.A != 255 || fallback.shadow.A != 0 {
				t.Fatal("accessibility settings did not restore opaque surfaces")
			}
			if fallback.sidebarDivider.A != 255 {
				t.Fatal("accessibility settings did not restore an opaque sidebar divider")
			}
			if preferences.HighContrast && (fallback.muted != fallback.text || fallback.rim != fallback.text || fallback.sidebarDivider != fallback.border || fallback.border != fallback.text) {
				t.Fatal("high contrast did not strengthen labels and surface edges")
			}
		}
		a := newApp("/Users/demo")
		if dark {
			a.config.Appearance = "dark"
		}
		a.page = settingsPage
		v := native.NewTester(a.view, 960, 680)
		v.SetVibrancy(true)
		v.Frame()
		if !a.themeVibrant || a.palette.card.A == 255 {
			t.Fatal("available native material did not enable glass surfaces")
		}
		v.SetPreferences(native.Preferences{ReduceTransparency: true, HighContrast: true, ReduceMotion: true})
		v.Frame()
		if a.themeVibrant || a.palette.card.A != 255 {
			t.Fatal("accessibility preference changes did not reach the view")
		}
		if err := v.Click("概览"); err != nil {
			t.Fatal(err)
		}
		if !v.HasText("开始扫描") {
			t.Fatal("primary action missing after changing accessibility preferences")
		}
		v.Advance(time.Second)
		if v.FramePending() {
			t.Fatal("glass styling requested continuous idle frames")
		}
	}
}
