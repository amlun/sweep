package ui

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"

	native "github.com/egoist/mygo/ui"
)

func spaceFixture() (*app, *pageData) {
	a := newApp("/Users/demo")
	a.page = page(scan.Space)
	d := a.pages[a.page]
	d.scanned = true
	d.result = scan.Result{Entries: []scan.Entry{
		{Path: a.home + "/Library", Name: "Library", Directory: true, Size: 28_000_000_000, State: scan.Partial},
		{Path: a.home + "/Documents", Name: "Documents", Directory: true, Size: 21_000_000_000, State: scan.Complete},
		{Path: a.home + "/Downloads", Name: "Downloads", Directory: true, Size: 12_000_000_000, State: scan.Complete},
		{Path: a.home + "/Movies", Name: "Movies", Directory: true, Size: 6_000_000_000, State: scan.Complete},
		{Path: a.home + "/Pictures", Name: "Pictures", Directory: true, Size: 4_000_000_000, State: scan.Complete},
		{Path: a.home + "/archive.zip", Name: "archive.zip", Size: 2_000_000_000, State: scan.Complete},
		{Path: a.home + "/notes.txt", Name: "notes.txt", Size: 200_000_000, State: scan.Complete},
		{Path: a.home + "/empty", Name: "empty", Directory: true, State: scan.Complete},
		{Path: a.home + "/private", Name: "private", Directory: true, State: scan.Unavailable},
	}, Skipped: 1}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	return a, d
}

func assertSpaceGeometry(t *testing.T, tiles []spaceTile) {
	t.Helper()
	var total, area float64
	for _, tile := range tiles {
		total += tile.weight
	}
	for i, tile := range tiles {
		r := tile.rect
		if math.IsNaN(float64(r.W)) || r.X < -1e-6 || r.Y < -1e-6 || r.W < 0 || r.H < 0 || r.X+r.W > 1.000001 || r.Y+r.H > 1.000001 {
			t.Fatalf("invalid tile bounds: %+v", r)
		}
		got := float64(r.W) * float64(r.H)
		area += got
		if math.Abs(got-tile.weight/total) > 2e-6 {
			t.Fatalf("tile area %.9f differs from byte share %.9f", got, tile.weight/total)
		}
		for _, other := range tiles[i+1:] {
			s := other.rect
			w, h := min(r.X+r.W, s.X+s.W)-max(r.X, s.X), min(r.Y+r.H, s.Y+s.H)-max(r.Y, s.Y)
			if w > 1e-6 && h > 1e-6 {
				t.Fatalf("tiles overlap: %+v %+v", r, s)
			}
		}
	}
	if len(tiles) > 0 && math.Abs(area-1) > 2e-6 {
		t.Fatalf("map leaves gaps or adds area: %.9f", area)
	}
}

func TestSpaceMapProportionsAndIncompleteMeasurements(t *testing.T) {
	_, d := spaceFixture()
	original := slices.Clone(d.result.Entries)
	d.prepareSpace()
	if d.space.bytes != 73_200_000_000 || d.space.withoutArea != 2 || len(d.space.tiles) != 7 || len(d.space.others) != 1 {
		t.Fatalf("measurement or aggregation mismatch: %+v", d.space)
	}
	if !d.space.tiles[0].partial || spaceSize(d.result.Entries[0]) != "28.0 GB +" || spaceSize(d.result.Entries[8]) != "不可读取" {
		t.Fatal("partial or unavailable measurement lost its state")
	}
	if !slices.EqualFunc(original, d.result.Entries, func(a, b scan.Entry) bool { return a.Path == b.Path && a.Size == b.Size && a.State == b.State }) {
		t.Fatal("map mutated the scanner's snapshot")
	}
	assertSpaceGeometry(t, d.space.tiles)
	for _, tile := range d.space.tiles {
		if tile.entry == 7 || tile.entry == 8 {
			t.Fatal("zero or unknown bytes invented a map area")
		}
	}
}

func TestSpaceSummaryIsPreparedOnceAndMarksTruncation(t *testing.T) {
	_, d := spaceFixture()
	d.result.Skipped = 0
	d.result.Entries[0].State = scan.Complete
	d.space.dirty = true
	d.prepareSpace()
	if strings.HasSuffix(d.space.headline, "+") || !strings.Contains(d.space.insight, "文件夹") {
		t.Fatalf("complete summary misreported: %q %q", d.space.headline, d.space.insight)
	}
	d.result.Truncated = true
	d.space.dirty = true
	d.prepareSpace()
	if !strings.HasSuffix(d.space.headline, "+") {
		t.Fatalf("truncated total shown as complete: %q", d.space.headline)
	}
}

func TestSpaceMapLimitsAndExtremeWeights(t *testing.T) {
	for _, count := range []int{0, 1, 48, 60, 20000} {
		_, d := spaceFixture()
		d.result.Entries = make([]scan.Entry, count)
		for i := range d.result.Entries {
			d.result.Entries[i] = scan.Entry{Path: fmt.Sprintf("/demo/%05d", i), Name: fmt.Sprintf("item-%05d", i), Size: int64(count - i), State: scan.Complete}
		}
		d.filter()
		d.prepareSpace()
		if len(d.space.tiles) > spaceTileLimit {
			t.Fatalf("%d items created %d tiles", count, len(d.space.tiles))
		}
		if count > spaceTileLimit && len(d.space.others) == 0 {
			t.Fatal("unbounded tail was not combined")
		}
		assertSpaceGeometry(t, d.space.tiles)
	}
	_, d := spaceFixture()
	d.result.Entries = []scan.Entry{{Path: "/a", Size: math.MaxInt64}, {Path: "/b", Size: math.MaxInt64}, {Path: "/c", Size: 1}}
	d.filter()
	d.prepareSpace()
	if d.space.bytes != math.MaxInt64 || d.space.weight <= 0 {
		t.Fatal("extreme logical sizes overflowed")
	}
	assertSpaceGeometry(t, d.space.tiles)
}

func TestSpaceMapAndKeyboardListSelectionStayLinked(t *testing.T) {
	a, d := spaceFixture()
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("空间图 Documents"); err != nil {
		t.Fatal(err)
	}
	if e, ok := d.focusedSpaceEntry(); !ok || e.Name != "Documents" || d.space.row != 1 {
		t.Fatal("tile did not select the corresponding list item")
	}
	if node, ok := v.Access("空间图 Documents"); !ok || !node.Selected {
		t.Fatal("selected tile lacks an accessible highlight")
	}
	if err := v.Click("Movies"); err != nil {
		t.Fatal(err)
	}
	if e, ok := d.focusedSpaceEntry(); !ok || e.Name != "Movies" {
		t.Fatal("list click did not update the map selection")
	}
	v.Key(0, native.KeyDown)
	if e, ok := d.focusedSpaceEntry(); !ok || e.Name != "Pictures" {
		t.Fatal("keyboard selection did not update detail")
	}
	if node, _ := v.Access("空间图 Pictures"); !node.Selected {
		t.Fatal("keyboard selection did not highlight its tile")
	}
	if err := v.Click("空间图 Library"); err != nil {
		t.Fatal(err)
	}
	v.Key(0, native.KeyRight)
	v.Key(0, native.KeySpace)
	if e, ok := d.focusedSpaceEntry(); !ok || e.Name != "Documents" {
		t.Fatal("map keyboard focus and activation did not select the next tile")
	}
	if a.busy || d.count != 0 {
		t.Fatal("read-only selection started filesystem work or cleanup selection")
	}
	v.Advance(time.Second)
	if v.FramePending() {
		t.Fatal("static map continuously requests frames")
	}
}

func TestSpaceMapOtherDirectoryAndAggregateHaveIndependentControls(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		t.Run(appearance, func(t *testing.T) {
			a, d := spaceFixture()
			a.config.Appearance = appearance
			path := a.home + "/其他"
			d.result.Entries[0].Name, d.result.Entries[0].Path = "其他", path
			d.filter()
			a.spaceCache[a.home] = spaceMeasurement{result: d.result, at: time.Now()}
			a.spaceCache[path] = spaceMeasurement{result: scan.Result{Entries: []scan.Entry{{Path: path + "/report.txt", Name: "report.txt", Size: 42, State: scan.Complete}}}, at: time.Now()}
			// The strict renderer rejects duplicate identities during construction.
			v := native.NewTester(a.view, 960, 680)
			if err := v.Click("空间图 其他"); err != nil {
				t.Fatal(err)
			}
			if e, ok := d.focusedSpaceEntry(); !ok || e.Path != path || d.space.aggregate {
				t.Fatal("real directory selection was overwritten by the aggregate")
			}
			if err := v.Click("空间图 小项汇总"); err != nil {
				t.Fatal(err)
			}
			if !d.space.aggregate || d.space.focusedPath != "" {
				t.Fatal("aggregate inherited the real directory's identity")
			}
			if _, ok := v.Find("打开所选目录"); ok {
				t.Fatal("aggregate exposes directory operations")
			}
			if err := v.Click("空间图 其他"); err != nil {
				t.Fatal(err)
			}
			if node, _ := v.Access("空间图 小项汇总"); node.Selected {
				t.Fatal("aggregate stayed highlighted after choosing the directory")
			}
			if err := v.Click("打开所选目录"); err != nil {
				t.Fatal(err)
			}
			if a.pages[a.page].scope != path || a.busy || !v.HasText("report.txt") {
				t.Fatal("other directory did not open its own cached measurement")
			}
			if err := v.Click("上一级"); err != nil {
				t.Fatal(err)
			}
			if a.pages[a.page].scope != a.home || a.busy {
				t.Fatal("could not return to the map containing both controls")
			}
		})
	}
}

func TestSpaceMapIdentityDoesNotDependOnAccessibleLabels(t *testing.T) {
	a, d := spaceFixture()
	path := a.home + "/小项汇总"
	d.result.Entries[0].Name, d.result.Entries[0].Path = "小项汇总", path
	d.filter()
	v := native.NewTester(a.view, 960, 680)
	var directory, aggregate native.Rect
	for _, node := range v.AccessAll() {
		if node.Name == "空间图 小项汇总" && node.Role == native.RoleListItem {
			if strings.HasPrefix(node.Description, path+"\n") {
				directory = node.Bounds
			} else {
				aggregate = node.Bounds
			}
		}
	}
	if directory.W <= 0 || aggregate.W <= 0 {
		t.Fatal("matching labels must still have independent controls")
	}
	v.ClickAt(directory.X+directory.W/2, directory.Y+directory.H/2)
	if e, ok := d.focusedSpaceEntry(); !ok || e.Path != path {
		t.Fatal("matching label redirected directory selection")
	}
	v.ClickAt(aggregate.X+aggregate.W/2, aggregate.Y+aggregate.H/2)
	if !d.space.aggregate || d.space.focusedPath != "" || a.busy {
		t.Fatal("matching label redirected aggregate selection")
	}
}

func TestSpaceMapDrilldownAndReturnUseBoundedCache(t *testing.T) {
	for _, method := range []string{"button", "double-click", "keyboard"} {
		t.Run(method, func(t *testing.T) {
			a, d := spaceFixture()
			child := a.home + "/Documents"
			a.spaceCache[a.home] = spaceMeasurement{result: d.result, at: time.Now()}
			a.spaceCache[child] = spaceMeasurement{result: scan.Result{Entries: []scan.Entry{{Path: child + "/report.txt", Name: "report.txt", Size: 42, State: scan.Complete}}}, at: time.Now()}
			v := native.NewTester(a.view, 1120, 760)
			if err := v.Click("空间图 Documents"); err != nil {
				t.Fatal(err)
			}
			switch method {
			case "button":
				if err := v.Click("打开所选目录"); err != nil {
					t.Fatal(err)
				}
			case "double-click":
				if err := v.Click("空间图 Documents"); err != nil {
					t.Fatal(err)
				}
			case "keyboard":
				v.Advance(time.Second)
				if err := v.Click("Documents"); err != nil {
					t.Fatal(err)
				}
				v.Key(0, native.KeyEnter)
			}
			if a.pages[a.page].scope != child || a.busy || !v.HasText("report.txt") {
				t.Fatal("directory drilldown did not use its cached read-only measurement")
			}
			if err := v.Click("上一级"); err != nil {
				t.Fatal(err)
			}
			if a.pages[a.page].scope != a.home || a.busy {
				t.Fatal("parent navigation failed after map drilldown")
			}
		})
	}
}

func TestSpaceDetailShowsAllocationWithoutReplacingLogicalSize(t *testing.T) {
	a, d := spaceFixture()
	d.result.Entries[1].Allocated = 10_000_000_000
	d.result.Entries[1].AllocatedKnown = true
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("Documents"); err != nil {
		t.Fatal(err)
	}
	if !v.HasText("21.0 GB · 占用 10.0 GB") {
		t.Fatal("allocation replaced or hid the logical size")
	}
}

func TestSpaceDetailKeepsLongPathsAndMeasurementReasonVisible(t *testing.T) {
	a, d := spaceFixture()
	d.result.Entries[1].Path = a.home + "/Documents/long-project-name/reports/retained-original-source-files"
	d.result.Entries[1].Note = "部分内容无权读取，已保留未计量的文件"
	d.filter()
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("Documents"); err != nil {
		t.Fatal(err)
	}
	for _, label := range []string{d.result.Entries[1].Note, "在 Finder 中显示", displayPath(d.result.Entries[1].Path, a.home)} {
		r, ok := v.Find(label)
		if !ok || r.Y < 0 || r.Y+r.H > 650 || r.X+r.W > 932.1 {
			t.Fatalf("detail content is inaccessible: %s %+v", label, r)
		}
	}
}

func TestSpaceSummaryShowsAllocationKindsAndAge(t *testing.T) {
	a, d := spaceFixture()
	now := time.Now()
	d.result.Allocated = 30_000_000_000
	d.result.AllocatedKnown = true
	d.result.Entries[1].Name = "photo.jpg"
	d.result.Entries[1].Directory = false
	d.result.Entries[1].Modified = now.Add(-2 * time.Hour)
	d.result.Entries[5].Modified = now.AddDate(-2, 0, 0)
	d.filter()
	v := native.NewTester(a.view, 1120, 760)
	for _, label := range []string{"逻辑", "占用 30.0 GB", "图片", "30 天内", "一年以上"} {
		if !v.HasText(label) {
			t.Fatalf("missing space summary %q", label)
		}
	}
}

func TestAggregateSelectionSurvivesTheNextFrame(t *testing.T) {
	a, d := spaceFixture()
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("空间图 小项汇总"); err != nil {
		t.Fatal(err)
	}
	v.Frame()
	if !d.space.aggregate || d.space.focusedPath != "" {
		t.Fatalf("next frame cleared the summary selection: aggregate=%v path=%q row=%d", d.space.aggregate, d.space.focusedPath, d.space.row)
	}
	if _, ok := v.Find("打开所选目录"); ok {
		t.Fatal("summary tile gained a directory action after the next frame")
	}
}

func TestSpaceMapSearchAndAggregationKeepPathsDistinct(t *testing.T) {
	a, d := spaceFixture()
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("空间图 小项汇总"); err != nil {
		t.Fatal(err)
	}
	if !d.space.aggregate || d.space.focusedPath != "" {
		t.Fatal("combined items were treated as a filesystem entry")
	}
	if _, ok := v.Find("打开所选目录"); ok {
		t.Fatal("aggregate exposes a path operation")
	}
	if err := v.Click("notes.txt"); err != nil {
		t.Fatal(err)
	}
	if e, ok := d.focusedSpaceEntry(); !ok || e.Name != "notes.txt" {
		t.Fatal("aggregate did not locate its individual entries")
	}
	if err := v.Click("搜索扫描结果"); err != nil {
		t.Fatal(err)
	}
	v.Type("Documents")
	if len(d.space.tiles) != 1 || d.space.bytes != 21_000_000_000 || d.space.focusedPath != "" || !v.HasText("匹配计量 21.0 GB") {
		t.Fatal("search did not filter the map or left a hidden path selected")
	}
	d.query = "no-match"
	d.filter()
	v.Frame()
	if !v.HasText("没有匹配项目") || len(d.space.tiles) != 0 {
		t.Fatal("empty search retained unrelated tiles")
	}
	d.query = "private"
	d.filter()
	v.Frame()
	if !v.HasText("暂无已计量容量") || !v.HasText("不可读取") {
		t.Fatal("unavailable result was presented as measured zero")
	}
}

func TestSpaceMapSnapshots(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{960, 1120} {
			height := 680
			if width == 1120 {
				height = 760
			}
			a, d := spaceFixture()
			a.config.Appearance = appearance
			v := native.NewTester(a.view, width, height)
			if err := v.Click("空间图 Library"); err != nil {
				t.Fatal(err)
			}
			v.Advance(300 * time.Millisecond)
			for _, label := range []string{"空间占用图", "打开所选目录", "在 Finder 中显示", "搜索扫描结果"} {
				r, ok := v.Find(label)
				if !ok || r.X < 220 || r.X+r.W > float32(width)-28+.1 || r.Y+r.H > float32(height)-30 {
					t.Fatalf("%s outside content: %+v", label, r)
				}
			}
			mapRect, _ := v.Find("空间占用图")
			var tileArea float32
			for _, tile := range d.space.tiles {
				name := "空间图 小项汇总"
				if tile.entry >= 0 {
					name = "空间图 " + d.result.Entries[tile.entry].Name
				}
				if r, ok := v.Find(name); ok {
					if r.W == 0 || r.H == 0 {
						continue // subpixel shares remain available in the list
					}
					if r.X < mapRect.X || r.Y < mapRect.Y || r.X+r.W > mapRect.X+mapRect.W+.1 || r.Y+r.H > mapRect.Y+mapRect.H+.1 {
						t.Fatalf("tile outside the map: %+v", r)
					}
					tileArea += r.W * r.H
				}
			}
			if tileArea < mapRect.W*mapRect.H*.8 {
				t.Fatalf("native tiles fail to fill the map: tiles=%f map=%+v", tileArea, mapRect)
			}
			if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("treemap-%s-%d.png", appearance, width)))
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
}

func TestSpaceMapLargeListStaysVirtualAndResizesWithoutRescanning(t *testing.T) {
	a, d := spaceFixture()
	d.result.Entries = make([]scan.Entry, 20000)
	for i := range d.result.Entries {
		d.result.Entries[i] = scan.Entry{Path: fmt.Sprintf("%s/folder-%05d", a.home, i), Name: fmt.Sprintf("folder-%05d", i), Size: int64(20000 - i), Directory: true, State: scan.Complete}
	}
	d.selected = make([]bool, len(d.result.Entries))
	d.filter()
	v := native.NewTester(a.view, 960, 680)
	if len(d.space.tiles) > spaceTileLimit {
		t.Fatal("map creates one control per scanned entry")
	}
	if len(v.AccessAll()) > 250 {
		t.Fatalf("large directory list builds beyond its viewport: %d nodes", len(v.AccessAll()))
	}
	geometry := &d.space.tiles[0]
	v.SetSize(1120, 760)
	if &d.space.tiles[0] != geometry || a.busy {
		t.Fatal("resize rebuilt the map or scanned the filesystem")
	}
	if err := v.Click("空间图 小项汇总"); err != nil {
		t.Fatal(err)
	}
	if _, ok := d.focusedSpaceEntry(); ok || a.busy {
		t.Fatal("aggregated files obtained an individual path or started a scan")
	}
	v.Advance(time.Second)
	if v.FramePending() {
		t.Fatal("large static map keeps requesting frames")
	}
}

func BenchmarkSpaceMap20000(b *testing.B) {
	_, d := spaceFixture()
	d.result.Entries = make([]scan.Entry, 20000)
	for i := range d.result.Entries {
		d.result.Entries[i] = scan.Entry{Path: fmt.Sprintf("/demo/%05d", i), Size: int64(20000 - i), State: scan.Complete}
	}
	d.filter()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		d.space.dirty = true
		d.prepareSpace()
	}
}
