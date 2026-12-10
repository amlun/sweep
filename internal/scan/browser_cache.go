package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/rules"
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
		}
		return add(e)
	}
	if err := securePath(scope.Root); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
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
			if err := scan(filepath.Join(scope.Root, profile.Name(), leaf)); err != nil {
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

func validateBrowserCachePath(scope rules.Cleanup, path string) error {
	if browserCacheMetadataFragment(scope, path) {
		return errors.New("缓存索引和共享数据不能单独清理，已保留")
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
