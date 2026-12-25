package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/amlun/sweep/internal/rules"
)

const maxSandboxContainers = 20000

func scanSandboxCaches(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	return eachContainer(ctx, scope.Root, r, func(id, dir string) error {
		if skipSandboxContainer(id) {
			return nil
		}
		cache := filepath.Join(dir, "Data/Library/Caches")
		return scanCacheChildren(ctx, scope, o, r, tick, add, cache, id)
	})
}

func scanGroupContainerCaches(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	return eachContainer(ctx, scope.Root, r, func(id, dir string) error {
		if skipAppleContainer(id) {
			return nil
		}
		for _, leaf := range []string{"Logs", "Library/Logs"} {
			if err := scanCacheChildren(ctx, scope, o, r, tick, add, filepath.Join(dir, leaf), id); err != nil {
				return err
			}
		}
		if skipProtectedGroup(id) {
			return nil
		}
		for _, leaf := range []string{"Caches", "Library/Caches", "tmp", "Library/tmp"} {
			if err := scanCacheChildren(ctx, scope, o, r, tick, add, filepath.Join(dir, leaf), id); err != nil {
				return err
			}
		}
		return nil
	})
}

func scanContainerCache(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if scope.WeChatWeb {
		return scanWeChatWebProfiles(ctx, scope, o, r, tick, add)
	}
	if strings.HasSuffix(scope.Root, "/aha/users") || strings.HasSuffix(scope.Root, "/iron/users") {
		return scanFeishuSandboxProfiles(ctx, scope, o, r, tick, add)
	}
	if strings.HasSuffix(scope.Root, "/cefcache") {
		return scanWeComCefCache(ctx, scope, o, r, tick, add)
	}
	if containerCacheChildren(scope.Root) {
		if containerTmpRoot(scope.Root) {
			return scanContainerTmpChildren(ctx, scope, o, r, tick, add)
		}
		return scanCacheChildren(ctx, scope, o, r, tick, add, scope.Root, containerBundleID(scope.Root))
	}
	if feishuSandboxCacheRoot(scope.Root) {
		return scanFeishuCacheChildren(ctx, scope, o, r, tick, add, func(path string) error {
			return offerCleanupPath(ctx, scope, o, r, tick, add, scope.Root, path)
		})
	}
	return offerCleanupPath(ctx, scope, o, r, tick, add, scope.Root, scope.Root)
}

func appleContainerLeaf(root string) bool {
	return strings.Contains(root, "/Containers/com.apple.") && (strings.HasSuffix(root, "/Data/Library/Caches") || strings.HasSuffix(root, "/Data/tmp"))
}

func containerTmpRoot(root string) bool {
	return strings.HasSuffix(root, "/Containers/com.utmapp.UTM/Data/tmp") || strings.HasSuffix(root, "/Containers/com.microsoft.Word/Data/tmp") || strings.HasSuffix(root, "/Containers/com.microsoft.Excel/Data/tmp")
}

func containerCacheChildren(root string) bool {
	return appleContainerLeaf(root) || containerTmpRoot(root) || strings.HasSuffix(root, "/Containers/com.tencent.WeWorkMac/Data/Library/Caches") || strings.HasSuffix(root, "/Containers/com.utmapp.UTM/Data/Library/Caches") || strings.HasSuffix(root, "/Containers/com.wuziqi.SenPlayer/Data/tmp/videoCache")
}

func skipContainerTmpName(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case "lock", "locks", "config", "session", "sessions", "clipboard", "plugin", "plugins", "plugin-market", "pluginmarket":
		return true
	}
	return strings.Contains(lower, "lock") || strings.HasPrefix(lower, "clipboard") || strings.Contains(lower, "plugin-market")
}

func skipContainerTmpChild(path string, name string) bool {
	if skipContainerTmpName(name) {
		return true
	}
	info, err := os.Lstat(path)
	if err != nil {
		return true
	}
	mode := info.Mode()
	return mode&os.ModeSocket != 0 || mode&os.ModeNamedPipe != 0 || mode&os.ModeDevice != 0
}

func scanContainerTmpChildren(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if err := securePath(scope.Root); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
	bundle := containerBundleID(scope.Root)
	return continueScan(ctx, r, eachDir(ctx, scope.Root, func(de os.DirEntry) error {
		path := filepath.Join(scope.Root, de.Name())
		if skipContainerTmpChild(path, de.Name()) {
			return nil
		}
		if bundle != "" {
			if hold, note, err := o.holdRunningBundle(ctx, bundle); err != nil {
				return err
			} else if hold {
				return addHeldPath(ctx, scope, o, scope.Root, path, note, tick, add)
			}
		}
		return offerCleanupPath(ctx, scope, o, r, tick, add, scope.Root, path)
	}))
}

func scanCrashReporter(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if err := securePath(scope.Root); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
	cutoff := o.Now.AddDate(0, 0, -scope.MinAgeDays)
	return continueScan(ctx, r, eachDir(ctx, scope.Root, func(de os.DirEntry) error {
		path := filepath.Join(scope.Root, de.Name())
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		if info.ModTime().After(cutoff) {
			return nil
		}
		return offerCleanupPath(ctx, scope, o, r, tick, add, scope.Root, path)
	}))
}

func containerBundleID(root string) string {
	const marker = "/Containers/"
	i := strings.Index(root, marker)
	if i < 0 {
		return ""
	}
	rest := root[i+len(marker):]
	id, _, _ := strings.Cut(rest, "/")
	return id
}

func scanDiagnosticReports(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	return offerCleanupPath(ctx, scope, o, r, tick, add, scope.Root, scope.Root)
}

func scanWeChatWebProfiles(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	return continueScan(ctx, r, eachDir(ctx, scope.Root, func(profile os.DirEntry) error {
		if !profile.IsDir() || !oneDirectoryName(profile.Name()) {
			return nil
		}
		base := filepath.Join(scope.Root, profile.Name())
		if err := offerCleanupPath(ctx, scope, o, r, tick, add, scope.Root, filepath.Join(base, "Cache")); err != nil {
			return err
		}
		return scanServiceWorkerCache(ctx, filepath.Join(base, "Service Worker/CacheStorage"), scope, o, r, tick, add)
	}))
}

func scanFeishuSandboxProfiles(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	leaf := "profile_explorer/Service Worker/CacheStorage"
	if strings.HasSuffix(scope.Root, "/iron/users") {
		leaf = "profile_main/Service Worker/CacheStorage"
	}
	return continueScan(ctx, r, eachDir(ctx, scope.Root, func(user os.DirEntry) error {
		if !user.IsDir() || !oneDirectoryName(user.Name()) {
			return nil
		}
		return offerCleanupPath(ctx, scope, o, r, tick, add, scope.Root, filepath.Join(scope.Root, user.Name(), leaf))
	}))
}

func scanWeComCefCache(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	return continueScan(ctx, r, eachDir(ctx, scope.Root, func(profile os.DirEntry) error {
		name := profile.Name()
		if !profile.IsDir() || name != "Default" && !strings.HasPrefix(name, "wew_") {
			return nil
		}
		base := filepath.Join(scope.Root, name)
		for _, leaf := range []string{"Cache", "Code Cache", "GPUCache"} {
			if err := offerCleanupPath(ctx, scope, o, r, tick, add, scope.Root, filepath.Join(base, leaf)); err != nil {
				return err
			}
		}
		return scanServiceWorkerCache(ctx, filepath.Join(base, "Service Worker/CacheStorage"), scope, o, r, tick, add)
	}))
}

func eachContainer(ctx context.Context, root string, r *Result, fn func(id, dir string) error) error {
	if err := securePath(root); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
	n := 0
	err := eachDir(ctx, root, func(de os.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		n++
		if n > maxSandboxContainers {
			r.warn("容器数量超过限制")
			return errLimit
		}
		if !de.IsDir() || strings.HasPrefix(de.Name(), ".") {
			return nil
		}
		dir := filepath.Join(root, de.Name())
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		return fn(de.Name(), dir)
	})
	if ctx.Err() != nil || errors.Is(err, errLimit) {
		return err
	}
	if err != nil {
		r.warnError(err)
	}
	return nil
}

func scanCacheChildren(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error, root, bundle string) error {
	if err := securePath(root); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
	return continueScan(ctx, r, eachDir(ctx, root, func(de os.DirEntry) error {
		path := filepath.Join(root, de.Name())
		if bundle != "" {
			if hold, note, err := o.holdRunningBundle(ctx, bundle); err != nil {
				return err
			} else if hold {
				return addHeldPath(ctx, scope, o, root, path, note, tick, add)
			}
		}
		return offerCleanupPath(ctx, scope, o, r, tick, add, root, path)
	}))
}

func offerCleanupPath(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error, root, path string) error {
	if IsProtected(path, o.ProtectedPaths) {
		return nil
	}
	if err := securePath(path); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
	held, note, err := processHold(ctx, o, scope.Processes)
	if err != nil {
		return err
	}
	if held {
		return addHeldPath(ctx, scope, o, root, path, note, tick, add)
	}
	e, err := captureInScope(ctx, root, path, scope.Category, tick)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}
	if e.Size == 0 {
		return nil
	}
	policy := *o.policy
	policy.scope.Root = root
	policy.exact = ""
	e = withRule(e, &policy)
	if o.policy.idle {
		open, known, err := occupancyState(ctx, o.policy, o.openFiles, path)
		if err != nil {
			return err
		}
		if known && open || !known {
			return add(applyOccupancy(e, open, known))
		}
	}
	if snap, snapErr := snapshot(ctx, path, tick, 0); snapErr == nil && snap.newest.After(o.Now.AddDate(0, 0, -o.CacheDays)) {
		e = holdRecent(e)
	}
	return add(e)
}

func captureInScope(ctx context.Context, root, path, category string, tick func(int64)) (Entry, error) {
	if path != root {
		return capture(ctx, root, path, category, tick)
	}
	e, err := capture(ctx, filepath.Dir(root), path, category, tick)
	if err != nil {
		return e, err
	}
	e.Root = root
	return e, nil
}

func addHeldPath(ctx context.Context, scope rules.Cleanup, o Options, root, path, note string, tick func(int64), add func(Entry) error) error {
	heldScope := scope
	heldScope.Root = root
	return addHeldCandidate(ctx, heldScope, o, path, note, tick, add)
}

func skipAppleContainer(id string) bool {
	lower := strings.ToLower(id)
	return strings.HasPrefix(lower, "com.apple.") || strings.HasPrefix(lower, "group.com.apple.") || strings.HasPrefix(lower, "systemgroup.com.apple.") || strings.Contains(lower, ".com.apple.")
}

func skipSandboxContainer(id string) bool {
	if skipAppleContainer(id) {
		return true
	}
	switch strings.ToLower(id) {
	case "com.tencent.xinwechat", "com.bytedance.macos.feishu", "com.tencent.weworkmac":
		return true
	}
	return false
}

func skipProtectedGroup(id string) bool {
	normalized := strings.TrimPrefix(strings.ToLower(id), "group.")
	switch normalized {
	case "com.tencent.xinwechat", "com.bytedance.macos.feishu", "com.tencent.weworkmac":
		return true
	}
	return false
}

func validateAlignedCachePath(scope rules.Cleanup, path string) error {
	if scope.DiagnosticReports {
		if path != scope.Root {
			return errors.New("诊断报告路径已变化，已保留")
		}
		return nil
	}
	if scope.CrashReporter {
		if filepath.Dir(path) != scope.Root {
			return errors.New("崩溃报告路径已变化，已保留")
		}
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("崩溃报告路径已变化，已保留")
		}
		return nil
	}
	if scope.SandboxCaches {
		rel, err := filepath.Rel(scope.Root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) == 5 && parts[1] == "Data" && parts[2] == "Library" && parts[3] == "Caches" && oneDirectoryName(parts[0]) && oneDirectoryName(parts[4]) && !skipSandboxContainer(parts[0]) {
			return nil
		}
		return errors.New("沙盒缓存路径已变化，已保留")
	}
	if scope.GroupCaches {
		rel, err := filepath.Rel(scope.Root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) >= 3 && oneDirectoryName(parts[0]) && !skipAppleContainer(parts[0]) {
			switch parts[1] {
			case "Logs", "Caches", "tmp":
				if len(parts) == 3 && oneDirectoryName(parts[2]) {
					return nil
				}
			case "Library":
				if len(parts) == 4 && (parts[2] == "Logs" || parts[2] == "Caches" || parts[2] == "tmp") && oneDirectoryName(parts[3]) {
					if parts[2] != "Logs" && skipProtectedGroup(parts[0]) {
						return errors.New("沙盒缓存路径已变化，已保留")
					}
					return nil
				}
			}
		}
		return errors.New("群组容器路径已变化，已保留")
	}
	if !within(scope.Root, path) && path != scope.Root {
		return errors.New("容器缓存路径已变化，已保留")
	}
	if scope.WeChatWeb {
		rel, err := filepath.Rel(scope.Root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) == 2 && oneDirectoryName(parts[0]) && parts[1] == "Cache" {
			return nil
		}
		if len(parts) == 5 && oneDirectoryName(parts[0]) && parts[1] == "Service Worker" && parts[2] == "CacheStorage" && oneDirectoryName(parts[3]) && oneDirectoryName(parts[4]) {
			return nil
		}
		return errors.New("微信网页缓存路径已变化，已保留")
	}
	if strings.HasSuffix(scope.Root, "/cefcache") {
		rel, err := filepath.Rel(scope.Root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) >= 2 && (parts[0] == "Default" || strings.HasPrefix(parts[0], "wew_")) {
			switch parts[1] {
			case "Cache", "Code Cache", "GPUCache":
				if len(parts) == 2 {
					return nil
				}
			case "Service Worker":
				if len(parts) == 5 && parts[2] == "CacheStorage" {
					return nil
				}
			}
		}
		return errors.New("企业微信缓存路径已变化，已保留")
	}
	if strings.HasSuffix(scope.Root, "/aha/users") || strings.HasSuffix(scope.Root, "/iron/users") {
		if within(scope.Root, path) && strings.HasSuffix(path, "/Service Worker/CacheStorage") {
			return nil
		}
		return errors.New("飞书缓存路径已变化，已保留")
	}
	if containerCacheChildren(scope.Root) {
		rel, err := filepath.Rel(scope.Root, path)
		if err == nil && oneDirectoryName(rel) && (!containerTmpRoot(scope.Root) || !skipContainerTmpChild(path, rel)) {
			return nil
		}
		return errors.New("沙盒缓存路径已变化，已保留")
	}
	if feishuSandboxCacheRoot(scope.Root) {
		if feishuSecurityKept(path) {
			return errors.New("飞书缓存路径已变化，已保留")
		}
		rel, err := filepath.Rel(scope.Root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) == 1 && oneDirectoryName(parts[0]) && !skipFeishuSecurity(parts[0]) && parts[0] != "LarkShell" && parts[0] != "LarkInternational" {
			return nil
		}
		if len(parts) == 2 && (parts[0] == "LarkShell" || parts[0] == "LarkInternational") && oneDirectoryName(parts[1]) && !skipFeishuSecurity(parts[1]) {
			return nil
		}
		return errors.New("飞书缓存路径已变化，已保留")
	}
	if path != scope.Root {
		return errors.New("容器缓存必须整项清理")
	}
	return nil
}
