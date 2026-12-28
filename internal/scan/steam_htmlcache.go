package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/amlun/sweep/internal/rules"
)

// Steam htmlcache is a Chromium profile. Only known regenerable cache leaves
// may be offered; cookies, history, storage and login state stay in place.
var (
	steamHTMLCacheLeaves = []string{"Cache", "Code Cache", "GPUCache", "ShaderCache", "DawnCache", "DawnGraphiteCache", "DawnWebGPUCache", "GrShaderCache", "GraphiteDawnCache", "Application Cache"}
	steamHTMLCacheShared = []string{"component_crx_cache"}
	steamHTMLCacheKept   = []string{"Cookies", "History", "Local Storage", "IndexedDB", "Session Storage", "Network", "Preferences", "Login Data", "Web Data", "blob_storage", "File System", "databases", "Service Worker"}
)

func steamHTMLCacheRoot(root string) bool {
	return strings.HasSuffix(root, "/Application Support/Steam/htmlcache") || strings.HasSuffix(root, "/Application Support/Steam/config/htmlcache")
}

func steamHTMLCacheLeafName(name string) bool {
	return slices.Contains(steamHTMLCacheLeaves, name) || slices.Contains(steamHTMLCacheShared, name)
}

func steamHTMLCacheKeptName(name string) bool {
	return slices.Contains(steamHTMLCacheKept, name)
}

func scanSteamHTMLCache(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if err := securePath(scope.Root); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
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
		policy.exact = path
		options := o
		options.policy = &policy
		return offerCleanupPath(ctx, scope, options, r, tick, add, path)
	}
	offerLeaves := func(dir string) error {
		for _, leaf := range steamHTMLCacheLeaves {
			if err := scan(filepath.Join(dir, leaf)); err != nil {
				return err
			}
		}
		return scanServiceWorkerCache(ctx, filepath.Join(dir, "Service Worker", "CacheStorage"), scope, o, r, tick, add)
	}
	if err := offerLeaves(scope.Root); err != nil {
		return err
	}
	for _, leaf := range steamHTMLCacheShared {
		if err := scan(filepath.Join(scope.Root, leaf)); err != nil {
			return err
		}
	}
	err := eachDir(ctx, scope.Root, func(profile os.DirEntry) error {
		if !profile.IsDir() || !oneDirectoryName(profile.Name()) || steamHTMLCacheLeafName(profile.Name()) || steamHTMLCacheKeptName(profile.Name()) {
			return nil
		}
		return offerLeaves(filepath.Join(scope.Root, profile.Name()))
	})
	if ctx.Err() != nil || errors.Is(err, errLimit) {
		return err
	}
	if err != nil {
		r.warnError(err)
	}
	return nil
}

func validateSteamHTMLCachePath(scope rules.Cleanup, path string) error {
	rel, err := filepath.Rel(scope.Root, path)
	if err != nil {
		return errors.New("Steam 缓存路径已变化，已保留")
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) == 1 && steamHTMLCacheLeafName(parts[0]) {
		return nil
	}
	if len(parts) == 2 && oneDirectoryName(parts[0]) && !steamHTMLCacheKeptName(parts[0]) && !steamHTMLCacheLeafName(parts[0]) && slices.Contains(steamHTMLCacheLeaves, parts[1]) {
		return nil
	}
	if len(parts) >= 4 && parts[0] == "Service Worker" && parts[1] == "CacheStorage" && oneDirectoryName(parts[2]) && oneDirectoryName(parts[3]) {
		return nil
	}
	if len(parts) >= 5 && oneDirectoryName(parts[0]) && !steamHTMLCacheKeptName(parts[0]) && parts[1] == "Service Worker" && parts[2] == "CacheStorage" && oneDirectoryName(parts[3]) && oneDirectoryName(parts[4]) {
		return nil
	}
	return errors.New("Steam 缓存路径已变化，已保留")
}
