package scan

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/rules"
)

var (
	serviceWorkerHost  = regexp.MustCompile(`https?://[A-Za-z0-9.-]+`)
	protectedSWDomains = []string{"capcut.com", "photopea.com", "pixlr.com", "docs.google.com", "sheets.google.com", "slides.google.com", "drive.google.com", "mail.google.com", "github.com", "gitlab.com", "codepen.io", "codesandbox.io", "replit.com", "stackblitz.com", "notion.so", "figma.com", "linear.app", "excalidraw.com"}
)

// Browser caches are indivisible leaves: index and shared blocks travel with
// their payload. Owner and open-file checks remain mandatory at execution.
func scanBrowserProfiles(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	scan := func(path string) error {
		fi, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			r.warnError(err)
			return nil
		}
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return nil
		}
		policy := *o.policy
		policy.scope.Root = filepath.Dir(path)
		policy.scope.BrowserProfiles = false
		policy.exact = path
		policy.cutoff = time.Time{}
		if err := securePath(path); err != nil {
			r.warnError(err)
			return nil
		}
		e, err := capture(ctx, policy.scope.Root, path, scope.Category, tick)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.warnError(err)
			return nil
		}
		if e.Size == 0 || IsProtected(path, o.ProtectedPaths) {
			return nil
		}
		e = withRule(e, &policy)
		checks := newRecycleChecks()
		checks.openFiles = o.openFiles
		if err := policy.validate(ctx, e, treeSnapshot{}, checks); err != nil {
			e.Removable = false
			e.Note = err.Error()
			if reason, ok := holdReason(err); ok {
				e.PolicyHold = reason
			} else if confirmableHold(err.Error()) {
				e.PolicyHold = err.Error()
			}
		}
		return add(e)
	}
	if err := securePath(scope.Root); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
	if strings.HasSuffix(scope.Root, "/Caches/com.apple.Safari") {
		return scanSafariCacheChildren(ctx, scope, o, r, tick, add)
	}
	if feishuUserCacheRoot(scope.Root) {
		return scanFeishuCacheChildren(ctx, scope, o, r, tick, add, scan)
	}
	profiles, shared := rules.BrowserLeaves(scope.Root)
	if len(profiles) == 0 {
		return scan(scope.Root)
	}
	for _, leaf := range shared {
		if err := scan(filepath.Join(scope.Root, leaf)); err != nil {
			return err
		}
	}
	err := eachDir(ctx, scope.Root, func(profile os.DirEntry) error {
		if !profile.IsDir() || !oneDirectoryName(profile.Name()) {
			return nil
		}
		for _, leaf := range profiles {
			path := filepath.Join(scope.Root, profile.Name(), leaf)
			if leaf == "Service Worker/CacheStorage" {
				if err := scanServiceWorkerCache(ctx, path, scope, o, r, tick, add); err != nil {
					return err
				}
				continue
			}
			if err := scan(path); err != nil {
				return err
			}
		}
		return nil
	})
	if ctx.Err() != nil || errors.Is(err, errLimit) {
		return err
	}
	if err != nil {
		r.warnError(err)
	}
	return nil
}

func feishuUserCacheRoot(root string) bool {
	return strings.HasSuffix(root, "/Caches/LarkShell") || strings.HasSuffix(root, "/Caches/LarkInternational")
}

func feishuSandboxCacheRoot(root string) bool {
	return strings.HasSuffix(root, "/Containers/com.bytedance.macos.feishu/Data/Library/Caches")
}

func skipFeishuSecurity(name string) bool {
	return strings.EqualFold(name, "security")
}

func feishuSecurityKept(path string) bool {
	for _, root := range []string{"/Caches/LarkShell/", "/Caches/LarkInternational/", "/Containers/com.bytedance.macos.feishu/Data/Library/Caches/"} {
		i := strings.Index(path, root)
		if i < 0 {
			continue
		}
		for _, part := range strings.Split(path[i+len(root):], "/") {
			if skipFeishuSecurity(part) {
				return true
			}
		}
	}
	return false
}

func scanFeishuCacheChildren(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error, scan func(string) error) error {
	return continueScan(ctx, r, eachDir(ctx, scope.Root, func(de os.DirEntry) error {
		if skipFeishuSecurity(de.Name()) {
			return nil
		}
		path := filepath.Join(scope.Root, de.Name())
		if de.IsDir() && (de.Name() == "LarkShell" || de.Name() == "LarkInternational") {
			return eachDir(ctx, path, func(child os.DirEntry) error {
				if skipFeishuSecurity(child.Name()) {
					return nil
				}
				return scan(filepath.Join(path, child.Name()))
			})
		}
		return scan(path)
	}))
}

func scanSafariCacheChildren(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	return continueScan(ctx, r, eachDir(ctx, scope.Root, func(de os.DirEntry) error {
		name := de.Name()
		switch strings.ToLower(name) {
		case "webkitcache", "webkit", "tabsnapshots", "cache.db", "cache.db-shm", "cache.db-wal":
			return nil
		}
		path := filepath.Join(scope.Root, name)
		policy := *o.policy
		policy.scope.Root = scope.Root
		policy.exact = path
		policy.cutoff = time.Time{}
		if err := securePath(path); err != nil {
			return nil
		}
		e, err := capture(ctx, scope.Root, path, scope.Category, tick)
		if err != nil || e.Size == 0 || IsProtected(path, o.ProtectedPaths) {
			return nil
		}
		e = withRule(e, &policy)
		return add(e)
	}))
}

func scanServiceWorkerCache(ctx context.Context, cachePath string, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if err := securePath(cachePath); err != nil {
		return nil
	}
	return continueScan(ctx, r, eachDir(ctx, cachePath, func(origin os.DirEntry) error {
		if !origin.IsDir() || !oneDirectoryName(origin.Name()) {
			return nil
		}
		originPath := filepath.Join(cachePath, origin.Name())
		if serviceWorkerOriginKept(originPath) {
			return nil
		}
		return eachDir(ctx, originPath, func(cache os.DirEntry) error {
			if !cache.IsDir() || !oneDirectoryName(cache.Name()) || cache.Name() == "index.txt" {
				return nil
			}
			path := filepath.Join(originPath, cache.Name())
			if scope.BrowserCache {
				policy := *o.policy
				policy.scope.Root = filepath.Dir(path)
				policy.scope.BrowserProfiles = false
				policy.exact = path
				policy.cutoff = time.Time{}
				if err := securePath(path); err != nil {
					return nil
				}
				e, err := capture(ctx, policy.scope.Root, path, scope.Category, tick)
				if err != nil || e.Size == 0 || IsProtected(path, o.ProtectedPaths) {
					return nil
				}
				e = withRule(e, &policy)
				checks := newRecycleChecks()
				checks.openFiles = o.openFiles
				if err := policy.validate(ctx, e, treeSnapshot{}, checks); err != nil {
					e.Removable = false
					e.Note = err.Error()
					if reason, ok := holdReason(err); ok {
						e.PolicyHold = reason
					} else if confirmableHold(err.Error()) {
						e.PolicyHold = err.Error()
					}
				}
				return add(e)
			}
			return offerCleanupPath(ctx, scope, o, r, tick, add, scope.Root, path)
		})
	}))
}

func serviceWorkerOriginKept(originPath string) bool {
	index := filepath.Join(originPath, "index.txt")
	info, err := os.Lstat(index)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return true
	}
	f, err := os.Open(index)
	if err != nil {
		return true
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return true
	}
	hosts := serviceWorkerHost.FindAll(data, 32)
	if len(hosts) == 0 {
		return true
	}
	for _, host := range hosts {
		name := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(string(host), "https://"), "http://"))
		for _, domain := range protectedSWDomains {
			if strings.Contains(name, domain) {
				return true
			}
		}
	}
	return false
}

func validateBrowserCachePath(scope rules.Cleanup, path string) error {
	if browserCacheMetadataFragment(scope, path) {
		return errors.New("缓存索引和共享数据不能单独清理，已保留")
	}
	if feishuUserCacheRoot(path) || feishuSecurityKept(path) {
		return errors.New("飞书缓存路径已变化，已保留")
	}
	if feishuUserCacheRoot(scope.Root) {
		rel, err := filepath.Rel(scope.Root, path)
		if err != nil {
			return err
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) == 1 && oneDirectoryName(parts[0]) && !skipFeishuSecurity(parts[0]) {
			return nil
		}
		if len(parts) == 2 && (parts[0] == "LarkShell" || parts[0] == "LarkInternational") && oneDirectoryName(parts[1]) && !skipFeishuSecurity(parts[1]) {
			return nil
		}
		return errors.New("飞书缓存路径已变化，已保留")
	}
	if feishuUserCacheRoot(filepath.Dir(scope.Root)) {
		rel, err := filepath.Rel(scope.Root, path)
		if err == nil && oneDirectoryName(rel) && !skipFeishuSecurity(rel) {
			return nil
		}
		return errors.New("飞书缓存路径已变化，已保留")
	}
	if !scope.BrowserProfiles {
		return nil
	}
	rel, err := filepath.Rel(scope.Root, path)
	if err != nil {
		return err
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) >= 2 && oneDirectoryName(parts[0]) && (parts[1] == "Cache" || parts[1] == "Code Cache") {
		return nil
	}
	if len(parts) >= 5 && oneDirectoryName(parts[0]) && parts[1] == "Service Worker" && parts[2] == "CacheStorage" && oneDirectoryName(parts[3]) && oneDirectoryName(parts[4]) {
		return nil
	}
	return errors.New("浏览器缓存路径已变化，已保留")
}

// Old index files, WebKit's salt/blobs and Chromium's shared block files can still
// describe recent cache entries. Keep them when splitting a mixed-age cache.
// They may be included in a parent candidate only if that entire tree is old.
func browserCacheMetadataFragment(scope rules.Cleanup, path string) bool {
	if !scope.BrowserCache && !scope.ChromiumCache {
		return false
	}
	rel, err := filepath.Rel(scope.Root, path)
	if err != nil {
		return true
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if scope.BrowserProfiles && len(parts) >= 2 {
		parts = parts[2:] // profile and Cache / Code Cache
	}
	for _, part := range parts {
		name := strings.ToLower(part)
		if strings.HasPrefix(name, "data_") || scope.ChromiumCache && strings.HasPrefix(name, "f_") {
			return true
		}
		switch name {
		case "index", "index-dir", "the-real-index", "salt", "blobs":
			return true
		}
	}
	return false
}

func validateServiceWorkerCachePath(root, path string) error {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return errors.New("缓存路径已变化，已保留")
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) == 2 && oneDirectoryName(parts[0]) && oneDirectoryName(parts[1]) {
		return nil
	}
	if len(parts) >= 5 && oneDirectoryName(parts[0]) && parts[1] == "Service Worker" && parts[2] == "CacheStorage" && oneDirectoryName(parts[3]) && oneDirectoryName(parts[4]) {
		return nil
	}
	return errors.New("缓存路径已变化，已保留")
}
