package ui

import (
	"fmt"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func monitorChartsFixture() *app {
	a := monitorReviewFixture()
	a.monitor.Processes[0].Name = "Terminal"
	a.monitor.Memory.FreeReady, a.monitor.Memory.InactiveReady, a.monitor.Memory.PurgeableReady = true, true, true
	a.monitor.Memory.Free, a.monitor.Memory.Inactive, a.monitor.Memory.Purgeable = 4<<30, 2<<30, 1<<30
	a.monitor.Battery.Health, a.monitor.Battery.HealthReady, a.monitor.Battery.Cycles, a.monitor.Battery.CyclesReady = 96, true, 42, true
	for i := range 30 {
		sample := a.monitor
		sample.CPU = float64(12 + i%8*4)
		sample.Memory.Used = uint64(10+i%4) << 30
		sample.Disks = []system.Rate{{Name: "disk0", In: float64((i%7 + 1) * 4_000_000)}, {Name: "disk1", In: 500_000}}
		sample.Network = []system.Rate{{Name: "en0", In: float64((i%6 + 1) * 2_000_000), Out: float64((i%4 + 1) * 500_000)}, {Name: "utun4", In: float64((i%6 + 1) * 2_000_000), Out: float64((i%4 + 1) * 500_000)}}
		a.monitorHistory.add(sample)
		a.monitor = sample
	}
	return a
}

func TestMonitorChartsKeepMetricsAndProcessesReachable(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			t.Run(fmt.Sprintf("%s-%d", appearance, size[0]), func(t *testing.T) {
				a := monitorChartsFixture()
				a.config.Appearance = appearance
				v := native.NewTester(a.view, size[0], size[1])
				for _, label := range []string{"CPU 趋势", "内存趋势", "已用 46%", "磁盘吞吐", "网络", "电池", "disk0", "en0", "充电中", "80%", "PID", "91000"} {
					r, ok := v.Find(label)
					if !ok || r.W <= 0 || r.H <= 0 || r.X < 192 || r.Y < 0 || r.X+r.W > float32(size[0]) || r.Y+r.H > float32(size[1]) {
						t.Fatalf("metric %q clipped: %+v", label, r)
					}
				}
				for _, metric := range []struct{ title, trend, value, last string }{{"CPU", "CPU 趋势", "32.0%", "优先级"}, {"内存", "内存趋势", "11.8 GB", "可清除"}} {
					title, _ := v.Find(metric.title)
					trend, _ := v.Find(metric.trend)
					value, valueOK := v.Find(metric.value)
					last, ok := v.Find(metric.last)
					if trend.H < 76 || !valueOK || value.X+value.W > trend.X-12 || value.Y < trend.Y || value.Y+value.H > trend.Y+trend.H || !ok || last.Y < trend.Y+trend.H || last.Y+last.H > title.Y-12+184-12 {
						t.Fatalf("expanded %s chart clipped its details: chart=%+v detail=%+v", metric.title, trend, last)
					}
				}
				cpuTrend, _ := v.Find("CPU 趋势")
				memoryTrend, _ := v.Find("内存趋势")
				if cpuTrend.Y != memoryTrend.Y || cpuTrend.H != memoryTrend.H {
					t.Fatal("CPU and memory charts are not aligned")
				}
				for _, node := range v.AccessAll() {
					if strings.Contains(node.Name, "可切换查看") {
						t.Fatal("throughput card retained its redundant footer")
					}
				}
				battery, _ := v.Find("电池状态")
				for _, label := range []string{"电池电量图", "充电中", "健康 96% · 循环 42"} {
					r, ok := v.Find(label)
					if !ok || math.Abs(float64(r.X+r.W/2-battery.X-battery.W/2)) > 1 || r.Y < battery.Y || r.Y+r.H > battery.Y+battery.H {
						t.Fatalf("battery content %q is not centered or escaped its panel: content=%+v panel=%+v", label, r, battery)
					}
				}
				gauge, _ := v.Find("电池电量图")
				value, _ := v.Find("80%")
				if math.Abs(float64(value.X+value.W/2-(gauge.X+49))) > 1 || math.Abs(float64(value.Y+value.H/2-(gauge.Y+24))) > 1 {
					t.Fatalf("percentage is not centered within the battery body: value=%+v gauge=%+v", value, gauge)
				}
				if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("monitor-charts-%s-%d.png", appearance, size[0])))
					if err != nil {
						t.Fatal(err)
					}
					err = png.Encode(f, v.Image())
					f.Close()
					if err != nil {
						t.Fatal(err)
					}
				}
				if err := v.Click("选择网络接口"); err != nil {
					t.Fatal(err)
				}
				if err := v.Click("utun4"); err != nil {
					t.Fatal(err)
				}
				if !v.HasText("utun4") {
					t.Fatal("VPN interface hidden by chart")
				}
				scrollMonitorTo(t, v, "91007", size[0], size[1])
				if !v.HasText("Helper-7") {
					t.Fatal("last process inaccessible after adding charts")
				}
				stopped := false
				a.monitorStop = func() { stopped = true }
				if err := v.Click("暂停"); err != nil {
					t.Fatal(err)
				}
				if !stopped || !a.monitorPaused || !v.HasText("80%") || a.monitorHistory.count != 30 {
					t.Fatal("pause erased chart data or left sampling active")
				}
				v.Advance(time.Second)
				if v.FramePending() {
					t.Fatal("paused charts continuously request frames")
				}
			})
		}
	}
}

func TestMonitorRateSummariesDoNotInventAggregateTraffic(t *testing.T) {
	a := monitorChartsFixture()
	a.monitor.Network = []system.Rate{{Name: "en0", In: 2_000_000, Out: 1_000_000}, {Name: "utun4", In: 2_000_000, Out: 1_000_000}}
	a.monitor.Disks = []system.Rate{{Name: "disk0", In: 3_000_000}, {Name: "disk1", In: 7_000_000}}
	a.monitorHistory.add(a.monitor)
	v := native.NewTester(a.view, 960, 680)
	for _, label := range []string{"↓ 2.0 MB/s", "↑ 1.0 MB/s", "3.0 MB/s"} {
		if !v.HasText(label) {
			t.Fatalf("missing independent rate %q", label)
		}
	}
	for _, label := range []string{"↓ 4.0 MB/s", "↑ 2.0 MB/s", "10.0 MB/s"} {
		if v.HasText(label) {
			t.Fatalf("invented aggregate rate %q", label)
		}
	}
}

func TestBatteryGaugeRendersChargeWithoutInventingUnknownValues(t *testing.T) {
	for _, theme := range []palette{lightPalette, darkPalette} {
		accentPixels := func(percent float64, ready bool) int {
			v := native.NewTester(func(c *native.Context) {
				c.Root().Background(theme.bg)
				native.Column(c).Padding(8).Children(func() { batteryGauge(c, percent, ready, theme) })
			}, 120, 64)
			ink := batteryColor(percent, ready, theme)
			fill := theme.wash(ink).Mix(ink, .24)
			want := color.RGBA{R: fill.R, G: fill.G, B: fill.B, A: 255}
			count := 0
			img := v.Image()
			for y := 0; y < 64; y++ {
				for x := 0; x < 120; x++ {
					got := img.RGBAAt(x, y)
					// Count only the interior; antialiased outline pixels can
					// coincidentally match the low-saturation fill color.
					if got == want && x >= 13 && x < 100 && y >= 17 && y < 47 {
						count++
					}
					if (x < 8 || y < 8 || x >= 112 || y >= 56) && got != (color.RGBA{R: theme.bg.R, G: theme.bg.G, B: theme.bg.B, A: 255}) {
						t.Fatalf("gauge escaped fixed bounds at %d,%d: %v", x, y, got)
					}
				}
			}
			v.Advance(time.Second)
			if v.FramePending() {
				t.Fatal("static charge gauge keeps requesting frames")
			}
			return count
		}
		empty, partial, full := accentPixels(0, true), accentPixels(80, true), accentPixels(100, true)
		if empty != 0 || partial < 100 || full <= partial {
			t.Fatalf("battery fill does not reflect actual value: empty=%d partial=%d full=%d", empty, partial, full)
		}
		if low := accentPixels(20, true); low <= 0 || low >= partial {
			t.Fatalf("low charge lost its warning fill or proportional width: %d", low)
		}
		for _, value := range []float64{math.NaN(), math.Inf(1), -1, 101} {
			if accentPixels(value, true) != 0 {
				t.Fatal("invalid charge drew a measured fill")
			}
		}
		if accentPixels(80, false) != 0 {
			t.Fatal("unknown charge drew a measured fill")
		}
	}
}

func TestMonitorThroughputChartBoundsAndDescriptions(t *testing.T) {
	a := monitorChartsFixture()
	a.monitor.Network = []system.Rate{{Name: "en0", In: 999_900_000, Out: 999_900_000}}
	a.monitorHistory.add(a.monitor)
	v := native.NewTester(a.view, 960, 680)
	for _, label := range []string{"磁盘吞吐趋势", "网络吞吐趋势", "电池电量图"} {
		node, ok := v.Access(label)
		if !ok || node.Bounds.W <= 0 || node.Bounds.H <= 0 || node.Bounds.X < 192 || node.Bounds.X+node.Bounds.W > 960 || node.Bounds.Y+node.Bounds.H > 680 {
			t.Fatalf("chart unavailable or clipped: %q %+v", label, node)
		}
		if node.Description == "" {
			t.Fatalf("chart %q has no accessible explanation", label)
		}
	}
	for _, label := range []string{"↓ 1000 MB/s", "↑ 1000 MB/s"} {
		r, ok := v.Find(label)
		if !ok {
			t.Fatalf("missing high-throughput summary %q", label)
		}
		network, _ := v.Find("网络")
		battery, _ := v.Find("电池")
		// Card titles follow a 22pt icon badge and an 8pt gap; cards are 12pt apart.
		const badge = 22 + 8
		if r.X < network.X-badge || r.X+r.W > battery.X-badge-12 {
			t.Fatalf("throughput escaped network card: %q %+v, network=%+v battery=%+v", label, r, network, battery)
		}
	}
}

func TestMonitorBatteryChartDistinguishesAbsentFailedAndZero(t *testing.T) {
	a := monitorChartsFixture()
	v := native.NewTester(a.view, 960, 680)
	if _, ok := v.Find("电池电量图"); !ok {
		t.Fatal("measured battery missing charge graph")
	}
	a.monitor.Battery = system.Battery{}
	v.Frame()
	if _, ok := v.Find("电池电量图"); ok || !v.HasText("未检测到电池") {
		t.Fatal("absent hardware displayed a charge chart")
	}
	a.monitor.Battery = system.Battery{Present: true, Percent: 0, PercentReady: true, State: "电池供电"}
	v.Frame()
	node, ok := v.Access("电池电量图")
	if !ok || node.Description != "当前电量 0%" || !v.HasText("0%") {
		t.Fatalf("measured zero hidden: %+v", node)
	}
	a.monitor.Errors = map[string]string{"battery": "unavailable"}
	v.Frame()
	if _, ok := v.Find("电池电量图"); ok || !v.HasText("暂不可用") {
		t.Fatal("failed battery collector retained a charge chart")
	}
	a.monitor = system.Status{}
	v.Frame()
	if _, ok := v.Find("电池电量图"); ok || v.HasText("未检测到电池") || !v.HasText("读取中…") {
		t.Fatal("warmup prematurely concluded battery absent")
	}
}

func TestDiskAreaLeavesCollectionFailureGapsEmpty(t *testing.T) {
	var history monitorTimeline
	for i := range 30 {
		sample := system.Status{DiskReady: true, Disks: []system.Rate{{Name: "disk0", In: 100}}}
		if i >= 10 && i <= 18 {
			sample.Errors = map[string]string{"disk": "unavailable"}
		}
		history.add(sample)
	}
	p := lightPalette
	v := native.NewTester(func(c *native.Context) {
		c.Root().Background(p.bg)
		native.Column(c).Padding(8).Children(func() { history.rateTrend(c, false, p) })
	}, 320, 56)
	bounds, ok := v.Find("磁盘吞吐趋势")
	if !ok {
		t.Fatal("missing disk graph")
	}
	img := v.Image()
	// Between curve and baseline, inside each valid segment, the area should
	// have pigment. The middle failed segment must retain the background.
	xAt := func(i int) int { return int(bounds.X + 2 + (bounds.W-4)*float32(i)/29) }
	y := int(bounds.Y + 29)
	bg := color.RGBA{R: p.bg.R, G: p.bg.G, B: p.bg.B, A: 255}
	for _, i := range []int{4, 24} {
		if got := img.RGBAAt(xAt(i), y); got == bg {
			t.Fatalf("valid area segment %d was not filled", i)
		}
	}
	for _, i := range []int{12, 14, 16} {
		if got := img.RGBAAt(xAt(i), y); got != bg {
			t.Fatalf("failed sample %d filled across gap: %v", i, got)
		}
	}
	for y := 0; y < 56; y++ {
		for x := 0; x < 320; x++ {
			if (float32(x) < bounds.X || float32(x) >= bounds.X+bounds.W || float32(y) < bounds.Y || float32(y) >= bounds.Y+bounds.H) && img.RGBAAt(x, y) != bg {
				t.Fatalf("disk graph escaped bounds at %d,%d", x, y)
			}
		}
	}
}

func TestMonitorPercentageAreasPreserveFailureGapsAndBounds(t *testing.T) {
	for _, p := range []palette{lightPalette, darkPalette} {
		for _, cpu := range []bool{true, false} {
			var history monitorTimeline
			for i := range monitorHistoryLimit {
				sample := system.Status{CPU: 80, CPUReady: true, Memory: system.Memory{Used: 80, Total: 100}}
				if i >= 10 && i <= 18 || i == 29 {
					sample.Errors = map[string]string{"cpu": "unavailable", "memory": "unavailable"}
				}
				history.add(sample)
			}
			v := native.NewTester(func(c *native.Context) {
				c.Root().Background(p.bg)
				native.Column(c).Padding(8).Children(func() { history.trend(c, cpu, p) })
			}, 320, 92)
			label := "内存趋势"
			if cpu {
				label = "CPU 趋势"
			}
			bounds, ok := v.Find(label)
			if !ok {
				t.Fatal("missing percentage graph")
			}
			img := v.Image()
			bg := color.RGBA{R: p.bg.R, G: p.bg.G, B: p.bg.B, A: 255}
			xAt := func(i int) int { return int(bounds.X + 29 + (bounds.W-33)*float32(i)/29) }
			y := int(bounds.Y + 5 + (bounds.H-10)*.75)
			for _, i := range []int{4, 24} {
				if img.RGBAAt(xAt(i), y) == bg {
					t.Fatalf("%s has no filled area at valid sample %d", label, i)
				}
			}
			for _, i := range []int{12, 14, 16, 29} {
				if got := img.RGBAAt(xAt(i), y); got != bg {
					t.Fatalf("%s filled across failure at %d: %v", label, i, got)
				}
			}
			for y := range img.Bounds().Dy() {
				for x := range 320 {
					if (float32(x) < bounds.X || float32(x) >= bounds.X+bounds.W || float32(y) < bounds.Y || float32(y) >= bounds.Y+bounds.H) && img.RGBAAt(x, y) != bg {
						t.Fatalf("%s escaped bounds at %d,%d", label, x, y)
					}
				}
			}
		}
	}
}

func TestMonitorMemoryPercentageDoesNotInventMissingOrInvalidValues(t *testing.T) {
	a := monitorChartsFixture()
	v := native.NewTester(a.view, 960, 680)
	if !v.HasText("已用 46%") {
		t.Fatal("valid memory usage is missing its proportion")
	}
	for _, memory := range []system.Memory{{}, {Used: 101, Total: 100}} {
		a.monitor.Memory = memory
		v.Frame()
		for _, node := range v.AccessAll() {
			if strings.HasPrefix(node.Name, "已用 ") {
				t.Fatalf("missing/invalid memory has a usage percentage: %s", node.Name)
			}
		}
	}
	a.monitor.Memory = system.Memory{Used: 50, Total: 100}
	a.monitor.Errors = map[string]string{"memory": "unavailable"}
	v.Frame()
	if v.HasText("已用 50%") {
		t.Fatal("failed memory collector retained a usage percentage")
	}
}

func TestMonitorChartsRemainStaticAndIdentifiableInHighContrast(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		a := monitorChartsFixture()
		a.config.Appearance = appearance
		v := native.NewTesterWith(a.view, 960, 680, native.TesterOptions{Preferences: native.Preferences{HighContrast: true, ReduceTransparency: true, ReduceMotion: true}})
		for _, label := range []string{"CPU 趋势", "内存趋势", "已用 46%", "磁盘吞吐趋势", "网络吞吐趋势", "电池电量图", "91000"} {
			r, ok := v.Find(label)
			if !ok || r.W <= 0 || r.H <= 0 || r.X+r.W > 960 || r.Y+r.H > 680 {
				t.Fatalf("high-contrast chart or process clipped: %s %+v", label, r)
			}
		}
		node, _ := v.Access("网络吞吐趋势")
		if !strings.Contains(node.Description, "接收为实线，发送为虚线") {
			t.Fatal("network directions require color to distinguish")
		}
		v.Advance(time.Second)
		if v.FramePending() {
			t.Fatal("high contrast charts request continuous frames")
		}
	}
}

func TestBatteryGaugeHighContrastChargeRemainsVisuallyDistinct(t *testing.T) {
	preferences := native.Preferences{HighContrast: true, ReduceTransparency: true, ReduceMotion: true}
	for _, dark := range []bool{false, true} {
		p := surfacePalette(dark, false, preferences)
		pixels := func(percent float64) int {
			v := native.NewTesterWith(func(c *native.Context) {
				c.Root().Background(p.bg)
				native.Column(c).Padding(8).Children(func() { batteryGauge(c, percent, true, p) })
			}, 120, 64, native.TesterOptions{Preferences: preferences})
			want := color.RGBA{R: p.text.R, G: p.text.G, B: p.text.B, A: 255}
			count := 0
			img := v.Image()
			for y := 8; y < 56; y++ {
				for x := 8; x < 112; x++ {
					if img.RGBAAt(x, y) == want {
						count++
					}
				}
			}
			return count
		}
		empty, partial, full := pixels(0), pixels(80), pixels(100)
		if !(empty < partial && partial < full) {
			t.Fatalf("high contrast charge indistinguishable: dark=%t, empty=%d partial=%d full=%d", dark, empty, partial, full)
		}
	}
}
