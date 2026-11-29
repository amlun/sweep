package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func monitorReviewFixture() *app {
	a := newApp("/Users/demo")
	a.page = statusPage
	a.monitor = system.Status{
		At: time.Date(2026, 11, 27, 12, 0, 0, 0, time.Local), CPU: 23.4, CPUReady: true,
		CPUUsage: system.CPUUsage{User: 12, System: 11.4, Idle: 76.6}, LoadReady: true,
		Load: [3]float64{1.2, .8, .5}, Memory: system.Memory{Total: 24 << 30, Used: 12 << 30, Active: 6 << 30, Wired: 3 << 30, Compressed: 3 << 30, Pressure: "正常"},
		Battery:   system.Battery{Present: true, Percent: 80, PercentReady: true, State: "充电中"},
		DiskReady: true, NetworkReady: true,
		Disks: []system.Rate{{Name: "disk0", In: 1 << 20}}, Network: []system.Rate{{Name: "en0", In: 1 << 20, Out: 2 << 20}},
	}
	for i := range 8 {
		a.monitor.Processes = append(a.monitor.Processes, system.Process{PID: 91000 + i, Name: fmt.Sprintf("Helper-%d", i), CPU: float64(150 - i), Memory: 2})
	}
	a.monitor.Processes[0].Name = strings.Repeat("Very long application helper name ", 8)
	return a
}

func TestMonitorProcessIdentityAndLongNamesStayInsideColumns(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			t.Run(fmt.Sprintf("%s-%d", appearance, size[0]), func(t *testing.T) {
				a := monitorReviewFixture()
				a.config.Appearance = appearance
				v := native.NewTester(a.view, size[0], size[1])
				for _, label := range []string{"PID", "91000", "150%", "2%"} {
					r, ok := v.Find(label)
					if !ok || r.X < 192 || r.Y < 0 || r.X+r.W > float32(size[0]) || r.Y+r.H > float32(size[1]) {
						t.Fatalf("process identity or value %q clipped: %+v", label, r)
					}
				}
				name, ok := v.Find(a.monitor.Processes[0].Name)
				pid, pidOK := v.Find("91000")
				if !ok || !pidOK || name.X+name.W > pid.X {
					t.Fatalf("long process name overlaps PID column: name=%+v PID=%+v", name, pid)
				}
				scrollMonitorTo(t, v, "91007", size[0], size[1])
				if !v.HasText("91007") || !v.HasText("Helper-7") {
					t.Fatal("process identity lost when scrolling to the last row")
				}
				v.Advance(time.Second)
				if v.FramePending() {
					t.Fatal("static monitor fixture keeps requesting frames")
				}
			})
		}
	}
}

func BenchmarkMonitorFrame(b *testing.B) {
	a := monitorReviewFixture()
	v := native.NewTester(a.view, 960, 680)
	b.ReportAllocs()
	for b.Loop() {
		v.Frame()
	}
}

func TestMonitorCollectionErrorsHideResidualMeasurementDetails(t *testing.T) {
	a := monitorReviewFixture()
	a.monitor.Errors = map[string]string{"cpu": "cpu failed", "memory": "memory failed"}
	v := native.NewTester(a.view, 960, 680)
	for _, stale := range []string{"23.4%", "12%", "77%", "12.9 GB", "压力 正常", "6.4 GB", "活跃", "压缩"} {
		if v.HasText(stale) {
			t.Fatalf("failed collector retained a misleading measurement %q", stale)
		}
	}
	if !v.HasText("暂不可用") || !v.HasText("—") || !v.HasText("91000") {
		t.Fatal("failed measurements lost unavailable markers or hid independent healthy metrics")
	}
	status, ok := v.Access("更新于 12:00:00")
	if !ok || !strings.Contains(status.Description, "2 项指标暂不可用") {
		t.Fatalf("partial failure missing from status explanation: %+v", status)
	}
}

func TestMonitorCardsStayFixedWhileProcessesScroll(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			t.Run(fmt.Sprintf("%s-%d", appearance, size[0]), func(t *testing.T) {
				a := monitorChartsFixture()
				a.config.Appearance = appearance
				v := native.NewTester(a.view, size[0], size[1])
				fixed := make(map[string]native.Rect)
				for _, label := range []string{"CPU", "内存", "磁盘吞吐", "网络", "电池", "电池电量图", "进程", "名称"} {
					r, ok := v.Find(label)
					if !ok || r.W <= 0 || r.H <= 0 {
						t.Fatalf("missing fixed element %q: %+v", label, r)
					}
					fixed[label] = r
				}
				first, _ := v.Find("91000")
				scrollMonitorTo(t, v, "91007", size[0], size[1])
				if r, _ := v.Find("91000"); r == first {
					t.Fatal("process wheel did not move the process rows")
				}
				for label, before := range fixed {
					if after, ok := v.Find(label); !ok || after != before {
						t.Fatalf("process scroll moved %q: before=%+v after=%+v", label, before, after)
					}
				}
				last, _ := v.Find("91007")
				cpu := fixed["CPU"]
				v.Scroll(cpu.X+20, cpu.Y+30, 0, 120)
				if r, _ := v.Find("91007"); r != last {
					t.Fatal("wheel outside the process list moved its rows")
				}
				if r, _ := v.Find("CPU"); r != cpu {
					t.Fatal("wheel over metrics scrolled the page")
				}
			})
		}
	}
}

// Wheel events inside the process list must leave the metrics fixed.
func scrollMonitorTo(t *testing.T, v *native.Tester, label string, width, height int) {
	t.Helper()
	list, ok := v.Find("进程列表")
	if !ok || list.H <= 0 {
		t.Fatal("process list has no scrolling viewport")
	}
	for range 30 {
		r, ok := v.Find(label)
		if ok && r.W > 0 && r.H > 0 && r.Y >= list.Y && r.Y+r.H <= list.Y+list.H {
			return
		}
		v.Scroll(list.X+list.W/2, list.Y+list.H/2, 0, 80)
	}
	r, _ := v.Find(label)
	t.Fatalf("process %q cannot be reached with list scroll: %+v (window %dx%d)", label, r, width, height)
}
