package ui

import (
	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
)

func recycleConfirmation(entries []scan.Entry) confirmationOptions {
	var bytes int64
	for _, entry := range entries {
		bytes = addSpaceBytes(bytes, max(0, entry.Size))
	}
	return confirmationOptions{Items: operationTargets(entries), MessageOptions: mygo.MessageOptions{
		Type: mygo.MessageWarning, Title: i18n.T("confirm_move_to_trash"),
		Message: i18n.T("move_d_items_to_trash_s", len(entries), system.Bytes(bytes)),
		Buttons: []string{i18n.T("cancel"), i18n.T("move_to_trash")}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
	}}
}
