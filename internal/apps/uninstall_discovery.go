package apps

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/rules"
)

// Enumeration is bounded and never follows directories supplied by a plist.
func userLaunchAgents(ctx context.Context, home, id string, owners map[string][]string) []rules.Related {
	root := filepath.Join(home, "Library/LaunchAgents")
	names := boundedNames(root, 2000)
	var out []rules.Related
	for _, name := range names {
		if ctx.Err() != nil {
			break
		}
		if name != id+".plist" && !(strings.HasPrefix(name, id+".") && strings.HasSuffix(name, ".plist") && len(name) > len(id)+len("..plist")) {
			continue
		}
		if launchAgentHasOtherOwner(name, id, owners) {
			continue
		}
		path := filepath.Join(root, name)
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		out = append(out, rules.Related{ID: "uninstall.launch-agent", Name: "用户启动项", Category: "启动项", Reason: "对应该应用的启动项", Root: root, Path: path})
	}
	return out
}

// Only enumerate immediate children with a full identifier and dot boundary.
func userPersonalAssociations(ctx context.Context, home, id string, owners map[string][]string) []rules.Related {
	var out []rules.Related
	for _, relative := range []string{"Preferences/ByHost", "Application Scripts", "Containers", "Application Support/FileProvider"} {
		root := filepath.Join(home, "Library", relative)
		for _, name := range boundedNames(root, 2000) {
			if ctx.Err() != nil {
				return out
			}
			if !strings.HasPrefix(name, id+".") || len(name) <= len(id)+1 {
				continue
			}
			byHost := relative == "Preferences/ByHost"
			if byHost && (!strings.HasSuffix(name, ".plist") || len(name) <= len(id)+len("..plist")) {
				continue
			}
			stem := name
			if byHost {
				stem = strings.TrimSuffix(name, ".plist")
			}
			if associationHasOtherOwner(stem, id, owners) {
				continue
			}
			path := filepath.Join(root, name)
			fi, err := os.Lstat(path)
			if err != nil || fi.Mode()&os.ModeSymlink != 0 || (byHost && !fi.Mode().IsRegular()) || (!byHost && !fi.IsDir()) {
				continue
			}
			out = append(out, rules.Related{ID: "uninstall.derived-personal", Name: "应用关联数据", Category: "关联数据", Reason: "对应该应用的数据", Root: root, Path: path, Personal: true})
		}
	}
	return out
}

func associationHasOtherOwner(stem, id string, owners map[string][]string) bool {
	stem, id = strings.ToLower(stem), strings.ToLower(id)
	for other := range owners {
		other = strings.ToLower(other)
		if other != id && len(other) > len(id) && (stem == other || strings.HasPrefix(stem, other+".")) {
			return true
		}
	}
	return false
}

// User-library leftovers named by the bundle identifier. Paths are fixed
// locations; names are matched exactly, never by the app's display name.
func userBundleResiduals(ctx context.Context, home, id string, owners map[string][]string) []rules.Related {
	if !bundleResidualID(id) {
		return nil
	}
	type item struct {
		rel, category string
		personal      bool
	}
	items := []item{
		{"Caches/" + id + ".ShipIt", "更新缓存", false},
		{"Caches/com.apple.nsurlsessiond/Downloads/" + id, "下载缓存", false},
		{"Caches/com.crashlytics.data/" + id, "崩溃报告", false},
		{"Caches/com.plausiblelabs.crashreporter.data/" + id, "崩溃报告", false},
		{"Application Support/com.bugsnag.Bugsnag/" + id, "崩溃报告", false},
		{"Application Support/CrashReporter/" + id, "崩溃报告", false},
		{"Autosave Information/" + id, "自动保存", true},
		{"SyncedPreferences/" + id + ".plist", "同步偏好", true},
		{"Input Methods/" + id + ".app", "输入法", false},
		{"Internet Plug-Ins/" + id + ".plugin", "浏览器插件", false},
		{"PreferencePanes/" + id + ".prefPane", "偏好设置面板", false},
		{"QuickLook/" + id + ".qlgenerator", "快速查看", false},
		{"Services/" + id + ".workflow", "服务", false},
		{"Spotlight/" + id + ".mdimporter", "聚焦插件", false},
		{"Screen Savers/" + id + ".saver", "屏幕保护", false},
		{"Frameworks/" + id + ".framework", "框架", false},
		{"ColorPickers/" + id + ".colorPicker", "取色器", false},
		{"Contextual Menu Items/" + id + ".plugin", "右键菜单", false},
		{"Mail/Bundles/" + id + ".mailbundle", "邮件插件", false},
		{"Audio/Plug-Ins/Components/" + id + ".component", "音频插件", false},
		{"Audio/Plug-Ins/VST/" + id + ".vst", "音频插件", false},
		{"Audio/Plug-Ins/VST3/" + id + ".vst3", "音频插件", false},
		{"Audio/Plug-Ins/Digidesign/" + id + ".dpm", "音频插件", false},
	}
	var out []rules.Related
	for _, item := range items {
		if ctx.Err() != nil {
			break
		}
		if associationHasOtherOwner(residualStem(filepath.Base(item.rel)), id, owners) {
			continue
		}
		path := filepath.Join(home, "Library", item.rel)
		fi, err := os.Lstat(path)
		if err != nil || fi.Mode()&os.ModeSymlink != 0 || (!fi.IsDir() && !fi.Mode().IsRegular()) {
			continue
		}
		out = append(out, rules.Related{ID: "uninstall.bundle-residual", Name: item.category, Category: item.category, Reason: "按 Bundle ID 匹配", Root: filepath.Dir(path), Path: path, Personal: item.personal})
	}
	return out
}

func bundleResidualID(id string) bool {
	if len(id) < 3 || len(id) > 240 || !strings.Contains(id, ".") || strings.Contains(id, "..") {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func residualStem(name string) string {
	lower := strings.ToLower(name)
	for _, ext := range []string{".binarycookies", ".savedstate", ".qlgenerator", ".mailbundle", ".colorpicker", ".prefpane", ".component", ".framework", ".workflow", ".mdimporter", ".plugin", ".plist", ".vst3", ".app", ".saver", ".vst", ".dpm"} {
		if strings.HasSuffix(lower, ext) && len(name) > len(ext) {
			return name[:len(name)-len(ext)]
		}
	}
	return name
}

func privilegedHelperExists(ctx context.Context, id string) bool {
	if !bundleResidualID(id) {
		return false
	}
	root := "/Library/PrivilegedHelperTools"
	for _, name := range boundedNames(root, 2000) {
		if ctx.Err() != nil {
			return false
		}
		stem := residualStem(name)
		if !strings.EqualFold(stem, id) && !strings.HasPrefix(strings.ToLower(stem), strings.ToLower(id)+".") {
			continue
		}
		if fi, err := os.Lstat(filepath.Join(root, name)); err == nil && fi.Mode().IsRegular() && fi.Mode()&os.ModeSymlink == 0 {
			return true
		}
	}
	return false
}

func systemHelperExists(ctx context.Context, root, id string) bool {
	if id == "" {
		return false
	}
	for _, name := range boundedNames(root, 2000) {
		if ctx.Err() != nil {
			return false
		}
		if name != id+".plist" && !(strings.HasPrefix(name, id+".") && strings.HasSuffix(name, ".plist") && len(name) > len(id)+len("..plist")) {
			continue
		}
		if fi, err := os.Lstat(filepath.Join(root, name)); err == nil && fi.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func boundedNames(path string, limit int) []string {
	if limit <= 0 {
		return nil
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	names, _ := f.Readdirnames(limit)
	return names
}

// Homebrew keeps a symlink to an installed app in Caskroom/<cask>/<version>.
// Inspect that evidence only; never execute brew or an application uninstaller.
func homebrewCask(ctx context.Context, app string) string {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	roots := []string{"/opt/homebrew/Caskroom", "/usr/local/Caskroom"}
	if brew, err := exec.LookPath("brew"); err == nil {
		roots = append(roots, filepath.Join(filepath.Dir(filepath.Dir(brew)), "Caskroom"))
	}
	return caskForApp(ctx, app, roots)
}

func caskForApp(ctx context.Context, app string, roots []string) string {
	budget := 4000
	for _, root := range roots {
		if ctx.Err() != nil {
			return ""
		}
		for _, cask := range boundedNames(root, min(budget, 2000)) {
			if ctx.Err() != nil {
				return ""
			}
			budget--
			for _, version := range boundedNames(filepath.Join(root, cask), min(budget, 100)) {
				budget--
				if ctx.Err() != nil || budget <= 0 {
					return ""
				}
				link := filepath.Join(root, cask, version, filepath.Base(app))
				fi, err := os.Lstat(link)
				if err != nil || fi.Mode()&os.ModeSymlink == 0 {
					continue
				}
				target, err := filepath.EvalSymlinks(link)
				if err == nil && target == app {
					return cleanLabel(cask)
				}
			}
			if budget <= 0 {
				return ""
			}
		}
	}
	return ""
}

func launchAgentHasOtherOwner(name, id string, owners map[string][]string) bool {
	id = strings.ToLower(id)
	stem, ok := strings.CutSuffix(strings.ToLower(name), ".plist")
	if !ok || stem == "" || stem == id {
		return false
	}
	// Omit helpers only when a more specific installed bundle id owns the stem.
	// A shorter prefix such as com.vendor must not steal com.vendor.app.plist.
	for other := range owners {
		other = strings.ToLower(other)
		if other == id || len(other) <= len(id) {
			continue
		}
		if stem == other || strings.HasPrefix(stem, other+".") {
			return true
		}
	}
	return false
}
