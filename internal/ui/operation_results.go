package ui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/apps"
	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/journal"
	"github.com/amlun/sweep/internal/scan"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	native "github.com/egoist/mygo/ui"
)

type operationStatus string

const (
	operationSucceeded operationStatus = "success"
	operationFailed    operationStatus = "failed"
	operationPending   operationStatus = "pending"
	operationNotice    operationStatus = "notice"
)

type operationTarget struct {
	path, name, group string
	size              int64
}

type operationItem struct {
	operationTarget
	status operationStatus
	detail string
}

// Only the most recent reviewed operation is retained. Its native list renders
// a viewport; rows are bounded by the reviewed targets and the engine's report.
type operationReview struct {
	page                  page
	title, completedLabel string
	open                  bool
	items                 []operationItem
	visible               []int
	counts                map[operationStatus]int
	filter                operationStatus
	query                 string
	searchText            []string
	feedback              string
	list                  native.ListState
	at                    time.Time
}

func operationTargets(entries []scan.Entry) []operationTarget {
	targets := make([]operationTarget, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name
		if name == "" {
			name = filepath.Base(entry.Path)
		}
		targets = append(targets, operationTarget{path: entry.Path, name: name, size: entry.Size})
	}
	return targets
}

func uninstallOperationTargets(plan apps.Plan) []operationTarget {
	var targets []operationTarget
	for _, group := range plan.Groups {
		for _, target := range group.Targets {
			if target.Selected && !target.Protected {
				targets = append(targets, operationTarget{path: target.Entry.Path, name: target.Entry.Name, group: group.Application.Path, size: target.Entry.Size})
			}
		}
	}
	return targets
}

func newOperationReview(p page, title, completedLabel string, targets []operationTarget, removed, failures []string, canceled bool) *operationReview {
	review := &operationReview{page: p, title: title, completedLabel: completedLabel, open: true, counts: make(map[operationStatus]int), at: time.Now()}
	moved := make(map[string]bool, len(removed))
	for _, path := range removed {
		moved[path] = true
	}
	aliases := make(map[string][]int, len(targets)*2)
	groups := make(map[string][]int)
	for _, target := range targets {
		if target.name == "" {
			target.name = filepath.Base(target.path)
		}
		item := operationItem{operationTarget: target, status: operationPending, detail: "此项尚未完成，相关内容已保留"}
		if canceled {
			item.detail = "任务已停止，此项尚未完成"
		}
		if moved[target.path] {
			item.status, item.detail = operationSucceeded, completedLabel
		}
		i := len(review.items)
		if target.group != "" {
			groups[target.group] = append(groups[target.group], i)
		}
		aliases[target.path] = append(aliases[target.path], i)
		if target.name != target.path {
			aliases[target.name] = append(aliases[target.name], i)
		}
		review.items = append(review.items, item)
	}
	for _, failure := range failures {
		i, reason, found := operationFailureTarget(failure, aliases)
		if !found {
			review.items = append(review.items, operationItem{operationTarget: operationTarget{name: "执行提示"}, status: operationNotice, detail: failure})
			continue
		}
		item := &review.items[i]
		if item.status != operationSucceeded {
			item.status, item.detail = operationFailed, reason
			if strings.Contains(strings.ToLower(reason), "context canceled") {
				item.status = operationPending
			}
		} else {
			// Group-level uninstall warnings can arrive after the app moved. The
			// remaining related targets show that reason without claiming success.
			review.items = append(review.items, operationItem{operationTarget: operationTarget{name: item.name}, status: operationNotice, detail: failure})
		}
		if item.group != "" && item.path == item.group {
			for _, j := range groups[item.group] {
				other := &review.items[j]
				if other.group == item.group && other.path != item.path && other.status == operationPending {
					other.detail = i18n.T("operation_related_kept", i18n.Text(reason))
				}
			}
		}
	}
	for _, item := range review.items {
		review.counts[item.status]++
	}
	review.applyFilter("")
	return review
}

// Engine errors prefix a path or application name with a full-width colon.
// Search complete known aliases first, so a colon inside a filename is safe.
// Ambiguous display names remain explicit report notices.
func operationFailureTarget(message string, aliases map[string][]int) (int, string, bool) {
	for end := len(message); end > 0; {
		i := strings.LastIndex(message[:end], "：")
		if i < 0 {
			break
		}
		if matches := aliases[message[:i]]; len(matches) == 1 {
			return matches[0], message[i+len("："):], true
		}
		end = i
	}
	return 0, "", false
}

func (r *operationReview) applyFilter(status operationStatus) {
	r.filter = status
	r.visible = r.visible[:0]
	query := strings.ToLower(strings.TrimSpace(r.query))
	if query != "" && r.searchText == nil {
		// Report items are immutable. Build the search text only on demand,
		// and reuse it for subsequent keystrokes and status changes.
		r.searchText = make([]string, len(r.items))
		for i, item := range r.items {
			r.searchText[i] = strings.ToLower(item.name + "\n" + item.path + "\n" + item.detail)
		}
	}
	for i, item := range r.items {
		if (status == "" || item.status == status) && (query == "" || strings.Contains(r.searchText[i], query)) {
			r.visible = append(r.visible, i)
		}
	}
	r.list = native.ListState{}
}

func (r *operationReview) summary() string {
	return i18n.T("operation_summary", i18n.Text(r.completedLabel), r.counts[operationSucceeded], r.counts[operationFailed], r.counts[operationPending])
}

func (r *operationReview) statusLabel(status operationStatus) string {
	switch status {
	case operationSucceeded:
		return i18n.Text(r.completedLabel)
	case operationFailed:
		return i18n.T("failed")
	case operationNotice:
		return i18n.T("notes")
	default:
		return i18n.T("skipped")
	}
}

func (r *operationReview) recoveryText() string {
	if r.page == page(scan.Trash) {
		return i18n.T("deletion_cannot_be_undone")
	}
	return ""
}

// textReport is generated only on an explicit copy action, never each frame.
// Always include every outcome, independently of the current search/filter.
func (r *operationReview) textReport() string {
	var text strings.Builder
	fmt.Fprintf(&text, "Sweep · %s\n%s\n%s", i18n.Text(r.title), r.at.Format("2006-01-02 15:04:05 MST"), r.summary())
	if notices := r.counts[operationNotice]; notices > 0 {
		text.WriteString(i18n.T("operation_notices", notices))
	}
	text.WriteString("\n\n")
	for _, item := range r.items {
		fmt.Fprintf(&text, "[%s] %s\n", r.statusLabel(item.status), i18n.Text(item.name))
		if item.path != "" {
			text.WriteString(i18n.T("operation_path", item.path))
		}
		text.WriteString(i18n.T("operation_note", i18n.Text(item.detail)))
	}
	if recovery := r.recoveryText(); recovery != "" {
		text.WriteString(recovery)
		text.WriteByte('\n')
	}
	return text.String()
}

func (r *operationReview) copyReport(write func(string) error) error {
	if err := write(r.textReport()); err != nil {
		r.feedback = i18n.T("copy_failed") + err.Error()
		return err
	}
	r.feedback = i18n.T("report_copied_includes_all_d_results", len(r.items))
	return nil
}

// copyOperationReport records a clipboard failure. The report body stays out of the log.
func (a *app) copyOperationReport(write func(string) error) {
	r := a.operation
	if r == nil {
		return
	}
	if err := r.copyReport(write); err != nil {
		a.logError("report.copy", err, journal.F("page", string(r.page)))
	}
}

func (a *app) operationResultsView(c *native.Context) {
	r, p := a.operation, a.palette
	native.Column(c).FillWidth().Gap(6).Children(func() {
		native.Row(c).FillWidth().Gap(16).AlignItems(native.Center).Children(func() {
			native.Text(c, i18n.Text(r.title)).FontSize(24).Bold()
			native.Spacer(c)
			if native.Button(c, i18n.T("copy_report")).Height(34).Tooltip(i18n.T("copy_all_operation_results_including_full_paths_and_failure_reas")).Clicked() {
				a.copyOperationReport(func(text string) error { return mygo.Clipboard.Write(transfer.TextData(text)) })
			}
			if native.Button(c, i18n.T("back_to_list")).Height(34).Clicked() {
				r.open = false
			}
		})
	})
	ink, symbol := p.green, "check"
	if r.counts[operationFailed]+r.counts[operationPending]+r.counts[operationNotice] > 0 {
		ink, symbol = p.amber, "clock"
	}
	native.Row(c).FillWidth().Padding(12, 14).Gap(10).AlignItems(native.Center).Radius(8).Background(p.wash(ink)).Children(func() {
		a.icon(c, symbol, 19, ink)
		native.Text(c, i18n.Text(r.summary())).FontSize(12).Bold().TextColor(p.text).MinWidth(0).MaxLines(2)
		native.Spacer(c)
		native.Text(c, i18n.Text(r.at.Format("15:04"))).FontSize(11).TextColor(p.muted).Tooltip(i18n.Text(r.at.Format("2006-01-02 15:04:05")))
	})
	native.Column(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		native.Row(c).FillWidth().Padding(10, 0).Gap(6).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
			for _, option := range []struct {
				status operationStatus
				label  string
			}{{"", "全部"}, {operationSucceeded, "成功"}, {operationFailed, "失败"}, {operationPending, "未处理"}, {operationNotice, "提示"}} {
				if option.status == operationNotice && r.counts[operationNotice] == 0 {
					continue
				}
				label := i18n.Text(option.label)
				if option.status != "" {
					label += fmt.Sprintf(" %d", r.counts[option.status])
				}
				if a.preferenceOption(c, "operation-filter-"+string(option.status), label, r.filter == option.status).Clicked() {
					r.applyFilter(option.status)
				}
			}
			native.Spacer(c)
			search := native.TextInput(c.Key("operation-search"), &r.query).Label(i18n.T("search_operation_results")).Placeholder(i18n.T("search_name_path_or_reason")).Width(198).Height(30).FontSize(11).Tooltip(i18n.T("search_operation_results_f"))
			if c.Shortcut(native.Cmd, native.KeyF) {
				search.Focus()
			}
			if search.Changed() {
				r.applyFilter(r.filter)
			}
		})
		if len(r.visible) == 0 {
			native.Column(c).Grow(1).FillWidth().Center().Gap(10).Children(func() {
				a.icon(c, "search", 24, p.muted)
				native.Text(c, i18n.T("no_matching_operation_results")).FontSize(14).Bold()
				native.Text(c, i18n.T("adjust_search_or_view_all_statuses")).FontSize(12).TextColor(p.muted)
				if native.Button(c, i18n.T("clear_filters")).FontSize(12).Height(30).Clicked() {
					r.query = ""
					r.applyFilter("")
				}
			})
			return
		}
		r.list.Key = func(i int) any { return r.visible[i] }
		native.List(c, &r.list, len(r.visible), func(row int) {
			item := r.items[r.visible[row]]
			native.Row(c).FillWidth().MinHeight(42).Padding(8, 16).Gap(14).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
				native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
					if item.status == operationSucceeded {
						native.Row(c).FillWidth().Gap(12).AlignItems(native.Center).Children(func() {
							native.Text(c, i18n.Text(item.name)).FontSize(13).Bold().MaxWidth(240).MaxLines(1).Tooltip(i18n.Text(item.name))
							if item.path != "" {
								native.Text(c, displayPath(item.path, a.home)).Grow(1).MinWidth(0).SingleLine().TruncateMiddle().FontSize(11).TextColor(p.muted).Tooltip(i18n.Text(item.path))
							}
						})
					} else {
						native.Text(c, i18n.Text(item.name)).FontSize(13).Bold().MaxLines(1).Tooltip(i18n.Text(item.name))
						if item.path != "" {
							native.Text(c, displayPath(item.path, a.home)).FillWidth().FontSize(11).TextColor(p.muted).Tooltip(i18n.Text(item.path))
						}
					}
					if item.status != operationSucceeded {
						native.Text(c, i18n.Text(item.detail)).FillWidth().FontSize(12).TextColor(p.text).Tooltip(i18n.Text(item.detail))
					}
				})
				label := r.statusLabel(item.status)
				color := p.amber
				switch item.status {
				case operationSucceeded:
					color = p.green
				case operationFailed:
					color = p.rose
				case operationNotice:
					color = p.blue
				}
				native.Text(c, i18n.Text(label)).FontSize(11).TextColor(color).Padding(4, 7).Radius(5).Background(p.wash(color))
				if item.path != "" && item.status != operationSucceeded {
					if native.Button(c.Key(fmt.Sprintf("operation-reveal-%d", r.visible[row])), i18n.T("show")).Label(i18n.Text("在 Finder 中显示 " + item.path)).FontSize(11).Clicked() {
						mygo.Shell.ShowItemInFolder(item.path)
					}
				}
			})
		}).Grow(1).MinHeight(0).FillWidth()
	})
	label := r.recoveryText()
	if r.counts[operationNotice] > 0 {
		if label != "" {
			label += i18n.T("plus_d_operation_notes", r.counts[operationNotice])
		} else {
			label = strings.TrimPrefix(i18n.T("plus_d_operation_notes", r.counts[operationNotice]), " · ")
		}
	}
	native.Column(c).FillWidth().Gap(4).Children(func() {
		if r.feedback != "" {
			native.Text(c, i18n.Text(r.feedback)).FontSize(11).TextColor(p.text).MaxLines(2).Tooltip(i18n.Text(r.feedback))
		}
		if label != "" {
			native.Text(c, i18n.Text(label)).FontSize(11).TextColor(p.muted).MaxLines(2)
		}
	})
}
