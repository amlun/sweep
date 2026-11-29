package system

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"strconv"
	"testing"
	"time"
)

func TestDiskIOArgsDisableTerminalWidthLimit(t *testing.T) {
	args := diskIOArgs()
	count := ""
	for i, arg := range args {
		if arg == "-n" && i+1 < len(args) {
			count = args[i+1]
		}
	}
	if count == "" || count == "0" {
		t.Fatalf("disk inventory is limited to the terminal width: %v", args)
	}
}

func TestMetricParsers(t *testing.T) {
	m, err := parseMemory("Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages free: 5.\nPages active: 4.\nPages inactive: 3.\nPages wired down: 2.\nPages occupied by compressor: 1.\nPages purgeable: 2.\n", 16*16384)
	if err != nil || m.Used != 7*16384 || m.Active != 4*16384 || m.Wired != 2*16384 || m.Compressed != 16384 || m.Free != 5*16384 || m.Inactive != 3*16384 || m.Purgeable != 2*16384 || !m.FreeReady || !m.InactiveReady || !m.PurgeableReady {
		t.Fatalf("memory=%+v err=%v", m, err)
	}
	optional := "Mach Virtual Memory Statistics: (page size of 16384 bytes)\nPages active: 4.\nPages wired down: 2.\nPages occupied by compressor: 1.\n"
	for _, tc := range []struct {
		name, line string
		value      uint64
		ready      bool
	}{
		{"missing", "", 0, false},
		{"malformed", "Pages free: unknown.\n", 0, false},
		{"out of range", "Pages free: 17.\n", 0, false},
		{"measured zero", "Pages free: 0.\n", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := parseMemory(optional+tc.line, 16*16384)
			if err != nil || m.Free != tc.value || m.FreeReady != tc.ready {
				t.Fatalf("memory=%+v err=%v", m, err)
			}
		})
	}
	loadRaw := make([]byte, 24)
	for i, value := range []uint32{1250, 750, 500} {
		binary.LittleEndian.PutUint32(loadRaw[i*4:], value)
	}
	binary.LittleEndian.PutUint64(loadRaw[16:], 1000)
	if load, err := parseLoadAverage(loadRaw); err != nil || load != [3]float64{1.25, .75, .5} {
		t.Fatalf("load=%v err=%v", load, err)
	}
	for _, input := range [][]byte{nil, make([]byte, 16), loadRaw[:23]} {
		if _, err := parseLoadAverage(input); err == nil {
			t.Fatalf("invalid load accepted: %v", input)
		}
	}
	badScale := append([]byte(nil), loadRaw...)
	binary.LittleEndian.PutUint64(badScale[16:], 0)
	if _, err := parseLoadAverage(badScale); err == nil {
		t.Fatal("zero load scale accepted")
	}
	text := "Name Mtu Network Address Ipkts Ierrs Ibytes Opkts Oerrs Obytes Coll\nen0 1500 <Link#1> aa:bb 5 0 1000 4 0 200 0\nen0 1500 192.168 192.168.1.1 5 - 1000 4 - 200 -\nutun4 1500 <Link#2> 4 0 900 3 0 160 0\n"
	n, err := parseNetwork(text)
	if err != nil || len(n) != 2 || n["en0"].In != 1000 || n["utun4"].Out != 160 {
		t.Fatalf("network=%v err=%v", n, err)
	}
	trailing := "Name Mtu Network Address Ipkts Ierrs Ibytes Opkts Oerrs Obytes\nutun4 1500 <Link#2> 4 0 900 3 0 160\n"
	n, err = parseNetwork(trailing)
	if err != nil || n["utun4"].In != 900 || n["utun4"].Out != 160 {
		t.Fatalf("mac-less trailing column dropped: network=%v err=%v", n, err)
	}
	d, err := parseDiskIO("disk0 disk1\nKB/t xfrs MB KB/t xfrs MB\n24.0 10 20.00 12.0 5 2.50\n")
	if err != nil || d["disk0"] != 20<<20 || d["disk1"] != 5<<19 {
		t.Fatalf("disk=%v err=%v", d, err)
	}
	if _, err := parseMemory("bad output", 10); err == nil {
		t.Fatal("invalid memory accepted")
	}
	if _, err := parseNetwork("bad output"); err == nil {
		t.Fatal("invalid network accepted")
	}
	if _, err := parseDiskIO("disk0\nKB/t xfrs MB\n0 0 NaN"); err == nil {
		t.Fatal("invalid disk accepted")
	}
	battery, err := parseBattery("\"ExternalConnected\" = Yes\n\"IsCharging\" = No\n\"CycleCount\" = 3\n\"BatteryData\" = {\"CurrentCapacity\"=100,\"AppleRawMaxCapacity\"=8888,\"AppleRawCurrentCapacity\"=8888,\"FedDesignCapacity\"=0,\"DesignCapacity\"=8579,\"FullChargeCapacity\"=8888,\"MaxCapacity\"=100,\"FullyCharged\"=1}\n\"FullyCharged\" = Yes\n")
	if err != nil || !battery.Present || !battery.PercentReady || battery.Percent != 100 || battery.State != "已接电 · 已充满" || !battery.HealthReady || battery.Health < 103 || battery.Health > 104 || battery.Cycles != 3 {
		t.Fatalf("battery=%+v err=%v", battery, err)
	}
	milliamp, err := parseBattery("\"ExternalConnected\" = No\n\"IsCharging\" = No\n\"CurrentCapacity\"=4500\n\"AppleRawMaxCapacity\"=9999\n\"MaxCapacity\"=9000\n\"DesignCapacity\"=10000\n\"FullChargeCapacity\"=9000\n")
	if err != nil || !milliamp.PercentReady || milliamp.Percent != 50 || milliamp.State != "电池供电" || !milliamp.HealthReady || milliamp.Health != 90 {
		t.Fatalf("milliamp battery=%+v err=%v", milliamp, err)
	}
	// Apple Silicon reports MaxCapacity as a 100 scale and omits FullChargeCapacity;
	// keys are sorted, so the nested BatteryData dictionary precedes top-level values.
	silicon := func(current int, charging string) string {
		return "      \"AppleRawMaxCapacity\" = 5026\n      \"BatteryData\" = {\"CurrentCapacity\"=4775,\"DesignCapacity\"=6075,\"CycleCount\"=412}\n      \"CurrentCapacity\" = " + strconv.Itoa(current) + "\n      \"CycleCount\" = 412\n      \"DesignCapacity\" = 6075\n      \"ExternalConnected\" = Yes\n      \"FullyCharged\" = No\n      \"IsCharging\" = " + charging + "\n      \"MaxCapacity\" = 100\n"
	}
	charging, err := parseBattery(silicon(95, "Yes"))
	if err != nil || !charging.PercentReady || charging.Percent != 95 || charging.State != "充电中" || !charging.HealthReady || charging.Health < 82.7 || charging.Health > 82.8 || charging.Cycles != 412 {
		t.Fatalf("apple silicon battery=%+v err=%v", charging, err)
	}
	if held, err := parseBattery(silicon(80, "No")); err != nil || held.Percent != 80 || held.State != "已接电" {
		t.Fatalf("battery held at 80%% reported as %+v err=%v", held, err)
	}
	if absent, err := parseBattery(""); err != nil || absent.Present {
		t.Fatalf("empty report=%+v err=%v", absent, err)
	}
	if absent, err := parseBattery(" \n"); err != nil || absent.Present {
		t.Fatalf("blank report=%+v err=%v", absent, err)
	}
	if desktop, err := parseBattery("+-o something"); err != nil || desktop.Present {
		t.Fatalf("desktop reported a battery: %+v %v", desktop, err)
	}
	procs, err := parseProcesses("  10  1.0  0.2 WindowServer\n  20 40.0  3.0 /Applications/Xcode.app/Contents/MacOS/Xcode\n  30  5.0  1.0 login\n  40 12.0  1.0 Helper\n  41  8.0  4.0 Helper\n")
	if err != nil || len(procs) != 5 || procs[0].Name != "Xcode" || procs[0].PID != 20 || procs[0].CPU != 40 || procs[1].PID != 40 || procs[2].PID != 41 || procs[1].Name != "Helper" || procs[2].Name != "Helper" {
		t.Fatalf("processes=%+v err=%v", procs, err)
	}
	named, err := parseProcesses("  50  3.0  0.5 /Applications/Foo  Bar.app/Contents/MacOS/Foo  Bar\n  60  2.0  0.1 npm run dev\n  70  1.0  0.1 node /srv/app/server.js\n")
	if err != nil || len(named) != 3 || named[0].Name != "Foo  Bar" || named[1].Name != "npm run dev" || named[2].Name != "node /srv/app/server.js" {
		t.Fatalf("process names lost spacing or titles: %+v err=%v", named, err)
	}
	if odd, err := parseProcesses("1\u00a02 3 cmd\n  80  1.0  0.1 ok\n"); err != nil || len(odd) != 1 || odd[0].PID != 80 {
		t.Fatalf("unusual whitespace was not skipped: %+v %v", odd, err)
	}
}

func TestRatesUseRealElapsedTimeAndRecoverAfterFailure(t *testing.T) {
	var sampler Sampler
	at := time.Now()
	first := RawSample{At: at, CPU: [4]uint32{10, 10, 80, 0}, Network: map[string]Counters{"en0": {In: 100, Out: 20}}, Disks: map[string]uint64{"disk0": 100}, Errors: map[string]string{}}
	if s := sampler.Next(first); s.CPUReady || s.NetworkReady || s.DiskReady {
		t.Fatal("rates available without baseline")
	}
	s := sampler.Next(RawSample{At: at.Add(time.Second), Errors: map[string]string{"cpu": "unavailable", "network": "unavailable", "disk": "unavailable"}})
	if s.CPUReady || s.NetworkReady || s.DiskReady {
		t.Fatal("failed metrics became zero rates")
	}
	second := RawSample{At: at.Add(2 * time.Second), CPU: [4]uint32{30, 30, 140, 0}, Network: map[string]Counters{"en0": {In: 300, Out: 60}}, Disks: map[string]uint64{"disk0": 300}, Errors: map[string]string{}}
	second.Load = [3]float64{1.5, 1.2, .9}
	s = sampler.Next(second)
	if math.Abs(s.CPU-40) > 0.01 || s.CPUUsage != (CPUUsage{User: 20, System: 20, Idle: 60}) || !s.LoadReady || s.Load != second.Load || s.Network[0].In != 100 || s.Disks[0].In != 100 {
		t.Fatalf("incorrect rates: %+v", s)
	}
}

func TestWatchStopsWithoutPublishingCanceledRead(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Watch(ctx, time.Millisecond, func(ctx context.Context) RawSample { cancel(); return RawSample{At: time.Now()} }, func(Status) { t.Error("canceled read was published") })
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("watch did not stop")
	}
}

func TestSamplerSortsActivityAndPreservesCumulativeCounts(t *testing.T) {
	var sampler Sampler
	at := time.Now()
	sampler.Next(RawSample{At: at, Network: map[string]Counters{"en0": {}, "en1": {}, "en2": {}}, Disks: map[string]uint64{"disk0": 0, "disk1": 0}})
	s := sampler.Next(RawSample{At: at.Add(time.Second), Network: map[string]Counters{"en0": {In: 10, Out: 20}, "en1": {In: 20, Out: 20}, "en2": {In: 30}}, Disks: map[string]uint64{"disk0": 20, "disk1": 40}})
	if s.Network[0].Name != "en1" || s.Network[1].Name != "en0" || s.Network[2].Name != "en2" || s.Network[0].TotalIn != 20 || s.Network[0].TotalOut != 20 || s.Disks[0].Name != "disk1" || s.Disks[0].TotalIn != 40 {
		t.Fatalf("unstable order or missing counters: %+v", s)
	}
}

func TestSamplerSkipsCountersThatRestarted(t *testing.T) {
	var sampler Sampler
	at := time.Now()
	sampler.Next(RawSample{At: at, Network: map[string]Counters{"utun3": {In: 1 << 30, Out: 1 << 20}, "en0": {In: 100}}, Disks: map[string]uint64{"disk4": 1 << 30}})
	s := sampler.Next(RawSample{At: at.Add(2 * time.Second), Network: map[string]Counters{"utun3": {In: 500, Out: 2 << 20}, "en0": {In: 300}}, Disks: map[string]uint64{"disk4": 10}})
	if len(s.Network) != 1 || s.Network[0].Name != "en0" || len(s.Disks) != 0 || !s.NetworkReady || !s.DiskReady {
		t.Fatalf("restarted counters shown as measured rates: %+v", s)
	}
	s = sampler.Next(RawSample{At: at.Add(4 * time.Second), Network: map[string]Counters{"utun3": {In: 700, Out: 2 << 20}}, Disks: map[string]uint64{"disk4": 30}})
	if len(s.Network) != 1 || s.Network[0].In != 100 || len(s.Disks) != 1 || s.Disks[0].In != 10 {
		t.Fatalf("restarted counters did not become the new baseline: %+v", s)
	}
}

func TestLiveReadOnlyStatus(t *testing.T) {
	if os.Getenv("SWEEP_LIVE_METRICS") != "1" {
		t.Skip("opt-in read-only macOS integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var sampler Sampler
	a := ReadStatus(ctx)
	t.Logf("sample errors: %v", a.Errors)
	if len(a.Errors) > 0 {
		t.Fatalf("system metrics failed: %v", a.Errors)
	}
	sampler.Next(a)
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	b := ReadStatus(ctx)
	status := sampler.Next(b)
	if len(b.Errors) > 0 || !status.CPUReady || !status.LoadReady || !status.NetworkReady || !status.DiskReady || status.Memory.Total == 0 || status.Memory.Active == 0 || !status.Memory.FreeReady {
		t.Fatalf("invalid live status: %+v", status)
	}
	parts := status.CPUUsage.User + status.CPUUsage.System + status.CPUUsage.Idle + status.CPUUsage.Nice
	if math.Abs(parts-100) > .01 {
		t.Fatalf("CPU breakdown does not sum to 100%%: %+v", status.CPUUsage)
	}
	t.Logf("CPU %.1f%% %+v; load %.2f/%.2f/%.2f; memory used %d/%d (active %d, wired %d, compressed %d, free %d, inactive %d, purgeable %d); network interfaces %d; disks %d",
		status.CPU, status.CPUUsage, status.Load[0], status.Load[1], status.Load[2], status.Memory.Used, status.Memory.Total,
		status.Memory.Active, status.Memory.Wired, status.Memory.Compressed, status.Memory.Free, status.Memory.Inactive, status.Memory.Purgeable,
		len(status.Network), len(status.Disks))
}

func BenchmarkReadStatus(b *testing.B) {
	if os.Getenv("SWEEP_LIVE_METRICS") != "1" {
		b.Skip("opt-in read-only macOS measurement")
	}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if raw := ReadStatus(ctx); len(raw.Errors) > 0 {
			b.Fatal(raw.Errors)
		}
	}
}
