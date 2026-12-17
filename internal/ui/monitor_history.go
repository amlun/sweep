package ui

import (
	"math"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

const monitorHistoryLimit = 30

type monitorPoint struct {
	cpu, memory           float64
	cpuReady, memoryReady bool
}

type monitorTimeline struct {
	points        [monitorHistoryLimit]monitorPoint
	count         int
	disk, network monitorRateHistory
}

func (h *monitorTimeline) add(s system.Status) {
	i := h.count
	if i == len(h.points) {
		copy(h.points[:], h.points[1:])
		i--
	} else {
		h.count++
	}
	p := monitorPoint{cpu: s.CPU, cpuReady: s.CPUReady && s.Errors["cpu"] == "" && finitePercent(s.CPU)}
	if s.Memory.Total > 0 && s.Errors["memory"] == "" {
		p.memory = float64(s.Memory.Used) / float64(s.Memory.Total) * 100
		p.memoryReady = finitePercent(p.memory)
	}
	h.points[i] = p
	h.disk.add(s.Disks, s.DiskReady && s.Errors["disk"] == "", false)
	h.network.add(s.Network, s.NetworkReady && s.Errors["network"] == "", true)
}

func finitePercent(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0 && value <= 100
}

// trend uses a fixed percentage scale so quiet and busy samples remain
// comparable. Both the line and its area stop at failed samples.
func (h *monitorTimeline) trend(c *native.Context, cpu bool, p palette) {
	label := "内存趋势"
	if cpu {
		label = "CPU 趋势"
	}
	ink := p.violet
	if cpu {
		ink = p.blue
	}
	native.Box(c).FillWidth().Height(76).Shrink(0).Clip().Label(i18n.Text(label)).Tooltip(i18n.T("last_30_samples_fixed_vertical_axis_0_100_solid_point_is_the_cur")).Draw(func(painter *native.Painter, rect native.Rect) {
		// Reserve room for scale labels and the endpoint marker inside the box.
		r := native.Rect{X: rect.X + 29, Y: rect.Y + 5, W: max(0, rect.W-33), H: max(0, rect.H-10)}
		if r.W <= 0 || r.H <= 0 {
			return
		}
		for _, tick := range []struct {
			label string
			ratio float32
		}{{"100", 0}, {"50", .5}, {"0%", 1}} {
			y := r.Y + r.H*tick.ratio
			painter.Line(r.X, y, r.X+r.W, y, 1, p.border.Alpha(.65))
			textY := y - 5
			// Painter.Text includes antialiased pixels below its nominal line
			// height. Keep the bottom label inside the clipped chart bounds.
			if tick.ratio == 1 {
				textY = min(textY, rect.Y+rect.H-11)
			}
			painter.Text(rect.X, textY, tick.label, 9, p.muted)
		}
		var path, area native.Path
		var lastX, lastY float32
		fillArea := func() {
			area.LineTo(lastX, r.Y+r.H).Close()
			painter.FillPath(&area, ink.Alpha(.14))
			area = native.Path{}
		}
		previousReady := false
		for i := 0; i < h.count; i++ {
			point := h.points[i]
			value, ready := point.memory, point.memoryReady
			if cpu {
				value, ready = point.cpu, point.cpuReady
			}
			if !ready {
				if previousReady {
					fillArea()
				}
				previousReady = false
				continue
			}
			x := r.X + r.W*float32(i+monitorHistoryLimit-h.count)/float32(monitorHistoryLimit-1)
			y := r.Y + r.H*(1-float32(value)/100)
			if previousReady {
				path.LineTo(x, y)
			} else {
				path.MoveTo(x, y)
				area.MoveTo(x, r.Y+r.H)
				painter.Fill(native.Rect{X: x - 1, Y: y - 1, W: 2, H: 2}, ink, 1)
			}
			area.LineTo(x, y)
			lastX, lastY = x, y
			previousReady = true
		}
		if previousReady {
			fillArea()
			painter.Fill(native.Rect{X: lastX - 3, Y: lastY - 3, W: 6, H: 6}, ink, 3)
		}
		painter.StrokePath(&path, 2, ink)
	})
}
