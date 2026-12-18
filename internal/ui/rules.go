package ui

import (
	"context"
	"errors"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/rules"
	"github.com/amlun/sweep/internal/scan"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

func (a *app) loadRuleStore() {
	url, keys, err := rules.Channel()
	if err != nil {
		a.ruleProblem = err.Error()
		a.logError("rules.load", err)
		return
	}
	path, err := rules.StorePath()
	if err != nil {
		a.ruleProblem = err.Error()
		a.logError("rules.load", err)
		return
	}
	a.ruleURL = url
	a.ruleStore = rules.NewStore(path, keys)
	a.ruleLoading = true
	store := a.ruleStore
	go func() {
		snapshot, err := store.Load()
		a.post(func() {
			a.ruleLoading = false
			if snapshot.Set != nil {
				a.ruleSnapshot = snapshot
			}
			if err != nil {
				a.ruleProblem = err.Error()
				a.logError("rules.load", err)
			}
		})
	}()
}

func (a *app) ruleSettings(c *native.Context) {
	label := ruleStatus(a.ruleSnapshot, a.ruleLoading)
	detail := "仅接受可信签名规则\n" + a.ruleSnapshot.Summary
	if a.ruleURL == "" {
		detail += "\n在线更新渠道未配置"
	}
	if a.ruleStore == nil || !a.ruleStore.CanImport() {
		detail += "\n尚未配置受信任的规则发布者"
	}
	if a.ruleProblem != "" {
		detail += "\n" + a.ruleProblem
	}
	a.preferenceSectionHeader(c, "rules", "清理规则", "更新后需重新扫描")
	p := a.palette
	a.settingsGroup(c, native.Column(c), func() {
		a.settingsDivider(native.Row(c).FillWidth().MinHeight(64).PaddingY(12).Shrink(0)).Gap(12).AlignItems(native.Center).Children(func() {
			native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				native.Text(c, i18n.Text(label)).FontSize(13).Bold().MaxLines(1).Tooltip(i18n.Text(detail))
				native.Text(c, i18n.T("only_trusted_signed_rule_files_are_accepted")).FontSize(11).TextColor(p.muted).MaxLines(1).Tooltip(i18n.Text(detail))
			})
			if !(a.ruleURL != "" || a.ruleStore != nil && (a.ruleStore.CanImport() || a.ruleSnapshot.CanRollback)) {
				return
			}
			if native.Button(c, i18n.T("check_for_update")).FontSize(11).Disabled(a.busy || a.ruleLoading || a.ruleStore == nil || a.ruleURL == "").Tooltip(i18n.Text(detail)).Clicked() {
				a.checkRuleUpdate(false)
			}
			if native.Button(c, i18n.T("import_rules")).FontSize(11).Disabled(a.busy || a.ruleLoading || a.ruleStore == nil || !a.ruleStore.CanImport()).Tooltip(i18n.Text(detail)).Clicked() {
				a.checkRuleUpdate(true)
			}
			if native.Button(c, i18n.T("roll_back_rules")).FontSize(11).Disabled(a.busy || a.ruleLoading || a.ruleStore == nil || !a.ruleSnapshot.CanRollback).Clicked() {
				a.applyRuleUpdate(true)
			}
			if a.busy && a.cancel != nil && native.Button(c, i18n.T("stop_update")).FontSize(11).Clicked() {
				a.cancel()
			}
		})
		if a.ruleProblem != "" {
			a.settingsDivider(native.Row(c).FillWidth().PaddingY(10)).Children(func() {
				native.Text(c, i18n.Text(a.ruleProblem)).Grow(1).MinWidth(0).FontSize(11).TextColor(p.amber)
			})
		}
		if candidate := a.ruleCandidate; candidate != nil {
			a.settingsDivider(native.Row(c).FillWidth().PaddingY(12)).Gap(8).AlignItems(native.Center).Children(func() {
				a.iconBadge(c, "sparkle", 24, p.accent)
				native.Text(c, i18n.Text(i18n.T("new_rules_s_s", candidate.Version(), candidate.Summary()))).Grow(1).MinWidth(0).MaxLines(2).FontSize(12).Tooltip(i18n.Text(candidate.Summary()))
				if native.Button(c, i18n.T("cancel_update")).FontSize(11).Disabled(a.busy).Clicked() {
					a.ruleCandidate = nil
				}
				if a.primary(c, "安装规则").Height(30).FontSize(11).Disabled(a.busy).Clicked() {
					a.applyRuleUpdate(false)
				}
			})
		}
	})
}

func (a *app) checkRuleUpdate(importFile bool) {
	if a.busy || a.choosingDirectory || a.ruleLoading || a.ruleStore == nil || a.uninstall != nil || importFile && !a.ruleStore.CanImport() {
		return
	}
	a.busy = true
	a.message = ""
	a.ruleCandidate = nil
	store, url := a.ruleStore, a.ruleURL
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	go func() {
		defer cancel()
		var candidate *rules.Update
		var err error
		if importFile {
			var paths []string
			paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: i18n.T("import_signed_rule_package")})
			if err == nil && len(paths) > 0 && ctx.Err() == nil {
				candidate, err = store.ReadUpdate(paths[0])
			}
		} else {
			candidate, err = store.Download(ctx, url)
		}
		if candidate != nil && err == nil {
			err = store.Check(candidate)
		}
		canceled := ctx.Err() != nil
		a.post(func() {
			a.busy = false
			a.cancel = nil
			if canceled {
				a.message = i18n.T("rule_update_stopped")
				return
			}
			if err != nil {
				if errors.Is(err, rules.ErrNoUpdate) {
					a.message = i18n.T("no_newer_rules_to_install")
					return
				}
				a.logError("rules.update", err)
				a.message = i18n.T("rule_update_failed") + err.Error()
				return
			}
			a.ruleCandidate = candidate
		})
	}()
}

func (a *app) applyRuleUpdate(rollback bool) {
	if a.busy || a.choosingDirectory || a.ruleLoading || a.ruleStore == nil || a.uninstall != nil || !rollback && a.ruleCandidate == nil {
		return
	}
	store, candidate := a.ruleStore, a.ruleCandidate
	a.busy = true
	go func() {
		var snapshot rules.Snapshot
		var err error
		if rollback {
			snapshot, err = store.Rollback()
		} else {
			snapshot, err = store.Install(candidate)
		}
		a.post(func() {
			a.busy = false
			if err != nil {
				a.logError("rules.switch", err)
				a.message = i18n.T("rule_switch_failed") + err.Error()
				return
			}
			a.ruleSwitched(snapshot)
		})
	}()
}

// ruleSwitched activates a policy. Results matched by the previous policy
// keep their provenance but can no longer be cleaned without a new scan,
// so a rollback cannot leave a withdrawn rule's candidates actionable.
func (a *app) ruleSwitched(snapshot rules.Snapshot) {
	a.ruleSnapshot = snapshot
	a.ruleCandidate = nil
	a.ruleProblem = ""
	a.markPageStale(page(scan.Smart))
	a.markPageStale(page(scan.Deep))
	a.markPageStale(page(scan.AI))
	a.message = i18n.T("rules_switched_scan_again", snapshot.Set.Version())
}

func ruleStatus(snapshot rules.Snapshot, loading bool) string {
	if snapshot.Set == nil || loading {
		return i18n.T("reading_rules")
	}
	source := i18n.T("built_in")
	if snapshot.Downloaded {
		source = i18n.T("updated")
	}
	return i18n.T("rules_status", snapshot.Set.Version(), source)
}
