package ui

import (
	"math"
	"testing"

	"github.com/amlun/sweep/internal/system"
)

func TestRateHistoryKeepsOneDeviceAndResetsOnReplacement(t *testing.T) {
	var h monitorTimeline
	first := system.Status{DiskReady: true, NetworkReady: true,
		Disks:   []system.Rate{{Name: "disk0", In: 100}, {Name: "disk1", In: 50}},
		Network: []system.Rate{{Name: "en0", In: 100, Out: 10}, {Name: "utun0", In: 90, Out: 9}},
	}
	h.add(first)
	// Rankings change but the chart must continue tracking the same device.
	second := first
	second.Disks = []system.Rate{{Name: "disk1", In: 200}, {Name: "disk0", In: 5}}
	second.Network = []system.Rate{{Name: "utun0", In: 900, Out: 50}, {Name: "en0", In: 20, Out: 2}}
	h.add(second)
	if h.disk.name != "disk0" || h.network.name != "en0" || h.disk.points[1].in != 5 || h.network.points[1].in != 20 || h.network.points[1].out != 2 {
		t.Fatalf("history switched or summed devices: disk=%+v network=%+v", h.disk, h.network)
	}
	second.Network = second.Network[:1]
	h.add(second)
	if h.network.name != "utun0" || h.network.count != 1 || h.network.points[0].in != 900 {
		t.Fatal("new interface was spliced into old interface history")
	}
	second.Network = nil
	h.add(second)
	if h.network.name != "" || h.network.points[0].ready {
		t.Fatal("successful empty inventory retained a measured interface")
	}
}

func TestRateHistoryDistinguishesFailuresWarmupAndZero(t *testing.T) {
	var h monitorTimeline
	status := system.Status{Network: []system.Rate{{Name: "en0", In: 12, Out: 3}}, NetworkReady: true}
	h.add(status)
	status.Errors = map[string]string{"network": "unavailable"}
	h.add(status)
	if h.network.name != "en0" || h.network.points[1].ready {
		t.Fatal("failure reset device identity or became measured zero")
	}
	status.Errors = nil
	status.NetworkReady = false
	h.add(status)
	if h.network.points[2].ready {
		t.Fatal("warmup became measured traffic")
	}
	status.NetworkReady = true
	status.Network[0].In, status.Network[0].Out = 0, 0
	h.add(status)
	if !h.network.points[3].ready || h.network.points[3].in != 0 {
		t.Fatal("measured zero was hidden")
	}
	for _, value := range []float64{math.NaN(), math.Inf(1), -1} {
		status.Network[0].In = value
		h.add(status)
		if h.network.points[h.network.count-1].ready {
			t.Fatal("invalid traffic entered chart geometry")
		}
	}
}

func TestRateHistoryBoundsAndAllocationBudget(t *testing.T) {
	var h monitorTimeline
	status := system.Status{NetworkReady: true, DiskReady: true, Network: []system.Rate{{Name: "en0", In: 12, Out: 3}}, Disks: []system.Rate{{Name: "disk0", In: 16}}}
	for i := range 100 {
		status.Network[0].In = float64(i)
		h.add(status)
	}
	if h.network.count != monitorHistoryLimit || h.disk.count != monitorHistoryLimit || h.network.points[0].in != 70 || h.network.points[29].in != 99 {
		t.Fatal("rate history exceeded fixed bound or lost ordering")
	}
	if allocations := testing.AllocsPerRun(100, func() { h.add(status) }); allocations != 0 {
		t.Fatalf("adding existing rate series allocates: %f", allocations)
	}
}

func BenchmarkMonitorHistoryWithRates(b *testing.B) {
	var h monitorTimeline
	status := system.Status{CPUReady: true, CPU: 12, Memory: system.Memory{Total: 100, Used: 50}, NetworkReady: true, DiskReady: true,
		Network: []system.Rate{{Name: "en0", In: 20, Out: 10}, {Name: "utun0", In: 5}}, Disks: []system.Rate{{Name: "disk0", In: 50}}}
	b.ReportAllocs()
	for b.Loop() {
		h.add(status)
	}
}
