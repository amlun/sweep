package rules

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func TestBuiltinPreservesSensitiveCachesAndPersonalDefaults(t *testing.T) {
	set, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"smart", "deep", "uninstall"} {
		items, err := set.Protected("/Users/demo", mode)
		want := 9
		if mode != "uninstall" {
			want = 12
		}
		if err != nil || len(items) != want {
			t.Fatalf("missing sensitive cache protection in %s: %+v %v", mode, items, err)
		}
	}
	items, err := set.Uninstall("/Users/demo", "com.example.editor")
	if err != nil || len(items) != 14 {
		t.Fatalf("unexpected uninstall rules: %+v %v", items, err)
	}
	for _, item := range items {
		if (strings.Contains(item.Path, "/Application Support/") || strings.Contains(item.Path, "/Preferences/") || strings.Contains(item.Path, "/Containers/") || strings.Contains(item.Path, "/Application Scripts/") || strings.Contains(item.Path, "/Group Containers/") || strings.Contains(item.Path, "/WebKit/") || strings.HasSuffix(item.Path, ".binarycookies")) && !item.Personal {
			t.Fatalf("personal data selected automatically: %+v", item)
		}
	}
	if _, err := set.Uninstall("/Users/demo", "../escape"); err == nil {
		t.Fatal("invalid identifier escaped uninstall scope")
	}
}

func TestRuleLoaderRejectsCapabilitiesAndUnsupportedFields(t *testing.T) {
	base := rule{ID: "test.cache", Name: "Test", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"user_caches", "com.example.editor"}, Category: "应用缓存", Reason: "regenerable test cache"}
	for _, test := range []struct {
		name string
		edit func(*rule)
	}{
		{"absolute", func(r *rule) { r.Target.Path = "/System" }},
		{"traversal", func(r *rule) { r.Target.Path = "../../Documents" }},
		{"unclean", func(r *rule) { r.Target.Path = "app/../other" }},
		{"glob", func(r *rule) { r.Target.Path = "*" }},
		{"shell", func(r *rule) { r.Target.Path = "$(env)" }},
		{"unknown-base", func(r *rule) { r.Target.Base = "system" }},
		{"personal-cleanup", func(r *rule) { r.Target.Base = "application_support" }},
		{"unknown-mode", func(r *rule) { r.Modes = []string{"permanent-delete"} }},
		{"unknown-placeholder", func(r *rule) { r.Target.Path = "{app_name}" }},
		{"unbound-placeholder", func(r *rule) { r.Target.Path = "{bundle_id}" }},
		{"unsafe-id", func(r *rule) { r.BundleIDs = []string{"../other"} }},
		{"ignored-id-condition", func(r *rule) { r.BundleIDs = []string{"com.example.editor"} }},
		{"download-documents", func(r *rule) { r.Target = target{"downloads", ""}; r.Extensions = []string{".pdf"} }},
		{"developer-root", func(r *rule) { r.Target = target{"developer_cache", ""} }},
		{"process-path", func(r *rule) { r.Processes = []string{"../go"} }},
		{"personal-uninstall", func(r *rule) {
			r.Kind = "uninstall"
			r.Modes = []string{"uninstall"}
			r.Target = target{"preferences", "{bundle_id}.plist"}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := base
			test.edit(&r)
			data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Load(data); err == nil {
				t.Fatalf("unsafe rule accepted: %s", data)
			}
		})
	}
	for _, data := range [][]byte{
		[]byte(strings.Replace(string(builtin), `"schemaVersion": 1`, `"schemaVersion": 2`, 1)),
		[]byte(strings.Replace(string(builtin), `"schemaVersion": 1`, `"command": "sh", "schemaVersion": 1`, 1)),
		append(append([]byte(nil), builtin...), []byte(` {}`)...),
		make([]byte, maxPackBytes+1),
	} {
		if _, err := Load(data); err == nil {
			t.Fatal("invalid rule pack accepted")
		}
	}
}

func TestApplicationSupportCleanupAllowsOnlyKnownEditorCaches(t *testing.T) {
	base := rule{ID: "editor.cache", Name: "编辑器缓存", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"app_support_cache", "Code/Cache"}, Category: "应用缓存", Reason: "可重新生成的编辑器缓存", Processes: []string{"Code", "Electron"}}
	for _, test := range []struct {
		name  string
		edit  func(*rule)
		valid bool
	}{
		{"known-cache", func(*rule) {}, true},
		{"durable-settings", func(r *rule) { r.Target.Path = "Code/User" }, false},
		{"unknown-cache", func(r *rule) { r.Target.Path = "Code/CacheStorage" }, false},
		{"missing-owner", func(r *rule) { r.Processes = nil }, false},
		{"weakened-owner", func(r *rule) { r.Processes = []string{"Code"} }, false},
		{"smart-mode", func(r *rule) { r.Modes = []string{"smart"} }, true},
		{"valid-log", func(r *rule) { r.Target.Path, r.Category, r.Idle, r.MinAgeDays = "Code/logs", "日志文件", true, 7 }, true},
		{"log-without-open-check", func(r *rule) { r.Target.Path, r.Category, r.MinAgeDays = "Code/logs", "日志文件", 7 }, false},
		{"recent-log", func(r *rule) { r.Target.Path, r.Category, r.Idle, r.MinAgeDays = "Code/logs", "日志文件", true, 1 }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := base
			r.Processes = slices.Clone(base.Processes)
			test.edit(&r)
			data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
			if err != nil {
				t.Fatal(err)
			}
			_, err = Load(data)
			if (err == nil) != test.valid {
				t.Fatalf("unexpected rule validation: %v", err)
			}
		})
	}
}

func TestBrowserRulesStayWithinKnownCaches(t *testing.T) {
	base := rule{ID: "browser.test", Name: "浏览器缓存", Kind: "cleanup", Modes: []string{"smart", "deep"}, Target: target{"browser_cache", "Caches/Google/Chrome"}, Category: "应用缓存", Reason: "可重新下载的网页缓存", Processes: []string{"Google Chrome", "Google Chrome Helper"}, Idle: true}
	for _, test := range []struct {
		name  string
		edit  func(*rule)
		valid bool
	}{
		{"known-chrome", func(*rule) {}, true},
		{"firefox-direct", func(r *rule) {
			r.Target.Path = "Caches/Firefox"
			r.Processes = []string{"firefox", "plugin-container"}
		}, true},
		{"firefox-support", func(r *rule) {
			r.Target.Path = "Application Support/Firefox/Profiles"
			r.Processes = []string{"firefox", "plugin-container"}
		}, true},
		{"firefox-support-parent", func(r *rule) {
			r.Target.Path = "Application Support/Firefox"
			r.Processes = []string{"firefox", "plugin-container"}
		}, false},
		{"firefox-missing-plugin-owner", func(r *rule) {
			r.Target.Path = "Application Support/Firefox/Profiles"
			r.Processes = []string{"firefox"}
		}, false},
		{"library-root", func(r *rule) { r.Target.Path = "" }, false},
		{"chrome-profile-cache-layout", func(r *rule) { r.Target.Path = "Application Support/Google/Chrome" }, true},
		{"chrome-fragment", func(r *rule) { r.Target.Path += "/Default" }, false},
		{"safari-container", func(r *rule) { r.Target.Path = "Containers/com.apple.Safari" }, false},
		{"safari-cache-storage", func(r *rule) { r.Target.Path = "Containers/com.apple.Safari/Data/Library/Caches/WebKit/CacheStorage" }, false},
		{"missing-owner", func(r *rule) { r.Processes = nil }, false},
		{"weakened-owner", func(r *rule) { r.Processes = []string{"Google Chrome"} }, false},
		{"open-check-required", func(r *rule) { r.Idle = false }, false},
		{"known-safari", func(r *rule) {
			r.Target.Path = "Containers/com.apple.Safari/Data/Library/Caches/WebKit/NetworkCache"
			r.Processes = []string{"Safari"}
		}, true},
		{"safari-webkit-cache", func(r *rule) {
			r.Target.Path = "Caches/com.apple.Safari/WebKitCache"
			r.Processes = []string{"Safari"}
		}, true},
		{"safari-cache-parent", func(r *rule) {
			r.Target.Path = "Caches/com.apple.Safari"
			r.Processes = []string{"Safari"}
		}, true},
		{"wechat-container", func(r *rule) {
			r.Target.Path = "Containers/com.tencent.xinWeChat"
			r.Processes = []string{"WeChat", "Weixin", "WeChatAppEx"}
		}, false},
		{"wechat-network-cache", func(r *rule) {
			r.Target.Path = "Containers/com.tencent.xinWeChat/Data/Library/Caches/WebKit/NetworkCache"
			r.Processes = []string{"WeChat", "Weixin", "WeChatAppEx"}
		}, true},
		{"wechat-weakened-owner", func(r *rule) {
			r.Target.Path = "Containers/com.tencent.xinWeChat/Data/Library/Caches/WebKit/NetworkCache"
			r.Processes = []string{"WeChat"}
		}, false},
		{"wechat-mixed-container-caches", func(r *rule) {
			r.Target.Path = "Containers/com.tencent.xinWeChat/Data/Library/Caches"
			r.Processes = []string{"WeChat", "Weixin", "WeChatAppEx"}
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := base
			test.edit(&r)
			data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.browser", Rules: []rule{r}})
			if err != nil {
				t.Fatal(err)
			}
			_, err = Load(data)
			if (err == nil) != test.valid {
				t.Fatalf("unexpected validation: %v", err)
			}
		})
	}
}

func TestProfileCacheRulesAreLimitedToKnownEditorRoots(t *testing.T) {
	base := rule{ID: "editor.profile-cache", Name: "编辑器配置缓存", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"app_support_cache", "Code/WebStorage"}, Category: "应用缓存", Reason: "仅整理配置内缓存", Processes: []string{"Code", "Electron"}, ProfileCache: true}
	for _, test := range []struct {
		name  string
		edit  func(*rule)
		valid bool
	}{
		{"known-root", func(*rule) {}, true},
		{"wrong-root", func(r *rule) { r.Target.Path = "Code/User" }, false},
		{"cursor-with-wrong-owner", func(r *rule) { r.Target.Path = "Cursor/WebStorage" }, false},
		{"missing-owner", func(r *rule) { r.Processes = nil }, false},
		{"smart-mode", func(r *rule) { r.Modes = []string{"smart"} }, true},
		{"idle-file-policy", func(r *rule) { r.Idle = true }, false},
		{"preserve-kind", func(r *rule) { r.Kind, r.ProfileCache, r.Processes = "preserve", true, nil }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := base
			r.Processes = slices.Clone(base.Processes)
			test.edit(&r)
			data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
			if err != nil {
				t.Fatal(err)
			}
			_, err = Load(data)
			if (err == nil) != test.valid {
				t.Fatalf("unexpected profile-cache rule validation: %v", err)
			}
		})
	}
}

func TestBuiltinMoleAlignedCacheScopesHaveNarrowRootsAndOwners(t *testing.T) {
	set, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		root    string
		process []string
	}{
		"developer.npm-prebuilds":                   {"/Users/demo/.npm/_prebuilds", []string{"npm", "npx", "node", "bun"}},
		"developer.pyenv-cache":                     {"/Users/demo/.pyenv/cache", []string{"pyenv", "python-build", "python", "python3"}},
		"developer.corepack-cache":                  {"/Users/demo/.cache/node/corepack", []string{"corepack", "node", "pnpm", "yarn"}},
		"developer.xcode-products":                  {"/Users/demo/Library/Developer/Xcode/Products", []string{"Xcode", "xcodebuild", "swift", "swift-frontend"}},
		"developer.xcode-docs-cache":                {"/Users/demo/Library/Developer/Xcode/DocumentationCache", []string{"Xcode", "xcodebuild"}},
		"developer.xcode-docs-index":                {"/Users/demo/Library/Developer/Xcode/DocumentationIndex", []string{"Xcode", "xcodebuild"}},
		"developer.coresimulator-caches":            {"/Users/demo/Library/Developer/CoreSimulator/Caches", []string{"Simulator", "com.apple.CoreSimulator.CoreSimulatorService"}},
		"app.vscode.cache":                          {"/Users/demo/Library/Application Support/Code/Cache", []string{"Code", "Electron"}},
		"app.vscode.cached-data":                    {"/Users/demo/Library/Application Support/Code/CachedData", []string{"Code", "Electron"}},
		"app.vscode.extension-downloads":            {"/Users/demo/Library/Application Support/Code/CachedExtensionVSIXs", []string{"Code", "Electron"}},
		"app.vscode.code-cache":                     {"/Users/demo/Library/Application Support/Code/Code Cache", []string{"Code", "Electron"}},
		"app.vscode.gpu-cache":                      {"/Users/demo/Library/Application Support/Code/GPUCache", []string{"Code", "Electron"}},
		"app.vscode.dawn-graphite-cache":            {"/Users/demo/Library/Application Support/Code/DawnGraphiteCache", []string{"Code", "Electron"}},
		"app.vscode.dawn-webgpu-cache":              {"/Users/demo/Library/Application Support/Code/DawnWebGPUCache", []string{"Code", "Electron"}},
		"app.vscode.profile-cache-storage":          {"/Users/demo/Library/Application Support/Code/WebStorage", []string{"Code", "Electron"}},
		"app.vscode.logs":                           {"/Users/demo/Library/Application Support/Code/logs", []string{"Code", "Electron"}},
		"app.cursor.cache":                          {"/Users/demo/Library/Application Support/Cursor/Cache", []string{"Cursor", "Electron"}},
		"app.cursor.cached-data":                    {"/Users/demo/Library/Application Support/Cursor/CachedData", []string{"Cursor", "Electron"}},
		"app.cursor.extension-downloads":            {"/Users/demo/Library/Application Support/Cursor/CachedExtensionVSIXs", []string{"Cursor", "Electron"}},
		"app.cursor.code-cache":                     {"/Users/demo/Library/Application Support/Cursor/Code Cache", []string{"Cursor", "Electron"}},
		"app.cursor.gpu-cache":                      {"/Users/demo/Library/Application Support/Cursor/GPUCache", []string{"Cursor", "Electron"}},
		"app.cursor.dawn-graphite-cache":            {"/Users/demo/Library/Application Support/Cursor/DawnGraphiteCache", []string{"Cursor", "Electron"}},
		"app.cursor.dawn-webgpu-cache":              {"/Users/demo/Library/Application Support/Cursor/DawnWebGPUCache", []string{"Cursor", "Electron"}},
		"app.cursor.profile-cache-storage":          {"/Users/demo/Library/Application Support/Cursor/WebStorage", []string{"Cursor", "Electron"}},
		"app.cursor.logs":                           {"/Users/demo/Library/Application Support/Cursor/logs", []string{"Cursor", "Electron"}},
		"app.codebuddy-cn.cache":                    {"/Users/demo/Library/Application Support/CodeBuddy CN/Cache", []string{"CodeBuddy", "Electron"}},
		"app.codebuddy-cn.cached-data":              {"/Users/demo/Library/Application Support/CodeBuddy CN/CachedData", []string{"CodeBuddy", "Electron"}},
		"app.codebuddy-cn.extension-downloads":      {"/Users/demo/Library/Application Support/CodeBuddy CN/CachedExtensionVSIXs", []string{"CodeBuddy", "Electron"}},
		"app.codebuddy-cn.code-cache":               {"/Users/demo/Library/Application Support/CodeBuddy CN/Code Cache", []string{"CodeBuddy", "Electron"}},
		"app.codebuddy-cn.gpu-cache":                {"/Users/demo/Library/Application Support/CodeBuddy CN/GPUCache", []string{"CodeBuddy", "Electron"}},
		"app.codebuddy-cn.dawn-graphite-cache":      {"/Users/demo/Library/Application Support/CodeBuddy CN/DawnGraphiteCache", []string{"CodeBuddy", "Electron"}},
		"app.codebuddy-cn.dawn-webgpu-cache":        {"/Users/demo/Library/Application Support/CodeBuddy CN/DawnWebGPUCache", []string{"CodeBuddy", "Electron"}},
		"app.codebuddy-cn.logs":                     {"/Users/demo/Library/Application Support/CodeBuddy CN/logs", []string{"CodeBuddy", "Electron"}},
		"app.vscode-insiders.cache":                 {"/Users/demo/Library/Application Support/Code - Insiders/Cache", []string{"Code - Insiders", "Electron"}},
		"app.vscode-insiders.cached-data":           {"/Users/demo/Library/Application Support/Code - Insiders/CachedData", []string{"Code - Insiders", "Electron"}},
		"app.vscode-insiders.extension-downloads":   {"/Users/demo/Library/Application Support/Code - Insiders/CachedExtensionVSIXs", []string{"Code - Insiders", "Electron"}},
		"app.vscode-insiders.code-cache":            {"/Users/demo/Library/Application Support/Code - Insiders/Code Cache", []string{"Code - Insiders", "Electron"}},
		"app.vscode-insiders.gpu-cache":             {"/Users/demo/Library/Application Support/Code - Insiders/GPUCache", []string{"Code - Insiders", "Electron"}},
		"app.vscode-insiders.dawn-graphite-cache":   {"/Users/demo/Library/Application Support/Code - Insiders/DawnGraphiteCache", []string{"Code - Insiders", "Electron"}},
		"app.vscode-insiders.dawn-webgpu-cache":     {"/Users/demo/Library/Application Support/Code - Insiders/DawnWebGPUCache", []string{"Code - Insiders", "Electron"}},
		"app.vscode-insiders.profile-cache-storage": {"/Users/demo/Library/Application Support/Code - Insiders/WebStorage", []string{"Code - Insiders", "Electron"}},
		"app.vscode-insiders.logs":                  {"/Users/demo/Library/Application Support/Code - Insiders/logs", []string{"Code - Insiders", "Electron"}},
		"app.antigravity.cache":                     {"/Users/demo/Library/Application Support/Antigravity/Cache", []string{"Antigravity", "Electron"}},
		"app.antigravity.code-cache":                {"/Users/demo/Library/Application Support/Antigravity/Code Cache", []string{"Antigravity", "Electron"}},
		"app.antigravity.gpu-cache":                 {"/Users/demo/Library/Application Support/Antigravity/GPUCache", []string{"Antigravity", "Electron"}},
		"app.antigravity.dawn-graphite-cache":       {"/Users/demo/Library/Application Support/Antigravity/DawnGraphiteCache", []string{"Antigravity", "Electron"}},
		"app.antigravity.dawn-webgpu-cache":         {"/Users/demo/Library/Application Support/Antigravity/DawnWebGPUCache", []string{"Antigravity", "Electron"}},
		"app.trae.cache":                            {"/Users/demo/Library/Application Support/Trae/Cache", []string{"Trae", "Electron"}},
		"app.trae.cached-data":                      {"/Users/demo/Library/Application Support/Trae/CachedData", []string{"Trae", "Electron"}},
		"app.trae.extension-downloads":              {"/Users/demo/Library/Application Support/Trae/CachedExtensionVSIXs", []string{"Trae", "Electron"}},
		"app.trae.code-cache":                       {"/Users/demo/Library/Application Support/Trae/Code Cache", []string{"Trae", "Electron"}},
		"app.trae.gpu-cache":                        {"/Users/demo/Library/Application Support/Trae/GPUCache", []string{"Trae", "Electron"}},
		"app.trae.dawn-graphite-cache":              {"/Users/demo/Library/Application Support/Trae/DawnGraphiteCache", []string{"Trae", "Electron"}},
		"app.trae.dawn-webgpu-cache":                {"/Users/demo/Library/Application Support/Trae/DawnWebGPUCache", []string{"Trae", "Electron"}},
		"app.trae.logs":                             {"/Users/demo/Library/Application Support/Trae/logs", []string{"Trae", "Electron"}},
		"app.windsurf.cache":                        {"/Users/demo/Library/Application Support/Windsurf/Cache", []string{"Windsurf", "Electron"}},
		"app.windsurf.cached-data":                  {"/Users/demo/Library/Application Support/Windsurf/CachedData", []string{"Windsurf", "Electron"}},
		"app.windsurf.extension-downloads":          {"/Users/demo/Library/Application Support/Windsurf/CachedExtensionVSIXs", []string{"Windsurf", "Electron"}},
		"app.windsurf.code-cache":                   {"/Users/demo/Library/Application Support/Windsurf/Code Cache", []string{"Windsurf", "Electron"}},
		"app.windsurf.gpu-cache":                    {"/Users/demo/Library/Application Support/Windsurf/GPUCache", []string{"Windsurf", "Electron"}},
		"app.windsurf.dawn-graphite-cache":          {"/Users/demo/Library/Application Support/Windsurf/DawnGraphiteCache", []string{"Windsurf", "Electron"}},
		"app.windsurf.dawn-webgpu-cache":            {"/Users/demo/Library/Application Support/Windsurf/DawnWebGPUCache", []string{"Windsurf", "Electron"}},
		"app.windsurf.logs":                         {"/Users/demo/Library/Application Support/Windsurf/logs", []string{"Windsurf", "Electron"}},
		"app.kiro.cache":                            {"/Users/demo/Library/Application Support/Kiro/Cache", []string{"Kiro", "Electron"}},
		"app.kiro.cached-data":                      {"/Users/demo/Library/Application Support/Kiro/CachedData", []string{"Kiro", "Electron"}},
		"app.kiro.extension-downloads":              {"/Users/demo/Library/Application Support/Kiro/CachedExtensionVSIXs", []string{"Kiro", "Electron"}},
		"app.kiro.code-cache":                       {"/Users/demo/Library/Application Support/Kiro/Code Cache", []string{"Kiro", "Electron"}},
		"app.kiro.gpu-cache":                        {"/Users/demo/Library/Application Support/Kiro/GPUCache", []string{"Kiro", "Electron"}},
		"app.kiro.dawn-graphite-cache":              {"/Users/demo/Library/Application Support/Kiro/DawnGraphiteCache", []string{"Kiro", "Electron"}},
		"app.kiro.dawn-webgpu-cache":                {"/Users/demo/Library/Application Support/Kiro/DawnWebGPUCache", []string{"Kiro", "Electron"}},
		"app.kiro.logs":                             {"/Users/demo/Library/Application Support/Kiro/logs", []string{"Kiro", "Electron"}},
		"app.github-desktop.cache":                  {"/Users/demo/Library/Application Support/GitHub Desktop/Cache", []string{"GitHub Desktop", "Electron"}},
		"app.github-desktop.code-cache":             {"/Users/demo/Library/Application Support/GitHub Desktop/Code Cache", []string{"GitHub Desktop", "Electron"}},
		"app.github-desktop.gpu-cache":              {"/Users/demo/Library/Application Support/GitHub Desktop/GPUCache", []string{"GitHub Desktop", "Electron"}},
		"app.github-desktop.dawn-graphite-cache":    {"/Users/demo/Library/Application Support/GitHub Desktop/DawnGraphiteCache", []string{"GitHub Desktop", "Electron"}},
		"app.github-desktop.dawn-webgpu-cache":      {"/Users/demo/Library/Application Support/GitHub Desktop/DawnWebGPUCache", []string{"GitHub Desktop", "Electron"}},
		"app.trae-cn.cache":                         {"/Users/demo/Library/Application Support/Trae CN/Cache", []string{"Trae CN", "Electron"}},
		"app.trae-cn.cached-data":                   {"/Users/demo/Library/Application Support/Trae CN/CachedData", []string{"Trae CN", "Electron"}},
		"app.trae-cn.extension-downloads":           {"/Users/demo/Library/Application Support/Trae CN/CachedExtensionVSIXs", []string{"Trae CN", "Electron"}},
		"app.trae-cn.code-cache":                    {"/Users/demo/Library/Application Support/Trae CN/Code Cache", []string{"Trae CN", "Electron"}},
		"app.trae-cn.gpu-cache":                     {"/Users/demo/Library/Application Support/Trae CN/GPUCache", []string{"Trae CN", "Electron"}},
		"app.trae-cn.dawn-graphite-cache":           {"/Users/demo/Library/Application Support/Trae CN/DawnGraphiteCache", []string{"Trae CN", "Electron"}},
		"app.trae-cn.dawn-webgpu-cache":             {"/Users/demo/Library/Application Support/Trae CN/DawnWebGPUCache", []string{"Trae CN", "Electron"}},
		"app.trae-cn.logs":                          {"/Users/demo/Library/Application Support/Trae CN/logs", []string{"Trae CN", "Electron"}},
		"app.antigravity-ide.cache":                 {"/Users/demo/Library/Application Support/Antigravity IDE/Cache", []string{"Antigravity IDE", "Electron"}},
		"app.antigravity-ide.code-cache":            {"/Users/demo/Library/Application Support/Antigravity IDE/Code Cache", []string{"Antigravity IDE", "Electron"}},
		"app.antigravity-ide.gpu-cache":             {"/Users/demo/Library/Application Support/Antigravity IDE/GPUCache", []string{"Antigravity IDE", "Electron"}},
		"app.antigravity-ide.dawn-graphite-cache":   {"/Users/demo/Library/Application Support/Antigravity IDE/DawnGraphiteCache", []string{"Antigravity IDE", "Electron"}},
		"app.antigravity-ide.dawn-webgpu-cache":     {"/Users/demo/Library/Application Support/Antigravity IDE/DawnWebGPUCache", []string{"Antigravity IDE", "Electron"}},
		"app.vscodium.cache":                        {"/Users/demo/Library/Application Support/VSCodium/Cache", []string{"VSCodium", "Electron"}},
		"app.vscodium.cached-data":                  {"/Users/demo/Library/Application Support/VSCodium/CachedData", []string{"VSCodium", "Electron"}},
		"app.vscodium.extension-downloads":          {"/Users/demo/Library/Application Support/VSCodium/CachedExtensionVSIXs", []string{"VSCodium", "Electron"}},
		"app.vscodium.code-cache":                   {"/Users/demo/Library/Application Support/VSCodium/Code Cache", []string{"VSCodium", "Electron"}},
		"app.vscodium.gpu-cache":                    {"/Users/demo/Library/Application Support/VSCodium/GPUCache", []string{"VSCodium", "Electron"}},
		"app.vscodium.dawn-graphite-cache":          {"/Users/demo/Library/Application Support/VSCodium/DawnGraphiteCache", []string{"VSCodium", "Electron"}},
		"app.vscodium.dawn-webgpu-cache":            {"/Users/demo/Library/Application Support/VSCodium/DawnWebGPUCache", []string{"VSCodium", "Electron"}},
		"app.vscodium.profile-cache-storage":        {"/Users/demo/Library/Application Support/VSCodium/WebStorage", []string{"VSCodium", "Electron"}},
		"app.vscodium.logs":                         {"/Users/demo/Library/Application Support/VSCodium/logs", []string{"VSCodium", "Electron"}},
	}
	for _, app := range []struct {
		name, path string
		owners     []string
	}{
		{"discord", "discord", []string{"Discord", "Electron"}},
		{"slack", "Slack", []string{"Slack", "Electron"}},
		{"teams", "Microsoft/Teams", []string{"Microsoft Teams", "Teams", "Electron"}},
	} {
		for _, leaf := range []struct{ id, path string }{{"cache", "Cache"}, {"code-cache", "Code Cache"}, {"gpucache", "GPUCache"}, {"dawn-graphite-cache", "DawnGraphiteCache"}, {"dawn-webgpu-cache", "DawnWebGPUCache"}} {
			want["app."+app.name+"."+leaf.id] = struct {
				root    string
				process []string
			}{"/Users/demo/Library/Application Support/" + app.path + "/" + leaf.path, app.owners}
		}
	}
	for id, path := range map[string]string{"app.teams.logs": "Microsoft/Teams/logs", "app.dingtalk.log": "iDingTalk/log", "app.dingtalk.holmeslogs": "iDingTalk/holmeslogs"} {
		owners := []string{"DingTalk"}
		if id == "app.teams.logs" {
			owners = []string{"Microsoft Teams", "Teams", "Electron"}
		}
		want[id] = struct {
			root    string
			process []string
		}{"/Users/demo/Library/Application Support/" + path, owners}
	}
	for _, leaf := range []struct{ id, path string }{{"cache", "Cache"}, {"code-cache", "Code Cache"}, {"gpucache", "GPUCache"}} {
		want["app.legcord."+leaf.id] = struct {
			root    string
			process []string
		}{"/Users/demo/Library/Application Support/legcord/" + leaf.path, []string{"Legcord", "Electron"}}
	}
	for _, leaf := range []struct{ id, path string }{{"cache", "Cache"}, {"code-cache", "Code Cache"}} {
		want["app.vesktop."+leaf.id] = struct {
			root    string
			process []string
		}{"/Users/demo/Library/Application Support/vesktop/sessionData/" + leaf.path, []string{"vesktop", "Electron"}}
	}
	scopes, err := set.Cleanup("/Users/demo", "deep", 7)
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range scopes {
		wantScope, ok := want[scope.ID]
		if !ok {
			continue
		}
		delete(want, scope.ID)
		if scope.Root != wantScope.root || !slices.Equal(scope.Processes, wantScope.process) || scope.MinAgeDays < 7 {
			t.Fatalf("unexpected cleanup scope: %+v", scope)
		}
		if (strings.HasSuffix(scope.Root, "/logs") || strings.Contains(scope.Root, "/iDingTalk/")) && (!scope.Idle || scope.Category != "日志文件") {
			t.Fatalf("log scope lacks the open-file check: %+v", scope)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing Mole-aligned cache scopes: %v", want)
	}
}

func TestInstallerRuleCapabilitiesAreRestrictedToKnownLocations(t *testing.T) {
	valid := rule{
		ID: "installers.test", Name: "安装包", Kind: "cleanup", Modes: []string{"deep"},
		Target: target{"downloads", ""}, Category: "安装包", Reason: "旧安装包",
		Extensions: []string{".dmg", ".pkg", ".mpkg", ".xip", ".iso", ".zip"},
		Idle:       true, Installers: true,
	}
	for _, test := range []struct {
		name  string
		edit  func(*rule)
		valid bool
	}{
		{"downloads", func(*rule) {}, true},
		{"desktop", func(r *rule) { r.Target.Base = "desktop" }, true},
		{"arbitrary-root", func(r *rule) { r.Target.Base = "user_caches" }, false},
		{"nested-rule-path", func(r *rule) { r.Target.Path = "subdirectory" }, false},
		{"smart-mode", func(r *rule) { r.Modes = []string{"smart"} }, false},
		{"unsupported-extension", func(r *rule) { r.Extensions = []string{".zip", ".pdf"} }, false},
		{"without-open-file-check", func(r *rule) { r.Idle = false }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := valid
			r.Modes = slices.Clone(valid.Modes)
			r.Extensions = slices.Clone(valid.Extensions)
			test.edit(&r)
			data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
			if err != nil {
				t.Fatal(err)
			}
			_, err = Load(data)
			if (err == nil) != test.valid {
				t.Fatalf("unexpected installer rule validation: %v", err)
			}
		})
	}
}

func TestRuleResolutionIsImmutableAndBounded(t *testing.T) {
	set, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	items, err := set.Cleanup("/Users/demo", "deep", 30)
	if err != nil || len(items) != 261 {
		t.Fatalf("unexpected cleanup rules: %+v %v", items, err)
	}
	roots := map[string]bool{}
	for _, item := range items {
		if roots[item.Root] && (item.BrowserCache || strings.Contains(item.Root, "/Library/Application Support/")) {
			t.Fatalf("duplicate cleanup scope: %s", item.Root)
		}
		roots[item.Root] = true
	}
	for _, path := range []string{"/Users/demo/.cache/go-build", "/Users/demo/Library/Caches/go-build", "/Users/demo/.cache/pip", "/Users/demo/Library/Caches/pip"} {
		if !roots[path] {
			t.Fatalf("developer cache missing: %s", path)
		}
	}
	for _, item := range items {
		if item.ID == "developer.go-build.macos" && (len(item.Processes) != 1 || item.Processes[0] != "go") {
			t.Fatalf("go cache has no owner process: %+v", item)
		}
		// Ruby and JVM tools run under their interpreter's process name.
		if want := map[string]string{"developer.homebrew-cache": "brew.rb", "developer.gradle-caches": "org.gradle.launcher.daemon.bootstrap.GradleDaemon", "developer.vscode-obsolete": "Electron"}[item.ID]; want != "" && !slices.Contains(item.Processes, want) {
			t.Fatalf("%s cannot be matched by its arguments: %+v", item.ID, item.Processes)
		}
	}
	for _, item := range items {
		if item.MinAgeDays < 30 {
			t.Fatal("rule weakened user retention")
		}
		if len(item.Extensions) > 0 {
			item.Extensions[0] = ".pdf"
		}
	}
	fresh, _ := set.Cleanup("/Users/demo", "deep", 7)
	for _, item := range fresh {
		if (item.ID == "downloads.installers" || item.ID == "desktop.installers") && (len(item.Extensions) == 0 || item.Extensions[0] != ".dmg") {
			t.Fatal("resolved values mutated the shared rule set")
		}
	}
	for _, home := range []string{"", "/", "relative", "/Users/demo/../other"} {
		if _, err := set.Cleanup(home, "deep", 7); err == nil {
			t.Fatalf("unsafe home accepted: %q", home)
		}
	}
	var p pack
	if err := json.Unmarshal(builtin, &p); err != nil {
		t.Fatal(err)
	}
	p.Rules = append(p.Rules, p.Rules[0])
	data, _ := json.Marshal(p)
	if _, err := Load(data); err == nil {
		t.Fatal("duplicate rule id accepted")
	}
	p.Rules[len(p.Rules)-1].ID = "different.id"
	data, _ = json.Marshal(p)
	duplicate, err := Load(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := duplicate.Cleanup("/Users/demo", "deep", 7); err == nil {
		t.Fatal("duplicate cleanup scope accepted")
	}
}

func TestBuiltinProjectRules(t *testing.T) {
	set, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	projects := set.Projects("deep")
	if len(projects) != 32 || len(set.Projects("smart")) != 0 {
		t.Fatalf("unexpected project rules: %d", len(projects))
	}
	byArtifact := map[string]Project{}
	for _, p := range projects {
		byArtifact[p.Artifact] = p
	}
	if p := byArtifact["node_modules"]; p.ID != "project.node-modules" || len(p.Markers) != 1 || p.Markers[0][0] != "package.json" || !p.Idle {
		t.Fatalf("node_modules rule: %+v", p)
	}
	if p := byArtifact["Pods"]; !p.GitIgnored || p.Markers[0][0] != "Podfile.lock" {
		t.Fatalf("Pods rule must require .gitignore: %+v", p)
	}
	if p := byArtifact["__pycache__"]; !p.MarkerInAncestor {
		t.Fatalf("pycache rule must search ancestors: %+v", p)
	}
	for _, name := range []string{".venv", "venv"} {
		p := byArtifact[name]
		if len(p.Contains) != 1 || p.Contains[0] != "pyvenv.cfg" || len(p.Markers) != 0 || !p.Idle || !slices.Equal(p.Activity, []string{"pyproject.toml", "requirements.txt", "uv.lock", "poetry.lock", "Pipfile.lock"}) {
			t.Fatalf("%s rule: %+v", name, p)
		}
	}
	if p := byArtifact[".next"]; len(p.Markers) != 2 {
		t.Fatalf(".next needs package.json and a Next config: %+v", p)
	}
	projects[0].Markers[0][0] = "changed"
	if set.Projects("deep")[0].Markers[0][0] == "changed" {
		t.Fatal("Projects exposed shared rule state")
	}
	scopes, err := set.Cleanup("/Users/demo", "deep", 7)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range scopes {
		if s.Root == "/Users/demo" || s.Category == ProjectCategory {
			t.Fatalf("project rule resolved as a home scope: %+v", s)
		}
	}
}

func TestProjectRuleCapabilities(t *testing.T) {
	base := rule{ID: "test.node", Name: "Node", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"project_roots", ""}, Category: ProjectCategory, Reason: "rebuilt by npm install", Artifact: "node_modules", Markers: [][]string{{"package.json"}}}
	data, _ := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{base}})
	if _, err := Load(data); err != nil {
		t.Fatalf("valid project rule rejected: %v", err)
	}
	for _, test := range []struct {
		name string
		edit func(*rule)
	}{
		{"glob-artifact", func(r *rule) { r.Artifact = "node_*" }},
		{"nested-artifact", func(r *rule) { r.Artifact = "a/b" }},
		{"dotdot", func(r *rule) { r.Artifact = ".." }},
		{"git", func(r *rule) { r.Artifact = ".git" }},
		{"marker-path", func(r *rule) { r.Markers = [][]string{{"../package.json"}} }},
		{"empty-group", func(r *rule) { r.Markers = [][]string{{}} }},
		{"no-evidence", func(r *rule) { r.Markers = nil }},
		{"ancestor-without-markers", func(r *rule) { r.Markers = nil; r.Contains = []string{"pyvenv.cfg"}; r.MarkerInAncestor = true }},
		{"smart", func(r *rule) { r.Modes = []string{"smart"} }},
		{"path", func(r *rule) { r.Target.Path = "src" }},
		{"age", func(r *rule) { r.MinAgeDays = 3 }},
		{"category", func(r *rule) { r.Category = "开发缓存" }},
		{"other-base", func(r *rule) { r.Target.Base = "user_caches"; r.Category = "应用缓存" }},
		{"artifact-category-elsewhere", func(r *rule) { r.Target.Base = "user_caches"; r.Artifact = ""; r.Markers = nil }},
		{"artifact-src", func(r *rule) { r.Artifact = "src" }},
		{"artifact-lib", func(r *rule) { r.Artifact = "lib" }},
		{"artifact-dist", func(r *rule) { r.Artifact = "dist" }},
		{"artifact-vendor", func(r *rule) { r.Artifact = "vendor" }},
		{"kind-uninstall", func(r *rule) { r.Kind = "uninstall" }},
		{"kind-preserve", func(r *rule) { r.Kind = "preserve" }},
		{"contains-path", func(r *rule) { r.Contains = []string{"lib/pyvenv.cfg"} }},
		{"activity-glob", func(r *rule) { r.Activity = []string{"*.lock"} }},
		{"too-many-groups", func(r *rule) { r.Markers = [][]string{{"a"}, {"b"}, {"c"}, {"d"}} }},
		{"too-many-contains", func(r *rule) { r.Contains = []string{"a", "b", "c", "d", "e"} }},
		{"too-many-activity", func(r *rule) { r.Activity = strings.Split("a b c d e f g h i j k l m", " ") }},
		{"too-many-group-names", func(r *rule) { r.Markers = [][]string{strings.Split("a b c d e f g h i", " ")} }},
		{"bad-process", func(r *rule) { r.Processes = []string{"npm install"} }},
		{"gitignored-elsewhere", func(r *rule) {
			r.Target.Base, r.Category, r.Artifact, r.Markers, r.GitIgnored = "user_caches", "应用缓存", "", nil, true
		}},
		{"activity-elsewhere", func(r *rule) {
			r.Target.Base, r.Category, r.Artifact, r.Markers, r.Activity = "user_caches", "应用缓存", "", nil, []string{"package.json"}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := base
			test.edit(&r)
			data, _ := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
			if _, err := Load(data); err == nil {
				t.Fatalf("unsafe project rule accepted: %s", data)
			}
		})
	}
	plain := base
	plain.Target.Base, plain.Category, plain.Artifact, plain.Markers = "user_caches", "应用缓存", "", nil
	data, _ = json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{plain}})
	if _, err := Load(data); err != nil {
		t.Fatalf("plain cache rule rejected, so the elsewhere cases prove nothing: %v", err)
	}
	if _, _, err := resolve("/Users/demo", target{"project_roots", ""}, ""); err == nil {
		t.Fatal("project_roots resolved to a home path")
	}
	other := base
	other.ID = "test.node2"
	data, _ = json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{base, other}})
	if _, err := Load(data); err == nil {
		t.Fatal("two rules for one artifact name accepted")
	}
}

func builtinVersion(t *testing.T) string {
	t.Helper()
	set, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	return set.Version()
}

func TestNpxRuleCannotDropOwnerOrOpenFileChecks(t *testing.T) {
	base := rule{ID: "test.npx", Name: "npx", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"npm", "_npx"}, Category: "开发缓存", Reason: "complete npx execution environments", Processes: []string{"npm", "npx", "node", "bun"}, Idle: true}
	for _, state := range []string{"valid", "no-owner", "no-idle", "other-cache-with-idle", "smart", "subtree", "case-subtree", "case-root", "wrong-owner"} {
		t.Run(state, func(t *testing.T) {
			r := base
			switch state {
			case "no-owner":
				r.Processes = nil
			case "no-idle":
				r.Idle = false
			case "other-cache-with-idle":
				r.Target.Path = "_cacache"
			case "smart":
				r.Modes = []string{"smart"}
			case "subtree":
				r.Target.Path = "_npx/0123456789abcdef/node_modules"
			case "case-subtree":
				r.Target.Path = "_NPX/0123456789abcdef"
			case "case-root":
				r.Target.Path = "_NPX"
			case "wrong-owner":
				r.Processes = []string{"unrelated"}
			}
			data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
			if err != nil {
				t.Fatal(err)
			}
			_, err = Load(data)
			if (err == nil) != (state == "valid") {
				t.Fatalf("unexpected rule validation: %v", err)
			}
		})
	}
}

func TestBuiltinNewCachesKeepNarrowScopesAndProvenance(t *testing.T) {
	set, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	scopes, err := set.Cleanup("/Users/demo", "deep", 90)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range scopes {
		if s.ID == "developer.npx-cache" {
			found = true
			if s.Root != "/Users/demo/.npm/_npx" || !s.Idle || !slices.Contains(s.Processes, "node") || s.MinAgeDays != 90 {
				t.Fatalf("unsafe npx scope: %+v", s)
			}
		}
		if strings.Contains(s.ID, "uv-cache") {
			t.Fatalf("uv cache still removable: %+v", s)
		}
	}
	if !found {
		t.Fatal("missing npx cache")
	}
	for _, mode := range []string{"smart", "deep", "uninstall"} {
		items, err := set.Protected("/Users/demo", mode)
		if err != nil {
			t.Fatal(err)
		}
		paths := map[string]bool{}
		for _, p := range items {
			paths[p.Path] = true
		}
		for _, path := range []string{"/Users/demo/.cache/uv", "/Users/demo/Library/Caches/uv"} {
			if !paths[path] {
				t.Fatalf("%s does not preserve %s", mode, path)
			}
		}
	}
	for _, p := range set.Projects("deep") {
		switch p.Artifact {
		case ".ruff_cache", ".parcel-cache", ".svelte-kit":
			if !p.Idle || len(p.Processes) == 0 || len(p.Markers) == 0 || len(p.Contains) == 0 {
				t.Fatalf("new cache lost semantic/owner/open-file evidence: %+v", p)
			}
		}
	}
}

func TestBuiltinMoleAlignedPythonCachesHaveOwnerGuardsAndKeepVirtualenvs(t *testing.T) {
	set, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	scopes, err := set.Cleanup("/Users/demo", "deep", 7)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"developer.poetry-artifacts.xdg":   {"poetry", "python", "python3"},
		"developer.poetry-packages.xdg":    {"poetry", "python", "python3"},
		"developer.poetry-artifacts.macos": {"poetry", "python", "python3"},
		"developer.poetry-packages.macos":  {"poetry", "python", "python3"},
		"developer.ruff-cache":             {"ruff", "ruff-lsp"},
		"developer.mypy-cache":             {"mypy", "dmypy", "python", "python3"},
	}
	for _, scope := range scopes {
		if owners, ok := want[scope.ID]; ok {
			delete(want, scope.ID)
			if !slices.Equal(scope.Processes, owners) || scope.MinAgeDays != 7 {
				t.Fatalf("Mole-aligned cache lost its owner or age guard: %+v", scope)
			}
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing Mole-aligned Python cache rules: %v", want)
	}
	for _, mode := range []string{"smart", "deep"} {
		preserved, err := set.Protected("/Users/demo", mode)
		if err != nil {
			t.Fatal(err)
		}
		paths := make(map[string]bool, len(preserved))
		for _, item := range preserved {
			paths[item.Path] = true
		}
		for _, path := range []string{
			"/Users/demo/Library/Caches/pypoetry/virtualenvs",
			"/Users/demo/.cache/pypoetry/virtualenvs",
			"/Users/demo/Library/Caches/Codex",
		} {
			if !paths[path] {
				t.Fatalf("%s does not preserve %s", mode, path)
			}
		}
		for _, path := range []string{
			"/Users/demo/Library/Caches/CodexHelper",
			"/Users/demo/Library/Caches/Codex Something",
			"/Users/demo/Library/Caches/com.openai.codex",
			"/Users/demo/Library/Caches/com.openai.codex.helper",
			"/Users/demo/Library/Caches/com.openai.chat",
		} {
			if paths[path] {
				t.Fatalf("%s preserved unrelated cache %s", mode, path)
			}
		}
	}
	uninstall, err := set.Protected("/Users/demo", "uninstall")
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range uninstall {
		if item.Path == "/Users/demo/Library/Caches/com.openai.codex" || item.Path == "/Users/demo/Library/Caches/Codex" {
			t.Fatalf("uninstall preserved Codex cache %s", item.Path)
		}
	}
	for _, mode := range []string{"smart", "deep"} {
		scopes, err := set.Cleanup("/Users/demo", mode, 7)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, scope := range scopes {
			if scope.Root != "/Users/demo/Library/Caches/com.openai.codex" {
				continue
			}
			found = true
			if scope.ID != "codex.bundle-cache" || !scope.Idle || !slices.Equal(scope.Processes, []string{"codex", "Codex", "ChatGPT"}) {
				t.Fatalf("%s Codex bundle cache lost owner or open-file checks: %+v", mode, scope)
			}
		}
		if !found {
			t.Fatalf("%s missing Codex bundle cache cleanup scope", mode)
		}
	}
}

func TestProjectCachePacksCannotRemoveLiveUseGuards(t *testing.T) {
	var p pack
	if err := json.Unmarshal(builtin, &p); err != nil {
		t.Fatal(err)
	}
	for _, r := range p.Rules {
		if len(projectCacheOwners[r.Artifact]) == 0 {
			continue
		}
		t.Run(r.Artifact, func(t *testing.T) {
			for _, state := range []string{"valid", "no-open-check", "no-owner", "wrong-owner"} {
				t.Run(state, func(t *testing.T) {
					copyOf := r
					switch state {
					case "no-open-check":
						copyOf.Idle = false
					case "no-owner":
						copyOf.Processes = nil
					case "wrong-owner":
						copyOf.Processes = []string{"unrelated"}
					}
					data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.safety", Rules: []rule{copyOf}})
					if err != nil {
						t.Fatal(err)
					}
					_, err = Load(data)
					if (err == nil) != (state == "valid") {
						t.Fatalf("unexpected live-use policy acceptance: %v", err)
					}
				})
			}
		})
	}
}

func TestScriptAndGroupContainerCapabilitiesRequireExactPersonalTargets(t *testing.T) {
	for _, base := range []string{"application_scripts", "group_containers", "file_provider", "webkit_content"} {
		for _, path := range []string{"{bundle_id}", "group.{bundle_id}", "{bundle_id}/data", "shared"} {
			for _, personal := range []bool{false, true} {
				r := rule{ID: "test.related", Name: "关联文件", Kind: "uninstall", Modes: []string{"uninstall"}, Target: target{base, path}, Category: "个人数据", Reason: "精确关联", Personal: personal, BundleIDs: []string{"com.example.editor"}}
				data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
				if err != nil {
					t.Fatal(err)
				}
				_, err = Load(data)
				if (err == nil) != (path == "{bundle_id}" && personal) {
					t.Fatalf("base=%s path=%s personal=%v: %v", base, path, personal, err)
				}
			}
		}
	}
}

func TestDailyAppsUninstallAssociationsAreExactAndPersonal(t *testing.T) {
	set, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	for _, app := range []struct{ id, path string }{
		{"com.hnc.Discord", "discord"}, {"com.tinyspeck.slackmacgap", "Slack"},
		{"company.thebrowser.Browser", "Arc"}, {"com.vivaldi.Vivaldi", "Vivaldi"}, {"md.obsidian", "obsidian"},
		{"com.microsoft.teams2", "Microsoft/Teams"}, {"com.alibaba.DingTalkMac", "iDingTalk"},
		{"app.legcord.Legcord", "legcord"}, {"dev.vencord.vesktop", "vesktop"},
		{"com.microsoft.VSCode", "Code"}, {"com.microsoft.VSCodeInsiders", "Code - Insiders"},
		{"com.todesktop.230313mzl4w4u92", "Cursor"},
		{"com.tencent.codebuddycn", "CodeBuddy CN"},
		{"com.google.antigravity", "Antigravity"}, {"com.google.antigravity-ide", "Antigravity IDE"},
		{"com.trae.app", "Trae"}, {"cn.trae.app", "Trae CN"},
		{"com.vscodium", "VSCodium"},
		{"com.exafunction.windsurf", "Windsurf"}, {"dev.kiro.desktop", "Kiro"},
		{"com.github.GitHubClient", "GitHub Desktop"},
		{"com.anthropic.claudefordesktop", "Claude"},
		{"com.postmanlabs.mac", "Postman"},
		{"notion.id", "Notion"}, {"com.figma.Desktop", "Figma"},
		{"com.electron.lark", "LarkShell"}, {"com.larksuite.larkApp", "LarkInternational"},
	} {
		items, err := set.Uninstall("/Users/demo", app.id)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, item := range items {
			if strings.HasSuffix(item.ID, ".support") && item.ID != "uninstall.support" && item.Path != "/Users/demo/Library/Application Support/"+app.path {
				t.Fatalf("unexpected support directory for %s: %s", app.id, item.Path)
			}
			if item.Path == "/Users/demo/Library/Application Support/"+app.path {
				found = true
				if !item.Personal {
					t.Fatalf("personal association selected: %+v", item)
				}
			}
			if strings.Contains(item.Path, "dd.work.exclusive4aliding") && (app.id != "com.alibaba.DingTalkMac" || item.Personal) {
				t.Fatalf("wrong cache ownership: %+v", item)
			}
		}
		if !found {
			t.Fatalf("missing association: %+v", app)
		}
	}
	for _, app := range []struct{ id, path string }{
		{"com.microsoft.VSCode", "Code - Insiders"},
		{"com.microsoft.VSCodeInsiders", "Code"},
		{"com.google.antigravity-ide", "Antigravity"},
		{"com.google.antigravity", "Antigravity IDE"},
		{"cn.trae.app", "Trae"},
		{"com.trae.app", "Trae CN"},
		{"com.microsoft.VSCode", "VSCodium"},
		{"com.vscodium", "Code"},
		{"com.example.editor", "VSCodium"},
		{"com.exafunction.windsurf", "Windsurf Next"},
		{"com.exafunction.windsurf", "Kiro"},
		{"com.exafunction.windsurf", "GitHub Desktop"},
		{"dev.kiro.desktop", "Windsurf"},
		{"dev.kiro.desktop", "GitHub Desktop"},
		{"com.github.GitHubClient", "Windsurf"},
		{"com.github.GitHubClient", "Kiro"},
		{"com.github.GitHubClient", "com.github.GitHubClient.ShipIt"},
		{"com.github.GitHubClient", "GitHub"},
	} {
		items, err := set.Uninstall("/Users/demo", app.id)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.Path == "/Users/demo/Library/Application Support/"+app.path || strings.HasPrefix(item.Path, "/Users/demo/Library/Application Support/"+app.path+"/") {
				t.Fatalf("%s received lookalike support %s: %+v", app.id, app.path, item)
			}
		}
	}
	for _, id := range []string{"com.example.editor", "com.tencent.codebuddy", "com.tencent.codebuddycn.helper", "com.anthropic.claudefordesktop.helper", "com.postmanlabs.mac.helper", "com.alibaba.AliLang.osx", "com.microsoft.teams", "com.bytedance.macos.feishu", "com.larksuite.macos.lark", "com.exafunction.windsurf.next", "dev.kiro.cli", "com.github.GitHubClient.ShipIt"} {
		items, err := set.Uninstall("/Users/demo", id)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if strings.HasSuffix(item.ID, ".support") && item.ID != "uninstall.support" {
				t.Fatalf("unexpected named support folder for %s: %+v", id, item)
			}
			if strings.HasSuffix(item.Path, "/LarkInternational") || strings.HasSuffix(item.Path, "/LarkShell") || strings.Contains(item.Path, "/iDingTalk") || strings.Contains(item.Path, "/Microsoft/Teams") || strings.Contains(item.Path, "/dd.work.exclusive4aliding") || strings.HasSuffix(item.Path, "/discord") || strings.HasSuffix(item.Path, "/Slack") || strings.HasSuffix(item.Path, "/legcord") || strings.HasSuffix(item.Path, "/vesktop") || strings.HasSuffix(item.Path, "/Code") || strings.HasSuffix(item.Path, "/Code - Insiders") || strings.HasSuffix(item.Path, "/VSCodium") || strings.HasSuffix(item.Path, "/Antigravity") || strings.HasSuffix(item.Path, "/Antigravity IDE") || strings.HasSuffix(item.Path, "/Trae") || strings.HasSuffix(item.Path, "/Trae CN") || strings.HasSuffix(item.Path, "/Windsurf") || strings.HasSuffix(item.Path, "/Kiro") || strings.HasSuffix(item.Path, "/GitHub Desktop") {
				t.Fatalf("unrelated app association: %+v", item)
			}
		}
	}
}

func TestDailyAppCacheCapabilitiesCannotBroadenOrWeakenGuards(t *testing.T) {
	for path, owners := range appSupportCacheOwners {
		if !strings.HasPrefix(path, "discord/") && !strings.HasPrefix(path, "Slack/") && !strings.HasPrefix(path, "Microsoft/Teams/") && !strings.HasPrefix(path, "iDingTalk/") && !strings.HasPrefix(path, "legcord/") && !strings.HasPrefix(path, "vesktop/") && !strings.HasPrefix(path, "GitHub Desktop/") {
			continue
		}
		base := rule{ID: "test.cache", Name: "应用缓存", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"app_support_cache", path}, Category: "应用缓存", Reason: "可再生成", Processes: owners, MinAgeDays: 7}
		if appSupportLogPath(path) {
			base.Category, base.Idle = "日志文件", true
		}
		for _, mutation := range []string{"valid", "owner", "root", "mode", "idle", "age"} {
			r := base
			valid := mutation == "valid"
			switch mutation {
			case "owner":
				r.Processes = []string{"Other"}
			case "root":
				r.Target.Path = strings.Split(path, "/")[0]
			case "mode":
				r.Modes = []string{"uninstall"}
			case "idle":
				if !appSupportLogPath(path) {
					continue
				}
				r.Idle = false
			case "age":
				if !appSupportLogPath(path) {
					continue
				}
				r.MinAgeDays = 1
			}
			data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
			if err != nil {
				t.Fatal(err)
			}
			set, err := Load(data)
			if (err == nil) != valid {
				t.Fatalf("%s %s: %v", path, mutation, err)
			}
			if valid && !appSupportLogPath(path) {
				scopes, err := set.Cleanup("/Users/demo", "deep", 7)
				if err != nil || len(scopes) != 1 || !scopes[0].Idle || !scopes[0].ChromiumCache {
					t.Fatalf("engine guards absent: %+v %v", scopes, err)
				}
			}
		}
	}
}

func TestInsidersAntigravityAndTraeCachesStayOnExactLeaves(t *testing.T) {
	for path, owners := range map[string][]string{
		"Code - Insiders/Cache": {"Code - Insiders", "Electron"}, "Code - Insiders/CachedData": {"Code - Insiders", "Electron"},
		"Code - Insiders/CachedExtensionVSIXs": {"Code - Insiders", "Electron"}, "Code - Insiders/logs": {"Code - Insiders", "Electron"},
		"Antigravity/Cache": {"Antigravity", "Electron"}, "Antigravity/Code Cache": {"Antigravity", "Electron"},
		"Antigravity/GPUCache": {"Antigravity", "Electron"}, "Antigravity/DawnGraphiteCache": {"Antigravity", "Electron"}, "Antigravity/DawnWebGPUCache": {"Antigravity", "Electron"},
		"Trae/Cache": {"Trae", "Electron"}, "Trae/CachedData": {"Trae", "Electron"}, "Trae/CachedExtensionVSIXs": {"Trae", "Electron"},
		"Trae/Code Cache": {"Trae", "Electron"}, "Trae/GPUCache": {"Trae", "Electron"},
		"Trae/DawnGraphiteCache": {"Trae", "Electron"}, "Trae/DawnWebGPUCache": {"Trae", "Electron"}, "Trae/logs": {"Trae", "Electron"},
		"Trae CN/Cache": {"Trae CN", "Electron"}, "Trae CN/CachedData": {"Trae CN", "Electron"}, "Trae CN/CachedExtensionVSIXs": {"Trae CN", "Electron"},
		"Trae CN/Code Cache": {"Trae CN", "Electron"}, "Trae CN/GPUCache": {"Trae CN", "Electron"},
		"Trae CN/DawnGraphiteCache": {"Trae CN", "Electron"}, "Trae CN/DawnWebGPUCache": {"Trae CN", "Electron"}, "Trae CN/logs": {"Trae CN", "Electron"},
		"Antigravity IDE/Cache": {"Antigravity IDE", "Electron"}, "Antigravity IDE/Code Cache": {"Antigravity IDE", "Electron"},
		"Antigravity IDE/GPUCache": {"Antigravity IDE", "Electron"}, "Antigravity IDE/DawnGraphiteCache": {"Antigravity IDE", "Electron"}, "Antigravity IDE/DawnWebGPUCache": {"Antigravity IDE", "Electron"},
		"VSCodium/Cache": {"VSCodium", "Electron"}, "VSCodium/CachedData": {"VSCodium", "Electron"},
		"VSCodium/CachedExtensionVSIXs": {"VSCodium", "Electron"}, "VSCodium/logs": {"VSCodium", "Electron"},
	} {
		if !slices.Equal(appSupportCacheOwners[path], owners) {
			t.Fatalf("unexpected owners for %s: %v", path, appSupportCacheOwners[path])
		}
		r := rule{ID: "test.cache", Name: "应用缓存", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"app_support_cache", path}, Category: "应用缓存", Reason: "可再生成", Processes: owners}
		if appSupportLogPath(path) {
			r.Category, r.Idle, r.MinAgeDays = "日志文件", true, 7
		}
		data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Load(data); err != nil {
			t.Fatalf("known leaf rejected: %s: %v", path, err)
		}
	}
	layout := profileLayouts["Code - Insiders/WebStorage"]
	if !slices.Equal(layout.owners, []string{"Code - Insiders", "Electron"}) || !slices.Equal(layout.leaves, []string{"CacheStorage"}) || layout.whole {
		t.Fatalf("unexpected Insiders profile layout: %+v", layout)
	}
	vscodium := profileLayouts["VSCodium/WebStorage"]
	if !slices.Equal(vscodium.owners, []string{"VSCodium", "Electron"}) || !slices.Equal(vscodium.leaves, []string{"CacheStorage"}) || vscodium.whole {
		t.Fatalf("unexpected VSCodium profile layout: %+v", vscodium)
	}
	for _, profile := range []rule{
		{ID: "test.profile", Name: "配置缓存", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"app_support_cache", "Code - Insiders/WebStorage"}, Category: "应用缓存", Reason: "仅整理配置内缓存", Processes: []string{"Code - Insiders", "Electron"}, ProfileCache: true},
		{ID: "test.profile", Name: "配置缓存", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"app_support_cache", "VSCodium/WebStorage"}, Category: "应用缓存", Reason: "仅整理配置内缓存", Processes: []string{"VSCodium", "Electron"}, ProfileCache: true},
	} {
		data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{profile}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Load(data); err != nil {
			t.Fatalf("profile cache rejected: %s: %v", profile.Target.Path, err)
		}
	}
	for _, path := range []string{
		"Antigravity/Local Storage", "Antigravity/Cookies", "Antigravity/IndexedDB", "Antigravity/Session Storage", "Antigravity/User", "Antigravity/Partitions",
		"Antigravity IDE/Local Storage", "Antigravity IDE/Cookies", "Antigravity IDE/IndexedDB", "Antigravity IDE/Session Storage", "Antigravity IDE/User", "Antigravity IDE/Partitions",
		"Trae/IndexedDB", "Trae/User", "Trae CN/IndexedDB", "Trae CN/User", "Code - Insiders/User", "VSCodium/User", "VSCodium/IndexedDB",
		"Antigravity", "Antigravity IDE", "Trae", "Trae CN", "Code - Insiders", "VSCodium", "VSCodium/WebStorage",
	} {
		if appSupportCacheOwners[path] != nil {
			t.Fatalf("unexpected application-support cleanup capability: %s", path)
		}
		r := rule{ID: "test.cache", Name: "应用缓存", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"app_support_cache", path}, Category: "应用缓存", Reason: "可再生成", Processes: []string{"Electron"}, MinAgeDays: 7}
		data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Load(data); err == nil {
			t.Fatalf("sibling path accepted: %s", path)
		}
	}
}

func TestWindsurfKiroAndGitHubDesktopCachesStayOnExactLeaves(t *testing.T) {
	if err := validateProcesses([]string{"GitHub Desktop", "Electron"}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"GitHub Desktop Helper", "GitHub  Desktop"} {
		if err := validateProcesses([]string{name}); err == nil {
			t.Fatalf("unexpected process name accepted: %s", name)
		}
	}
	for path, owners := range map[string][]string{
		"Windsurf/Cache": {"Windsurf", "Electron"}, "Windsurf/CachedData": {"Windsurf", "Electron"},
		"Windsurf/CachedExtensionVSIXs": {"Windsurf", "Electron"}, "Windsurf/Code Cache": {"Windsurf", "Electron"},
		"Windsurf/GPUCache": {"Windsurf", "Electron"}, "Windsurf/DawnGraphiteCache": {"Windsurf", "Electron"},
		"Windsurf/DawnWebGPUCache": {"Windsurf", "Electron"}, "Windsurf/logs": {"Windsurf", "Electron"},
		"Kiro/Cache": {"Kiro", "Electron"}, "Kiro/CachedData": {"Kiro", "Electron"},
		"Kiro/CachedExtensionVSIXs": {"Kiro", "Electron"}, "Kiro/Code Cache": {"Kiro", "Electron"},
		"Kiro/GPUCache": {"Kiro", "Electron"}, "Kiro/DawnGraphiteCache": {"Kiro", "Electron"},
		"Kiro/DawnWebGPUCache": {"Kiro", "Electron"}, "Kiro/logs": {"Kiro", "Electron"},
		"GitHub Desktop/Cache": {"GitHub Desktop", "Electron"}, "GitHub Desktop/Code Cache": {"GitHub Desktop", "Electron"},
		"GitHub Desktop/GPUCache": {"GitHub Desktop", "Electron"}, "GitHub Desktop/DawnGraphiteCache": {"GitHub Desktop", "Electron"},
		"GitHub Desktop/DawnWebGPUCache": {"GitHub Desktop", "Electron"},
	} {
		if !slices.Equal(appSupportCacheOwners[path], owners) {
			t.Fatalf("unexpected owners for %s: %v", path, appSupportCacheOwners[path])
		}
		for _, owner := range owners {
			if owner == "GitHub" {
				t.Fatalf("bare GitHub owner on %s", path)
			}
		}
		r := rule{ID: "test.cache", Name: "应用缓存", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"app_support_cache", path}, Category: "应用缓存", Reason: "可再生成", Processes: owners}
		if strings.HasPrefix(path, "GitHub Desktop/") {
			r.MinAgeDays = 7
		}
		if appSupportLogPath(path) {
			r.Category, r.Idle, r.MinAgeDays = "日志文件", true, 7
		}
		data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Load(data); err != nil {
			t.Fatalf("known leaf rejected: %s: %v", path, err)
		}
	}
	set, err := Builtin()
	if err != nil {
		t.Fatal(err)
	}
	scopes, err := set.Cleanup("/Users/demo", "deep", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range scopes {
		if strings.Contains(scope.Root, "/GitHub Desktop/") && (scope.MinAgeDays < 7 || !slices.Equal(scope.Processes, []string{"GitHub Desktop", "Electron"})) {
			t.Fatalf("GitHub Desktop cache lost its age floor or owners: %+v", scope)
		}
	}
	for _, path := range []string{
		"Windsurf/User", "Windsurf/IndexedDB", "Windsurf", "Windsurf Next/Cache",
		"Kiro/IndexedDB", "Kiro/User", "Kiro",
		"GitHub Desktop/Local Storage", "GitHub Desktop/IndexedDB", "GitHub Desktop/logs", "GitHub Desktop",
		"GitHub Desktop/Session Storage", "GitHub Desktop/Cookies", "GitHub/Cache",
	} {
		if appSupportCacheOwners[path] != nil {
			t.Fatalf("unexpected application-support cleanup capability: %s", path)
		}
		r := rule{ID: "test.cache", Name: "应用缓存", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"app_support_cache", path}, Category: "应用缓存", Reason: "可再生成", Processes: []string{"Electron"}, MinAgeDays: 7}
		data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Load(data); err == nil {
			t.Fatalf("sibling path accepted: %s", path)
		}
	}
}

func TestEditorSupportPathsUseWholeComponents(t *testing.T) {
	var paths []string
	for path := range appSupportCacheOwners {
		paths = append(paths, path)
		if strings.Contains(path, "//") || strings.HasPrefix(path, "/") || strings.HasSuffix(path, "/") {
			t.Fatalf("unclean support path: %s", path)
		}
	}
	for path := range profileLayouts {
		paths = append(paths, path)
	}
	for _, pair := range []struct{ short, long string }{
		{"Trae", "Trae CN"},
		{"Antigravity", "Antigravity IDE"},
		{"Code", "VSCodium"},
		{"Code", "Code - Insiders"},
	} {
		shortPaths, longPaths := 0, 0
		for _, path := range paths {
			root := strings.Split(path, "/")[0]
			switch root {
			case pair.short:
				shortPaths++
				if strings.HasPrefix(path, pair.long) {
					t.Fatalf("%s path entered %s scope: %s", pair.long, pair.short, path)
				}
			case pair.long:
				longPaths++
				if strings.HasPrefix(path, pair.short+"/") {
					t.Fatalf("%s path entered %s scope: %s", pair.short, pair.long, path)
				}
			}
		}
		if shortPaths == 0 || longPaths == 0 {
			t.Fatalf("missing exact scopes for %s and %s", pair.short, pair.long)
		}
	}
}

func TestKnownSpacedEditorNamesStayExact(t *testing.T) {
	for _, name := range []string{"Trae CN", "Antigravity IDE", "GitHub Desktop", "Opera Helper", "Claude Helper", "Microsoft PowerPoint"} {
		if err := validateProcesses([]string{name}); err != nil {
			t.Fatalf("%s rejected: %v", name, err)
		}
	}
	for _, name := range []string{"Trae CN Helper", "Antigravity IDE Extra", "Not An Editor", "Opera Helper Extra"} {
		if err := validateProcesses([]string{name}); err == nil {
			t.Fatalf("unknown spaced process accepted: %s", name)
		}
	}
}

func TestLegcordAndVesktopCacheCapabilitiesStayOnExactLeaves(t *testing.T) {
	for _, path := range []string{
		"legcord", "legcord/Local Storage", "legcord/IndexedDB", "legcord/storage", "legcord/sessionData/Cache",
		"vesktop", "vesktop/sessionData", "vesktop/sessionData/IndexedDB", "vesktop/sessionData/Local Storage",
		"vesktop/sessionData/vencordFiles", "vesktop/vencordFiles", "vesktop/Cache", "vesktop/settings",
		"com.bohemiancoding.sketch3", "com.bohemiancoding.sketch3/cache",
	} {
		if appSupportCacheOwners[path] != nil {
			t.Fatalf("unexpected application-support cleanup capability: %s", path)
		}
		r := rule{ID: "test.cache", Name: "应用缓存", Kind: "cleanup", Modes: []string{"deep"}, Target: target{"app_support_cache", path}, Category: "应用缓存", Reason: "可再生成", Processes: []string{"Electron"}, MinAgeDays: 7}
		data, err := json.Marshal(pack{SchemaVersion: 1, Version: "test.1", Rules: []rule{r}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Load(data); err == nil {
			t.Fatalf("rule outside the known cache leaves was accepted: %s", path)
		}
	}
	for path, owners := range map[string][]string{
		"legcord/Cache": {"Legcord", "Electron"}, "legcord/Code Cache": {"Legcord", "Electron"}, "legcord/GPUCache": {"Legcord", "Electron"},
		"vesktop/sessionData/Cache": {"vesktop", "Electron"}, "vesktop/sessionData/Code Cache": {"vesktop", "Electron"},
	} {
		if !slices.Equal(appSupportCacheOwners[path], owners) {
			t.Fatalf("unexpected owners for %s: %v", path, appSupportCacheOwners[path])
		}
	}
}

func TestCommonAppProfileCapabilities(t *testing.T) {
	var builtinPack pack
	if err := json.Unmarshal(builtin, &builtinPack); err != nil {
		t.Fatal(err)
	}
	for _, r := range builtinPack.Rules {
		if !r.ProfileCache || !profileLayouts[r.Target.Path].whole {
			continue
		}
		for _, edit := range []func(*rule){
			func(r *rule) { r.Processes = []string{"Other"} },
			func(r *rule) { r.Target.Path = strings.Split(r.Target.Path, "/")[0] },
			func(r *rule) { r.MinAgeDays = 0 },
			func(r *rule) { r.ProfileCache = false },
			func(r *rule) { r.Modes = []string{"uninstall"} },
		} {
			changed := r
			edit(&changed)
			if validate(changed) == nil {
				t.Errorf("unsafe profile scope accepted: %+v", changed)
			}
		}
	}
}
