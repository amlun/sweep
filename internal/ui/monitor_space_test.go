package ui

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func TestMonitorAndSpaceSnapshots(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, width := range []int{960, 1120} {
			height := 680
			if width == 1120 {
				height = 760
			}
			a := newApp("/Users/demo")
			a.config.Appearance = appearance
			a.page = statusPage
			processes := make([]system.Process, 8)
			for i := range processes {
				processes[i] = system.Process{PID: i + 1, Name: "Helper", CPU: float64(20 - i), Memory: 1}
			}
			processes[0] = system.Process{PID: 1, Name: "WindowServer", CPU: 40, Memory: 2}
			a.monitor = system.Status{At: time.Now(), CPU: 23.4, CPUUsage: system.CPUUsage{User: 12, System: 9, Idle: 76, Nice: 3}, CPUReady: true, Load: [3]float64{1.2, .8, .5}, LoadReady: true, Memory: system.Memory{Used: 12 << 30, Total: 24 << 30, Active: 6 << 30, Wired: 3 << 30, Compressed: 3 << 30, Free: 4 << 30, Inactive: 2 << 30, Purgeable: 1 << 30, FreeReady: true, InactiveReady: true, PurgeableReady: true, Pressure: "正常"}, Battery: system.Battery{Present: true, Percent: 80, PercentReady: true, State: "充电中", Health: 96, HealthReady: true, Cycles: 42, CyclesReady: true}, Processes: processes, NetworkReady: true, DiskReady: true, Network: []system.Rate{{Name: "en0", In: 15000000, Out: 2300000}, {Name: "utun4", In: 14000000, Out: 2200000}}, Disks: []system.Rate{{Name: "disk0", In: 34000000}}}
			for _, value := range []float64{12, 15, 6, 23, 45, 16, 20, 30, 23} {
				sample := a.monitor
				sample.CPU = value
				a.monitorHistory.add(sample)
			}
			v := native.NewTester(a.view, width, height)
			if !v.HasText("23.4%") || !v.HasText("磁盘吞吐") || !v.HasText("用户") || !v.HasText("空闲") || !v.HasText("负载") || !v.HasText("活跃") || !v.HasText("压缩") || !v.HasText("空闲") {
				t.Fatal("missing status metrics")
			}
			if r, ok := v.Find("disk0"); !ok || r.Y+r.H > float32(height) {
				t.Fatal("disk metrics do not fit in the minimum window")
			}
			if r, ok := v.Find("可清除"); !ok || r.Y < 0 || r.Y+r.H > float32(height) {
				t.Fatal("memory breakdown does not fit in the minimum window")
			}
			for _, label := range []string{"充电中", "WindowServer", "2%", "电池", "进程", "8 项 · 按 CPU 排序，可滚动"} {
				if r, ok := v.Find(label); !ok || r.Y+r.H > float32(height) {
					t.Fatalf("%s outside the minimum window", label)
				}
			}
			for _, label := range []string{"状态监控", "设置"} {
				if r, ok := v.Find(label); !ok || r.Y+r.H > float32(height) {
					t.Fatalf("%s outside window", label)
				}
			}
			for _, state := range []string{"monitor", "space", "deep"} {
				if state == "space" {
					a.page = page(scan.Space)
					d := a.pages[a.page]
					d.scanned = true
					d.result = scan.Result{Entries: []scan.Entry{{Path: "/Users/demo/Documents", Name: "Documents", Size: 45000000000, Directory: true, State: scan.Complete}, {Path: "/Users/demo/Library", Name: "Library", Size: 12000000000, Directory: true, State: scan.Partial}, {Path: "/Users/demo/Protected", Name: "Protected", Directory: true, State: scan.Unavailable}}, Skipped: 2}
					d.selected = make([]bool, 3)
					d.filter()
				}
				if state == "deep" {
					a.page = page(scan.Deep)
					d := a.pages[a.page]
					d.scanned = true
					d.result = scan.Result{Entries: []scan.Entry{{Path: "/Users/demo/.npm/_cacache/old", Name: "old", Category: "开发缓存", Size: 340000000, Removable: true, Directory: true}, {Path: "/Users/demo/Downloads/Editor.dmg", Name: "Editor.dmg", Category: "安装包", Size: 120000000, Removable: true}}}
					d.selected = make([]bool, 2)
					d.filter()
				}
				v.Frame()
				if state == "space" && !v.HasText("不可读取") {
					t.Fatal("unavailable size shown as zero")
				}
				if state == "deep" {
					if r, ok := v.Find("移入废纸篓…"); !ok || r.Y+r.H > float32(height) || r.X+r.W > float32(width) {
						t.Fatal("deep cleanup action outside window")
					}
				}
				if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" {
					if err := os.MkdirAll(dir, 0700); err != nil {
						t.Fatal(err)
					}
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%s-%d.png", state, appearance, width)))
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
}

func TestMonitorDoesNotPresentUnknownMemoryPagesAsZero(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = statusPage
	a.monitor = system.Status{Memory: system.Memory{Total: 16_000_000_000, Used: 8_000_000_000, Active: 5_000_000_000, Wired: 2_000_000_000, Compressed: 1_000_000_000}}
	v := native.NewTester(a.view, 960, 680)
	if !v.HasText("5.0 GB") || !v.HasText("2.0 GB") || !v.HasText("1.0 GB") || !v.HasText("—") {
		t.Fatal("measured pages or unavailable markers are missing")
	}
	if v.HasText("0 B") {
		t.Fatal("unknown optional memory pages were rendered as measured zero")
	}
}

func TestMonitorShowsCollectionErrorsWithoutInventingZeroMetrics(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = statusPage
	a.monitor = system.Status{At: time.Now(), Errors: map[string]string{
		"cpu": "cpu unavailable", "memory": "memory unavailable", "load": "load unavailable",
		"disk": "disk unavailable", "network": "network unavailable",
	}}
	v := native.NewTester(a.view, 960, 680)
	for _, label := range []string{"暂不可用", "CPU", "网络", "磁盘吞吐"} {
		if !v.HasText(label) {
			t.Fatalf("missing unavailable state %q", label)
		}
	}
	if v.HasText("0.00") || v.HasText("0 B") || v.HasText("0.0%") {
		t.Fatal("missing system measurements were rendered as zero")
	}
	if !v.HasText("未检测到电池") {
		t.Fatal("absent battery was presented as a collection failure")
	}
	a.monitor = system.Status{}
	v = native.NewTester(a.view, 960, 680)
	if v.HasText("未检测到电池") || !v.HasText("读取中…") {
		t.Fatal("battery absence was concluded before the first sample")
	}
}

func TestSpaceCachePreservesCompleteResultAndBoundsHistory(t *testing.T) {
	a := newApp("/Users/demo")
	d := a.pages[page(scan.Space)]
	complete := scan.Result{Entries: []scan.Entry{{Name: "measured", Size: 100}}}
	at := time.Now()
	a.acceptSpaceResult(d, complete, at)
	if !a.acceptSpaceResult(d, scan.Result{Skipped: 1}, at.Add(time.Second)) || d.result.Entries[0].Size != 100 || !d.cached {
		t.Fatal("partial refresh replaced complete measurement")
	}
	for i := 0; i < 20; i++ {
		d.scope = fmt.Sprintf("/Users/demo/%d", i)
		a.acceptSpaceResult(d, complete, at.Add(time.Duration(i)*time.Second))
	}
	if len(a.spaceCache) > 16 {
		t.Fatal("space history unbounded")
	}
	large := scan.Result{Entries: make([]scan.Entry, 12000)}
	d.scope = "/Users/demo/large1"
	a.acceptSpaceResult(d, large, at.Add(time.Hour))
	d.scope = "/Users/demo/large2"
	a.acceptSpaceResult(d, large, at.Add(2*time.Hour))
	count := 0
	for _, item := range a.spaceCache {
		count += len(item.result.Entries)
	}
	if count > 20000 {
		t.Fatal("cached entries exceed memory budget")
	}
	previous := a.pages[page(scan.Space)]
	a.openSpace("/Users/elsewhere")
	if a.pages[page(scan.Space)] != previous {
		t.Fatal("drill escaped analysis scope")
	}
}

func TestSmartEmptyExplainsProtectionAndPermissions(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = page(scan.Smart)
	d := a.pages[a.page]
	d.scanned = true
	d.result.Skipped = 1
	v := native.NewTester(a.view, 960, 680)
	if v.HasText("查看错误提示，或更换目录后重试") || !v.HasText("暂无可清理项目") {
		t.Fatal("misleading smart cleanup empty state")
	}
}

func TestMonitorStopsOnNavigation(t *testing.T) {
	a := newApp("/Users/demo")
	a.page = statusPage
	canceled := false
	a.monitorStop = func() { canceled = true }
	a.navigate(homePage)
	if !canceled || a.monitorStop != nil {
		t.Fatal("monitor survived navigation")
	}
	if strings.Contains(initialDescription(page(scan.Deep)), "删除") {
		t.Fatal("deep cleanup should begin with discovery")
	}
}

func TestCorruptConfigurationBlocksCleanup(t *testing.T) {
	a := newApp("/Users/demo")
	a.configProblem = "invalid protected path"
	a.page = page(scan.Deep)
	d := a.pages[a.page]
	d.scanned = true
	d.result.Entries = []scan.Entry{{Path: "/Users/demo/Downloads/setup.dmg", Name: "setup.dmg", Size: 100, Removable: true}}
	d.selected = []bool{true}
	d.recount()
	d.filter()
	a.recycle()
	if a.busy {
		t.Fatal("cleanup started despite unreadable protection list")
	}
	a.page = page(scan.Applications)
	a.prepareUninstall()
	if a.busy {
		t.Fatal("uninstall started despite unreadable protection list")
	}
	a.page = settingsPage
	a.configProblem = ""
	a.config.ProtectedPaths = []string{"/Users/demo/Library/Caches/one", "/Users/demo/Library/Caches/two"}
	v := native.NewTester(a.view, 960, 680)
	if !v.HasText("保护清单") {
		t.Fatal("missing protection settings")
	}
	scrollUntilVisible(t, v, "解除保护 /Users/demo/Library/Caches/one")
	if err := v.Click("解除保护 /Users/demo/Library/Caches/one"); err != nil {
		t.Fatal(err)
	}
	if len(a.config.ProtectedPaths) != 1 || !strings.HasSuffix(a.config.ProtectedPaths[0], "two") {
		t.Fatal("failed to remove protected path")
	}
}
