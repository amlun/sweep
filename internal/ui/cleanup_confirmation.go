package ui

import (
	"fmt"
	"strings"

	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
)

func recycleConfirmation(entries []scan.Entry) mygo.MessageOptions {
	var bytes int64
	var detail strings.Builder
	sessions, models := 0, 0
	impacts := make(map[string]bool)
	var managementImpacts []string
	for i, entry := range entries {
		bytes = addSpaceBytes(bytes, max(0, entry.Size))
		if i < 8 {
			detail.WriteString(entry.Path + "\n")
		}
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
			impact := entry.AI.Tool + " · " + entry.AI.Impact
			if !impacts[impact] {
				impacts[impact] = true
				if len(managementImpacts) < 8 {
					managementImpacts = append(managementImpacts, impact)
				}
			}
		}
	}
	if len(entries) > 8 {
		fmt.Fprintf(&detail, "另有 %d 项；完整选择可在结果列表中审阅。\n", len(entries)-8)
	}
	if sessions > 0 {
		fmt.Fprintf(&detail, "\n包含 %d 个本地会话，回收后这些本地历史将无法继续使用。\n", sessions)
	}
	if models > 0 {
		fmt.Fprintf(&detail, "\n包含 %d 个模型或版本，后续使用可能需要重新下载或重建工具索引。\n", models)
	}
	for _, impact := range managementImpacts {
		detail.WriteString(impact + "\n")
	}
	if len(impacts) > len(managementImpacts) {
		detail.WriteString("其他影响可在所选项目详情中查看。\n")
	}
	detail.WriteString("\n将移入系统废纸篓，可在 Finder 中恢复。磁盘空间在清空废纸篓后释放。请先关闭相关应用。")
	return mygo.MessageOptions{
		Type: mygo.MessageWarning, Title: "确认移入废纸篓",
		Message: fmt.Sprintf("移入废纸篓 %d 项（%s）？", len(entries), system.Bytes(bytes)), Detail: detail.String(),
		Buttons: []string{"取消", "移入废纸篓"}, DefaultButton: 0, CancelButton: 0, DestructiveButtons: []int{1},
	}
}
