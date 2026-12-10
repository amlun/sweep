package ui

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/settings"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

func (a *app) addProjectRoot(path string) {
	path = filepath.Clean(path)
	if err := scan.ValidProjectRoot(path, a.home); err != nil {
		a.message = "不能添加项目目录：" + err.Error()
		return
	}
	if slices.Contains(a.config.ProjectRoots, path) {
		return
	}
	if len(a.config.ProjectRoots) >= settings.MaxProjectRoots {
		a.message = fmt.Sprintf("最多添加 %d 个项目目录", settings.MaxProjectRoots)
		return
	}
	a.config.ProjectRoots = append(slices.Clone(a.config.ProjectRoots), path)
	a.markPageStale(page(scan.Deep))
	a.markPageStale(page(scan.AI))
	a.saveConfig()
}

func (a *app) removeProjectRoot(path string) {
	i := slices.Index(a.config.ProjectRoots, path)
	if i < 0 {
		return
	}
	a.config.ProjectRoots = slices.Delete(slices.Clone(a.config.ProjectRoots), i, i+1)
	a.markPageStale(page(scan.Deep))
	a.markPageStale(page(scan.AI))
	a.saveConfig()
}

func (a *app) chooseProjectRoot() {
	if a.busy {
		return
	}
	a.busy = true
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "添加项目目录", DefaultPath: a.home, Directory: true})
		a.post(func() {
			a.busy = false
			if err != nil {
				a.message = "无法选择目录：" + err.Error()
				return
			}
			if len(paths) > 0 {
				a.addProjectRoot(paths[0])
			}
		})
	}()
}

func (a *app) projectSettingRow(c *native.Context) {
	description := "默认检查常见项目目录与 Agent worktrees，可补充目录"
	if n := len(a.config.ProjectRoots); n > 0 {
		description = fmt.Sprintf("已登记 %d 个目录 · 默认常见目录与 Agent worktrees 仍会检查 · 超过所选天数未修改才列出", n)
	}
	a.settingRowWithAction(c, "项目产物", description, func() {
		for _, days := range []int{14, 30, 90} {
			b := a.preferenceOption(c, fmt.Sprint("project-", days), fmt.Sprintf("%d 天", days), a.config.ProjectIdleDays == days)
			if b.Clicked() && a.config.ProjectIdleDays != days {
				a.config.ProjectIdleDays = days
				a.markPageStale(page(scan.Deep))
				a.markPageStale(page(scan.AI))
				a.saveConfig()
			}
		}
	}, func() {
		if native.Button(c, "添加目录…").FontSize(11).Height(35).Clicked() {
			a.chooseProjectRoot()
		}
	})
}

func (a *app) projectRootList(c *native.Context) {
	if len(a.config.ProjectRoots) == 0 {
		return
	}
	roots := slices.Clone(a.config.ProjectRoots)
	// Project roots are bounded and share the page's scroll, so scrolling
	// through settings never gets caught in a second small viewport.
	for _, root := range roots {
		a.settingsDivider(native.Row(c).FillWidth().Height(44).Shrink(0)).Gap(10).AlignItems(native.Center).Children(func() {
			a.icon(c, "folder", 16, a.palette.amber).MarginStart(2)
			native.Text(c, displayPath(root, a.home)).FontSize(12).Grow(1).MinWidth(0).MaxLines(1).TruncateMiddle().Tooltip(root)
			if native.Button(c.Key("project-"+root), "移除").Label("移除项目目录 " + root).Height(26).FontSize(11).Disabled(a.busy || a.configProblem != "").Clicked() {
				a.removeProjectRoot(root)
			}
		})
	}
}
