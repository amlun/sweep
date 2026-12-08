package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/amlun/sweep/internal/rules"
)

// scanProfileCaches limits WebStorage cleanup to the editor's CacheStorage
// directory inside each direct profile. Other profile data stays out of the
// candidate tree entirely.
func scanProfileCaches(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := securePath(scope.Root); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
	rootInfo, err := os.Lstat(scope.Root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		r.warnError(err)
		return nil
	}
	if !rootInfo.IsDir() || rootInfo.Mode()&os.ModeSymlink != 0 {
		r.warn("编辑器缓存目录结构不符合预期")
		return nil
	}
	if held, _, err := processHold(ctx, o, scope.Processes); err != nil {
		return err
	} else if held {
		return nil
	}
	return eachDir(ctx, scope.Root, func(profile os.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !oneDirectoryName(profile.Name()) {
			return nil
		}
		profilePath := filepath.Join(scope.Root, profile.Name())
		profileInfo, err := os.Lstat(profilePath)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			r.warnError(err)
			return nil
		}
		if !profileInfo.IsDir() || profileInfo.Mode()&os.ModeSymlink != 0 || IsProtected(profilePath, o.ProtectedPaths) {
			return nil
		}
		cachePath := filepath.Join(profilePath, "CacheStorage")
		cacheInfo, err := os.Lstat(cachePath)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			r.warnError(err)
			return nil
		}
		if !cacheInfo.IsDir() || cacheInfo.Mode()&os.ModeSymlink != 0 || IsProtected(cachePath, o.ProtectedPaths) {
			return nil
		}
		if err := securePath(cachePath); err != nil {
			r.warnError(err)
			return nil
		}
		return deepCandidate(ctx, scope.Root, cachePath, scope.Category, 0, o, r, tick, add)
	})
}

func validateProfileCachePath(root, path string) error {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return errors.New("编辑器缓存路径已变化，请重新扫描")
	}
	components := strings.Split(rel, string(filepath.Separator))
	if len(components) < 2 || !oneDirectoryName(components[0]) || components[1] != "CacheStorage" {
		return errors.New("编辑器缓存路径已变化，请重新扫描")
	}
	cacheRoot := filepath.Join(root, components[0], "CacheStorage")
	if path != cacheRoot && !within(cacheRoot, path) {
		return errors.New("编辑器缓存路径已变化，请重新扫描")
	}
	if err := securePath(path); err != nil {
		return errors.New("编辑器缓存目录无法确认，已保留")
	}
	profileInfo, err := os.Lstat(filepath.Join(root, components[0]))
	if err != nil || !profileInfo.IsDir() || profileInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("编辑器配置目录已变化，已保留")
	}
	cacheInfo, err := os.Lstat(cacheRoot)
	if err != nil || !cacheInfo.IsDir() || cacheInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("编辑器缓存目录已变化，已保留")
	}
	return nil
}
