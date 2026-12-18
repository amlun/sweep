package ui

import (
	"context"
	"fmt"
	"time"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/system"
	native "github.com/egoist/mygo/ui"
)

func (a *app) stopMonitor() {
	a.monitorEpoch++
	if a.monitorStop != nil {
		a.monitorStop()
		a.monitorStop = nil
	}
}

func (a *app) syncMonitor() {
	if a.page != statusPage || !a.monitorVisible || a.monitorPaused || a.win == nil {
		a.stopMonitor()
		return
	}
	if a.monitorStop != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.monitorStop = cancel
	a.monitorEpoch++
	epoch := a.monitorEpoch
	a.monitor = system.Status{}
	a.monitorHistory = monitorTimeline{}
	a.monitorLogged = ""
	go system.Watch(ctx, 2*time.Second, system.ReadStatus, func(status system.Status) {
		a.post(func() {
			if a.monitorEpoch != epoch || ctx.Err() != nil {
				return
			}
			a.monitor = status
			a.monitorHistory.add(status)
			a.noteMonitor(status)
		})
	})
}

func (a *app) monitorView(c *native.Context) {
	p := a.palette
	s := a.monitor
	native.Row(c).FillWidth().AlignItems(native.Center).Gap(10).Children(func() {
		native.Column(c).Grow(1).MinWidth(0).Children(func() {
			a.heading(c, destination{id: statusPage, title: "状态监控", description: "本机负载、吞吐与电池"})
		})
		label := "正在采样…"
		if !s.At.IsZero() {
			label = "更新于 " + s.At.Format("15:04:05")
		}
		if a.monitorPaused {
			label = "已暂停"
		}
		stateColor := p.green
		stateDetail := "每 2 秒采样。离开此页、隐藏或最小化后立即停止。"
		if len(s.Errors) > 0 {
			stateColor = p.amber
			stateDetail += fmt.Sprintf("\n%d 项指标暂不可用，请查看对应项目的提示。", len(s.Errors))
		}
		if a.monitorPaused || s.At.IsZero() {
			stateColor = p.muted
		}
		native.Row(c).Height(28).PaddingX(11).Gap(7).Radius(14).Background(stateColor.Alpha(.11)).AlignItems(native.Center).Transition(colorTransition).Children(func() {
			native.Box(c).Size(7, 7).Shrink(0).Radius(3.5).Background(stateColor).Transition(colorTransition)
			native.Text(c, i18n.Text(label)).FontSize(11).TextColor(p.text).Tooltip(i18n.Text(stateDetail))
		})
		button := "暂停"
		if a.monitorPaused {
			button = "继续监控"
		}
		if a.pressFeedback(c, native.Button(c, i18n.Text(button)).Height(30).MinWidth(64).PaddingX(14).FontSize(12)).Clicked() {
			a.monitorPaused = !a.monitorPaused
			a.syncMonitor()
		}
	})

	// Metric cards keep their geometry; only the process list scrolls.
	native.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(12).Children(func() {
		native.Row(c).FillWidth().Height(184).Shrink(0).Gap(12).Children(func() {
			a.monitorMetric(c, "CPU", 184, func() {
				value := "采样中…"
				if s.CPUReady {
					value = fmt.Sprintf("%.1f%%", s.CPU)
				}
				if s.Errors["cpu"] != "" {
					value = "暂不可用"
				}
				native.Row(c).FillWidth().Height(76).Shrink(0).Gap(12).AlignItems(native.Center).Label(i18n.T("cpu_overview")).Children(func() {
					native.Column(c).Width(112).Shrink(0).Gap(4).Children(func() {
						numericTransition(c, native.Text(c, i18n.Text(value)).FontSize(26).Bold().TextColor(p.blue).Tooltip(i18n.Text(s.Errors["cpu"])))
						native.Text(c, i18n.T("overall_system_usage")).FontSize(10).TextColor(p.muted)
					})
					native.Column(c).Grow(1).MinWidth(0).Children(func() { a.monitorHistory.trend(c, true, p) })
				})
				native.Spacer(c)
				native.Row(c).FillWidth().Gap(9).Children(func() {
					cpuPart(c, "用户", s.CPUUsage.User, s.CPUReady && s.Errors["cpu"] == "", p.muted)
					cpuPart(c, "系统", s.CPUUsage.System, s.CPUReady && s.Errors["cpu"] == "", p.muted)
					cpuPart(c, "空闲", s.CPUUsage.Idle, s.CPUReady && s.Errors["cpu"] == "", p.muted)
					cpuPart(c, "优先级", s.CPUUsage.Nice, s.CPUReady && s.Errors["cpu"] == "", p.muted)
				})
				load := "系统负载  采样中…"
				if s.Errors["load"] != "" {
					load = "系统负载  暂不可用"
				} else if s.LoadReady {
					load = fmt.Sprintf("负载  1 分钟 %.2f · 5 分钟 %.2f · 15 分钟 %.2f", s.Load[0], s.Load[1], s.Load[2])
				}
				native.Text(c, i18n.Text(load)).FontSize(10).TextColor(p.muted).Tooltip(i18n.Text("macOS vm.loadavg · 系统平均可运行任务负载，不等同于 CPU 百分比\n" + s.Errors["load"]))
			})
			a.monitorMetric(c, "内存", 184, func() {
				value := "读取中…"
				if s.Memory.Total > 0 {
					value = system.Bytes(int64(s.Memory.Used))
				}
				if s.Errors["memory"] != "" {
					value = "暂不可用"
				}
				native.Row(c).FillWidth().Height(76).Shrink(0).Gap(12).AlignItems(native.Center).Label(i18n.T("memory_overview")).Children(func() {
					native.Column(c).Width(112).Shrink(0).Gap(4).Children(func() {
						numericTransition(c, native.Text(c, i18n.Text(value)).FontSize(26).Bold().TextColor(p.violet).Tooltip(i18n.Text(s.Errors["memory"])))
						if s.Memory.Total > 0 && s.Memory.Used <= s.Memory.Total && s.Errors["memory"] == "" {
							percent := float64(s.Memory.Used) / float64(s.Memory.Total) * 100
							native.Text(c, i18n.Text(fmt.Sprintf("已用 %.0f%%", percent))).FontSize(11).TextColor(p.muted).Tooltip(i18n.T("used_physical_memory_share_not_the_same_as_memory_pressure"))
						}
					})
					if s.Memory.Total > 0 && s.Errors["memory"] == "" {
						native.Column(c).Grow(1).MinWidth(0).Children(func() { a.monitorHistory.trend(c, false, p) })
					}
				})
				if s.Memory.Total > 0 && s.Errors["memory"] == "" {
					native.Spacer(c)
					native.Row(c).FillWidth().Gap(8).Tooltip(i18n.T("vm_stat_page_categories_purgeable_pages_are_included_in_other_ca")).Children(func() {
						memoryPart(c, "活跃", s.Memory.Active, true, p.muted)
						memoryPart(c, "固定", s.Memory.Wired, true, p.muted)
						memoryPart(c, "压缩", s.Memory.Compressed, true, p.muted)
					})
					native.Row(c).FillWidth().Gap(8).Children(func() {
						memoryPart(c, "空闲", s.Memory.Free, s.Memory.FreeReady, p.muted)
						memoryPart(c, "非活跃", s.Memory.Inactive, s.Memory.InactiveReady, p.muted)
						memoryPart(c, "可清除", s.Memory.Purgeable, s.Memory.PurgeableReady, p.muted)
					})
					native.Text(c, i18n.Text("共 "+system.Bytes(int64(s.Memory.Total))+" · 压力 "+fallback(s.Memory.Pressure, "未知"))).FontSize(10).TextColor(p.muted)
				}
			})
		})
		native.Row(c).FillWidth().Height(176).Shrink(0).Gap(12).Children(func() {
			a.monitorMetric(c, "磁盘吞吐", 176, func() {
				a.rateSummary(c, s.Disks, s.DiskReady, s.Errors["disk"], false)
				a.monitorHistory.rateTrend(c, false, p)
				a.rateRows(c, s.Disks, s.DiskReady, s.Errors["disk"], false)
			})
			a.monitorMetric(c, "网络", 176, func() {
				a.rateSummary(c, s.Network, s.NetworkReady, s.Errors["network"], true)
				a.monitorHistory.rateTrend(c, true, p)
				a.rateRows(c, s.Network, s.NetworkReady, s.Errors["network"], true)
			})
			a.monitorMetric(c, "电池", 176, func() {
				native.Column(c).FillWidth().Grow(1).MinHeight(0).Center().Gap(4).Label(i18n.T("battery_state")).Children(func() { a.batteryBody(c, s) })
			})
		})
		a.panel(native.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(6).Padding(10, 12, 6)).Children(func() {
			native.Row(c).FillWidth().Height(22).Shrink(0).Gap(8).PaddingX(2).AlignItems(native.Center).Children(func() {
				a.iconBadge(c, "apps", 22, p.accent)
				native.Text(c, i18n.T("processes")).FontSize(13).Bold()
				native.Spacer(c)
				if s.Errors["processes"] == "" && len(s.Processes) > 0 {
					native.Text(c, i18n.Text(fmt.Sprintf("%d 项 · 按 CPU 排序，可滚动", len(s.Processes)))).FontSize(10).TextColor(p.muted)
				}
			})
			a.processRows(c, s)
		})
	})
}

func cpuPart(c *native.Context, label string, value float64, ready bool, muted native.Color) {
	text := "—"
	if ready {
		text = fmt.Sprintf("%.0f%%", value)
	}
	native.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
		native.Text(c, i18n.Text(label)).FontSize(10).TextColor(muted)
		native.Text(c, i18n.Text(text)).FontSize(13).Bold().Tooltip(i18n.Text(label + " CPU 时间"))
	})
}

func memoryPart(c *native.Context, label string, value uint64, ready bool, muted native.Color) {
	text := "—"
	if ready {
		text = system.Bytes(int64(value))
	}
	native.Row(c).Grow(1).MinWidth(0).Gap(4).AlignItems(native.Center).Children(func() {
		native.Text(c, i18n.Text(label)).FontSize(10).TextColor(muted)
		native.Text(c, i18n.Text(text)).FontSize(11).Bold().MaxLines(1).Tooltip(i18n.Text(label + " · " + text))
	})
}

func (a *app) monitorMetric(c *native.Context, title string, height float32, body func()) {
	p := a.palette
	ink := p.categoryColor(title)
	metric := native.Column(c).Grow(1).MinWidth(0).Height(height).Shrink(0).Gap(4)
	metric.Padding(12, 14).Radius(12).Background(p.wash(ink)).Transition(colorTransition)
	if c.Preferences().HighContrast {
		metric.Border(1, p.border)
	}
	symbol := map[string]string{"CPU": "cpu", "内存": "memory", "磁盘吞吐": "disk", "网络": "network", "电池": "battery"}[title]
	metric.Children(func() {
		native.Row(c).FillWidth().Height(22).Shrink(0).Gap(8).AlignItems(native.Center).Children(func() {
			a.iconBadge(c, symbol, 22, ink)
			native.Text(c, i18n.Text(title)).FontSize(12).Bold().TextColor(p.text).Transition(colorTransition)
			if title == "CPU" || title == "内存" {
				native.Spacer(c)
				native.Text(c, i18n.T("last_1_minute")).FontSize(10).TextColor(p.muted).Tooltip(i18n.T("keeps_at_most_30_samples_samples_every_2_seconds_gaps_left_blank"))
			} else if title == "网络" || title == "磁盘吞吐" {
				network := title == "网络"
				rows := a.monitor.Disks
				if network {
					rows = a.monitor.Network
				}
				if row, ok := monitorFocusRate(rows, a.monitorHistory.rateFocus(network)); ok {
					native.Spacer(c)
					native.Text(c, i18n.Text(row.Name)).FontSize(10).TextColor(p.muted).MaxLines(1).Shrink(1).MinWidth(0).Tooltip(i18n.Text("曲线跟踪 " + row.Name + " · 最近 30 次采样；接口 / 设备消失后重新建立曲线"))
				}
			}
		})
		body()
	})
}

func (a *app) batteryBody(c *native.Context, s system.Status) {
	p := a.palette
	if s.Errors["battery"] != "" {
		native.Text(c, i18n.T("unavailable")).FontSize(19).Tooltip(i18n.Text(s.Errors["battery"]))
		return
	}
	if s.At.IsZero() {
		native.Text(c, i18n.T("reading")).FontSize(16).TextColor(p.muted)
		return
	}
	if !s.Battery.Present {
		native.Text(c, i18n.T("no_battery_detected")).FontSize(16).TextColor(p.muted)
		return
	}
	value := "—"
	if s.Battery.PercentReady {
		value = fmt.Sprintf("%.0f%%", s.Battery.Percent)
	}
	native.Column(c).FillWidth().Grow(1).MinHeight(0).Center().Gap(8).Children(func() {
		batteryGauge(c, s.Battery.Percent, s.Battery.PercentReady, p).Center().Children(func() {
			text := native.Text(c, i18n.Text(value)).FontSize(20).Bold().TextColor(batteryColor(s.Battery.Percent, s.Battery.PercentReady, p)).MarginEnd(6)
			if c.Preferences().HighContrast {
				text.Background(p.card).Radius(4).PaddingX(4)
			}
			numericTransition(c, text)
		})
		native.Text(c, i18n.Text(s.Battery.State)).FontSize(12).Bold().MaxLines(1).Tooltip(i18n.Text(s.Battery.State))
	})
	detail := "健康 —"
	if s.Battery.HealthReady {
		detail = fmt.Sprintf("健康 %.0f%%", s.Battery.Health)
	}
	if s.Battery.CyclesReady {
		detail += fmt.Sprintf(" · 循环 %d", s.Battery.Cycles)
	}
	native.Text(c, i18n.Text(detail)).FontSize(10).TextColor(p.muted).Tooltip(i18n.T("health_estimates_full_charge_capacity_versus_design_capacity_and"))
}

func (a *app) processRows(c *native.Context, s system.Status) {
	if s.Errors["processes"] != "" {
		native.Text(c, i18n.T("unavailable")).FontSize(19).Tooltip(i18n.Text(s.Errors["processes"]))
		return
	}
	if len(s.Processes) == 0 {
		native.Text(c, i18n.T("sampling_2")).FontSize(16).TextColor(a.palette.muted)
		return
	}
	p := a.palette
	column := func(text string, width float32, color native.Color, tooltip string) {
		native.Column(c).Width(width).Shrink(0).AlignItems(native.End).Children(func() {
			native.Text(c, i18n.Text(text)).FontSize(11).TextColor(color).MaxLines(1).Tooltip(i18n.Text(tooltip))
		})
	}
	native.Row(c).FillWidth().Height(24).Shrink(0).PaddingX(8).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
		native.Text(c, i18n.T("name")).FontSize(10).TextColor(p.muted).Grow(1).MarginStart(36)
		column("PID", 56, p.muted, "进程标识，用于区分同名进程")
		column("CPU", 104, p.muted, "按单核 CPU 占用降序排列，多核可能超过 100%")
		column("内存", 64, p.muted, "占物理内存的比例")
	})
	list := &a.monitorProcesses
	list.Key = func(i int) any { return s.Processes[i].PID }
	list.KeepOffset = true
	native.List(c, list, len(s.Processes), func(i int) {
		row := s.Processes[i]
		r := native.Row(c).FillWidth().Height(34).PaddingX(8).Gap(12).Radius(7).AlignItems(native.Center)
		if r.Hovered() {
			r.Background(p.soft)
		}
		r.Children(func() {
			a.processIcon(c, row)
			native.Text(c, i18n.Text(row.Name)).FontSize(12).Grow(1).MinWidth(0).MaxLines(1).Tooltip(i18n.Text(fmt.Sprintf("%s · PID %d", row.Name, row.PID)))
			column(fmt.Sprint(row.PID), 56, p.muted, "进程标识")
			native.Row(c).Width(104).Shrink(0).Gap(8).AlignItems(native.Center).Children(func() {
				// A short bar gives the sorted column a glanceable scale; the
				// number stays authoritative and multi-core values cap the bar.
				share := float32(min(max(row.CPU, 0), 100) / 100)
				native.Box(c).Width(48).Height(4).Shrink(0).Radius(2).Background(p.border.Alpha(.7)).Children(func() {
					native.Box(c).Width(48 * share).Height(4).Radius(2).Background(p.blue)
				})
				native.Spacer(c)
				native.Text(c, fmt.Sprintf("%.0f%%", row.CPU)).FontSize(11).TextColor(p.text).MaxLines(1).Tooltip(i18n.T("ps_reports_a_1_minute_decayed_average_per_core_and_may_exceed_10"))
			})
			column(fmt.Sprintf("%.0f%%", row.Memory), 64, p.muted, "占物理内存的比例")
		})
	}).FillWidth().Grow(1).MinHeight(0).Label(i18n.T("process_list")).Tooltip(i18n.T("top_8_processes_by_cpu_usage"))
}

// rateSummary and the chart use the same stable device/interface identity.
// Interface rates stay independent: VPN and physical traffic are never summed.
func (a *app) rateSummary(c *native.Context, rows []system.Rate, ready bool, err string, network bool) {
	p := a.palette
	value := "采样中…"
	if err != "" {
		value = "暂不可用"
	} else if ready {
		value = "—"
		if row, ok := monitorFocusRate(rows, a.monitorHistory.rateFocus(network)); ok {
			if network {
				native.Row(c).FillWidth().Height(24).Gap(8).AlignItems(native.Center).Tooltip(i18n.Text("当前曲线：" + row.Name + " · 接收 / 发送独立计量")).Children(func() {
					native.Text(c, i18n.Text("↓ "+system.Bytes(int64(row.In)))+"/s").FontSize(12).Bold().TextColor(p.categoryColor("网络")).MaxLines(1)
					native.Text(c, i18n.Text("↑ "+system.Bytes(int64(row.Out)))+"/s").FontSize(12).Bold().TextColor(p.blue).MaxLines(1)
				})
				return
			}
			value = system.Bytes(int64(row.In)) + "/s"
		}
	}
	ink := p.categoryColor("磁盘吞吐")
	if network {
		ink = p.categoryColor("网络")
	}
	native.Text(c, i18n.Text(value)).FontSize(22).Bold().TextColor(ink).Height(24).MaxLines(1).Tooltip(i18n.Text(err))
}

func (a *app) rateRows(c *native.Context, rows []system.Rate, ready bool, err string, network bool) {
	if err != "" {
		native.Text(c, i18n.T("waiting_for_next_sample")).FontSize(10).TextColor(a.palette.muted).Tooltip(i18n.Text(err))
		return
	}
	if !ready {
		native.Text(c, i18n.T("establishing_rate_baseline")).FontSize(10).TextColor(a.palette.muted)
		return
	}
	if len(rows) == 0 {
		label := "暂无可用设备"
		if network {
			label = "暂无可用接口"
		}
		native.Text(c, i18n.Text(label)).TextColor(a.palette.muted)
		return
	}
	// A selector keeps every source accessible without nesting another scroller.
	history := &a.monitorHistory.disk
	label := "选择磁盘设备"
	if network {
		history = &a.monitorHistory.network
		label = "选择网络接口"
	}
	options := make([]string, 0, len(rows))
	for _, row := range rows {
		if validRate(row, network) {
			options = append(options, row.Name)
		}
	}
	focused, ok := monitorFocusRate(rows, history.name)
	if !ok {
		native.Text(c, i18n.T("no_valid_rate_yet")).FontSize(10).TextColor(a.palette.muted)
		return
	}
	selected := focused.Name
	detail := "累计读写 " + system.Bytes(int64(focused.TotalIn))
	if network {
		detail = "累计接收 " + system.Bytes(int64(focused.TotalIn)) + " · 发送 " + system.Bytes(int64(focused.TotalOut))
	}
	if localizedSelect(c, &selected, options).Label(i18n.Text(label)).FillWidth().Height(28).FontSize(11).Tooltip(i18n.Text(detail)).Changed() {
		*history = monitorRateHistory{name: selected}
		history.add(rows, true, network)
	}
}

func fallback(value, otherwise string) string {
	if value == "" {
		return otherwise
	}
	return value
}
