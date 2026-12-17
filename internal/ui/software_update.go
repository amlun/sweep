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
	s.status = "正在检查新版本…"
	go func() {
		defer cancel()
		candidate, err := checkSoftwareVersion(ctx)
		a.post(func() {
			if s.ctx.Err() != nil {
				return
			}
			s.checking = false
			s.cancelCheck = nil
			s.checked(candidate, err)
			if candidate != nil && err == nil && !a.busy && !a.choosingDirectory {
				a.message = "Sweep " + candidate.version + " 已可用，可在设置中下载更新"
			}
		})
	}()
}

func (s *softwareUpdateState) checked(candidate *softwareUpdate, err error) {
	if err != nil {
		if errors.Is(err, context.Canceled) {
			s.status = "已停止检查"
		} else {
			s.status = "检查失败，请稍后重试"
		}
		return // A network failure must not discard an already offered update.
	}
	s.candidate = candidate
	s.status = "已是最新版本"
	if candidate != nil {
		s.status = "发现新版本 " + candidate.version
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
	a.progress = scan.Progress{Phase: "准备应用更新"}
	s.status = "正在准备更新…"
	go func() {
		defer cancel()
		ready, err := prepareSoftwareUpdate(ctx, candidate, func() (bool, error) {
			answer, err := mygo.Dialog.Message(mygo.MessageOptions{
				Parent: a.win, Type: mygo.MessageQuestion, Title: i18n.T("update_sweep"),
				Message: i18n.Text("下载 Sweep " + candidate.version + "？"),
				Detail:  i18n.T("after_download_and_verification_you_can_restart_into_the_new_ver"),
				Buttons: []string{i18n.T("cancel"), i18n.T("download_update")}, DefaultButton: 0, CancelButton: 0,
			})
			if err == nil && answer.Button == 1 && ctx.Err() == nil {
				a.post(func() {
					s.status = "正在下载并校验更新…"
					a.progress = scan.Progress{Phase: "下载并校验更新"}
				})
			}
			return answer.Button == 1, err
		})
		a.post(func() {
			a.busy, s.installing = false, false
			a.cancel = nil
			a.progress = scan.Progress{}
			s.installed(ready, err)
		})
	}()
}

func (s *softwareUpdateState) installed(ready bool, err error) {
	switch {
	case ready:
		s.ready, s.candidate = true, nil
		s.status = "更新已准备好，重启后生效"
	case errors.Is(err, context.Canceled):
		s.status = "更新已停止"
	case err != nil:
		s.status = "更新未完成，请重试或手动下载"
	default:
		s.status = "已取消更新"
	}
}

func (a *app) softwareUpdateSettings(c *native.Context) {
	s := &a.software
	detail := s.status
	if !s.enabled {
		detail = "此版本未启用应用内更新，或安装位置不可写"
	}
	if version := s.currentVersion; version != "" {
		if detail != "" {
			detail = "当前版本 " + version + " · " + detail
		} else {
			detail = "当前版本 " + version
		}
	}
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
			if a.primary(c, "重启 Sweep").Height(30).FontSize(11).Disabled(a.busy || a.uninstall != nil).Clicked() {
				mygo.App.Relaunch()
			}
		default:
			if !s.enabled {
				if native.Button(c, i18n.T("open_download_page")).FontSize(11).Disabled(a.busy).Clicked() {
					if err := mygo.Shell.OpenExternal("https://github.com/amlun/sweep/releases/latest"); err != nil {
						a.message = "无法打开下载页，请稍后重试"
					}
				}
				break
			}
			if native.Button(c, i18n.T("check_for_updates")).FontSize(11).Disabled(!s.enabled || a.busy || s.checking).Clicked() {
				a.checkSoftwareUpdate()
			}
			if s.candidate != nil && a.primary(c, "下载更新").Height(30).FontSize(11).Disabled(a.busy || s.checking).Clicked() {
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
