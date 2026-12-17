package ui

import (
	"fmt"
	"strings"

	"github.com/amlun/sweep/internal/i18n"

	"github.com/amlun/sweep/internal/system"
)

// classifyCleanup reads only the reason after the leading "path：" or
// "name：" prefix so file names cannot change how a failure is reported.
func classifyCleanup(message string) string {
	if i := strings.Index(message, "："); i >= 0 {
		message = message[i+len("："):]
	}
	lower := strings.ToLower(message)
	switch {
	case strings.Contains(lower, "context canceled"):
		return "canceled"
	case strings.Contains(message, "请先退出") || strings.Contains(message, "运行状态") || strings.Contains(message, "运行中") || strings.Contains(message, "正在运行"):
		return "running"
	case strings.Contains(message, "仍在使用"):
		return "busy"
	case strings.Contains(lower, "no such file") || strings.Contains(lower, "not exist") || strings.Contains(message, "不存在"):
		return "missing"
	case strings.Contains(message, "已受保护") || strings.Contains(message, "受保护"):
		return "protected"
	case strings.Contains(lower, "permission") || strings.Contains(lower, "not permitted") || strings.Contains(message, "权限"):
		return "denied"
	default:
		return "other"
	}
}

func cleanupFailureKindCounts(failed []string) (running, busy, missing, protected, denied, other int) {
	for _, item := range failed {
		switch classifyCleanup(item) {
		case "running":
			running++
		case "busy":
			busy++
		case "missing":
			missing++
		case "protected":
			protected++
		case "denied":
			denied++
		case "canceled":
		default:
			other++
		}
	}
	return running, busy, missing, protected, denied, other
}

// cleanupNeedsRescan reports whether remaining failures are explained by a
// fresh scan (vanished paths or changed snapshots), not by user action first.
func cleanupNeedsRescan(failed []string) bool {
	_, _, missing, _, _, other := cleanupFailureKindCounts(failed)
	return missing+other > 0
}

func cleanupOutcome(prefix string, failed []string, canceled bool) string {
	running, busy, missing, protected, denied, other := cleanupFailureKindCounts(failed)
	parts := []string{prefix}
	for _, item := range []struct {
		label string
		count int
	}{
		{i18n.T("running_2"), running},
		{i18n.T("in_use"), busy},
		{i18n.T("missing"), missing},
		{i18n.T("protected_2"), protected},
		{i18n.T("insufficient_permissions"), denied},
		{i18n.T("other"), other},
	} {
		if item.count > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", item.label, item.count))
		}
	}
	if canceled {
		parts = append(parts, i18n.T("stopped_2"))
	}
	// Running, busy, protected or denied items need the user to act first;
	// only vanished or changed items are explained by a fresh scan.
	if cleanupNeedsRescan(failed) {
		parts = append(parts, i18n.T("scan_again"))
	}
	return strings.Join(parts, " · ")
}

func recycleOutcome(moved int, bytes int64, failed []string, canceled bool) string {
	return cleanupOutcome(i18n.T("moved_d_items_to_trash_s", moved, system.Bytes(bytes)), failed, canceled)
}
