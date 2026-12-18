package ui

import (
	"fmt"
	"math"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

type monitorRatePoint struct {
	in, out float64
	ready   bool
}

// One stable device per chart avoids both VPN double counting and a changing
// winner splicing unrelated devices into one apparently continuous history.
type monitorRateHistory struct {
	name   string
	points [monitorHistoryLimit]monitorRatePoint
	count  int
}

func finiteRate(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0) && value >= 0
}

func validRate(row system.Rate, network bool) bool {
	return row.Name != "" && finiteRate(row.In) && (!network || finiteRate(row.Out))
}

func (h *monitorRateHistory) add(rows []system.Rate, ready, network bool) {
	var point monitorRatePoint
	if ready {
		row, found := h.focus(rows, network)
		if !found {
			// A successful empty inventory means the tracked device disappeared.
			*h = monitorRateHistory{}
		} else {
			if row.Name != h.name {
				*h = monitorRateHistory{name: row.Name}
			}
			point = monitorRatePoint{in: row.In, out: row.Out, ready: validRate(row, network)}
		}
	}
	i := h.count
	if i == len(h.points) {
		copy(h.points[:], h.points[1:])
		i--
	} else {
		h.count++
	}
	h.points[i] = point
}

func (h *monitorRateHistory) focus(rows []system.Rate, network bool) (system.Rate, bool) {
	for _, row := range rows {
		if row.Name == h.name && row.Name != "" {
			return row, true
		}
	}
	for _, row := range rows {
		if validRate(row, network) {
			return row, true
		}
	}
	return system.Rate{}, false
}

func (h *monitorTimeline) rateFocus(network bool) string {
	if network {
		return h.network.name
	}
	return h.disk.name
}

// monitorFocusRate also supports the initial fixture/first frame before a
// history sample exists. Once selected, a live device remains the focus.
func monitorFocusRate(rows []system.Rate, name string) (system.Rate, bool) {
	for _, row := range rows {
		if name != "" && row.Name == name {
			return row, validRate(row, true)
		}
	}
	for _, row := range rows {
		if validRate(row, true) {
			return row, true
		}
	}
	return system.Rate{}, false
}

func (h *monitorRateHistory) scale(network bool) float64 {
	peak := float64(1)
	for i := 0; i < h.count; i++ {
		point := h.points[i]
		if point.ready {
			peak = max(peak, point.in)
			if network {
				peak = max(peak, point.out)
			}
		}
	}
	return peak
}

// rateTrend uses a common scale for receive/send, with a dashed send line so
// directions remain distinguishable under high contrast or color deficiency.
func (h *monitorTimeline) rateTrend(c *native.Context, network bool, p palette) {
	history := &h.disk
	label, detail := "磁盘吞吐趋势", "单个设备累计读写总量的采样差分，不区分读和写"
	color := p.categoryColor("磁盘吞吐")
	if network {
		history = &h.network
		label, detail, color = "网络吞吐趋势", "按接口分别计量。接收是实线，发送是虚线，不与 VPN 或其他接口相加。", p.categoryColor("网络")
	}
	peak := history.scale(network)
	tooltip := fmt.Sprintf("%s\n%s · 最近 30 次采样，失败处留空\n共享纵轴 0–%s/s", detail, history.name, system.Bytes(int64(min(peak, float64(math.MaxInt64-1024)))))
	native.Box(c).FillWidth().Height(40).Grow(1).Shrink(0).Clip().Label(i18n.Text(label)).Tooltip(i18n.Text(tooltip)).Draw(func(painter *native.Painter, rect native.Rect) {
		r := native.Rect{X: rect.X + 2, Y: rect.Y + 3, W: max(0, rect.W-4), H: max(0, rect.H-6)}
		if r.W <= 0 || r.H <= 0 {
			return
		}
		painter.Line(r.X, r.Y+r.H, r.X+r.W, r.Y+r.H, 1, p.border)
		painter.Line(r.X, r.Y+r.H/2, r.X+r.W, r.Y+r.H/2, 1, p.border.Alpha(.45))
		draw := func(out bool, ink native.Color) {
			var path native.Path
			var area native.Path
			var lastX float32
			fillArea := func() {
				if !network && !out {
					area.LineTo(lastX, r.Y+r.H).Close()
					painter.FillPath(&area, ink.Alpha(.12))
					area = native.Path{}
				}
			}
			if out {
				path.Dash(0, 3, 3)
			}
			previousReady := false
			for i := 0; i < history.count; i++ {
				point := history.points[i]
				if !point.ready {
					if previousReady {
						fillArea()
					}
					previousReady = false
					continue
				}
				value := point.in
				if out {
					value = point.out
				}
				x := r.X + r.W*float32(i+monitorHistoryLimit-history.count)/float32(monitorHistoryLimit-1)
				y := r.Y + r.H*(1-float32(value/peak))
				if previousReady {
					path.LineTo(x, y)
				} else {
					path.MoveTo(x, y)
					if !network && !out {
						area.MoveTo(x, r.Y+r.H)
					}
					painter.Fill(native.Rect{X: x - 1, Y: y - 1, W: 2, H: 2}, ink, 1)
				}
				if !network && !out {
					area.LineTo(x, y)
					lastX = x
				}
				previousReady = true
			}
			if previousReady {
				fillArea()
			}
			painter.StrokePath(&path, 1.7, ink)
		}
		draw(false, color)
		if network {
			draw(true, p.blue)
		}
	})
}

func batteryColor(percent float64, ready bool, p palette) native.Color {
	if ready && finitePercent(percent) && percent <= 20 {
		return p.amber
	}
	return p.categoryColor("电池")
}

// batteryGauge is a current charge meter, never invented charge history.
// The body leaves room for native text; its terminal is included in centering.
func batteryGauge(c *native.Context, percent float64, ready bool, p palette) native.Element {
	ready = ready && finitePercent(percent)
	ink := batteryColor(percent, ready, p)
	outline := ink.Alpha(.55)
	fill := p.wash(ink).Mix(ink, .24)
	if c.Preferences().HighContrast {
		outline, fill = p.text, p.text
	}
	label := "电量暂不可用"
	if ready {
		label = fmt.Sprintf("当前电量 %.0f%%", percent)
	}
	return native.Box(c).Size(104, 48).Shrink(0).Clip().Label(i18n.T("battery_level_chart")).Tooltip(i18n.Text(label)).Draw(func(painter *native.Painter, rect native.Rect) {
		body := native.Rect{X: rect.X + 1, Y: rect.Y + 4, W: 96, H: 40}
		painter.Stroke(body, outline, 8, 1.5)
		painter.Fill(native.Rect{X: rect.X + 99, Y: rect.Y + 17, W: 4, H: 14}, outline, 2)
		if !ready || percent == 0 {
			return
		}
		charge := native.Rect{X: body.X + 4, Y: body.Y + 4, W: (body.W - 8) * float32(percent/100), H: body.H - 8}
		painter.Fill(charge, fill, min(float32(4), charge.W/2))
	})
}
