// Package rules loads declarative cleanup knowledge within fixed engine capabilities.
package rules

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const maxPackBytes = 256 << 10

//go:embed builtin.json
var builtin []byte

var loadBuiltin = sync.OnceValues(func() (*Set, error) { return Load(builtin) })

// Builtin returns the immutable rule set shipped with the application.
func Builtin() (*Set, error) { return loadBuiltin() }

type target struct {
	Base string `json:"base"`
	Path string `json:"path"`
}

type rule struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Kind         string   `json:"kind"`
	Modes        []string `json:"modes"`
	Target       target   `json:"target"`
	Category     string   `json:"category,omitempty"`
	Reason       string   `json:"reason"`
	BundleIDs    []string `json:"bundleIDs,omitempty"`
	MinAgeDays   int      `json:"minAgeDays,omitempty"`
	Extensions   []string `json:"extensions,omitempty"`
	Personal     bool     `json:"personal,omitempty"`
	Processes    []string `json:"processes,omitempty"`
	Obsolete     bool     `json:"obsoleteExtensions,omitempty"`
	Idle         bool     `json:"idleFile,omitempty"`
	ProfileCache bool     `json:"profileCache,omitempty"`
	Installers   bool     `json:"installerFiles,omitempty"`

	Artifact         string     `json:"artifact,omitempty"`
	Markers          [][]string `json:"markers,omitempty"`
	MarkerInAncestor bool       `json:"markerInAncestor,omitempty"`
	Contains         []string   `json:"contains,omitempty"`
	Activity         []string   `json:"activity,omitempty"`
	GitIgnored       bool       `json:"gitignored,omitempty"`
}

type pack struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       string `json:"version"`
	Rules         []rule `json:"rules"`
}

// Set has no mutable exported fields; callers receive resolved value copies.
type Set struct{ pack pack }

func (s *Set) Version() string { return s.pack.Version }

type capability struct {
	path               string
	cleanup, uninstall bool
	personal           bool
}

// ProjectCategory groups build artifacts found under user project roots.
const ProjectCategory = "构建产物"

var bases = map[string]capability{
	"user_caches":           {"Library/Caches", true, true, false},
	"user_logs":             {"Library/Logs", true, true, false},
	"diagnostic_reports":    {"Library/Logs/DiagnosticReports", true, false, false},
	"library_reports":       {"Library/DiagnosticReports", true, false, false},
	"sandbox_caches":        {"Library/Containers", true, false, false},
	"group_container_cache": {"Library/Group Containers", true, false, false},
	"container_cache":       {"Library/Containers", true, false, false},
	"browser_cache":         {"Library", true, false, false},
	"derived_data":          {"Library/Developer/Xcode/DerivedData", true, false, false},
	"developer_cache":       {".cache", true, false, false},
	"npm":                   {".npm", true, false, false},
	"downloads":             {"Downloads", true, false, false},
	"desktop":               {"Desktop", true, false, false},
	"pyenv_cache":           {".pyenv/cache", true, false, false},
	"gradle_caches":         {".gradle/caches", true, false, false},
	"cargo_registry_cache":  {".cargo/registry/cache", true, false, false},
	"bun_install_cache":     {".bun/install/cache", true, false, false},
	"xcode_products":        {"Library/Developer/Xcode/Products", true, false, false},
	"xcode_docs_cache":      {"Library/Developer/Xcode/DocumentationCache", true, false, false},
	"xcode_docs_index":      {"Library/Developer/Xcode/DocumentationIndex", true, false, false},
	"coresimulator_caches":  {"Library/Developer/CoreSimulator/Caches", true, false, false},
	"app_support_cache":     {"Library/Application Support", true, false, false},
	"crash_reporter":        {"Library/Application Support/CrashReporter", true, false, false},
	"vscode_extensions":     {".vscode/extensions", true, false, false},
	"cursor_extensions":     {".cursor/extensions", true, false, false},
	"cookies":               {"Library/Cookies", false, true, true},
	"webkit_content":        {"Library/WebKit/com.apple.WebKit.WebContent", false, true, true},
	"file_provider":         {"Library/Application Support/FileProvider", false, true, true},
	"preferences":           {"Library/Preferences", false, true, true},
	"saved_state":           {"Library/Saved Application State", false, true, false},
	"http_storage":          {"Library/HTTPStorages", false, true, false},
	"application_support":   {"Library/Application Support", false, true, true},
	"containers":            {"Library/Containers", false, true, true},
	"application_scripts":   {"Library/Application Scripts", false, true, true},
	"group_containers":      {"Library/Group Containers", false, true, true},
	"webkit":                {"Library/WebKit", false, true, true},
	"project_roots":         {"", true, false, false},
}

// Application Support contains settings, sessions and extension data alongside
// caches. Only these exact application-owned cache leaves may enter cleanup rules.
var appSupportCacheOwners = map[string][]string{
	"obsidian/Cache":                       {"Obsidian", "Electron"},
	"obsidian/Code Cache":                  {"Obsidian", "Electron"},
	"obsidian/GPUCache":                    {"Obsidian", "Electron"},
	"obsidian/Service Worker/CacheStorage": {"Obsidian", "Electron"},
	"Microsoft/Teams/Application Cache":    {"Microsoft Teams", "Teams", "Electron"},
	"discord/Cache":                        {"Discord", "Electron"},
	"discord/Code Cache":                   {"Discord", "Electron"},
	"discord/GPUCache":                     {"Discord", "Electron"},
	"discord/DawnGraphiteCache":            {"Discord", "Electron"},
	"discord/DawnWebGPUCache":              {"Discord", "Electron"},
	"Slack/Cache":                          {"Slack", "Electron"},
	"Slack/Code Cache":                     {"Slack", "Electron"},
	"Slack/GPUCache":                       {"Slack", "Electron"},
	"Slack/DawnGraphiteCache":              {"Slack", "Electron"},
	"Slack/DawnWebGPUCache":                {"Slack", "Electron"},
	"Microsoft/Teams/Cache":                {"Microsoft Teams", "Teams", "Electron"},
	"Microsoft/Teams/Code Cache":           {"Microsoft Teams", "Teams", "Electron"},
	"Microsoft/Teams/GPUCache":             {"Microsoft Teams", "Teams", "Electron"},
	"Microsoft/Teams/DawnGraphiteCache":    {"Microsoft Teams", "Teams", "Electron"},
	"Microsoft/Teams/DawnWebGPUCache":      {"Microsoft Teams", "Teams", "Electron"},
	"Claude/Cache":                         {"Claude", "Claude Helper", "Electron"},
	"Claude/Code Cache":                    {"Claude", "Claude Helper", "Electron"},
	"Claude/GPUCache":                      {"Claude", "Claude Helper", "Electron"},
	"Claude/DawnGraphiteCache":             {"Claude", "Claude Helper", "Electron"},
	"Claude/DawnWebGPUCache":               {"Claude", "Claude Helper", "Electron"},
	"Claude/logs":                          {"Claude", "Claude Helper", "Electron"},
	"Steam/appcache":                       {"Steam", "steam_osx", "steamwebhelper", "Steam Helper"},
	"Steam/depotcache":                     {"Steam", "steam_osx", "steamwebhelper", "Steam Helper"},
	"Steam/htmlcache":                      {"Steam", "steam_osx", "steamwebhelper", "Steam Helper"},
	"Steam/config/htmlcache":               {"Steam", "steam_osx", "steamwebhelper", "Steam Helper"},
	"Steam/steamapps/shadercache":          {"Steam", "steam_osx", "steamwebhelper", "Steam Helper"},
	"Steam/logs":                           {"Steam", "steam_osx", "steamwebhelper", "Steam Helper"},
	"Microsoft/Teams/logs":                 {"Microsoft Teams", "Teams", "Electron"},
	"iDingTalk/log":                        {"DingTalk"},
	"iDingTalk/holmeslogs":                 {"DingTalk"},
	"legcord/Cache":                        {"Legcord", "Electron"},
	"legcord/Code Cache":                   {"Legcord", "Electron"},
	"legcord/GPUCache":                     {"Legcord", "Electron"},
	"vesktop/sessionData/Cache":            {"vesktop", "Electron"},
	"vesktop/sessionData/Code Cache":       {"vesktop", "Electron"},
	"LarkShell/Cache":                      {"Feishu", "Lark"},
	"LarkShell/Code Cache":                 {"Feishu", "Lark"},
	"LarkShell/GPUCache":                   {"Feishu", "Lark"},
	"LarkShell/DawnGraphiteCache":          {"Feishu", "Lark"},
	"LarkShell/DawnWebGPUCache":            {"Feishu", "Lark"},
	"LarkInternational/Cache":              {"Feishu", "Lark"},
	"LarkInternational/Code Cache":         {"Feishu", "Lark"},
	"LarkInternational/GPUCache":           {"Feishu", "Lark"},
	"LarkInternational/DawnGraphiteCache":  {"Feishu", "Lark"},
	"LarkInternational/DawnWebGPUCache":    {"Feishu", "Lark"},

	"Code/Cache":                           {"Code", "Electron"},
	"Code/CachedData":                      {"Code", "Electron"},
	"Code/CachedExtensionVSIXs":            {"Code", "Electron"},
	"Code/Code Cache":                      {"Code", "Electron"},
	"Code/GPUCache":                        {"Code", "Electron"},
	"Code/DawnGraphiteCache":               {"Code", "Electron"},
	"Code/DawnWebGPUCache":                 {"Code", "Electron"},
	"Code/logs":                            {"Code", "Electron"},
	"Cursor/molten/compile-cache":          {"Cursor", "Electron"},
	"Cursor/Cache":                         {"Cursor", "Electron"},
	"Cursor/CachedData":                    {"Cursor", "Electron"},
	"Cursor/CachedExtensionVSIXs":          {"Cursor", "Electron"},
	"Cursor/Code Cache":                    {"Cursor", "Electron"},
	"Cursor/GPUCache":                      {"Cursor", "Electron"},
	"Cursor/DawnGraphiteCache":             {"Cursor", "Electron"},
	"Cursor/DawnWebGPUCache":               {"Cursor", "Electron"},
	"Cursor/logs":                          {"Cursor", "Electron"},
	"CodeBuddy CN/Cache":                   {"CodeBuddy", "Electron"},
	"CodeBuddy CN/CachedData":              {"CodeBuddy", "Electron"},
	"CodeBuddy CN/CachedExtensionVSIXs":    {"CodeBuddy", "Electron"},
	"CodeBuddy CN/Code Cache":              {"CodeBuddy", "Electron"},
	"CodeBuddy CN/GPUCache":                {"CodeBuddy", "Electron"},
	"CodeBuddy CN/DawnGraphiteCache":       {"CodeBuddy", "Electron"},
	"CodeBuddy CN/DawnWebGPUCache":         {"CodeBuddy", "Electron"},
	"CodeBuddy CN/logs":                    {"CodeBuddy", "Electron"},
	"Code - Insiders/Cache":                {"Code - Insiders", "Electron"},
	"Code - Insiders/CachedData":           {"Code - Insiders", "Electron"},
	"Code - Insiders/CachedExtensionVSIXs": {"Code - Insiders", "Electron"},
	"Code - Insiders/Code Cache":           {"Code - Insiders", "Electron"},
	"Code - Insiders/GPUCache":             {"Code - Insiders", "Electron"},
	"Code - Insiders/DawnGraphiteCache":    {"Code - Insiders", "Electron"},
	"Code - Insiders/DawnWebGPUCache":      {"Code - Insiders", "Electron"},
	"Code - Insiders/logs":                 {"Code - Insiders", "Electron"},
	"VSCodium/Cache":                       {"VSCodium", "Electron"},
	"VSCodium/CachedData":                  {"VSCodium", "Electron"},
	"VSCodium/CachedExtensionVSIXs":        {"VSCodium", "Electron"},
	"VSCodium/Code Cache":                  {"VSCodium", "Electron"},
	"VSCodium/GPUCache":                    {"VSCodium", "Electron"},
	"VSCodium/DawnGraphiteCache":           {"VSCodium", "Electron"},
	"VSCodium/DawnWebGPUCache":             {"VSCodium", "Electron"},
	"VSCodium/logs":                        {"VSCodium", "Electron"},
	"Antigravity/Cache":                    {"Antigravity", "Electron"},
	"Antigravity/Code Cache":               {"Antigravity", "Electron"},
	"Antigravity/GPUCache":                 {"Antigravity", "Electron"},
	"Antigravity/DawnGraphiteCache":        {"Antigravity", "Electron"},
	"Antigravity/DawnWebGPUCache":          {"Antigravity", "Electron"},
	"Antigravity IDE/Cache":                {"Antigravity IDE", "Electron"},
	"Antigravity IDE/Code Cache":           {"Antigravity IDE", "Electron"},
	"Antigravity IDE/GPUCache":             {"Antigravity IDE", "Electron"},
	"Antigravity IDE/DawnGraphiteCache":    {"Antigravity IDE", "Electron"},
	"Antigravity IDE/DawnWebGPUCache":      {"Antigravity IDE", "Electron"},
	"Trae/Cache":                           {"Trae", "Electron"},
	"Trae/CachedData":                      {"Trae", "Electron"},
	"Trae/CachedExtensionVSIXs":            {"Trae", "Electron"},
	"Trae/Code Cache":                      {"Trae", "Electron"},
	"Trae/GPUCache":                        {"Trae", "Electron"},
	"Trae/DawnGraphiteCache":               {"Trae", "Electron"},
	"Trae/DawnWebGPUCache":                 {"Trae", "Electron"},
	"Trae/logs":                            {"Trae", "Electron"},
	"Windsurf/Cache":                       {"Windsurf", "Electron"},
	"Windsurf/CachedData":                  {"Windsurf", "Electron"},
	"Windsurf/CachedExtensionVSIXs":        {"Windsurf", "Electron"},
	"Windsurf/Code Cache":                  {"Windsurf", "Electron"},
	"Windsurf/GPUCache":                    {"Windsurf", "Electron"},
	"Windsurf/DawnGraphiteCache":           {"Windsurf", "Electron"},
	"Windsurf/DawnWebGPUCache":             {"Windsurf", "Electron"},
	"Windsurf/logs":                        {"Windsurf", "Electron"},
	"Kiro/Cache":                           {"Kiro", "Electron"},
	"Kiro/CachedData":                      {"Kiro", "Electron"},
	"Kiro/CachedExtensionVSIXs":            {"Kiro", "Electron"},
	"Kiro/Code Cache":                      {"Kiro", "Electron"},
	"Kiro/GPUCache":                        {"Kiro", "Electron"},
	"Kiro/DawnGraphiteCache":               {"Kiro", "Electron"},
	"Kiro/DawnWebGPUCache":                 {"Kiro", "Electron"},
	"Kiro/logs":                            {"Kiro", "Electron"},
	"GitHub Desktop/Cache":                 {"GitHub Desktop", "Electron"},
	"GitHub Desktop/Code Cache":            {"GitHub Desktop", "Electron"},
	"GitHub Desktop/GPUCache":              {"GitHub Desktop", "Electron"},
	"GitHub Desktop/DawnGraphiteCache":     {"GitHub Desktop", "Electron"},
	"GitHub Desktop/DawnWebGPUCache":       {"GitHub Desktop", "Electron"},
	"Trae CN/Cache":                        {"Trae CN", "Electron"},
	"Trae CN/CachedData":                   {"Trae CN", "Electron"},
	"Trae CN/CachedExtensionVSIXs":         {"Trae CN", "Electron"},
	"Trae CN/Code Cache":                   {"Trae CN", "Electron"},
	"Trae CN/GPUCache":                     {"Trae CN", "Electron"},
	"Trae CN/DawnGraphiteCache":            {"Trae CN", "Electron"},
	"Trae CN/DawnWebGPUCache":              {"Trae CN", "Electron"},
	"Trae CN/logs":                         {"Trae CN", "Electron"},
}

// Rule packages can select a profile root, but cannot supply leaf paths.
type profileLayout struct {
	owners, leaves []string
	whole          bool
}

var profileLayouts = map[string]profileLayout{
	"Code/WebStorage":              {[]string{"Code", "Electron"}, []string{"CacheStorage"}, false},
	"Code - Insiders/WebStorage":   {[]string{"Code - Insiders", "Electron"}, []string{"CacheStorage"}, false},
	"VSCodium/WebStorage":          {[]string{"VSCodium", "Electron"}, []string{"CacheStorage"}, false},
	"Cursor/WebStorage":            {[]string{"Cursor", "Electron"}, []string{"CacheStorage"}, false},
	"Figma/DesktopProfile":         {[]string{"Figma", "Electron"}, []string{"Cache", "Code Cache", "GPUCache", "DawnGraphiteCache", "DawnWebGPUCache"}, true},
	"Notion/Partitions":            {[]string{"Notion", "Electron"}, []string{"Cache", "Code Cache", "Service Worker/CacheStorage"}, true},
	"Postman/Partitions":           {[]string{"Postman", "Electron"}, []string{"Cache", "Code Cache"}, true},
	"LarkShell/aha/users":          {[]string{"Feishu", "Lark"}, []string{"profile_explorer/Service Worker/CacheStorage"}, true},
	"LarkShell/iron/users":         {[]string{"Feishu", "Lark"}, []string{"profile_main/Service Worker/CacheStorage"}, true},
	"LarkInternational/aha/users":  {[]string{"Feishu", "Lark"}, []string{"profile_explorer/Service Worker/CacheStorage"}, true},
	"LarkInternational/iron/users": {[]string{"Feishu", "Lark"}, []string{"profile_main/Service Worker/CacheStorage"}, true},
}

// Exact sandboxed cache and log leaves. Rules cannot widen these to a container root.
var containerCacheOwners = map[string][]string{
	"com.tencent.xinWeChat/Data/Documents/app_data/log":                                {"WeChat", "Weixin", "WeChatAppEx"},
	"com.tencent.xinWeChat/Data/.wxapplet/WMPF":                                        {"WeChat", "Weixin", "WeChatAppEx"},
	"com.tencent.xinWeChat/Data/Documents/app_data/radium/web/profiles":                {"WeChat", "Weixin", "WeChatAppEx"},
	"com.bytedance.macos.feishu/Data/Library/Caches":                                   {"Feishu", "Lark"},
	"com.bytedance.macos.feishu/Data/Library/Application Support/LarkShell/aha/users":  {"Feishu", "Lark"},
	"com.bytedance.macos.feishu/Data/Library/Application Support/LarkShell/iron/users": {"Feishu", "Lark"},
	"com.tencent.WeWorkMac/Data/Library/Application Support/WXWork/Log":                {"WeCom", "WXWork", "WeComAgent"},
	"com.tencent.WeWorkMac/Data/Documents/cefcache":                                    {"WeCom", "WXWork", "WeComAgent"},
	"com.tencent.WeWorkMac/Data/Library/Caches":                                        {"WeCom", "WXWork", "WeComAgent"},
	"com.utmapp.UTM/Data/Library/Caches":                                               {"UTM"},
	"com.utmapp.UTM/Data/tmp":                                                          {"UTM"},
	"com.wuziqi.SenPlayer/Data/tmp/videoCache":                                         {"SenPlayer"},
	"com.microsoft.Word/Data/tmp":                                                      {"Microsoft Word"},
	"com.microsoft.Excel/Data/tmp":                                                     {"Microsoft Excel"},
	"com.microsoft.Powerpoint/Data/tmp":                                                {"Microsoft PowerPoint"},
	"com.apple.AppStore/Data/Library/Caches":                                           {"AppStore", "appstoreagent"},
	"com.apple.stocks/Data/Library/Caches":                                             {"Stocks", "StocksKitService"},
	"com.apple.AvatarUI.AvatarPickerMemojiPicker/Data/Library/Caches":                  {"AvatarPickerMemojiPicker"},
	"com.apple.AMPArtworkAgent/Data/Library/Caches":                                    {"AMPArtworkAgent"},
	"com.apple.CoreDevice.CoreDeviceService/Data/Library/Caches":                       {"CoreDeviceService"},
	"com.apple.NeptuneOneExtension/Data/Library/Caches":                                {"NeptuneOneExtension"},
	"com.apple.configurator.xpc.InternetService/Data/tmp":                              {"InternetService"},
	"com.apple.wallpaper.extension.aerials/Data/tmp":                                   {"WallpaperAerialsExtension", "WallpaperAgent"},
	"com.apple.geod/Data/tmp":                                                          {"geod", "com.apple.geod"},
	"com.apple.AppleMediaServicesUI.UtilityExtension/Data/tmp":                         {"amsengagementd", "amsaccountsd"},
}

// Browser data and caches often share a parent. Keep this capability limited
// to known network/code cache layouts, never arbitrary Library or container data.
var browserCacheOwners = map[string][]string{
	"Application Support/Arc":                                                       {"Arc", "Arc Helper"},
	"Application Support/Arc/User Data":                                             {"Arc", "Arc Helper"},
	"Application Support/Vivaldi":                                                   {"Vivaldi", "Vivaldi Helper"},
	"Caches/Google/Chrome":                                                          {"Google Chrome", "Google Chrome Helper"},
	"Application Support/Google/Chrome":                                             {"Google Chrome", "Google Chrome Helper"},
	"Caches/Microsoft Edge":                                                         {"Microsoft Edge", "Microsoft Edge Helper"},
	"Application Support/Microsoft Edge":                                            {"Microsoft Edge", "Microsoft Edge Helper"},
	"Caches/BraveSoftware/Brave-Browser":                                            {"Brave Browser", "Brave Browser Helper"},
	"Application Support/BraveSoftware/Brave-Browser":                               {"Brave Browser", "Brave Browser Helper"},
	"Caches/Firefox":                                                                {"firefox", "plugin-container"},
	"Application Support/Firefox/Profiles":                                          {"firefox", "plugin-container"},
	"Caches/Firefox/Profiles":                                                       {"firefox", "plugin-container"},
	"Caches/com.apple.Safari/WebKit/NetworkCache":                                   {"Safari"},
	"Caches/com.apple.Safari/WebKitCache":                                           {"Safari"},
	"Caches/com.apple.WebKit.Networking":                                            {"Safari"},
	"Caches/com.apple.Safari/fsCachedData":                                          {"Safari"},
	"Caches/com.apple.Safari":                                                       {"Safari"},
	"Application Support/Google/Chrome/Crashpad/completed":                          {"Google Chrome", "Google Chrome Helper"},
	"Application Support/Google/Chrome/OptGuideOnDeviceModel":                       {"Google Chrome", "Google Chrome Helper"},
	"Application Support/Google/Chrome/OptGuideOnDeviceClassifierModel":             {"Google Chrome", "Google Chrome Helper"},
	"Application Support/Google/Chrome/optimization_guide_model_store":              {"Google Chrome", "Google Chrome Helper"},
	"Application Support/Microsoft Edge/Crashpad/completed":                         {"Microsoft Edge", "Microsoft Edge Helper"},
	"Application Support/BraveSoftware/Brave-Browser/Crashpad/completed":            {"Brave Browser", "Brave Browser Helper"},
	"Application Support/Arc/Crashpad/completed":                                    {"Arc", "Arc Helper"},
	"Application Support/Arc/User Data/Crashpad/completed":                          {"Arc", "Arc Helper"},
	"Application Support/Vivaldi/Crashpad/completed":                                {"Vivaldi", "Vivaldi Helper"},
	"Application Support/QQBrowser3/Crashpad/completed":                             {"QQBrowser3", "QQBrowser3 Helper"},
	"Containers/com.apple.Safari/Data/Library/Caches/WebKit/NetworkCache":           {"Safari"},
	"Containers/com.apple.Safari/Data/Library/Caches/com.apple.Safari/WebKitCache":  {"Safari"},
	"Containers/com.apple.Safari/Data/Library/Caches/com.apple.Safari/fsCachedData": {"Safari"},
	"Caches/Chromium":                                                               {"Chromium", "Chromium Helper"},
	"Application Support/Chromium":                                                  {"Chromium", "Chromium Helper"},
	"Caches/Dia/User Data":                                                          {"Dia", "Dia Helper"},
	"Application Support/Dia/User Data":                                             {"Dia", "Dia Helper"},
	"Caches/net.imput.helium":                                                       {"Helium", "Helium Helper"},
	"Application Support/net.imput.helium":                                          {"Helium", "Helium Helper"},
	"Caches/com.tencent.QQBrowser3":                                                 {"QQBrowser3", "QQBrowser3 Helper"},
	"Application Support/QQBrowser3":                                                {"QQBrowser3", "QQBrowser3 Helper"},
	"Caches/com.operasoftware.Opera":                                                {"Opera", "Opera Helper"},
	"Application Support/com.operasoftware.Opera":                                   {"Opera", "Opera Helper"},
	"Caches/LarkShell":                                                              {"Feishu", "Lark"},
	"Caches/LarkInternational":                                                      {"Feishu", "Lark"},
	"Caches/com.tencent.xinWeChat":                                                  {"WeChat", "Weixin", "WeChatAppEx"},
	"Containers/com.tencent.xinWeChat/Data/Library/Caches/WebKit/NetworkCache":      {"WeChat", "Weixin", "WeChatAppEx"},
}

// BrowserLeaves defines the engine's exact cache units. Empty means the root
// itself is the cache leaf. Rules cannot supply leaf names or wildcards.
func BrowserLeaves(root string) (profile, shared []string) {
	switch {
	case strings.HasSuffix(root, "/Application Support/Arc"):
		return []string{"Code Cache", "GPUCache", "DawnCache", "GrShaderCache", "GraphiteDawnCache"}, []string{"ShaderCache", "GrShaderCache", "GraphiteDawnCache"}
	case strings.HasSuffix(root, "/Firefox/Profiles"), strings.HasSuffix(root, "/Caches/Firefox"):
		return []string{"cache2"}, nil
	case strings.HasSuffix(root, "/NetworkCache"), strings.HasSuffix(root, "/WebKitCache"),
		strings.HasSuffix(root, "/fsCachedData"), strings.HasSuffix(root, "/Caches/com.apple.WebKit.Networking"),
		strings.HasSuffix(root, "/Crashpad/completed"), strings.HasSuffix(root, "/OptGuideOnDeviceModel"),
		strings.HasSuffix(root, "/OptGuideOnDeviceClassifierModel"), strings.HasSuffix(root, "/optimization_guide_model_store"),
		strings.HasSuffix(root, "/Caches/com.tencent.xinWeChat"):
		return nil, nil
	default:
		profile = []string{"Cache", "Code Cache", "GPUCache", "ShaderCache", "DawnCache", "DawnGraphiteCache", "DawnWebGPUCache", "GrShaderCache", "GraphiteDawnCache", "Application Cache", "Service Worker/CacheStorage"}
		if strings.Contains(root, "/Application Support/") {
			shared = []string{"ShaderCache", "GrShaderCache", "GraphiteDawnCache", "DawnCache", "component_crx_cache"}
			if strings.HasSuffix(root, "/Application Support/Google/Chrome") || strings.HasSuffix(root, "/Application Support/Dia/User Data") || strings.HasSuffix(root, "/Application Support/net.imput.helium") {
				shared = append(shared, "GPUPersistentCache", "extensions_crx_cache")
			}
		}
		return profile, shared
	}
}

// Load validates a rule pack without reading the filesystem or executing code.
// No user import or network update path is enabled by this API alone.
func Load(data []byte) (*Set, error) {
	if len(data) > maxPackBytes {
		return nil, errors.New("rule pack exceeds size limit")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	var p pack
	if err := d.Decode(&p); err != nil {
		return nil, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, errors.New("rule pack contains trailing data")
	}
	if p.SchemaVersion != 1 || !identifier(p.Version) || len(p.Rules) == 0 || len(p.Rules) > 512 {
		return nil, errors.New("unsupported or invalid rule pack")
	}
	seen := make(map[string]bool)
	artifacts := make(map[string]bool)
	for _, r := range p.Rules {
		if seen[r.ID] {
			return nil, fmt.Errorf("duplicate rule id: %s", r.ID)
		}
		seen[r.ID] = true
		if err := validate(r); err != nil {
			return nil, fmt.Errorf("%s: %w", r.ID, err)
		}
		if r.Artifact != "" {
			if artifacts[r.Artifact] {
				return nil, fmt.Errorf("duplicate artifact: %s", r.Artifact)
			}
			artifacts[r.Artifact] = true
		}
	}
	return &Set{pack: p}, nil
}

func validate(r rule) error {
	base, ok := bases[r.Target.Base]
	if !ok || !identifier(r.ID) || !label(r.Name, 120) || !label(r.Reason, 500) || len(r.Modes) == 0 || len(r.Modes) > 3 {
		return errors.New("invalid identity, description, mode or base")
	}
	path := r.Target.Path
	plain := strings.ReplaceAll(path, "{bundle_id}", "com.example.app")
	if path != "" && (filepath.IsAbs(plain) || filepath.Clean(plain) != plain || plain == "." || plain == ".." || strings.HasPrefix(plain, "../") || strings.ContainsAny(plain, "\\*?[]{}$~\x00\r\n")) {
		return errors.New("target must be a clean relative path without patterns")
	}
	if len(path) > 300 || strings.Count(path, "{bundle_id}") > 1 || len(r.BundleIDs) > 16 {
		return errors.New("target exceeds limits")
	}
	for _, id := range r.BundleIDs {
		if !bundleID(id) {
			return errors.New("invalid bundle id")
		}
	}
	if r.Kind != "uninstall" && len(r.BundleIDs) > 0 && !strings.Contains(path, "{bundle_id}") {
		return errors.New("cleanup and preserve bundle ids require a path placeholder")
	}
	modes := make(map[string]bool)
	for _, mode := range r.Modes {
		if modes[mode] || mode != "smart" && mode != "deep" && mode != "uninstall" {
			return errors.New("unknown or repeated mode")
		}
		modes[mode] = true
	}
	project := r.Target.Base == "project_roots"
	installerBase := r.Target.Base == "downloads" || r.Target.Base == "desktop"
	if r.Installers && (r.Kind != "cleanup" || project || !installerBase || path != "" || len(r.Modes) != 1 || r.Modes[0] != "deep" || r.Category != "安装包" || !r.Idle || !sameExtensions(r.Extensions, ".dmg", ".pkg", ".mpkg", ".xip", ".iso", ".zip")) {
		return errors.New("installer discovery requires a fixed personal root, known types, deep mode and open-file checks")
	}
	if r.Target.Base == "desktop" && !r.Installers {
		return errors.New("desktop only supports validated installer discovery")
	}
	if r.ProfileCache && r.Target.Base != "app_support_cache" {
		return errors.New("profile cache selection requires application-support capability")
	}
	if !project && (r.Artifact != "" || len(r.Markers) > 0 || r.MarkerInAncestor || len(r.Contains) > 0 || len(r.Activity) > 0 || r.GitIgnored) {
		return errors.New("project fields require the project_roots base")
	}
	if project != (r.Category == ProjectCategory) {
		return errors.New("build artifacts must come from project roots")
	}
	if project {
		return validateProject(r)
	}
	switch r.Kind {
	case "cleanup":
		if !base.cleanup || modes["uninstall"] || r.Personal || r.MinAgeDays < 0 || r.MinAgeDays > 365 || !slices.Contains([]string{"应用缓存", "日志文件", "开发缓存", "安装包", "下载文件"}, r.Category) {
			return errors.New("cleanup exceeds engine capabilities")
		}
		if strings.Contains(path, "{bundle_id}") && len(r.BundleIDs) == 0 {
			return errors.New("application cleanup requires exact bundle ids")
		}
		if r.Target.Base == "browser_cache" {
			owners, supported := browserCacheOwners[path]
			if !supported || !slices.Equal(r.Processes, owners) || r.Category != "应用缓存" || !r.Idle || r.ProfileCache || r.Obsolete || r.Installers || len(r.Extensions) > 0 {
				return errors.New("browser cleanup requires a known cache root, exact owners and open-file checks")
			}
		}
		if r.Target.Base == "container_cache" {
			owners, supported := containerCacheOwners[path]
			if !supported || !slices.Equal(r.Processes, owners) || !r.Idle || r.ProfileCache || r.Obsolete || r.Installers || len(r.Extensions) > 0 {
				return errors.New("container cleanup requires a known cache leaf, exact owners and open-file checks")
			}
			if strings.EqualFold(filepath.Base(path), "log") {
				if r.Category != "日志文件" {
					return errors.New("container logs require the log category")
				}
			} else if r.Category != "应用缓存" {
				return errors.New("container caches cannot include durable state")
			}
		}
		if (r.Target.Base == "sandbox_caches" || r.Target.Base == "group_container_cache") && (path != "" || r.Category != "应用缓存" || !r.Idle || len(r.Processes) > 0) {
			return errors.New("sandbox cache scans stay on the container roots")
		}
		if (r.Target.Base == "diagnostic_reports" || r.Target.Base == "library_reports") && (path != "" || r.Category != "日志文件" || !r.Idle) {
			return errors.New("diagnostic reports stay on their own log roots")
		}
		if r.Target.Base == "crash_reporter" && (path != "" || r.Category != "日志文件" || !r.Idle || r.MinAgeDays < 30) {
			return errors.New("crash reporter cleanup stays on aged report files")
		}
		if (r.Target.Base == "developer_cache" || r.Target.Base == "npm") && path == "" {
			return errors.New("developer cleanup must name a cache subdirectory")
		}
		if r.Target.Base == "npm" {
			npmPath := strings.ToLower(path)
			if strings.HasPrefix(npmPath, "_prebuilds/") || npmPath == "_prebuilds" && (path != "_prebuilds" || len(r.Modes) != 1 || r.Modes[0] != "deep" || r.Category != "开发缓存" || !slices.Equal(r.Processes, []string{"npm", "npx", "node", "bun"})) {
				return errors.New("npm prebuild cache requires its exact root, deep mode and known owner processes")
			}
		}
		if r.Target.Base == "downloads" && (len(r.Extensions) == 0 || modes["smart"] || path != "") {
			return errors.New("downloads cleanup must select direct files")
		}
		if r.Target.Base == "downloads" && r.Category == "安装包" && !r.Installers && !sameExtensions(r.Extensions, ".dmg", ".pkg", ".mpkg", ".xip", ".iso") {
			return errors.New("downloads cleanup must select direct installer files")
		}
		if r.Target.Base == "downloads" && r.Category == "下载文件" && (!r.Idle || !sameExtensions(r.Extensions, ".crdownload", ".download", ".part", ".partial")) {
			return errors.New("incomplete downloads must be idle files of a known partial type")
		}
		npxPath := strings.ToLower(path)
		if r.Target.Base == "npm" && strings.HasPrefix(npxPath, "_npx/") {
			return errors.New("npx execution caches cannot target an environment or its fragments")
		}
		npxCache := r.Target.Base == "npm" && npxPath == "_npx"
		if npxCache && (path != "_npx" || len(r.Modes) != 1 || !modes["deep"] || !r.Idle) {
			return errors.New("npx execution caches require their exact root, deep mode and open-file checks")
		}
		if npxCache {
			for _, owner := range []string{"npm", "npx", "node", "bun"} {
				if !slices.Contains(r.Processes, owner) {
					return errors.New("npx execution caches require their known owner processes")
				}
			}
		}
		codexBundleCache := r.Target.Base == "user_caches" && path == "com.openai.codex"
		if r.Idle && r.Category != "下载文件" && r.Category != "日志文件" && !npxCache && !r.Installers && !codexBundleCache && r.Target.Base != "browser_cache" && r.Target.Base != "container_cache" && r.Target.Base != "sandbox_caches" && r.Target.Base != "group_container_cache" {
			return errors.New("idle file checks are only for incomplete downloads, logs and npx execution caches")
		}
		if len(r.Extensions) > 12 || len(r.Extensions) > 0 && r.Target.Base != "downloads" && !r.Installers {
			return errors.New("extension selection is only supported for downloads")
		}
		if err := validateProcesses(r.Processes); err != nil {
			return err
		}
		fixedCache := r.Target.Base == "gradle_caches" || r.Target.Base == "cargo_registry_cache" || r.Target.Base == "bun_install_cache" || r.Target.Base == "pyenv_cache" || r.Target.Base == "xcode_products" || r.Target.Base == "xcode_docs_cache" || r.Target.Base == "xcode_docs_index" || r.Target.Base == "coresimulator_caches"
		if fixedCache && (path != "" || len(r.Processes) == 0 || len(r.Modes) != 1 || r.Modes[0] != "deep") {
			return errors.New("rebuildable tool cache must stay on its own root and name an owner process")
		}
		if r.Target.Base == "pyenv_cache" && (r.Category != "开发缓存" || !slices.Equal(r.Processes, []string{"pyenv", "python-build", "python", "python3"})) {
			return errors.New("pyenv downloads require the known root and owner processes")
		}
		if r.Target.Base == "xcode_products" && (r.Category != "开发缓存" || !slices.Equal(r.Processes, []string{"Xcode", "xcodebuild", "swift", "swift-frontend"})) {
			return errors.New("Xcode products require the known root and build processes")
		}
		if (r.Target.Base == "xcode_docs_cache" || r.Target.Base == "xcode_docs_index") && (r.Category != "开发缓存" || !slices.Equal(r.Processes, []string{"Xcode", "xcodebuild"})) {
			return errors.New("Xcode documentation caches require the known root and Xcode processes")
		}
		if r.Target.Base == "coresimulator_caches" && (r.Category != "开发缓存" || !slices.Equal(r.Processes, []string{"Simulator", "com.apple.CoreSimulator.CoreSimulatorService"})) {
			return errors.New("simulator caches require the known root and Simulator processes")
		}
		if r.Target.Base == "user_caches" && path == "cursor-compile-cache" && !slices.Equal(r.Processes, appSupportCacheOwners["Cursor/molten/compile-cache"]) {
			return errors.New("Cursor compile cache requires Cursor and Electron processes")
		}
		if r.Target.Base == "user_caches" && path == "com.openai.codex" && (r.Category != "应用缓存" || !r.Idle || !cleanupModes(r.Modes) || !slices.Equal(r.Processes, []string{"codex", "Codex", "ChatGPT"})) {
			return errors.New("Codex bundle cache requires its exact root, owner processes and open-file checks")
		}
		if r.Target.Base == "app_support_cache" {
			if r.ProfileCache {
				layout, supported := profileLayouts[path]
				if !supported || !slices.Equal(r.Processes, layout.owners) || !cleanupModes(r.Modes) || r.Category != "应用缓存" || r.Idle || len(r.Extensions) > 0 || (layout.whole && r.MinAgeDays < 7) {
					return errors.New("invalid application profile cache scope or policy")
				}
			} else {
				owners, supported := appSupportCacheOwners[path]
				if !supported || !slices.Equal(r.Processes, owners) || !cleanupModes(r.Modes) {
					return errors.New("application-support cleanup requires a known cache path and owner")
				}
				if appSupportLogPath(path) {
					if r.Category != "日志文件" || !r.Idle || r.MinAgeDays < 7 {
						return errors.New("application-support logs require an age and open-file check")
					}
				} else if r.Category != "应用缓存" || r.Idle {
					return errors.New("application-support cache paths cannot include durable state or log policies")
				}
			}
		}
		editorBase := r.Target.Base == "vscode_extensions" || r.Target.Base == "cursor_extensions"
		if editorBase && (path != "" || !r.Obsolete) || r.Obsolete && !editorBase {
			return errors.New("obsolete extension cleanup must use its own extensions directory")
		}
		for _, ext := range r.Extensions {
			if !slices.Contains([]string{".dmg", ".pkg", ".mpkg", ".xip", ".iso", ".crdownload", ".download", ".part", ".partial"}, ext) && !(r.Installers && ext == ".zip") {
				return errors.New("unsupported download extension")
			}
		}
	case "preserve":
		if path == "" || r.MinAgeDays != 0 || len(r.Extensions) > 0 || r.Personal || len(r.Processes) > 0 || r.Obsolete || r.Idle || r.ProfileCache {
			return errors.New("preserve requires an exact path")
		}
		if strings.Contains(path, "{bundle_id}") && len(r.BundleIDs) == 0 {
			return errors.New("application preservation requires exact bundle ids")
		}
	case "uninstall":
		if (r.Target.Base == "application_scripts" || r.Target.Base == "group_containers" || r.Target.Base == "file_provider" || r.Target.Base == "webkit_content") && path != "{bundle_id}" {
			return errors.New("identifier-owned directories require an exact bundle id")
		}
		if !base.uninstall || path == "" || len(r.Modes) != 1 || !modes["uninstall"] || !label(r.Category, 120) || r.MinAgeDays != 0 || len(r.Extensions) > 0 || len(r.Processes) > 0 || r.Obsolete || r.Idle || r.ProfileCache {
			return errors.New("uninstall exceeds engine capabilities")
		}
		if len(r.BundleIDs) == 0 && (!strings.HasPrefix(path, "{bundle_id}") || strings.Contains(path, "/")) {
			return errors.New("generic uninstall requires an exact identifier-based name")
		}
		if (base.personal || strings.HasSuffix(path, ".binarycookies")) && !r.Personal {
			return errors.New("personal data must remain unselected by default")
		}
	default:
		return errors.New("unknown rule kind")
	}
	return nil
}

func sameExtensions(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[string]bool{}
	for _, ext := range got {
		seen[ext] = true
	}
	for _, ext := range want {
		if !seen[ext] {
			return false
		}
	}
	return true
}

func validateProcesses(names []string) error {
	if len(names) > 4 {
		return errors.New("too many owner processes")
	}
	seen := make(map[string]bool)
	for _, name := range names {
		// Keep arbitrary commands invalid; these are known macOS executable names.
		knownSpacedName := slices.Contains([]string{"Google Chrome", "Google Chrome Helper", "Microsoft Edge", "Microsoft Edge Helper", "Brave Browser", "Brave Browser Helper", "Microsoft Teams", "Microsoft Word", "Microsoft Excel", "Microsoft PowerPoint", "Arc Helper", "Vivaldi Helper", "Chromium Helper", "Dia Helper", "Helium Helper", "QQBrowser3 Helper", "Opera Helper", "Claude Helper", "Steam Helper", "Code - Insiders", "Trae CN", "Antigravity IDE", "GitHub Desktop"}, name)
		if seen[name] || len(name) > 64 || !identifier(name) && !knownSpacedName {
			return errors.New("owner process must be an executable name")
		}
		seen[name] = true
	}
	return nil
}

// artifactNames is fixed in the engine: a signed pack must not be able to
// turn source directories into artifacts, so new names need an app release.
var artifactNames = []string{"node_modules", "target", ".build", "build", ".gradle", ".next", ".nuxt", ".pytest_cache", ".mypy_cache", "__pycache__", ".venv", "venv", "Pods", ".ruff_cache", ".parcel-cache", ".svelte-kit", "dist", ".turbo", ".output", ".astro", ".angular", ".expo", ".dart_tool", "zig-cache", "zig-out", "coverage", ".tox", ".nox", "vendor", "obj", ".cxx", ".terragrunt-cache"}

// These known caches must not lose their live-use checks through a rule-pack
// edit. The lists are fixed engine capabilities, like artifactNames itself.
var projectCacheOwners = map[string][]string{
	".pytest_cache":     {"pytest", "py.test", "python", "python3"},
	".mypy_cache":       {"mypy", "dmypy", "python", "python3"},
	".ruff_cache":       {"ruff", "ruff-lsp"},
	".parcel-cache":     {"parcel", "node", "bun"},
	".svelte-kit":       {"vite", "node", "bun"},
	"dist":              {"node", "bun"},
	".turbo":            {"node", "bun"},
	".output":           {"node", "bun"},
	".astro":            {"node", "bun"},
	".angular":          {"node"},
	".expo":             {"node"},
	".dart_tool":        {"dart", "flutter"},
	"zig-cache":         {"zig"},
	"zig-out":           {"zig"},
	"coverage":          {"node", "python3", "go", "cargo"},
	".tox":              {"tox", "python", "python3"},
	".nox":              {"nox", "python", "python3"},
	"vendor":            {"go", "composer", "php"},
	"obj":               {"dotnet"},
	".cxx":              {"cmake", "ninja", "gradle"},
	".terragrunt-cache": {"terragrunt", "terraform", "tofu"},
}

func validateProject(r rule) error {
	if r.Kind != "cleanup" || r.Target.Path != "" || len(r.Modes) != 1 || r.Modes[0] != "deep" || r.MinAgeDays != 0 || r.Obsolete || r.Personal || len(r.Extensions) > 0 || len(r.BundleIDs) > 0 {
		return errors.New("project artifacts are deep cleanup of an exact directory name")
	}
	if !slices.Contains(artifactNames, r.Artifact) {
		return errors.New("artifact name is not supported by this engine")
	}
	if len(r.Markers) == 0 && len(r.Contains) == 0 || len(r.Markers) > 3 || len(r.Contains) > 4 || len(r.Activity) > 12 || r.MarkerInAncestor && len(r.Markers) == 0 {
		return errors.New("project evidence exceeds engine capabilities")
	}
	names := slices.Concat(r.Contains, r.Activity)
	for _, group := range r.Markers {
		if len(group) == 0 || len(group) > 8 {
			return errors.New("marker groups need one to eight file names")
		}
		names = append(names, group...)
	}
	for _, name := range names {
		if !fileName(name) {
			return errors.New("project markers must be exact file names")
		}
	}
	if owners := projectCacheOwners[r.Artifact]; len(owners) > 0 {
		if !r.Idle {
			return errors.New("known project caches require open-file checks")
		}
		for _, owner := range owners {
			if !slices.Contains(r.Processes, owner) {
				return errors.New("known project caches require their owner processes")
			}
		}
	}
	return validateProcesses(r.Processes)
}

func fileName(s string) bool {
	return len(s) <= 64 && identifier(s) && s != "." && s != ".."
}

func identifier(s string) bool {
	if len(s) == 0 || len(s) > 100 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func bundleID(s string) bool {
	if len(s) < 3 || len(s) > 240 || !strings.Contains(s, ".") {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if part == "" {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}

func label(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= limit && !strings.ContainsAny(s, "\x00\r\n")
}

func resolve(home string, t target, id string) (string, string, error) {
	if !filepath.IsAbs(home) || filepath.Clean(home) != home || home == string(filepath.Separator) {
		return "", "", errors.New("invalid home directory")
	}
	if t.Base == "project_roots" {
		return "", "", errors.New("project rules have no home path")
	}
	root := filepath.Join(home, bases[t.Base].path)
	return root, filepath.Join(root, strings.ReplaceAll(t.Path, "{bundle_id}", id)), nil
}

// Cleanup is one resolved scan scope. Filesystem validation remains in scan.
type Cleanup struct {
	ID, Name, Category, Reason, Root string
	MinAgeDays                       int
	Extensions                       []string
	Processes                        []string
	Obsolete                         bool
	Idle                             bool
	ProfileCache                     bool
	WholeCacheDir                    bool
	WholeProfileLeaf                 bool
	ProfileLeaves                    []string
	Installers                       bool
	BrowserCache                     bool
	BrowserProfiles                  bool
	ChromiumCache                    bool
	SandboxCaches                    bool
	GroupCaches                      bool
	ContainerCache                   bool
	WeChatWeb                        bool
	DiagnosticReports                bool
	CrashReporter                    bool
}

func (s *Set) Cleanup(home, mode string, userDays int) ([]Cleanup, error) {
	var out []Cleanup
	seen := make(map[string]bool)
	for _, r := range s.pack.Rules {
		if r.Kind != "cleanup" || r.Target.Base == "project_roots" || !slices.Contains(r.Modes, mode) {
			continue
		}
		for _, id := range expansionIDs(r) {
			_, path, err := resolve(home, r.Target, id)
			if err != nil {
				return nil, err
			}
			key := path
			if len(r.Extensions) > 0 {
				exts := slices.Clone(r.Extensions)
				slices.Sort(exts)
				key += "\x00" + strings.Join(exts, ",")
			}
			if seen[key] {
				return nil, fmt.Errorf("duplicate cleanup scope: %s", path)
			}
			seen[key] = true
			var layout profileLayout
			if r.ProfileCache {
				layout = profileLayouts[r.Target.Path]
			}
			// Only these fixed leaves may be offered as a single compile cache.
			wholeCache := r.Target.Base == "user_caches" && r.Target.Path == "cursor-compile-cache" ||
				r.Target.Base == "app_support_cache" && r.Target.Path == "Cursor/molten/compile-cache"
			codexBundleCache := r.Target.Base == "user_caches" && r.Target.Path == "com.openai.codex"
			out = append(out, Cleanup{
				WholeCacheDir: wholeCache,
				ID:            r.ID, Name: r.Name, Category: r.Category, Reason: r.Reason, Root: path,
				MinAgeDays: max(r.MinAgeDays, userDays), Extensions: slices.Clone(r.Extensions),
				Processes: slices.Clone(r.Processes), Obsolete: r.Obsolete, Idle: r.Idle || wholeCache || editorChromiumCache(r.Target) || layout.whole || codexBundleCache, Installers: r.Installers,
				ProfileCache: r.ProfileCache, WholeProfileLeaf: layout.whole, ProfileLeaves: slices.Clone(layout.leaves),
				BrowserCache: r.Target.Base == "browser_cache", BrowserProfiles: r.Target.Base == "browser_cache" && r.Target.Path == "Caches/Google/Chrome",
				ChromiumCache: r.Target.Base == "browser_cache" && r.Target.Path == "Caches/Google/Chrome" || editorChromiumCache(r.Target),
				SandboxCaches: r.Target.Base == "sandbox_caches", GroupCaches: r.Target.Base == "group_container_cache",
				ContainerCache:    r.Target.Base == "container_cache",
				WeChatWeb:         r.Target.Base == "container_cache" && strings.HasSuffix(r.Target.Path, "/radium/web/profiles"),
				DiagnosticReports: r.Target.Base == "diagnostic_reports" || r.Target.Base == "library_reports",
				CrashReporter:     r.Target.Base == "crash_reporter",
			})
		}
	}
	return out, nil
}

// Derive storage safety from the engine capability; a remote rule cannot turn it
// off or apply it to arbitrary Application Support data.
func editorChromiumCache(t target) bool {
	if t.Base != "app_support_cache" || appSupportCacheOwners[t.Path] == nil {
		return false
	}
	switch filepath.Base(t.Path) {
	case "Application Cache", "Cache", "Code Cache", "GPUCache", "DawnGraphiteCache", "DawnWebGPUCache":
		return true
	}
	return false
}

type Protection struct{ ID, Path, Reason string }

func (s *Set) Protected(home, mode string) ([]Protection, error) {
	var out []Protection
	for _, r := range s.pack.Rules {
		if r.Kind != "preserve" || r.Target.Base == "project_roots" || !slices.Contains(r.Modes, mode) {
			continue
		}
		for _, id := range expansionIDs(r) {
			_, path, err := resolve(home, r.Target, id)
			if err != nil {
				return nil, err
			}
			out = append(out, Protection{r.ID, path, r.Reason})
		}
	}
	return out, nil
}

func expansionIDs(r rule) []string {
	if strings.Contains(r.Target.Path, "{bundle_id}") {
		return r.BundleIDs
	}
	return []string{""}
}

type Related struct {
	ID, Name, Category, Reason, Root, Path string
	Personal                               bool
}

func (s *Set) Uninstall(home, id string) ([]Related, error) {
	if !bundleID(id) {
		return nil, errors.New("invalid bundle id")
	}
	var out []Related
	seen := make(map[string]int)
	for _, r := range s.pack.Rules {
		if r.Kind != "uninstall" || len(r.BundleIDs) > 0 && !slices.Contains(r.BundleIDs, id) {
			continue
		}
		root, path, err := resolve(home, r.Target, id)
		if err != nil {
			return nil, err
		}
		if i, ok := seen[path]; ok {
			out[i].Personal = out[i].Personal || r.Personal
			continue
		}
		seen[path] = len(out)
		out = append(out, Related{r.ID, r.Name, r.Category, r.Reason, root, path, r.Personal})
	}
	return out, nil
}

// Project is a build-artifact rule. Roots come from user settings, so the
// engine applies it to each registered directory instead of a home path.
type Project struct {
	ID, Name, Reason, Artifact string
	Markers                    [][]string
	MarkerInAncestor           bool
	Contains, Activity         []string
	GitIgnored, Idle           bool
	Processes                  []string
}

func (s *Set) Projects(mode string) []Project {
	var out []Project
	for _, r := range s.pack.Rules {
		if r.Kind != "cleanup" || r.Target.Base != "project_roots" || !slices.Contains(r.Modes, mode) {
			continue
		}
		markers := make([][]string, len(r.Markers))
		for i, group := range r.Markers {
			markers[i] = slices.Clone(group)
		}
		out = append(out, Project{
			ID: r.ID, Name: r.Name, Reason: r.Reason, Artifact: r.Artifact,
			Markers: markers, MarkerInAncestor: r.MarkerInAncestor,
			Contains: slices.Clone(r.Contains), Activity: slices.Clone(r.Activity),
			GitIgnored: r.GitIgnored, Idle: r.Idle, Processes: slices.Clone(r.Processes),
		})
	}
	return out
}

func appSupportLogPath(path string) bool {
	return strings.HasSuffix(path, "/logs") || path == "iDingTalk/log" || path == "iDingTalk/holmeslogs"
}

func cleanupModes(modes []string) bool {
	if len(modes) == 0 {
		return false
	}
	for _, mode := range modes {
		if mode != "smart" && mode != "deep" {
			return false
		}
	}
	return true
}
