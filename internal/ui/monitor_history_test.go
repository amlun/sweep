package ui

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func TestMonitorTimelineBoundsAndFailureGaps(t *testing.T) {
	var history monitorTimeline
	for i := 0; i < 100; i++ {
		history.add(system.Status{CPU: float64(i), CPUReady: true, Memory: system.Memory{Total: 100, Used: uint64(i)}})
	}
	if history.count != 30 || history.points[0].cpu != 70 || history.points[29].memory != 99 {
		t.Fatal("history exceeded its bound or lost chronological order")
	}
	history.add(system.Status{CPU: 0, CPUReady: true, Memory: system.Memory{Total: 100}, Errors: map[string]string{"cpu": "unavailable", "memory": "unavailable"}})
	if p := history.points[29]; p.cpuReady || p.memoryReady {
		t.Fatal("failure appeared as a zero measurement")
	}
	history.add(system.Status{CPU: 0, CPUReady: true, Memory: system.Memory{Total: 100}})
	if p := history.points[29]; !p.cpuReady || !p.memoryReady {
		t.Fatal("measured zero was hidden as unavailable")
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), -1, 101} {
		history.add(system.Status{CPU: value, CPUReady: true})
		if history.points[29].cpuReady {
			t.Fatal("invalid CPU value entered chart geometry")
		}
	}
	if allocations := testing.AllocsPerRun(100, func() { history.add(system.Status{CPU: 50, CPUReady: true}) }); allocations != 0 {
		t.Fatalf("sampling history allocates: %f", allocations)
	}
}

func TestMonitorPauseStopsSamplingAndRetainsVisibleSnapshot(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = statusPage
	a.monitor = system.Status{CPU: 42, CPUReady: true}
	stopped := false
	a.monitorStop = func() { stopped = true }
	v := native.NewTester(a.view, 960, 680)
	if err := v.Click("暂停"); err != nil {
		t.Fatal(err)
	}
	if !stopped || !a.monitorPaused || a.monitorStop != nil || !v.HasText("42.0%") || !v.HasText("已暂停") {
		t.Fatal("pause left sampling active or erased last measurement")
	}
	if err := v.Click("继续监控"); err != nil {
		t.Fatal(err)
	}
	if a.monitorPaused {
		t.Fatal("resume did not release pause state")
	}
	v.Advance(time.Second)
	if v.FramePending() {
		t.Fatal("monitor without a worker requests continuous frames")
	}
}

func TestMonitorInterfaceSelectorKeepsClosedPageBounded(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = statusPage
	a.monitor.NetworkReady = true
	for i := 0; i < 100; i++ {
		a.monitor.Network = append(a.monitor.Network, system.Rate{Name: fmt.Sprintf("en%03d", i), In: float64(100 - i), TotalIn: 1000})
	}
	v := native.NewTester(a.view, 960, 680)
	if !v.HasText("en000") {
		t.Fatal("list did not begin with the most active interface")
	}
	// Select's popup is keyboard navigable even with a large source inventory.
	if err := v.Click("选择网络接口"); err != nil {
		t.Fatal(err)
	}
	v.Key(0, native.KeyEnd)
	v.Key(0, native.KeyEnter)
	if !v.HasText("en099") {
		t.Fatal("interfaces beyond the first four are inaccessible")
	}
	if a.monitorHistory.network.name != "en099" || a.monitorHistory.network.count != 1 {
		t.Fatal("source selection mixed histories from different interfaces")
	}
	if len(v.AccessAll()) > 250 {
		t.Fatal("interface list rendered all entries outside the viewport")
	}
}

func TestMonitorProcessListUsesContentWidthAndKeepsAllRowsReachable(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = statusPage
	for i := range 8 {
		a.monitor.Processes = append(a.monitor.Processes, system.Process{PID: i + 1, Name: fmt.Sprintf("process-%d", i), CPU: float64(80 - i), Memory: 2})
	}
	v := native.NewTester(a.view, 960, 680)
	r, ok := v.Find("进程列表")
	if !ok || r.W < 600 || r.H < 60 || r.Y+r.H > 680 {
		t.Fatalf("process list is squeezed or clipped: %+v", r)
	}
	scrolls := 0
	for _, node := range v.AccessAll() {
		if node.Bounds.X >= 192 && (node.Role == native.RoleScroll || node.Role == native.RoleList) {
			scrolls++
			if node.Name != "进程列表" || node.Role != native.RoleList {
				t.Fatalf("unexpected scrolling region: %+v", node)
			}
		}
	}
	if scrolls != 1 {
		t.Fatalf("monitor content has %d scrolling regions, want one", scrolls)
	}
	scrollMonitorTo(t, v, "process-7", 960, 680)
	if !v.HasText("process-7") {
		t.Fatal("last process cannot be reached through the list")
	}
	if a.monitorStop != nil {
		t.Fatal("fixture layout unexpectedly started a monitoring worker")
	}
}
