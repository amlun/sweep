package ui

import (
	"strings"

	"github.com/amlun/sweep/internal/i18n"

	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
)

func recycleConfirmation(entries []scan.Entry) confirmationOptions {
	var bytes int64
	var detail strings.Builder
	sessions, models := 0, 0
	impacts := make(map[string]bool)
	var managementImpacts []string
	for _, entry := range entries {
		bytes = addSpaceBytes(bytes, max(0, entry.Size))
		if entry.AI == nil {
			continue
		}
		switch entry.AI.Action {
		case scan.AIActionSession:
			sessions++
		case scan.AIActionModel:
			models++
		}
		if entry.AI.Action != "" && entry.AI.Impact != "" {
			impact := i18n.Text(entry.AI.Tool) + " · " + i18n.Text(entry.AI.Impact)
			if !impacts[impact] {
				impacts[impact] = true
				if len(managementImpacts) < 8 {
					managementImpacts = append(managementImpacts, impact)
				}
			}
		}
	}
	if sessions > 0 {
		detail.WriteString(i18n.T("includes_d_local_sessions_after_recycling_this_local_history_can_2", sessions))
		detail.WriteByte('\n')
	}
	if models > 0 {
		detail.WriteString(i18n.T("includes_d_models_or_versions_later_use_may_require_re_download_2", models))
		detail.WriteByte('\n')
	}
	for _, impact := range managementImpacts {
		detail.WriteString(impact + "\n")
	}
	if len(impacts) > len(managementImpacts) {
		detail.WriteString(strings.TrimSpace(i18n.T("other_impacts_are_in_the_selected_item_details")) + "\n")
	}
	detail.WriteString(strings.TrimSpace(i18n.T("items_move_to_trash_and_can_be_restored_in_finder_disk_space_fre")))
	return confirmationOptions{Items: operationTargets(entries), MessageOptions: mygo.MessageOptions{
		Type: mygo.MessageWarning, Title: i18n.T("confirm_move_to_trash"),
		Message: i18n.T("move_d_items_to_trash_s", len(entries), system.Bytes(bytes)), Detail: detail.String(),
		Buttons: []string{i18n.T("cancel"), i18n.T("move_to_trash")}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
	}}
}
