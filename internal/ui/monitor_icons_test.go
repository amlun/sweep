package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

func TestProcessIconsRenderCachedBitmapAndFallbackWithoutIO(t *testing.T) {
	a := newApp("/Users/demo")
	pixels := image.NewRGBA(image.Rect(0, 0, 24, 24))
	want := color.RGBA{R: 241, G: 17, B: 197, A: 255}
	draw.Draw(pixels, pixels.Bounds(), &image.Uniform{C: want}, image.Point{}, draw.Src)
	a.iconCache["process:/Applications/Example.app"] = &appIcon{bitmap: native.NewBitmap(pixels)}
	v := native.NewTester(func(c *native.Context) {
		a.applyTheme(c)
		native.Row(c).Gap(8).Children(func() {
			a.processIcon(c, system.Process{PID: 11, AppPath: "/Applications/Example.app"})
			a.processIcon(c, system.Process{PID: 12})
		})
	}, 80, 32)
	img := v.Image()
	if got := img.RGBAAt(12, 12); got != want {
		t.Fatalf("cached app bitmap was not rendered: got %v, want %v", got, want)
	}
	if got := img.RGBAAt(44, 12); got == want {
		t.Fatal("process without a bundle inherited another process's icon")
	}
	if img.RGBAAt(44, 12).A == 0 {
		t.Fatal("generic process fallback is invisible")
	}
	if len(a.iconQueue) != 0 || len(a.iconCache) != 1 {
		t.Fatal("headless fallback unexpectedly requested icon IO")
	}
}

func TestProcessIconRequestsDeduplicateAndCacheFailures(t *testing.T) {
	a := newApp("/Users/demo")
	a.win = &mygo.Window{}
	const path = "/Applications/Example.app"
	const key = "process:" + path
	for range 20 {
		a.cachedFileIcon(key, path)
	}
	if len(a.iconQueue) != 1 || len(a.iconCache) != 1 {
		t.Fatal("helper processes repeatedly queued the same bundle icon")
	}
	job := <-a.iconQueue
	if job.path != path || job.key != key {
		t.Fatalf("wrong icon request: %+v", job)
	}
	// A completed failed native lookup has no bitmap. It must be negatively
	// cached rather than retried on every frame or every process sample.
	a.iconCache[key].pending = false
	for range 20 {
		a.cachedFileIcon(key, path)
	}
	if len(a.iconQueue) != 0 {
		t.Fatal("failed lookup is retried on each frame")
	}
}

func TestProcessIconQueueAndLRUStayBounded(t *testing.T) {
	a := newApp("/Users/demo")
	a.win = &mygo.Window{}
	for i := range 1000 {
		key := fmt.Sprintf("process:/Applications/App%d.app", i)
		a.cachedFileIcon(key, key)
	}
	if len(a.iconQueue) != cap(a.iconQueue) || len(a.iconCache) != cap(a.iconQueue) {
		t.Fatalf("full work queue did not provide bounded backpressure: queue=%d cache=%d", len(a.iconQueue), len(a.iconCache))
	}
	for len(a.iconQueue) > 0 {
		job := <-a.iconQueue
		a.iconCache[job.key].pending = false
	}
	for i := range 128 {
		key := fmt.Sprintf("completed-%d", i)
		a.cachedFileIcon(key, key)
		job := <-a.iconQueue
		a.iconCache[job.key].pending = false
	}
	if len(a.iconCache) != 128 {
		t.Fatalf("icon cache exceeded or missed its bound: %d", len(a.iconCache))
	}
	a.cachedFileIcon("completed-0", "completed-0")
	a.cachedFileIcon("new", "new")
	if a.iconCache["completed-0"] == nil || a.iconCache["completed-1"] != nil || len(a.iconCache) != 128 {
		t.Fatal("icon cache did not evict its least recently used completed entry")
	}
}

func BenchmarkProcessIconCacheHit(b *testing.B) {
	a := newApp("/Users/demo")
	const key = "process:/Applications/Example.app"
	a.iconCache[key] = &appIcon{}
	b.ReportAllocs()
	for b.Loop() {
		a.cachedFileIcon(key, "/Applications/Example.app")
	}
}
