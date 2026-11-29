package ui

import (
	"image"
	colorpalette "image/color/palette"
	"image/draw"
	"image/gif"
	"os"
	"path/filepath"
	"testing"
	"time"

	native "github.com/egoist/mygo/ui"
)

func TestButtonMotionSettlesAndHonorsReduceMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		a := newApp("/Users/demo")
		v := native.NewTesterWith(a.view, 960, 680, native.TesterOptions{Preferences: native.Preferences{ReduceMotion: reduced}})
		r, ok := v.Find("开始扫描")
		if !ok {
			t.Fatal("missing primary action")
		}
		x, y := r.X+r.W/2, r.Y+r.H/2
		v.Move(x, y)
		v.Advance(time.Second)
		v.Press(x, y)
		v.Advance(80 * time.Millisecond)
		pressed, _ := v.Find("开始扫描")
		if reduced && pressed != r {
			t.Fatalf("reduced motion moved the primary action: %v -> %v", r, pressed)
		}
		if !reduced && (pressed.W >= r.W || pressed.W < r.W*.95) {
			t.Fatalf("press feedback was absent or excessive: %v -> %v", r, pressed)
		}
		// Releasing outside must cancel the press and restore the action.
		v.Release(200, 20)
		v.Move(200, 20)
		v.Advance(time.Second)
		if restored, _ := v.Find("开始扫描"); restored != r || a.busy || v.FramePending() {
			t.Fatalf("canceled press did not settle: rect=%v busy=%v pending=%v", restored, a.busy, v.FramePending())
		}
	}
}

func TestOverviewHoverMotionEvidence(t *testing.T) {
	a := newApp("/Users/demo")
	v := native.NewTester(a.view, 960, 680)
	// Let the hero scene finish drawing itself in before hovering.
	v.Advance(time.Second)
	r, _ := v.Find("AI 与开发快捷入口")
	v.Move(r.X+r.W/2, r.Y+r.H/2)
	var animation gif.GIF
	for range 8 {
		v.Advance(40 * time.Millisecond)
		if os.Getenv("SWEEP_SNAPSHOT_DIR") != "" {
			frame := image.NewPaletted(v.Image().Bounds(), colorpalette.Plan9)
			draw.FloydSteinberg.Draw(frame, frame.Bounds(), v.Image(), image.Point{})
			animation.Image = append(animation.Image, frame)
			animation.Delay = append(animation.Delay, 4)
		}
	}
	if v.FramePending() || a.busy {
		t.Fatal("hover kept requesting idle frames or started a scan")
	}
	if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		f, err := os.Create(filepath.Join(dir, "overview-hover.gif"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := gif.EncodeAll(f, &animation); err != nil {
			t.Fatal(err)
		}
	}
}
