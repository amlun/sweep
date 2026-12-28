package scan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amlun/sweep/internal/rules"
)

func TestMoleAlignedCachesAreFoundWithoutScanningEditorState(t *testing.T) {
	home := testDir(t)
	fixtures := map[string]string{
		".npm/_prebuilds/node-v115/package.node":                                                              "developer.npm-prebuilds",
		".pyenv/cache/Python-3.12.0.tar.xz":                                                                   "developer.pyenv-cache",
		".cache/node/corepack/v1/pnpm.tgz":                                                                    "developer.corepack-cache",
		"Library/Developer/Xcode/Products/Debug/Sample.app/Contents/Info.plist":                               "developer.xcode-products",
		"Library/Developer/Xcode/DocumentationCache/docset/index":                                             "developer.xcode-docs-cache",
		"Library/Developer/Xcode/DocumentationIndex/index.db":                                                 "developer.xcode-docs-index",
		"Library/Developer/CoreSimulator/Caches/runtime/data":                                                 "developer.coresimulator-caches",
		"Library/Application Support/Code/Cache/Cache_Data/index":                                             "app.vscode.cache",
		"Library/Application Support/Code/CachedData/renderer/data.bin":                                       "app.vscode.cached-data",
		"Library/Application Support/Code/CachedExtensionVSIXs/editor.vsix":                                   "app.vscode.extension-downloads",
		"Library/Application Support/Code/Code Cache/js/index":                                                "app.vscode.code-cache",
		"Library/Application Support/Code/GPUCache/data":                                                      "app.vscode.gpu-cache",
		"Library/Application Support/Code/DawnGraphiteCache/data":                                             "app.vscode.dawn-graphite-cache",
		"Library/Application Support/Code/DawnWebGPUCache/data":                                               "app.vscode.dawn-webgpu-cache",
		"Library/Application Support/Code/WebStorage/Profile 1/CacheStorage/index":                            "app.vscode.profile-cache-storage",
		"Library/Application Support/Code/logs/window/exthost.log":                                            "app.vscode.logs",
		"Library/Application Support/Cursor/Cache/Cache_Data/index":                                           "app.cursor.cache",
		"Library/Application Support/Cursor/CachedData/renderer/data.bin":                                     "app.cursor.cached-data",
		"Library/Application Support/Cursor/CachedExtensionVSIXs/editor.vsix":                                 "app.cursor.extension-downloads",
		"Library/Application Support/Cursor/Code Cache/js/index":                                              "app.cursor.code-cache",
		"Library/Application Support/Cursor/GPUCache/data":                                                    "app.cursor.gpu-cache",
		"Library/Application Support/Cursor/DawnGraphiteCache/data":                                           "app.cursor.dawn-graphite-cache",
		"Library/Application Support/Cursor/DawnWebGPUCache/data":                                             "app.cursor.dawn-webgpu-cache",
		"Library/Application Support/Cursor/WebStorage/Default/CacheStorage/index":                            "app.cursor.profile-cache-storage",
		"Library/Application Support/Cursor/logs/window/main.log":                                             "app.cursor.logs",
		"Library/Application Support/CodeBuddy CN/Cache/Cache_Data/index":                                     "app.codebuddy-cn.cache",
		"Library/Application Support/CodeBuddy CN/CachedData/renderer/data.bin":                               "app.codebuddy-cn.cached-data",
		"Library/Application Support/CodeBuddy CN/CachedExtensionVSIXs/editor.vsix":                           "app.codebuddy-cn.extension-downloads",
		"Library/Application Support/CodeBuddy CN/Code Cache/js/index":                                        "app.codebuddy-cn.code-cache",
		"Library/Application Support/CodeBuddy CN/GPUCache/data":                                              "app.codebuddy-cn.gpu-cache",
		"Library/Application Support/CodeBuddy CN/DawnGraphiteCache/data":                                     "app.codebuddy-cn.dawn-graphite-cache",
		"Library/Application Support/CodeBuddy CN/DawnWebGPUCache/data":                                       "app.codebuddy-cn.dawn-webgpu-cache",
		"Library/Application Support/CodeBuddy CN/logs/window/main.log":                                       "app.codebuddy-cn.logs",
		"Library/Application Support/Code - Insiders/Cache/Cache_Data/index":                                  "app.vscode-insiders.cache",
		"Library/Application Support/Code - Insiders/CachedData/renderer/data.bin":                            "app.vscode-insiders.cached-data",
		"Library/Application Support/Code - Insiders/CachedExtensionVSIXs/editor.vsix":                        "app.vscode-insiders.extension-downloads",
		"Library/Application Support/Code - Insiders/Code Cache/js/index":                                     "app.vscode-insiders.code-cache",
		"Library/Application Support/Code - Insiders/GPUCache/data":                                           "app.vscode-insiders.gpu-cache",
		"Library/Application Support/Code - Insiders/DawnGraphiteCache/data":                                  "app.vscode-insiders.dawn-graphite-cache",
		"Library/Application Support/Code - Insiders/DawnWebGPUCache/data":                                    "app.vscode-insiders.dawn-webgpu-cache",
		"Library/Application Support/Code - Insiders/WebStorage/Profile 1/CacheStorage/index":                 "app.vscode-insiders.profile-cache-storage",
		"Library/Application Support/Code - Insiders/logs/window/exthost.log":                                 "app.vscode-insiders.logs",
		"Library/Application Support/Antigravity/Cache/Cache_Data/index":                                      "app.antigravity.cache",
		"Library/Application Support/Antigravity/Code Cache/js/index":                                         "app.antigravity.code-cache",
		"Library/Application Support/Antigravity/GPUCache/data":                                               "app.antigravity.gpu-cache",
		"Library/Application Support/Antigravity/DawnGraphiteCache/data":                                      "app.antigravity.dawn-graphite-cache",
		"Library/Application Support/Antigravity/DawnWebGPUCache/data":                                        "app.antigravity.dawn-webgpu-cache",
		"Library/Application Support/Trae/Cache/Cache_Data/index":                                             "app.trae.cache",
		"Library/Application Support/Trae/CachedData/renderer/data.bin":                                       "app.trae.cached-data",
		"Library/Application Support/Trae/CachedExtensionVSIXs/editor.vsix":                                   "app.trae.extension-downloads",
		"Library/Application Support/Trae/Code Cache/js/index":                                                "app.trae.code-cache",
		"Library/Application Support/Trae/GPUCache/data":                                                      "app.trae.gpu-cache",
		"Library/Application Support/Trae/DawnGraphiteCache/data":                                             "app.trae.dawn-graphite-cache",
		"Library/Application Support/Trae/DawnWebGPUCache/data":                                               "app.trae.dawn-webgpu-cache",
		"Library/Application Support/Trae/logs/window/main.log":                                               "app.trae.logs",
		"Library/Application Support/Windsurf/Cache/Cache_Data/index":                                         "app.windsurf.cache",
		"Library/Application Support/Windsurf/CachedData/renderer/data.bin":                                   "app.windsurf.cached-data",
		"Library/Application Support/Windsurf/CachedExtensionVSIXs/editor.vsix":                               "app.windsurf.extension-downloads",
		"Library/Application Support/Windsurf/Code Cache/js/index":                                            "app.windsurf.code-cache",
		"Library/Application Support/Windsurf/GPUCache/data":                                                  "app.windsurf.gpu-cache",
		"Library/Application Support/Windsurf/DawnGraphiteCache/data":                                         "app.windsurf.dawn-graphite-cache",
		"Library/Application Support/Windsurf/DawnWebGPUCache/data":                                           "app.windsurf.dawn-webgpu-cache",
		"Library/Application Support/Windsurf/logs/window/main.log":                                           "app.windsurf.logs",
		"Library/Application Support/Kiro/Cache/Cache_Data/index":                                             "app.kiro.cache",
		"Library/Application Support/Kiro/CachedData/renderer/data.bin":                                       "app.kiro.cached-data",
		"Library/Application Support/Kiro/CachedExtensionVSIXs/editor.vsix":                                   "app.kiro.extension-downloads",
		"Library/Application Support/Kiro/Code Cache/js/index":                                                "app.kiro.code-cache",
		"Library/Application Support/Kiro/GPUCache/data":                                                      "app.kiro.gpu-cache",
		"Library/Application Support/Kiro/DawnGraphiteCache/data":                                             "app.kiro.dawn-graphite-cache",
		"Library/Application Support/Kiro/DawnWebGPUCache/data":                                               "app.kiro.dawn-webgpu-cache",
		"Library/Application Support/Kiro/logs/window/main.log":                                               "app.kiro.logs",
		"Library/Application Support/GitHub Desktop/Cache/Cache_Data/index":                                   "app.github-desktop.cache",
		"Library/Application Support/GitHub Desktop/Code Cache/js/index":                                      "app.github-desktop.code-cache",
		"Library/Application Support/GitHub Desktop/GPUCache/data":                                            "app.github-desktop.gpu-cache",
		"Library/Application Support/GitHub Desktop/DawnGraphiteCache/data":                                   "app.github-desktop.dawn-graphite-cache",
		"Library/Application Support/GitHub Desktop/DawnWebGPUCache/data":                                     "app.github-desktop.dawn-webgpu-cache",
		"Library/Application Support/Trae CN/Cache/Cache_Data/index":                                          "app.trae-cn.cache",
		"Library/Application Support/Trae CN/CachedData/renderer/data.bin":                                    "app.trae-cn.cached-data",
		"Library/Application Support/Trae CN/CachedExtensionVSIXs/editor.vsix":                                "app.trae-cn.extension-downloads",
		"Library/Application Support/Trae CN/Code Cache/js/index":                                             "app.trae-cn.code-cache",
		"Library/Application Support/Trae CN/GPUCache/data":                                                   "app.trae-cn.gpu-cache",
		"Library/Application Support/Trae CN/DawnGraphiteCache/data":                                          "app.trae-cn.dawn-graphite-cache",
		"Library/Application Support/Trae CN/DawnWebGPUCache/data":                                            "app.trae-cn.dawn-webgpu-cache",
		"Library/Application Support/Trae CN/logs/window/main.log":                                            "app.trae-cn.logs",
		"Library/Application Support/Antigravity IDE/Cache/Cache_Data/index":                                  "app.antigravity-ide.cache",
		"Library/Application Support/Antigravity IDE/Code Cache/js/index":                                     "app.antigravity-ide.code-cache",
		"Library/Application Support/Antigravity IDE/GPUCache/data":                                           "app.antigravity-ide.gpu-cache",
		"Library/Application Support/Antigravity IDE/DawnGraphiteCache/data":                                  "app.antigravity-ide.dawn-graphite-cache",
		"Library/Application Support/Antigravity IDE/DawnWebGPUCache/data":                                    "app.antigravity-ide.dawn-webgpu-cache",
		"Library/Application Support/VSCodium/Cache/Cache_Data/index":                                         "app.vscodium.cache",
		"Library/Application Support/VSCodium/CachedData/renderer/data.bin":                                   "app.vscodium.cached-data",
		"Library/Application Support/VSCodium/CachedExtensionVSIXs/editor.vsix":                               "app.vscodium.extension-downloads",
		"Library/Application Support/VSCodium/Code Cache/js/index":                                            "app.vscodium.code-cache",
		"Library/Application Support/VSCodium/GPUCache/data":                                                  "app.vscodium.gpu-cache",
		"Library/Application Support/VSCodium/DawnGraphiteCache/data":                                         "app.vscodium.dawn-graphite-cache",
		"Library/Application Support/VSCodium/DawnWebGPUCache/data":                                           "app.vscodium.dawn-webgpu-cache",
		"Library/Application Support/VSCodium/WebStorage/Profile 1/CacheStorage/index":                        "app.vscodium.profile-cache-storage",
		"Library/Application Support/VSCodium/logs/window/exthost.log":                                        "app.vscodium.logs",
		"Library/Application Support/Code/WebStorage/Profile 1/Local Storage/leveldb/000001.log":              "durable",
		"Library/Application Support/Code/WebStorage/Profile 1/IndexedDB/https_example/000001.log":            "durable",
		"Library/Application Support/Cursor/WebStorage/Default/Local Storage/leveldb/000001.log":              "durable",
		"Library/Application Support/Code/User/settings.json":                                                 "durable",
		"Library/Application Support/Code/workspaceStorage/workspace/state.vscdb":                             "durable",
		"Library/Application Support/Cursor/User/globalStorage/state.vscdb":                                   "durable",
		"Library/Application Support/Cursor/workspaceStorage/workspace/state.vscdb":                           "durable",
		"Library/Application Support/CodeBuddy CN/User/settings.json":                                         "durable",
		"Library/Application Support/Code - Insiders/User/settings.json":                                      "durable",
		"Library/Application Support/Code - Insiders/WebStorage/Profile 1/Local Storage/leveldb/000001.log":   "durable",
		"Library/Application Support/Code - Insiders/WebStorage/Profile 1/IndexedDB/https_example/000001.log": "durable",
		"Library/Application Support/Antigravity/Local Storage/leveldb/data":                                  "durable",
		"Library/Application Support/Antigravity/IndexedDB/data":                                              "durable",
		"Library/Application Support/Antigravity/Session Storage/data":                                        "durable",
		"Library/Application Support/Antigravity/Cookies":                                                     "durable",
		"Library/Application Support/Antigravity/User/settings.json":                                          "durable",
		"Library/Application Support/Antigravity/Partitions/data":                                             "durable",
		"Library/Application Support/Antigravity IDE/Local Storage/leveldb/data":                              "durable",
		"Library/Application Support/Antigravity IDE/IndexedDB/data":                                          "durable",
		"Library/Application Support/Antigravity IDE/Session Storage/data":                                    "durable",
		"Library/Application Support/Antigravity IDE/Cookies":                                                 "durable",
		"Library/Application Support/Antigravity IDE/User/settings.json":                                      "durable",
		"Library/Application Support/Antigravity IDE/Partitions/data":                                         "durable",
		"Library/Application Support/Trae/IndexedDB/data":                                                     "durable",
		"Library/Application Support/Trae/User/settings.json":                                                 "durable",
		"Library/Application Support/Windsurf/User/settings.json":                                             "durable",
		"Library/Application Support/Windsurf/IndexedDB/data":                                                 "durable",
		"Library/Application Support/Windsurf Next/Cache/Cache_Data/index":                                    "durable",
		"Library/Application Support/Kiro/IndexedDB/data":                                                     "durable",
		"Library/Application Support/Kiro/User/settings.json":                                                 "durable",
		"Library/Application Support/GitHub Desktop/Local Storage/leveldb/data":                               "durable",
		"Library/Application Support/GitHub Desktop/IndexedDB/data":                                           "durable",
		"Library/Application Support/GitHub Desktop/logs/main.log":                                            "durable",
		"Library/Application Support/GitHub Desktop/Cookies":                                                  "durable",
		"Library/Application Support/GitHub/Cache/Cache_Data/index":                                           "durable",
		"Library/Application Support/Trae CN/IndexedDB/data":                                                  "durable",
		"Library/Application Support/Trae CN/User/settings.json":                                              "durable",
		"Library/Application Support/VSCodium/User/settings.json":                                             "durable",
		"Library/Application Support/VSCodium/workspaceStorage/workspace/state.vscdb":                         "durable",
		"Library/Developer/CoreSimulator/Devices/AAAA/data/data.db":                                           "durable",
		"Library/Developer/Xcode/Archives/App.xcarchive/Info.plist":                                           "durable",
		"Library/Application Support/VSCodium/WebStorage/Profile 1/Local Storage/leveldb/000001.log":          "durable",
		"Library/Application Support/VSCodium/WebStorage/Profile 1/IndexedDB/https_example/000001.log":        "durable",
	}
	for _, app := range []struct{ id, path string }{{"discord", "discord"}, {"slack", "Slack"}, {"teams", "Microsoft/Teams"}} {
		for _, leaf := range []struct{ id, path string }{{"cache", "Cache/Cache_Data/index"}, {"code-cache", "Code Cache/js/index"}, {"gpucache", "GPUCache/data"}, {"dawn-graphite-cache", "DawnGraphiteCache/data"}, {"dawn-webgpu-cache", "DawnWebGPUCache/data"}} {
			fixtures["Library/Application Support/"+app.path+"/"+leaf.path] = "app." + app.id + "." + leaf.id
		}
		for _, leaf := range []string{"Cookies", "Local Storage/leveldb/data", "IndexedDB/data", "Service Worker/CacheStorage/data"} {
			fixtures["Library/Application Support/"+app.path+"/"+leaf] = "durable"
		}
	}
	for _, leaf := range []struct{ id, path string }{{"cache", "Cache/Cache_Data/index"}, {"code-cache", "Code Cache/js/index"}, {"gpu-cache", "GPUCache/data"}} {
		fixtures["Library/Application Support/obsidian/"+leaf.path] = "app.obsidian." + leaf.id
	}
	for _, leaf := range []string{"Cookies", "Local Storage/db", "IndexedDB/db", "Service Worker/ScriptCache/data", "vault/note.md"} {
		fixtures["Library/Application Support/obsidian/"+leaf] = "durable"
	}
	fixtures["Library/Application Support/Microsoft/Teams/Application Cache/data"] = "app.teams.application-cache"
	fixtures["Library/Application Support/Microsoft/Teams/tmp/data"] = "durable"
	fixtures["Library/Application Support/Microsoft/Teams/logs/main.log"] = "app.teams.logs"
	fixtures["Library/Application Support/iDingTalk/log/main.log"] = "app.dingtalk.log"
	fixtures["Library/Application Support/iDingTalk/holmeslogs/main.log"] = "app.dingtalk.holmeslogs"
	for _, leaf := range []struct{ id, path string }{{"cache", "Cache/Cache_Data/index"}, {"code-cache", "Code Cache/js/index"}, {"gpucache", "GPUCache/data"}} {
		fixtures["Library/Application Support/legcord/"+leaf.path] = "app.legcord." + leaf.id
	}
	for _, leaf := range []string{"Cookies", "Local Storage/leveldb/data", "IndexedDB/data", "storage/settings.json", "themes/theme.css", "plugins/plugin.js", "userAssets/asset.png", "Service Worker/CacheStorage/data"} {
		fixtures["Library/Application Support/legcord/"+leaf] = "durable"
	}
	for _, leaf := range []struct{ id, path string }{{"cache", "Cache/Cache_Data/index"}, {"code-cache", "Code Cache/js/index"}} {
		fixtures["Library/Application Support/vesktop/sessionData/"+leaf.path] = "app.vesktop." + leaf.id
	}
	for _, leaf := range []string{"sessionData/Cookies", "sessionData/Local Storage/leveldb/data", "sessionData/IndexedDB/data", "sessionData/vencordFiles/vencordDesktopMain.js", "sessionData/GPUCache/data", "vencordFiles/data", "settings/settings.json", "themes/theme.css", "Cache/data"} {
		fixtures["Library/Application Support/vesktop/"+leaf] = "durable"
	}
	for rel := range fixtures {
		writeFile(t, filepath.Join(home, rel), "fixture")
	}
	obsidianSW := filepath.Join(home, "Library/Application Support/obsidian/Service Worker/CacheStorage/abcd1234")
	writeFile(t, filepath.Join(obsidianSW, "index.txt"), "https://example.com/\n")
	writeFile(t, filepath.Join(obsidianSW, "cache-uuid/index"), "cache")
	fixtures["Library/Application Support/obsidian/Service Worker/CacheStorage/abcd1234/cache-uuid/index"] = "app.obsidian.cache-storage"
	outside := testDir(t)
	writeFile(t, filepath.Join(outside, "index"), "outside cache")
	if err := os.MkdirAll(filepath.Join(home, "Library/Application Support/Code/WebStorage"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, "Library/Application Support/Code/WebStorage/LinkedProfile")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "Library/Application Support/Cursor/WebStorage/LinkedProfile"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, "Library/Application Support/Cursor/WebStorage/LinkedProfile/CacheStorage")); err != nil {
		t.Fatal(err)
	}
	ageTree(t, home)
	closedFiles := func(context.Context, string) (bool, bool, error) { return false, true, nil }
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedFiles, RunningBundles: closedBrowserBundles}, nil)
	found := make(map[string]bool)
	for _, entry := range r.Entries {
		if entry.Removable {
			found[entry.RuleID] = true
		}
		if entry.Removable {
			for path, id := range fixtures {
				if id == "durable" && (entry.Path == filepath.Join(home, path) || strings.HasPrefix(filepath.Join(home, path), entry.Path+string(filepath.Separator))) {
					t.Fatalf("durable state entered cleanup: %+v", entry)
				}
			}
		}
		for _, durable := range []string{"/Code/User/", "/Code/workspaceStorage/", "/Cursor/User/", "/Cursor/workspaceStorage/", "/CodeBuddy CN/User/", "/Code - Insiders/User/", "/VSCodium/User/", "/VSCodium/workspaceStorage/", "/Antigravity/Local Storage/", "/Antigravity/IndexedDB/", "/Antigravity/Session Storage/", "/Antigravity/User/", "/Antigravity/Partitions/", "/Antigravity IDE/Local Storage/", "/Antigravity IDE/IndexedDB/", "/Antigravity IDE/Session Storage/", "/Antigravity IDE/Cookies", "/Antigravity IDE/User/", "/Antigravity IDE/Partitions/", "/Trae/IndexedDB/", "/Trae/User/", "/Trae CN/IndexedDB/", "/Trae CN/User/", "/Windsurf/User/", "/Windsurf/IndexedDB/", "/Windsurf Next/", "/Kiro/IndexedDB/", "/Kiro/User/", "/GitHub Desktop/Local Storage/", "/GitHub Desktop/IndexedDB/", "/GitHub Desktop/logs/", "/GitHub Desktop/Cookies", "/GitHub/Cache/", "/WebStorage/LinkedProfile/", "/WebStorage/Profile 1/Local Storage/", "/WebStorage/Profile 1/IndexedDB/", "/WebStorage/Default/Local Storage/"} {
			if strings.Contains(entry.Path, durable) {
				t.Fatalf("durable editor state entered cleanup results: %+v", entry)
			}
		}
	}
	for _, ruleID := range fixtures {
		if ruleID != "durable" && !found[ruleID] {
			t.Errorf("Mole-aligned cache %s was not found: %+v", ruleID, r.Entries)
		}
	}
	if r.Skipped != 0 {
		t.Fatalf("unexpected incomplete cache scan: %+v", r)
	}
}

func TestProfileCacheRevalidationRequiresExactCacheStorageDirectory(t *testing.T) {
	home := testDir(t)
	root := filepath.Join(home, "Library/Application Support/Code/WebStorage")
	profile := filepath.Join(root, "Profile 1")
	cache := filepath.Join(profile, "CacheStorage")
	writeFile(t, filepath.Join(cache, "index"), "cache")
	writeFile(t, filepath.Join(cache, "nested/CacheStorage/index"), "nested cache")
	writeFile(t, filepath.Join(profile, "Local Storage/leveldb/000001.log"), "persistent")
	for _, test := range []struct {
		path  string
		valid bool
	}{
		{cache, true},
		{filepath.Join(cache, "nested/CacheStorage"), true},
		{filepath.Join(profile, "Local Storage"), false},
		{filepath.Join(profile, "Local Storage/CacheStorage"), false},
	} {
		if err := validateProfileCachePath(rules.Cleanup{Root: root, ProfileLeaves: []string{"CacheStorage"}}, test.path); (err == nil) != test.valid {
			t.Fatalf("unexpected validation for %s: %v", test.path, err)
		}
	}
}

func TestProfileCacheOwnerIsRecheckedBeforeRecycle(t *testing.T) {
	set, err := rules.Load([]byte(`{"schemaVersion":1,"version":"test.profile-cache","rules":[{"id":"app.vscode.profile-cache-storage","name":"VS Code 配置缓存","kind":"cleanup","modes":["deep"],"target":{"base":"app_support_cache","path":"Code/WebStorage"},"category":"应用缓存","reason":"仅整理配置内缓存","processes":["Code","Electron"],"profileCache":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	home := testDir(t)
	cache := filepath.Join(home, "Library/Application Support/Code/WebStorage/Profile 1/CacheStorage")
	writeFile(t, filepath.Join(cache, "index"), "cache")
	ageTree(t, cache)
	calls := 0
	probe := func(context.Context, []string) (bool, bool, error) {
		calls++
		return calls > 1, true, nil
	}
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Rules: set, Process: probe}, nil)
	if len(r.Entries) != 1 || !r.Entries[0].Removable || calls != 1 {
		t.Fatalf("expected an idle profile cache candidate before the owner starts: calls=%d result=%+v", calls, r)
	}
	report := Recycle(context.Background(), r.Entries, func(string) error {
		t.Fatal("profile cache was recycled after its owner started")
		return nil
	})
	if report.Moved != 0 || len(report.Failed) != 1 || calls != 2 {
		t.Fatalf("profile-cache owner state was not refreshed: calls=%d report=%+v", calls, report)
	}
}

func TestEditorCacheOwnerIsRecheckedBeforeRecycle(t *testing.T) {
	set, err := rules.Load([]byte(`{"schemaVersion":1,"version":"test.editor-cache","rules":[{"id":"app.vscode.cache","name":"VS Code 缓存","kind":"cleanup","modes":["deep"],"target":{"base":"app_support_cache","path":"Code/Cache"},"category":"应用缓存","reason":"可重新生成的编辑器缓存","processes":["Code","Electron"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	home := testDir(t)
	cache := filepath.Join(home, "Library/Application Support/Code/Cache/Cache_Data")
	writeFile(t, filepath.Join(cache, "index"), "cache")
	ageTree(t, cache)
	calls := 0
	probe := func(context.Context, []string) (bool, bool, error) {
		calls++
		return calls > 1, true, nil
	}
	r := Run(context.Background(), Options{Mode: Deep, Home: home, Rules: set, Process: probe, OpenFile: closedBrowserFiles}, nil)
	if len(r.Entries) != 1 || !r.Entries[0].Removable || calls != 1 {
		t.Fatalf("expected an idle editor cache candidate before the owner starts: calls=%d result=%+v", calls, r)
	}
	report := Recycle(context.Background(), r.Entries, func(string) error {
		t.Fatal("cache was recycled after its owner started")
		return nil
	})
	if report.Moved != 0 || len(report.Failed) != 1 || calls != 2 {
		t.Fatalf("owner state was not refreshed at the recycle boundary: calls=%d report=%+v", calls, report)
	}
}

func TestCommonAppProfileLeaves(t *testing.T) {
	home := testDir(t)
	support := filepath.Join(home, "Library/Application Support")
	want := map[string]bool{}
	for root, leaves := range map[string][]string{
		"Postman/Partitions/work":        {"Cache", "Code Cache"},
		"Postman/Partitions/personal":    {"Cache", "Code Cache"},
		"Notion/Partitions/work":         {"Cache", "Code Cache", "Service Worker/CacheStorage"},
		"Figma/DesktopProfile/v43":       {"Cache", "Code Cache", "GPUCache", "DawnGraphiteCache", "DawnWebGPUCache"},
		"LarkShell/aha/users/a":          {"profile_explorer/Service Worker/CacheStorage"},
		"LarkInternational/aha/users/b":  {"profile_explorer/Service Worker/CacheStorage"},
		"LarkShell/iron/users/c":         {"profile_main/Service Worker/CacheStorage"},
		"LarkInternational/iron/users/d": {"profile_main/Service Worker/CacheStorage"},
	} {
		for _, leaf := range leaves {
			path := filepath.Join(support, root, leaf)
			want[path] = true
			writeFile(t, filepath.Join(path, "index"), "cache")
		}
		for _, other := range []string{"Service Worker/ScriptCache", "Service Worker/Database", "Cookies", "Local Storage", "IndexedDB", "extra/Cache"} {
			writeFile(t, filepath.Join(support, root, other, "data"), "keep")
		}
	}
	for _, other := range []string{"Figma/DesktopProfile/vault/Cache", "Figma/DesktopProfile/v43/Service Worker/CacheStorage", "Notion/Partitions/work/GPUCache", "LarkShell/aha/users/a/profile_main/Service Worker/CacheStorage", "LarkInternational/iron/users/d/profile_explorer/Service Worker/CacheStorage", "Notion/Partitions/protected/Cache", "Notion/Partitions/fresh/Cache"} {
		writeFile(t, filepath.Join(support, other, "index"), "keep")
	}
	partitions := filepath.Join(support, "Postman/Partitions")
	for _, other := range []string{"Service Worker/CacheStorage", "databases", "GPUCache"} {
		writeFile(t, filepath.Join(partitions, "work", other, "index"), "keep")
	}
	ageTree(t, home)
	for link, target := range map[string]string{"linked": "work", "personal-link/Cache": "work/Cache"} {
		path := filepath.Join(partitions, link)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(partitions, target), path); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(support, "Notion/Partitions/fresh/Cache/new"), "fresh")
	if err := os.Symlink(filepath.Join(support, "Notion/Partitions/work/Service Worker"), filepath.Join(support, "Notion/Partitions/fresh/Service Worker")); err != nil {
		t.Fatal(err)
	}
	opts := Options{Mode: Deep, Home: home, Process: idleOwners, OpenFile: closedBrowserFiles, ProtectedPaths: []string{filepath.Join(support, "Notion/Partitions/protected/Cache/index")}}
	result := Run(context.Background(), opts, nil)
	fresh := filepath.Join(support, "Notion/Partitions/fresh/Cache")
	for _, e := range result.Entries {
		if e.Path == fresh {
			if e.Removable || !e.PolicyKept() {
				t.Fatalf("fresh profile cache was not held: %+v", e)
			}
			continue
		}
		if !want[e.Path] || !e.Directory || !e.policy.idle || !e.Removable && !e.PolicyKept() {
			t.Fatalf("unexpected candidate: %+v", e)
		}
		if validateProfileCachePath(e.policy.scope, filepath.Join(e.Path, "index")) == nil {
			t.Fatal("cache fragment accepted")
		}
		delete(want, e.Path)
	}
	if len(want) != 0 {
		t.Fatalf("missing caches: %v", want)
	}
	var selected []Entry
	for _, e := range result.Entries {
		if e.Removable {
			selected = append(selected, e)
		}
	}
	report := Recycle(context.Background(), selected, func(string) error { return nil })
	if report.Moved != len(selected) {
		t.Fatalf("revalidation failed: %+v", report)
	}
}

func TestCommonAppProfileHolds(t *testing.T) {
	for _, app := range []string{"Notion", "Postman"} {
		t.Run(app, func(t *testing.T) { testCommonAppProfileHolds(t, app) })
	}
}

func testCommonAppProfileHolds(t *testing.T, app string) {
	home := testDir(t)
	path := filepath.Join(home, "Library/Application Support", app, "Partitions/work/Cache")
	writeFile(t, filepath.Join(path, "index"), "cache")
	ageTree(t, home)
	running, known, busy := false, true, false
	opts := Options{Mode: Deep, Home: home, Process: func(context.Context, []string) (bool, bool, error) { return running, known, nil }, OpenFile: func(context.Context, string) (bool, bool, error) { return busy, true, nil }}
	ctx := context.Background()
	result := Run(ctx, opts, nil)
	if len(result.Entries) != 1 {
		t.Fatalf("missing candidate: %+v", result)
	}
	for _, state := range []string{"running", "unknown", "busy", "changed"} {
		running, known, busy = state == "running", state != "unknown", state == "busy"
		if state == "changed" {
			writeFile(t, filepath.Join(path, "new"), "new")
		}
		got := Run(ctx, opts, nil)
		if len(got.Entries) != 1 || got.Entries[0].Removable {
			t.Fatalf("%s offered: %+v", state, got)
		}
		if (state == "running" || state == "unknown" || state == "changed") != got.Entries[0].PolicyKept() {
			t.Fatalf("%s hold mismatch: %+v", state, got)
		}
		report := Recycle(ctx, result.Entries, func(string) error { t.Fatalf("recycled while %s", state); return nil })
		if len(report.Failed) != 1 {
			t.Fatalf("%s: %+v", state, report)
		}
	}
}
