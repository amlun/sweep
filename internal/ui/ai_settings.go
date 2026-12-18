package ui

import (
	"maps"
	"os"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

var aiStorageTools = []struct{ key, name string }{
	{"codex", "Codex"}, {"claude", "Claude Code"}, {"gemini", "Gemini CLI"}, {"cursor", "Cursor"},
	{"huggingface", "Hugging Face"}, {"ollama", "Ollama"}, {"lmstudio", "LM Studio"}, {"playwright", "Playwright"},
}

func (a *app) aiStorageSettings(c *native.Context) {
	p := a.palette
	labels := make([]string, len(aiStorageTools))
	for i, tool := range aiStorageTools {
		labels[i] = tool.name
	}
	if a.aiStorageTool == "" {
		a.aiStorageTool = labels[0]
	}
	key := aiStorageTools[0].key
	for _, tool := range aiStorageTools {
		if tool.name == a.aiStorageTool {
			key = tool.key
		}
	}
	a.settingsDivider(native.Column(c).FillWidth().Padding(14, 0)).Gap(10).Disabled(a.busy || a.configProblem != "").Children(func() {
		native.Row(c).FillWidth().Gap(10).AlignItems(native.Center).Children(func() {
			native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				native.Text(c, i18n.T("ai_storage_locations")).FontSize(13).Bold()
				native.Text(c, i18n.T("set_session_and_cache_folders_per_tool")).FontSize(11).TextColor(p.muted).MaxLines(1)
			})
			localizedSelect(c, &a.aiStorageTool, labels).Label(i18n.T("ai_storage_tools")).Width(156).Height(30)
			for _, tool := range aiStorageTools {
				if tool.name == a.aiStorageTool {
					key = tool.key
				}
			}
			if a.config.AIPaths[key] != "" && native.Button(c.Key("ai-reset-"+key), i18n.T("restore_automatic")).Tooltip(i18n.T("restore_the_tool_default_location_or_environment_variable")).Label(i18n.Text("重置 "+a.aiStorageTool+" 存储位置")).Height(30).FontSize(11).Clicked() {
				a.config.AIPaths = maps.Clone(a.config.AIPaths)
				delete(a.config.AIPaths, key)
				a.markPageStale(page(scan.AI))
				a.saveConfig()
			}
			if native.Button(c.Key("ai-location-"+key), i18n.T("change_location")).Label(i18n.Text("选择 " + a.aiStorageTool + " 存储位置")).Height(30).FontSize(11).Clicked() {
				a.chooseAIStorage(key, a.aiStorageTool)
			}
		})
		path := a.config.AIPaths[key]
		label := "自动识别工具默认位置"
		if path == "" {
			if fromEnvironment := scan.AIEnvironmentPaths()[key]; fromEnvironment != "" {
				path = fromEnvironment
				label = displayPath(path, a.home) + " · 来自环境变量"
			}
		}
		if path != "" {
			if a.config.AIPaths[key] != "" {
				label = displayPath(path, a.home)
			}
		}
		native.Row(c).FillWidth().Height(34).PaddingX(10).Gap(8).Radius(8).Background(p.soft).AlignItems(native.Center).Children(func() {
			a.icon(c, "folder", 15, p.amber)
			native.Text(c, i18n.Text(label)).Grow(1).MinWidth(0).FontSize(12).TextColor(p.text).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(path))
		})
		if key == "cursor" {
			native.Text(c, i18n.T("this_location_is_for_agent_working_directories_cursor_app_caches")).FillWidth().FontSize(11).TextColor(p.muted)
		}
	})
}

func (a *app) setAIStorage(key, path string) {
	if err := scan.ValidAIStoragePath(path, a.home); err != nil {
		a.message = err.Error()
		a.logAIStorage(key, path, err)
		return
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		a.message = "请选择真实存在的工具存储目录"
		a.logAIStorage(key, path, err)
		return
	}
	if a.config.AIPaths == nil {
		a.config.AIPaths = make(map[string]string)
	} else {
		a.config.AIPaths = maps.Clone(a.config.AIPaths)
	}
	a.config.AIPaths[key] = path
	a.markPageStale(page(scan.AI))
	a.saveConfig()
}

func (a *app) chooseAIStorage(key, name string) {
	initial := a.config.AIPaths[key]
	if initial == "" {
		initial = a.home
	}
	a.chooseDirectory(mygo.OpenDialogOptions{Title: i18n.Text("选择 " + name + " 存储位置"), DefaultPath: initial, Directory: true}, func(path string) {
		a.setAIStorage(key, path)
	})
}
