//go:build darwin

package system

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

var cpuAPI struct {
	once       sync.Once
	host       uint32
	statistics func(uint32, int32, *uint32, *uint32) int32
	err        error
}

func readCPU() ([4]uint32, error) {
	cpuAPI.once.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			cpuAPI.err = err
			return
		}
		addr, err := purego.Dlsym(lib, "mach_host_self")
		if err != nil {
			cpuAPI.err = err
			return
		}
		var hostSelf func() uint32
		purego.RegisterFunc(&hostSelf, addr)
		addr, err = purego.Dlsym(lib, "host_statistics")
		if err != nil {
			cpuAPI.err = err
			return
		}
		purego.RegisterFunc(&cpuAPI.statistics, addr)
		// One send right and library handle are held for the process lifetime.
		cpuAPI.host = hostSelf()
	})
	var ticks [4]uint32
	if cpuAPI.err != nil {
		return ticks, cpuAPI.err
	}
	count := uint32(len(ticks))
	if code := cpuAPI.statistics(cpuAPI.host, 3, &ticks[0], &count); code != 0 || count != 4 {
		return ticks, fmt.Errorf("host_statistics: %d", code)
	}
	return ticks, nil
}

type limitedOutput struct{ bytes.Buffer }

func (b *limitedOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 1<<20 {
		return 0, fmt.Errorf("metric output exceeds limit")
	}
	return b.Buffer.Write(p)
}

func metricCommand(ctx context.Context, path string, args ...string) (string, error) {
	bounded, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(bounded, path, args...)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	var out limitedOutput
	cmd.Stdout = &out
	err := cmd.Run()
	return out.String(), err
}

// ReadStatus uses bounded, read-only system interfaces; no privileges are requested.
func ReadStatus(ctx context.Context) RawSample {
	r := RawSample{At: time.Now(), Errors: map[string]string{}}
	var err error
	r.CPU, err = readCPU()
	if err != nil {
		r.Errors["cpu"] = err.Error()
	}
	var wg sync.WaitGroup
	var memErr, loadErr, netErr, diskErr, battErr, procErr error
	wg.Add(6)
	go func() {
		defer wg.Done()
		total, e := unix.SysctlUint64("hw.memsize")
		if e != nil {
			memErr = e
			return
		}
		text, e := metricCommand(ctx, "/usr/bin/vm_stat")
		if e != nil {
			memErr = e
			return
		}
		r.Memory, memErr = parseMemory(text, total)
		if pressure, e := unix.SysctlUint32("kern.memorystatus_vm_pressure_level"); e == nil {
			switch pressure {
			case 1:
				r.Memory.Pressure = "正常"
			case 2:
				r.Memory.Pressure = "偏高"
			case 4:
				r.Memory.Pressure = "紧张"
			case 8:
				r.Memory.Pressure = "临界"
			}
		}
	}()
	go func() {
		defer wg.Done()
		data, e := unix.SysctlRaw("vm.loadavg")
		if e != nil {
			loadErr = e
			return
		}
		r.Load, loadErr = parseLoadAverage(data)
	}()
	go func() {
		defer wg.Done()
		text, e := metricCommand(ctx, "/usr/sbin/netstat", "-ibn")
		if e != nil {
			netErr = e
			return
		}
		r.Network, netErr = parseNetwork(text)
	}()
	go func() {
		defer wg.Done()
		text, e := metricCommand(ctx, "/usr/sbin/iostat", diskIOArgs()...)
		if e != nil {
			diskErr = e
			return
		}
		r.Disks, diskErr = parseDiskIO(text)
	}()
	go func() {
		defer wg.Done()
		text, e := metricCommand(ctx, "/usr/sbin/ioreg", "-rn", "AppleSmartBattery", "-d", "1")
		if e != nil {
			battErr = e
			return
		}
		r.Battery, battErr = parseBattery(text)
	}()
	go func() {
		defer wg.Done()
		text, e := metricCommand(ctx, "/bin/ps", "-axo", "pid=,pcpu=,pmem=,comm=")
		if e != nil {
			procErr = e
			return
		}
		r.Processes, procErr = parseProcesses(text)
	}()
	wg.Wait()
	for key, e := range map[string]error{"memory": memErr, "load": loadErr, "network": netErr, "disk": diskErr, "battery": battErr, "processes": procErr} {
		if e != nil {
			r.Errors[key] = e.Error()
		}
	}
	return r
}
