package system

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func parseMemory(text string, total uint64) (Memory, error) {
	var page uint64
	first, _, _ := strings.Cut(text, "\n")
	_, tail, ok := strings.Cut(first, "page size of ")
	if ok {
		fmt.Sscanf(tail, "%d", &page)
	}
	if page == 0 || total == 0 {
		return Memory{}, errors.New("invalid memory page size or total")
	}
	values := map[string]uint64{}
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if n, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(value), "."), 10, 64); err == nil {
			values[key] = n
		}
	}
	var used uint64
	var segments [3]uint64
	for i, key := range []string{"Pages active", "Pages wired down", "Pages occupied by compressor"} {
		n, ok := values[key]
		if !ok {
			return Memory{}, errors.New("incomplete memory counters")
		}
		if n > total/page {
			return Memory{}, errors.New("invalid memory counter")
		}
		segments[i] = n * page
		used += segments[i]
	}
	optional := func(key string) (uint64, bool) {
		n, ok := values[key]
		if !ok {
			return 0, false
		}
		if n > total/page {
			return 0, false
		}
		return n * page, true
	}
	free, freeReady := optional("Pages free")
	inactive, inactiveReady := optional("Pages inactive")
	purgeable, purgeableReady := optional("Pages purgeable")
	return Memory{Total: total, Used: min(total, used), Active: segments[0], Wired: segments[1], Compressed: segments[2],
		Free: free, Inactive: inactive, Purgeable: purgeable, FreeReady: freeReady, InactiveReady: inactiveReady, PurgeableReady: purgeableReady}, nil
}

func parseLoadAverage(raw []byte) ([3]float64, error) {
	var out [3]float64
	// Darwin struct loadavg is three 32-bit fixpt_t values, four bytes of
	// alignment padding on 64-bit macOS, then a native-width long fscale.
	if len(raw) != 24 {
		return out, errors.New("invalid load average")
	}
	scale := binary.LittleEndian.Uint64(raw[16:24])
	if scale == 0 {
		return out, errors.New("invalid load average scale")
	}
	for i := range out {
		out[i] = float64(binary.LittleEndian.Uint32(raw[i*4:i*4+4])) / float64(scale)
		if math.IsNaN(out[i]) || math.IsInf(out[i], 0) || out[i] < 0 {
			return [3]float64{}, errors.New("invalid load average")
		}
	}
	return out, nil
}

func parseNetwork(text string) (map[string]Counters, error) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 {
		return nil, errors.New("missing network counters")
	}
	header := strings.Fields(lines[0])
	in, out := -1, -1
	for i, k := range header {
		if k == "Ibytes" {
			in = i
		}
		if k == "Obytes" {
			out = i
		}
	}
	if in < 0 || out < 0 {
		return nil, errors.New("missing network byte columns")
	}
	result := map[string]Counters{}
	for _, line := range lines[1:] {
		f := strings.Fields(line)
		if len(f) < 3 || !strings.HasPrefix(f[2], "<Link#") {
			continue
		}
		name := strings.TrimSuffix(f[0], "*")
		if name == "lo0" {
			continue
		}
		// Link rows without a MAC address have one fewer field than the header.
		shift := len(header) - len(f)
		if shift < 0 || shift > 1 || in-shift < 0 || out-shift < 0 || in-shift >= len(f) || out-shift >= len(f) {
			continue
		}
		i, e1 := strconv.ParseUint(f[in-shift], 10, 64)
		o, e2 := strconv.ParseUint(f[out-shift], 10, 64)
		if e1 != nil || e2 != nil {
			continue
		}
		result[name] = Counters{In: i, Out: o}
	}
	if len(result) == 0 {
		return nil, errors.New("no network interfaces measured")
	}
	return result, nil
}

func parseDiskIO(text string) (map[string]uint64, error) {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) < 3 {
		return nil, errors.New("missing disk counters")
	}
	names := strings.Fields(lines[0])
	values := strings.Fields(lines[len(lines)-1])
	if len(values) != len(names)*3 {
		return nil, errors.New("unexpected disk counter layout")
	}
	out := map[string]uint64{}
	for i, name := range names {
		mb, err := strconv.ParseFloat(values[i*3+2], 64)
		if err != nil || math.IsNaN(mb) || math.IsInf(mb, 0) || mb < 0 || mb > 1e12 {
			return nil, errors.New("invalid disk counter")
		}
		out[name] = uint64(mb * (1 << 20))
	}
	return out, nil
}

func parseBattery(text string) (Battery, error) {
	if strings.TrimSpace(text) == "" {
		return Battery{}, nil
	}
	design, designOK := batteryInt(text, "DesignCapacity")
	// Apple Silicon reports CurrentCapacity on a MaxCapacity=100 scale; Intel
	// reports both in mAh. The ratio is the charge level on either.
	var percent int
	current, currentOK := batteryInt(text, "CurrentCapacity")
	maxCap, maxOK := batteryInt(text, "MaxCapacity")
	percentOK := currentOK && maxOK && maxCap > 0 && current >= 0 && current <= maxCap
	if percentOK {
		percent = int(math.Round(float64(current) / float64(maxCap) * 100))
	}
	full, fullOK := batteryInt(text, "FullChargeCapacity")
	if !fullOK && maxOK && maxCap > 100 {
		full, fullOK = maxCap, true
	}
	if !fullOK {
		full, fullOK = batteryInt(text, "AppleRawMaxCapacity")
	}
	if !percentOK && !designOK {
		return Battery{}, nil
	}
	charging := strings.Contains(text, `"IsCharging" = Yes`) || strings.Contains(text, `"IsCharging"=Yes`)
	external := strings.Contains(text, `"ExternalConnected" = Yes`) || strings.Contains(text, `"ExternalConnected"=Yes`)
	fullCharge, _ := batteryInt(text, "FullyCharged")
	state := "电池供电"
	if external && (fullCharge == 1 || (percentOK && percent == 100 && !charging)) {
		state = "已接电 · 已充满"
	} else if external && charging {
		state = "充电中"
	} else if external {
		state = "已接电"
	}
	out := Battery{Present: true, State: state, Percent: float64(percent), PercentReady: percentOK}
	if designOK && fullOK && design > 0 {
		health := float64(full) / float64(design) * 100
		if health > 0 && health <= 150 {
			out.Health, out.HealthReady = health, true
		}
	}
	if cycles, ok := batteryInt(text, "CycleCount"); ok && cycles >= 0 && cycles < 100000 {
		out.Cycles, out.CyclesReady = cycles, true
	}
	return out, nil
}

func batteryInt(text, key string) (int, bool) {
	// The leading quote keeps AppleRawMaxCapacity from matching MaxCapacity.
	// Top-level ioreg properties use " = "; nested dictionaries such as
	// BatteryData use "=" and may hold different values for the same key.
	for _, token := range []string{`"` + key + `" = `, `"` + key + `"=`} {
		i := strings.Index(text, token)
		if i < 0 {
			continue
		}
		rest := strings.TrimLeft(text[i+len(token):], " ")
		end := 0
		for end < len(rest) && rest[end] >= '0' && rest[end] <= '9' {
			end++
		}
		if end == 0 {
			continue
		}
		n, err := strconv.Atoi(rest[:end])
		if err == nil {
			return n, true
		}
	}
	return 0, false
}

func parseProcesses(text string) ([]Process, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("empty process list")
	}
	// Only eight processes are displayed. Keep a bounded sorted selection,
	// rather than retaining and sorting every row from ps on every sample.
	out := make([]Process, 0, 8)
	compare := func(a, b Process) int {
		if cpu := cmp.Compare(b.CPU, a.CPU); cpu != 0 {
			return cpu
		}
		if name := strings.Compare(a.Name, b.Name); name != 0 {
			return name
		}
		return cmp.Compare(a.PID, b.PID)
	}
	for line := range strings.SplitSeq(text, "\n") {
		var fields [3]string
		name := strings.TrimSpace(line)
		for i := range fields {
			end := strings.IndexAny(name, " \t")
			if end < 0 {
				name = ""
				break
			}
			fields[i], name = name[:end], strings.TrimLeft(name[end:], " \t")
		}
		if name == "" {
			continue
		}
		pid, err0 := strconv.Atoi(fields[0])
		cpu, err1 := strconv.ParseFloat(fields[1], 64)
		mem, err2 := strconv.ParseFloat(fields[2], 64)
		if err0 != nil || pid < 0 || err1 != nil || err2 != nil || cpu < 0 || mem < 0 || math.IsNaN(cpu) || math.IsNaN(mem) || math.IsInf(cpu, 0) || math.IsInf(mem, 0) {
			continue
		}
		if len(out) == cap(out) && cpu < out[len(out)-1].CPU {
			continue
		}
		// Keep the raw command text: executable paths may contain repeated
		// spaces, and retitled processes ("npm run dev") are not paths.
		appPath := processApplicationPath(name)
		if strings.HasPrefix(name, "/") {
			name = filepath.Base(name)
		}
		if name == "" || name == "." {
			continue
		}
		row := Process{PID: pid, Name: name, AppPath: appPath, CPU: cpu, Memory: mem}
		at, _ := slices.BinarySearchFunc(out, row, compare)
		if at >= cap(out) {
			continue
		}
		if len(out) < cap(out) {
			out = append(out, Process{})
		}
		copy(out[at+1:], out[at:len(out)-1])
		out[at] = row
	}
	if len(out) == 0 {
		return nil, errors.New("no processes parsed")
	}
	for i := range out {
		// Detach the displayed names from the full command output buffer.
		out[i].Name = strings.Clone(out[i].Name)
		out[i].AppPath = strings.Clone(out[i].AppPath)
	}
	return out, nil
}

// processApplicationPath uses the command path already collected by ps, so
// discovering process icons adds neither subprocesses nor filesystem reads.
// Choose the outer bundle: embedded helpers belong to the host application.
func processApplicationPath(command string) string {
	if !filepath.IsAbs(command) || filepath.Clean(command) != command {
		return ""
	}
	const marker = ".app/Contents/"
	start := 0
	for {
		i := strings.Index(command[start:], marker)
		if i < 0 {
			return ""
		}
		i += start
		// A bare .app directory or Contents directory alone is not an app
		// executable. Retitled commands are not guessed from their names.
		if i > 0 && command[i-1] != '/' && i+len(marker) < len(command) {
			return command[:i+len(".app")]
		}
		start = i + len(marker)
	}
}
