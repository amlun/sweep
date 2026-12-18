package ui

import (
	"context"
	"errors"
	"time"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

type softwareUpdate struct {
	version string
	install func(context.Context) error
}

type softwareUpdateState struct {
	enabled, checking, installing, ready bool
	status                               string
	currentVersion                       string
	candidate                            *softwareUpdate
	ctx                                  context.Context
	stop                                 context.CancelFunc
	cancelCheck                          context.CancelFunc
}

// Only the packaged release has an update feed and trust key. Probing whether
// the installation is writable also stays off the rendering path.
func (a *app) startSoftwareUpdates() {
	a.software.currentVersion = mygo.App.Version()
	a.software.ctx, a.software.stop = context.WithCancel(context.Background())
	ctx := a.software.ctx
	auto := a.config.CheckAppUpdates && a.configProblem == ""
	go func() {
		enabled := mygo.Updater.Enabled()
		a.post(func() {
			if ctx.Err() != nil {
				return
			}
			a.software.enabled = enabled
			if auto && enabled {
				a.checkSoftwareUpdate()
			}
		})
	}()
}

func (a *app) stopSoftwareUpdates() {
	if a.software.stop != nil {
		a.software.stop()
	}
}

func checkSoftwareVersion(ctx context.Context) (*softwareUpdate, error) {
	update, err := mygo.Updater.Check(ctx)
	if err != nil || update == nil {
		return nil, err
	}
	return &softwareUpdate{version: update.Version, install: func(ctx context.Context) error {
		return update.Install(ctx, nil)
	}}, nil
}

func (a *app) checkSoftwareUpdate() {
	s := &a.software
	if !s.enabled || s.checking || s.ready || a.busy || a.choosingDirectory || s.ctx == nil || s.ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, 20*time.Second)
	s.cancelCheck = cancel
	s.checking = true
	s.status = i18n.T("checking_for_updates")
	go func() {
		defer cancel()
		candidate, err := checkSoftwareVersion(ctx)
		a.post(func() {
			if s.ctx.Err() != nil {
				return
			}
			s.checking = false
			s.cancelCheck = nil
			a.logUpdate("check", "", err)
			s.checked(candidate, err)
			if candidate != nil && err == nil && !a.busy && !a.choosingDirectory {
				a.message = i18n.T("sweep_s_is_available_download_the_update_in_settings", candidate.version)
			}
		})
	}()
}

func (s *softwareUpdateState) checked(candidate *softwareUpdate, err error) {
	if err != nil {
		if errors.Is(err, context.Canceled) {
			s.status = i18n.T("stopped_checking")
		} else {
			s.status = i18n.T("check_failed_try_again_later")
		}
		return // A network failure must not discard an already offered update.
	}
	s.candidate = candidate
	s.status = i18n.T("already_up_to_date")
	if candidate != nil {
		s.status = i18n.T("software_new_version", candidate.version)
	}
}

// A successful Install on macOS stages a verified bundle for replacement after
// exit. Success takes precedence over a cancellation arriving after staging.
func prepareSoftwareUpdate(ctx context.Context, candidate *softwareUpdate, confirm func() (bool, error)) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	accepted, err := confirm()
	if err != nil || !accepted {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	bounded, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := candidate.install(bounded); err != nil {
		return false, err
	}
	return true, nil
}

func (a *app) installSoftwareUpdate() {
	s := &a.software
	if a.busy || a.choosingDirectory || a.uninstall != nil || s.checking || s.ready || s.candidate == nil || s.ctx == nil || s.ctx.Err() != nil {
		return
	}
	candidate := s.candidate
	ctx, cancel := context.WithCancel(s.ctx)
	a.busy, s.installing = true, true
	a.cancel = cancel
	a.progress = scan.Progress{Phase: i18n.T("preparing_app_update")}
	s.status = i18n.T("preparing_update")
	go func() {
		defer cancel()
		ready, err := prepareSoftwareUpdate(ctx, candidate, func() (bool, error) {
			answer, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent: a.win, Type: mygo.MessageQuestion, Title: i18n.T("update_sweep"),
				Message: i18n.T("download_sweep_s", candidate.version),
				Detail:  i18n.T("after_download_and_verification_you_can_restart_into_the_new_ver"),
				Buttons: []string{i18n.T("cancel"), i18n.T("download_update")}, DefaultButton: 0, CancelButton: 0,
			})
			if err == nil && answer.Button == 1 && ctx.Err() == nil {
				a.post(func() {
					s.status = i18n.T("downloading_and_verifying_update")
					a.progress = scan.Progress{Phase: i18n.T("download_and_verify_update")}
				})
			}
			return answer.Button == 1, err
		})
		a.post(func() {
			a.busy, s.installing = false, false
			a.cancel = nil
			a.progress = scan.Progress{}
			version := ""
			if candidate != nil {
				version = candidate.version
			}
			a.logUpdate("install", version, err)
			s.installed(ready, err)
		})
	}()
}

func (s *softwareUpdateState) installed(ready bool, err error) {
	switch {
	case ready:
		s.ready, s.candidate = true, nil
		s.status = i18n.T("update_ready_takes_effect_after_restart")
	case errors.Is(err, context.Canceled):
		s.status = i18n.T("update_stopped")
	case err != nil:
		s.status = i18n.T("update_incomplete_retry_or_download_manually")
	default:
		s.status = i18n.T("update_canceled")
	}
}

func (a *app) softwareUpdateSettings(c *native.Context) {
	s := &a.software
	detail := s.settingsDetail()
	a.settingsDivider(native.Row(c).FillWidth().MinHeight(68).PaddingY(12)).Gap(12).AlignItems(native.Center).Children(func() {
		native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			native.Text(c, i18n.T("software_update")).FontSize(13).Bold()
			native.Text(c, i18n.Text(detail)).FillWidth().FontSize(11).TextColor(a.palette.muted).MaxLines(2).Tooltip(i18n.Text(detail))
		})
		switch {
		case s.installing:
			if native.Button(c, i18n.T("stop_download")).FontSize(11).Clicked() && a.cancel != nil {
				a.cancel()
			}
		case s.ready:
			if a.primary(c, i18n.T("restart_sweep")).Height(30).FontSize(11).Disabled(a.busy || a.uninstall != nil).Clicked() {
				mygo.App.Relaunch()
			}
		default:
			if !s.enabled {
				if native.Button(c, i18n.T("open_download_page")).FontSize(11).Disabled(a.busy).Clicked() {
					if err := mygo.Shell.OpenExternal("https://github.com/amlun/sweep/releases/latest"); err != nil {
						a.message = i18n.T("unable_to_open_the_download_page_try_again_later")
						a.logOpen("download-page", err)
					}
				}
				break
			}
			if native.Button(c, i18n.T("check_for_updates")).FontSize(11).Disabled(!s.enabled || a.busy || s.checking).Clicked() {
				a.checkSoftwareUpdate()
			}
			if s.candidate != nil && a.primary(c, i18n.T("download_update")).Height(30).FontSize(11).Disabled(a.busy || s.checking).Clicked() {
				a.installSoftwareUpdate()
			}
			if s.checking && native.Button(c, i18n.T("stop_check")).FontSize(11).Clicked() && s.cancelCheck != nil {
				s.cancelCheck()
			}
		}
	})
	a.settingsDivider(native.Row(c).FillWidth().MinHeight(48).PaddingY(12)).Children(func() {
		if native.Checkbox(c, &a.config.CheckAppUpdates, i18n.T("check_for_updates_on_launch")).Disabled(a.busy || a.configProblem != "").Changed() {
			a.saveConfig()
		}
	})
}

func (s *softwareUpdateState) settingsDetail() string {
	detail := s.status
	if !s.enabled {
		detail = i18n.T("in_app_updates_are_disabled_in_this_build_or_the_install_locatio")
	}
	if s.currentVersion != "" {
		version := i18n.T("software_current_version", s.currentVersion)
		if detail != "" {
			return version + " · " + detail
		}
		return version
	}
	return detail
}
