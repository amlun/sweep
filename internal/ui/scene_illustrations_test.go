package ui

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	native "github.com/egoist/mygo/ui"
)

func TestSceneIllustrationsThemesAndMotion(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, contrast := range []bool{false, true} {
			for _, reduced := range []bool{false, true} {
				for _, symbol := range []string{"hero", "smart-clean", "deep-clean", "apps", "space", "disk", "large", "code", "file", "package", "folder", "copy", "clock", "trash", "search", "launch"} {
					t.Run(fmt.Sprintf("%s-dark%t-contrast%t-reduced%t", symbol, dark, contrast, reduced), func(t *testing.T) {
						a := newApp("/Users/demo")
						preferences := native.Preferences{HighContrast: contrast, ReduceMotion: reduced}
						a.palette = surfacePalette(dark, false, preferences)
						v := native.NewTesterWith(func(c *native.Context) {
							c.Root().Background(a.palette.canvas)
							native.Column(c).Padding(12).Children(func() { a.sceneIllustration(c, symbol, 280, 192) })
						}, 304, 216, native.TesterOptions{Preferences: preferences})
						v.Advance(80 * time.Millisecond)
						entering := append([]byte(nil), v.Image().Pix...)
						v.Advance(180 * time.Millisecond)
						changed := !bytes.Equal(entering, v.Image().Pix)
						if reduced && changed {
							t.Fatal("reduced motion still animates entry")
						}
						if !reduced && !changed {
							t.Fatal("main artwork did not animate on entry")
						}
						v.Advance(time.Second)
						bounds, ok := v.Find("整理主题插画")
						if !ok || bounds.X < 0 || bounds.Y < 0 || bounds.X+bounds.W > 304 || bounds.Y+bounds.H > 216 {
							t.Fatalf("illustration clipped: %+v", bounds)
						}
						v.Advance(time.Second)
						first := append([]byte(nil), v.Image().Pix...)
						if v.FramePending() {
							t.Fatal("resting illustration keeps requesting frames")
						}
						v.Move(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
						v.Advance(time.Second)
						moved := !bytes.Equal(first, v.Image().Pix)
						if reduced && moved {
							t.Fatal("reduced motion still moves illustration")
						}
						if !reduced && !moved {
							t.Fatal("hover did not produce layered depth")
						}
						if v.FramePending() {
							t.Fatal("hover animation did not settle")
						}
						v.Move(1, 1)
						v.Advance(time.Second)
						if !bytes.Equal(first, v.Image().Pix) || v.FramePending() {
							t.Fatal("pointer exit did not restore the resting scene")
						}
						if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" && !reduced {
							if err := os.MkdirAll(dir, 0700); err != nil {
								t.Fatal(err)
							}
							f, err := os.Create(filepath.Join(dir, fmt.Sprintf("scene-%s-dark%t-contrast%t.png", symbol, dark, contrast)))
							if err != nil {
								t.Fatal(err)
							}
							err = png.Encode(f, v.Image())
							f.Close()
							if err != nil {
								t.Fatal(err)
							}
						}
					})
				}
			}
		}
	}
}

func TestSceneVariantsRemainDistinct(t *testing.T) {
	symbols := []string{"hero", "smart-clean", "deep-clean", "apps", "space", "disk", "large", "code", "file", "package", "folder", "copy", "clock", "trash", "search", "launch"}
	seen := make(map[string]string)
	for _, symbol := range symbols {
		a := newApp("/Users/demo")
		a.palette = lightPalette
		v := native.NewTester(func(c *native.Context) {
			c.Root().Background(a.palette.canvas)
			a.sceneIllustration(c, symbol, 280, 192)
		}, 280, 192)
		v.Advance(time.Second)
		pixels := string(v.Image().Pix)
		if previous, ok := seen[pixels]; ok {
			t.Fatalf("%s and %s render identical illustrations", previous, symbol)
		}
		seen[pixels] = symbol
	}
}

func TestSceneHoverAnimatesAndRemovalSettles(t *testing.T) {
	a := newApp("/Users/demo")
	a.palette = lightPalette
	visible := true
	symbol := "apps"
	v := native.NewTester(func(c *native.Context) {
		c.Root().Background(a.palette.canvas)
		if visible {
			a.sceneIllustration(c, symbol, 280, 192)
		}
	}, 304, 216)
	v.Advance(time.Second)
	rest := append([]byte(nil), v.Image().Pix...)
	v.Move(140, 96)
	v.Advance(120 * time.Millisecond)
	middle := append([]byte(nil), v.Image().Pix...)
	v.Advance(time.Second)
	end := append([]byte(nil), v.Image().Pix...)
	if bytes.Equal(rest, middle) || bytes.Equal(middle, end) || v.FramePending() {
		t.Fatal("hover did not animate through an intermediate frame and settle")
	}
	symbol = "copy"
	v.Frame()
	v.Advance(time.Second)
	visible = false
	v.Frame()
	v.Advance(time.Second)
	if v.FramePending() {
		t.Fatal("removed scene keeps requesting animation frames")
	}
}
