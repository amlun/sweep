package ui

import (
	"maps"
	"os"
	"path/filepath"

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
				native.Text(c, "AI 存储位置").FontSize(13).Bold()
				native.Text(c, "按工具指定会话与缓存所在目录").FontSize(11).TextColor(p.muted).MaxLines(1)
			})
			native.Select(c, &a.aiStorageTool, labels).Label("AI 存储工具").Width(156).Height(30)
			for _, tool := range aiStorageTools {
				if tool.name == a.aiStorageTool {
					key = tool.key
				}
			}
			if a.config.AIPaths[key] != "" && native.Button(c.Key("ai-reset-"+key), "恢复自动").Tooltip("恢复使用工具默认位置或环境变量").Label("重置 "+a.aiStorageTool+" 存储位置").Height(30).FontSize(11).Clicked() {
				a.config.AIPaths = maps.Clone(a.config.AIPaths)
				delete(a.config.AIPaths, key)
				a.markPageStale(page(scan.AI))
				a.saveConfig()
			}
			if native.Button(c.Key("ai-location-"+key), "更改位置…").Label("选择 " + a.aiStorageTool + " 存储位置").Height(30).FontSize(11).Clicked() {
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
			native.Text(c, label).Grow(1).MinWidth(0).FontSize(12).TextColor(p.text).MaxLines(1).TruncateMiddle().Tooltip(path)
		})
		if key == "cursor" {
			native.Text(c, "此位置用于 Agent 工作目录；Cursor 应用缓存按系统位置识别").FillWidth().FontSize(11).TextColor(p.muted)
		}
	})
}

func (a *app) setAIStorage(key, path string) {
	if err := scan.ValidAIStoragePath(path, a.home); err != nil {
		a.message = err.Error()
		return
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		a.message = "请选择真实存在的工具存储目录"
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
	if a.busy {
		return
	}
	a.busy = true
	initial := a.config.AIPaths[key]
	if initial == "" {
		initial = a.home
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: a.win, Title: "选择 " + name + " 存储位置", DefaultPath: initial, Directory: true})
		a.post(func() {
			a.busy = false
			if err != nil {
				a.message = "无法选择目录：" + err.Error()
				return
			}
			if len(paths) > 0 {
				a.setAIStorage(key, filepath.Clean(paths[0]))
			}
		})
	}()
}
