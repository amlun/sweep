package system

import (
	"context"
	"slices"
	"strings"
	"time"
)

// diskIOArgs asks iostat for cumulative totals. -n overrides the 80-column device limit.
func diskIOArgs() []string { return []string{"-Id", "-n", "128", "-c", "1"} }

// Counters holds monotonically increasing received and sent byte counts.
type Counters struct{ In, Out uint64 }

// Memory contains physical page counts reported by vm_stat, in bytes.
type Memory struct {
	Total, Used                              uint64
	Active, Wired, Compressed                uint64
	Free, Inactive, Purgeable                uint64
	FreeReady, InactiveReady, PurgeableReady bool
	Pressure                                 string
}

// CPUUsage separates the host tick delta into user, system, idle and nice.
type CPUUsage struct{ User, System, Idle, Nice float64 }

// Battery is a read-only power snapshot. Absent hardware is not an error.
type Battery struct {
	Present      bool
	Percent      float64
	PercentReady bool
	State        string
	Health       float64
	HealthReady  bool
	Cycles       int
	CyclesReady  bool
}

// Process is one running program. CPU is per-core, so it may exceed 100.
// PID distinguishes programs that share a command name.
type Process struct {
	PID  int
	Name string
	// AppPath is the containing macOS application bundle, when comm supplies
	// an executable path. It is display metadata, never an uninstall target.
	AppPath     string
	CPU, Memory float64
}

// RawSample contains independent system counters and per-collector failures.
type RawSample struct {
	At        time.Time
	CPU       [4]uint32 // user, system, idle, nice ticks
	Memory    Memory
	Battery   Battery
	Processes []Process
	Load      [3]float64 // 1, 5 and 15 minute load averages
	Network   map[string]Counters
	Disks     map[string]uint64 // cumulative bytes transferred per device
	Errors    map[string]string
}

// Rate reports bytes per second for one network interface or disk device.
type Rate struct {
	Name              string
	In, Out           float64
	TotalIn, TotalOut uint64
}

// Status holds one display frame; Ready flags distinguish warmup from zero usage.
type Status struct {
	At                                time.Time
	CPU                               float64
	CPUUsage                          CPUUsage
	CPUReady, NetworkReady, DiskReady bool
	LoadReady                         bool
	Load                              [3]float64
	Memory                            Memory
	Battery                           Battery
	Processes                         []Process
	Network                           []Rate
	Disks                             []Rate
	Errors                            map[string]string
}

// Sampler belongs to a single worker. Failure never becomes a zero-valued metric.
type Sampler struct{ cpu, network, disk RawSample }

func (s *Sampler) Next(raw RawSample) Status {
	out := Status{At: raw.At, Memory: raw.Memory, Battery: raw.Battery, Processes: raw.Processes, Load: raw.Load, Errors: raw.Errors}
	if raw.Errors["load"] == "" {
		out.LoadReady = true
	}
	if raw.Errors["cpu"] == "" {
		if !s.cpu.At.IsZero() {
			var total uint64
			var ticks [4]uint64
			for i, n := range raw.CPU {
				ticks[i] = uint64(n - s.cpu.CPU[i])
				total += ticks[i]
			}
			if total > 0 {
				out.CPUReady = true
				percent := func(ticks uint64) float64 { return float64(ticks) * 100 / float64(total) }
				out.CPUUsage = CPUUsage{User: percent(ticks[0]), System: percent(ticks[1]), Idle: percent(ticks[2]), Nice: percent(ticks[3])}
				out.CPU = out.CPUUsage.User + out.CPUUsage.System + out.CPUUsage.Nice
			}
		}
		s.cpu = raw
	}
	if raw.Errors["network"] == "" {
		dt := raw.At.Sub(s.network.At).Seconds()
		if !s.network.At.IsZero() && dt > 0 {
			for name, c := range raw.Network {
				if p, ok := s.network.Network[name]; ok && c.In >= p.In && c.Out >= p.Out {
					out.Network = append(out.Network, Rate{Name: name, In: float64(c.In-p.In) / dt, Out: float64(c.Out-p.Out) / dt, TotalIn: c.In, TotalOut: c.Out})
				}
			}
			out.NetworkReady = true
		}
		s.network = raw
	}
	if raw.Errors["disk"] == "" {
		dt := raw.At.Sub(s.disk.At).Seconds()
		if !s.disk.At.IsZero() && dt > 0 {
			for name, c := range raw.Disks {
				if p, ok := s.disk.Disks[name]; ok && c >= p {
					out.Disks = append(out.Disks, Rate{Name: name, In: float64(c-p) / dt, TotalIn: c})
				}
			}
			out.DiskReady = true
		}
		s.disk = raw
	}
	byActivity := func(a, b Rate) int {
		if a.In+a.Out > b.In+b.Out {
			return -1
		}
		if a.In+a.Out < b.In+b.Out {
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	}
	slices.SortFunc(out.Network, byActivity)
	slices.SortFunc(out.Disks, byActivity)
	return out
}

// Watch samples immediately and then at interval, with no overlapping collection.
func Watch(ctx context.Context, interval time.Duration, read func(context.Context) RawSample, publish func(Status)) {
	var sampler Sampler
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		raw := read(ctx)
		if ctx.Err() != nil {
			return
		}
		publish(sampler.Next(raw))
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
