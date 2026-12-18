package ui

import (
	"runtime"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/journal"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

func (a *app) feedbackSettings(c *native.Context) {
	a.settingsDivider(native.Row(c).FillWidth().MinHeight(68).PaddingY(12)).Gap(12).AlignItems(native.Center).Children(func() {
		native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			native.Text(c, i18n.T("feedback")).FontSize(13).Bold()
			native.Text(c, i18n.T("feedback_detail")).FillWidth().FontSize(11).TextColor(a.palette.muted).MaxLines(2)
		})
		if native.Button(c, i18n.T("export_feedback")).Height(30).FontSize(11).Disabled(a.busy || a.choosingDirectory).Clicked() {
			a.exportFeedback()
		}
	})
}

// exportFeedback asks where to save a zip of local logs and basic system info.
// The dialog is the user's choice; nothing is uploaded.
func (a *app) exportFeedback() {
	if a.busy || a.choosingDirectory {
		return
	}
	a.choosingDirectory = true
	opts := mygo.SaveDialogOptions{
		Parent:      a.win,
		Title:       i18n.T("export_feedback_title"),
		DefaultPath: "Sweep-feedback.zip",
		Message:     i18n.T("feedback_detail"),
		Filters:     []mygo.FileFilter{{Name: i18n.T("feedback_archive"), Extensions: []string{"zip"}}},
	}
	complete := func(path string, err error) {
		a.choosingDirectory = false
		if err != nil {
			a.logError("feedback.export", err)
			a.message = i18n.T("feedback_export_failed") + err.Error()
			return
		}
		if path == "" {
			return
		}
		info := journal.Info{App: "Sweep", Version: a.version, OS: runtime.GOOS, Arch: runtime.GOARCH, Locale: string(i18n.Current())}
		var exportErr error
		if a.logs != nil {
			exportErr = a.logs.Export(path, info)
		} else {
			exportErr = journal.Export("", path, info)
		}
		if exportErr != nil {
			a.logError("feedback.export", exportErr)
			a.message = i18n.T("feedback_export_failed") + exportErr.Error()
			return
		}
		a.logInfo("feedback.export", journal.F("result", "saved"))
		a.message = i18n.T("feedback_saved")
	}
	if a.saveDialog != nil {
		a.saveDialog(opts, complete)
		return
	}
	go func() {
		path, err := mygo.Dialog.Save(opts)
		a.post(func() { complete(path, err) })
	}()
}
