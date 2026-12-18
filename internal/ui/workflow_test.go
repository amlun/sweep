package ui

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
	native "github.com/egoist/mygo/ui"
)

func TestSpaceLongRootFitsHeaderAndKeepsNavigation(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{960, 1120} {
			for _, name := range []string{strings.Repeat("很长的目录", 10), strings.Repeat("archive-", 30)} {
				t.Run(fmt.Sprintf("%s-%d-%d", appearance, width, len(name)), func(t *testing.T) {
					a := newApp("/Users/demo")
					a.config.Appearance = appearance
					a.page = page(scan.Space)
					root := filepath.Join(a.home, name)
					parent := filepath.Join(root, "Documents")
					d := a.pages[a.page]
					d.scopeRoot, d.scope = root, filepath.Join(parent, "Reports")
					d.scanned = true
					// Cached ancestors keep this navigation test independent of personal files.
					measurement := spaceMeasurement{at: time.Now(), result: scan.Result{Entries: []scan.Entry{{Name: "document", Path: filepath.Join(root, "document"), Size: 42, State: scan.Complete}}}}
					a.spaceCache[root], a.spaceCache[parent] = measurement, measurement
					v := native.NewTester(a.view, width, 680)
					button, ok := v.Find("起始目录")
					if !ok || button.W > 140.5 || button.W <= 0 {
						t.Fatalf("root button is not bounded: %+v", button)
					}
					for _, label := range []string{"上一级", "选择目录…", "重新扫描"} {
						r, ok := v.Find(label)
						if !ok || r.X < button.X+button.W || r.X+r.W > float32(width)-28 || r.Y+r.H > 680 {
							t.Fatalf("%s overlaps the breadcrumb or leaves the window: %+v", label, r)
						}
					}
					if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" && strings.HasPrefix(name, "很") {
						if err := os.MkdirAll(dir, 0700); err != nil {
							t.Fatal(err)
						}
						f, err := os.Create(filepath.Join(dir, fmt.Sprintf("space-long-root-%s-%d.png", appearance, width)))
						if err != nil {
							t.Fatal(err)
						}
						err = png.Encode(f, v.Image())
						f.Close()
						if err != nil {
							t.Fatal(err)
						}
					}
					if err := v.Click("上一级"); err != nil {
						t.Fatal(err)
					}
					if a.pages[a.page].scope != parent || a.busy {
						t.Fatal("parent navigation did not use the cached ancestor")
					}
					if err := v.Click("起始目录"); err != nil {
						t.Fatal(err)
					}
					if a.pages[a.page].scope != root || a.busy {
						t.Fatal("truncated root button lost its navigation target")
					}
				})
			}
		}
	}
}

func TestInitialScanShowsActivityInsteadOfReadyState(t *testing.T) {
	// Progress arrives faster than a numeric roll settles; the counters
	// must show the new value in the same frame, without ghosting the old.
	t.Run("counters switch directly", func(t *testing.T) {
		a := newApp("/Users/demo")
		a.page = page(scan.Smart)
		a.busy = true
		a.cancel = func() {}
		a.progress = scan.Progress{Phase: "检查应用缓存", Files: 60871, Bytes: 786_000_000, Candidates: 7}
		v := native.NewTester(a.view, 960, 680)
		v.Advance(time.Second)
		a.progress = scan.Progress{Phase: "检查应用缓存", Files: 93018, Bytes: 1_100_000_000, Candidates: 11}
		v.Frame()
		if !v.HasText("93018") || !v.HasText("1.1 GB") || v.HasText("60871") || v.HasText("786 MB") {
			t.Fatalf("counters keep the previous value: %v", v.Texts())
		}
		label, ok := v.Find("已检查文件")
		if !ok {
			t.Fatal("counter label missing")
		}
		counters := func() []byte {
			img := v.Image()
			s := float32(img.Bounds().Dx()) / 960
			var out []byte
			for y := int((label.Y - 36) * s); y < int(label.Y*s); y++ {
				out = append(out, img.Pix[y*img.Stride:(y+1)*img.Stride]...)
			}
			return out
		}
		now := counters()
		v.Advance(time.Second)
		if !bytes.Equal(now, counters()) {
			t.Fatal("counters still animate after a progress update")
		}
	})
	for _, appearance := range []string{"light", "dark"} {
		a := newApp("/Users/demo")
		a.page = page(scan.Deep)
		a.config.Appearance = appearance
		a.busy = true
		a.cancel = func() {}
		a.progress = scan.Progress{Phase: "检查开发缓存", Path: "/Users/demo/Library/Caches/Editor", Files: 1234, Bytes: 250_000_000, Candidates: 24}
		v := native.NewTester(a.view, 960, 680)
		if v.HasText("准备扫描") || !v.HasText("检查开发缓存") || !v.HasText("已检查文件") || !v.HasText("候选项目") || !v.HasText("1234") || !v.HasText("250 MB") {
			t.Fatal("active scan still shows ready state or omits measured progress")
		}
		for _, label := range []string{"取消任务", "候选项目"} {
			if r, ok := v.Find(label); !ok || r.X+r.W > 960 || r.Y+r.H > 680 {
				t.Fatalf("%s leaves the window: %+v", label, r)
			}
		}
		if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, "scan-progress-"+appearance+".png"))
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
}

func TestDisplayPathHonorsDirectoryBoundary(t *testing.T) {
	a := newApp("/Users/al")
	a.page = page(scan.Large)
	a.pages[a.page].scope = "/Users/alice/Downloads"
	v := native.NewTester(a.view, 960, 680)
	if v.HasText("~ice/Downloads") || !v.HasText("/Users/alice/Downloads") {
		t.Fatal("prefix collision corrupted sibling user home path")
	}
	a.pages[a.page].scope = "/Users/al/Downloads"
	v.Frame()
	if !v.HasText("~/Downloads") {
		t.Fatal("expected ~/Downloads for home subdirectory")
	}
}

func TestStaleAndReadOnlyCancelNoticesDoNotPolluteUnscannedPages(t *testing.T) {
	a := newApp("/Users/demo")
	a.config.ProtectedPaths = []string{"/Users/demo/Library/Caches/one"}
	a.page = settingsPage
	v := native.NewTester(a.view, 960, 680)
	if !v.HasText("100 MB") || v.HasText("100 MiB") {
		t.Fatal("expected decimal MB unit in settings")
	}
	scrollUntilVisible(t, v, "解除保护 /Users/demo/Library/Caches/one")
	if err := v.Click("解除保护 /Users/demo/Library/Caches/one"); err != nil {
		t.Fatal(err)
	}
	a.page = page(scan.Smart)
	v.Frame()
	if v.HasText("请重新扫描后再清理") {
		t.Fatal("unscanned page showed stale cleanup warning")
	}

	a.page = page(scan.Space)
	spaceData := a.pages[a.page]
	spaceData.result.Canceled = true
	v.Frame()
	if v.HasText("请重新扫描后再清理") || !v.HasText("扫描已取消") {
		t.Fatal("read-only canceled page showed cleanup warning instead of cancel notice")
	}
}

func TestCleanupSoftInvalidatesSpaceMeasurement(t *testing.T) {
	a := newApp("/Users/demo")
	d := a.pages[page(scan.Space)]
	d.scanned = true
	d.result.Entries = []scan.Entry{{Path: "/Users/demo/Downloads", Name: "Downloads", Size: 100, Directory: true, State: scan.Complete}}
	d.filter()
	a.spaceCache[a.home] = spaceMeasurement{result: d.result, at: time.Now()}
	a.spaceCache["/Users/demo/Downloads"] = spaceMeasurement{at: time.Now()}

	// Cleanup and uninstall share this invalidation path. Space keeps its last
	// measurement so reopening the page does not force another full analysis.
	a.markPagesStale(page(scan.Applications))
	if len(a.spaceCache) != 2 || !d.stale {
		t.Fatalf("cleanup should soft-invalidate space: cache=%d stale=%v", len(a.spaceCache), d.stale)
	}
	a.navigate(page(scan.Space))
	v := native.NewTester(a.view, 960, 680)
	if !v.HasText("清理后容量可能已变化，可刷新") || v.HasText("请重新扫描后再清理") || !v.HasText("Downloads") {
		t.Fatal("space measurement should stay browsable with a soft refresh hint")
	}

	// A completed refresh (same path as start after acceptSpaceResult) clears stale.
	fresh := scan.Result{Entries: []scan.Entry{{Path: "/Users/demo/refreshed", Name: "refreshed", Size: 42, State: scan.Complete}}}
	if a.acceptSpaceResult(d, fresh, time.Now()) {
		t.Fatal("completed scan was replaced with a cached result")
	}
	d.result, d.stale, d.cached, d.scannedAt = fresh, false, false, time.Now()
	d.selected = make([]bool, len(fresh.Entries))
	d.filter()
	a.openSpace(a.home)
	v.Frame()
	if !v.HasText("refreshed") || v.HasText("清理后容量可能已变化，可刷新") || a.pages[page(scan.Space)].stale {
		t.Fatal("fresh space measurement was not shown without a stale notice")
	}
}

func TestProtectSelectedPrunesEntriesAndThresholdChangeMarksStale(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = page(scan.Smart)
	d := a.pages[a.page]
	d.scanned = true
	d.result.Entries = []scan.Entry{
		{Path: "/Users/demo/Library/Caches/Alpha", Name: "Alpha", Category: "应用缓存", Size: 100, Removable: true},
		{Path: "/Users/demo/Library/Caches/Beta", Name: "Beta", Category: "应用缓存", Size: 200, Removable: true},
	}
	d.selected = []bool{true, false}
	d.recount()
	d.filter()

	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("保护所选"); err != nil {
		t.Fatal(err)
	}
	if len(a.config.ProtectedPaths) != 1 || a.config.ProtectedPaths[0] != "/Users/demo/Library/Caches/Alpha" {
		t.Fatalf("unexpected protected paths: %+v", a.config.ProtectedPaths)
	}
	if err := v.Click("展开分类 应用缓存"); err != nil {
		t.Fatal(err)
	}
	if v.HasText("Alpha") || !v.HasText("Beta") {
		t.Fatal("protected entry remained in cleanup list or sibling disappeared")
	}

	a.page = settingsPage
	v.Frame()
	scrollUntilVisible(t, v, "30 天")
	if err := v.Click("30 天"); err != nil {
		t.Fatal(err)
	}
	a.page = page(scan.Smart)
	v.Frame()
	if !v.HasText("请重新扫描后再清理") {
		t.Fatal("changing cache retention days did not invalidate prior smart scan")
	}
}

func TestProtectionQuotaOverflowPreservesSelectionAndCanceledEmptyState(t *testing.T) {
	a := newApp("/Users/demo")
	for i := 0; i < 999; i++ {
		a.config.ProtectedPaths = append(a.config.ProtectedPaths, fmt.Sprintf("/Users/demo/keep/%d", i))
	}
	a.page = page(scan.Smart)
	d := a.pages[a.page]
	d.scanned = true
	d.result.Entries = []scan.Entry{
		{Path: "/Users/demo/Library/Caches/One", Name: "One", Category: "应用缓存", Size: 100, Removable: true},
		{Path: "/Users/demo/Library/Caches/Two", Name: "Two", Category: "应用缓存", Size: 200, Removable: true},
	}
	d.selected = []bool{true, true}
	d.recount()
	d.filter()

	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("保护所选"); err != nil {
		t.Fatal(err)
	}
	if len(a.config.ProtectedPaths) != 999 || d.count != 2 || !strings.Contains(a.message, "1000") {
		t.Fatalf("quota overflow silently dropped selection: protected=%d count=%d msg=%q", len(a.config.ProtectedPaths), d.count, a.message)
	}

	a.page = page(scan.Large)
	large := a.pages[a.page]
	large.scanned = true
	large.result.Canceled = true
	v.Frame()
	if !v.HasText("扫描已取消") {
		t.Fatal("canceled empty scan showed misleading empty state")
	}
}
