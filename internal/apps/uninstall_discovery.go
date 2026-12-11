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
		out = append(out, rules.Related{ID: "uninstall.launch-agent", Name: "用户启动项", Category: "启动项", Reason: "按完整 Bundle ID 或点分隔的辅助项名称匹配；移入废纸篓不会卸载正在运行的服务", Root: root, Path: path})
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
			out = append(out, rules.Related{ID: "uninstall.derived-personal", Name: "应用关联数据", Category: "关联数据 · 可能含个人数据", Reason: "按完整 Bundle ID 的点分隔后缀匹配，可能包含个人配置和文档", Root: root, Path: path, Personal: true})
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
