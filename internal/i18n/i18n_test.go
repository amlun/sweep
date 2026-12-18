package i18n

import (
	"fmt"
	"testing"
)

func TestFallbackIsEnglish(t *testing.T) {
	SyncFromPreferred(nil)
	if Current() != English {
		t.Fatalf("empty preference = %q, want en", Current())
	}
	SyncFromLocale("fr-FR")
	if Current() != English {
		t.Fatalf("fr-FR = %q, want en", Current())
	}
	SyncFromLocale("C")
	if Current() != English {
		t.Fatalf("C = %q, want en", Current())
	}
}

func TestSystemLanguageSelection(t *testing.T) {
	SyncFromPreferred([]string{"zh-Hans-CN", "en-US"})
	if Current() != Chinese {
		t.Fatalf("zh-Hans-CN = %q, want zh", Current())
	}
	if got := T("cancel"); got != "取消" {
		t.Fatalf("zh cancel = %q", got)
	}
	SyncFromPreferred([]string{"en-GB"})
	if Current() != English {
		t.Fatalf("en-GB = %q, want en", Current())
	}
	if got := T("cancel"); got != "Cancel" {
		t.Fatalf("en cancel = %q", got)
	}
	SyncFromPreferred([]string{"fr-FR", "zh-CN"})
	if Current() != Chinese {
		t.Fatalf("fr then zh = %q, want zh", Current())
	}
}

func TestKeyLookupDoesNotUseSourceText(t *testing.T) {
	Set(English)
	if got := T("取消"); got != "取消" {
		t.Fatalf("source text is not a key, got %q", got)
	}
	if got := Text("取消"); got != "Cancel" {
		t.Fatalf("Text(取消) = %q", got)
	}
	Set(Chinese)
	if got := Text("取消"); got != "取消" {
		t.Fatalf("Chinese Text = %q", got)
	}
}

func TestFormattedSourceText(t *testing.T) {
	Set(English)
	defer Set(Chinese)
	cases := map[string]string{
		"启动时检查新版本":      "Check for updates on launch",
		"选择扫描目录":        "Choose scan folder",
		"添加项目目录":        "Add project folder",
		"选择 Codex 存储位置": "Select Codex storage location",
		"导入签名规则包":       "Import signed rule package",
		"正在扫描":          "Scanning",
		fmt.Sprintf("%d 个应用 · %d 项 · %s", 3, 12, "1.2 GB"): "3 apps · 12 items · 1.2 GB",
		fmt.Sprintf("%d 项", 4):                             "4 items",
		fmt.Sprintf("%d 项 · 按 CPU 排序，可滚动", 8):              "8 items · sorted by CPU, scrollable",
		fmt.Sprintf("已用 %.0f%%", 42.0):                     "Used 42%",
		"共 16 GB · 压力 正常":                                  "Total 16 GB · pressure Normal",
		"共 16 GB · 压力 未知":                                  "Total 16 GB · pressure Unknown",
		"下载 Sweep 1.2.0？":                                  "Download Sweep 1.2.0?",
		"已选 2 项 · 12 MB · 筛选外 1 项":                         "Selected 2 items · 12 MB · 1 outside filter",
		"定位到通用":                                            "Jump to General",
		"通用设置分区":                                           "General settings sections",
		"扫描用时 1.5 秒 · 检查 12 个文件":                           "Scan took 1.5 s · checked 12 files",
	}
	for in, want := range cases {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestComposedCategoryText(t *testing.T) {
	samples := []string{
		"Codex · 工作目录",
		"Claude Code · 会话历史",
		"Hugging Face · 本地模型",
		"Playwright · 运行环境",
		"Playwright · 浏览器运行环境",
		"Cursor · 工作目录",
		"Codex · 构建产物",
		"Claude Code · 工具缓存",
		"Gemini CLI · 运行日志",
		"Cursor · 生成文件",
		"Ollama · 工具数据",
		"LM Studio · 浏览器环境",
		"Codex · 任务输出",
		"文件夹 204 GB",
		"图片 42.1 GB",
		"视频 1.5 GB",
		"音频 10.4 GB",
		"安装包 280 MB",
		"文档 12.6 GB",
		"其他 3.0 GB",
		"30 天内 62.3 GB",
		"一年内 16.7 GB",
		"一年以上 10.4 GB",
		"文件夹 204 GB · 图片 42.1 GB · 文档 12.6 GB",
		"文件夹 204 GB  ·  30 天内 62.3 GB · 一年以上 10.4 GB",
		"图片 300 B",
		"视频 28.0 GB +",
		"构建产物 · 修改于 2026-11-26",
		"逻辑 204 GB · 占用 204 GB",
		"文件夹仍在扫描",
	}
	want := map[string]string{
		"Codex · 工作目录":                         "Codex · Working directories",
		"Claude Code · 会话历史":                   "Claude Code · Session history",
		"Hugging Face · 本地模型":                  "Hugging Face · Local models",
		"Playwright · 运行环境":                    "Playwright · Runtime",
		"Playwright · 浏览器运行环境":                 "Playwright · Browser runtime",
		"Cursor · 工作目录":                        "Cursor · Working directories",
		"Codex · 构建产物":                         "Codex · Build artifacts",
		"Claude Code · 工具缓存":                   "Claude Code · Tool caches",
		"Gemini CLI · 运行日志":                    "Gemini CLI · Runtime logs",
		"Cursor · 生成文件":                        "Cursor · Generated files",
		"Ollama · 工具数据":                        "Ollama · Tool data",
		"LM Studio · 浏览器环境":                    "LM Studio · Browser environment",
		"Codex · 任务输出":                         "Codex · Task output",
		"文件夹 204 GB":                           "Folders 204 GB",
		"图片 42.1 GB":                           "Images 42.1 GB",
		"视频 1.5 GB":                            "Videos 1.5 GB",
		"音频 10.4 GB":                           "Audio 10.4 GB",
		"安装包 280 MB":                           "Installers 280 MB",
		"文档 12.6 GB":                           "Documents 12.6 GB",
		"其他 3.0 GB":                            "Other 3.0 GB",
		"30 天内 62.3 GB":                        "Within 30 days 62.3 GB",
		"一年内 16.7 GB":                          "Within a year 16.7 GB",
		"一年以上 10.4 GB":                         "Over a year 10.4 GB",
		"文件夹 204 GB · 图片 42.1 GB · 文档 12.6 GB": "Folders 204 GB · Images 42.1 GB · Documents 12.6 GB",
		"文件夹 204 GB  ·  30 天内 62.3 GB · 一年以上 10.4 GB": "Folders 204 GB  ·  Within 30 days 62.3 GB · Over a year 10.4 GB",
		"图片 300 B":              "Images 300 B",
		"视频 28.0 GB +":          "Videos 28.0 GB +",
		"构建产物 · 修改于 2026-11-26": "Build artifacts · modified 2026-11-26",
		"逻辑 204 GB · 占用 204 GB": "Logical 204 GB · allocated 204 GB",
		"文件夹仍在扫描":               "文件夹仍在扫描",
	}
	Set(English)
	for _, in := range samples {
		got := Text(in)
		if got != want[in] {
			t.Errorf("en Text(%q) = %q, want %q", in, got, want[in])
		}
		if in != "文件夹仍在扫描" && hasChinese(got) {
			t.Errorf("English still contains Chinese: %q -> %q", in, got)
		}
	}
	Set(Chinese)
	for _, in := range samples {
		if got := Text(in); got != in {
			t.Errorf("zh Text(%q) = %q", in, got)
		}
	}
}

func TestCatalogsShareKeys(t *testing.T) {
	loadCatalog()
	base := catalogs["en"]
	for _, lang := range langs {
		cat := catalogs[lang]
		for key := range base {
			if _, ok := cat[key]; !ok {
				t.Errorf("%s missing key %s", lang, key)
			}
		}
		for key := range cat {
			if _, ok := base[key]; !ok {
				t.Errorf("%s has extra key %s", lang, key)
			}
		}
	}
}
