package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/amlun/sweep/internal/rules"
)

var figmaVersion = regexp.MustCompile("^v[0-9]+$")

func validProfileName(scope rules.Cleanup, name string) bool {
	return oneDirectoryName(name) && (filepath.Base(scope.Root) != "DesktopProfile" || figmaVersion.MatchString(name))
}

// Enumerate direct profiles and probe only engine-defined paths inside them.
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
		r.warn("应用缓存目录结构不符合预期")
		return nil
	}
	held, note, err := processHold(ctx, o, scope.Processes)
	if err != nil {
		return err
	}
	return continueScan(ctx, r, eachDir(ctx, scope.Root, func(profile os.DirEntry) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !validProfileName(scope, profile.Name()) {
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
		depth := 0
		if scope.WholeProfileLeaf {
			// Snapshot the entire store. Never offer fragments of a fresh or busy cache.
			depth = maxCleanupCandidateDepth
		}
		for _, leaf := range scope.ProfileLeaves {
			if err := ctx.Err(); err != nil {
				return err
			}
			path := filepath.Join(profilePath, leaf)
			if IsProtected(path, o.ProtectedPaths) {
				continue
			}
			if err := securePath(filepath.Dir(path)); err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					r.warnError(err)
				}
				continue
			}
			info, err := os.Lstat(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				r.warnError(err)
				continue
			}
			if !info.IsDir() {
				continue
			}
			if held {
				if err := addHeldCandidate(ctx, scope, o, path, note, tick, add); err != nil {
					return err
				}
				continue
			}
			if err := deepCandidate(ctx, scope.Root, path, scope.Category, depth, o, r, tick, add); err != nil {
				return err
			}
		}
		return nil
	}))
}

func addHeldCandidate(ctx context.Context, scope rules.Cleanup, o Options, path, note string, tick func(int64), add func(Entry) error) error {
	if err := securePath(path); err != nil {
		return nil
	}
	e, err := captureInScope(ctx, scope.Root, path, scope.Category, tick)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}
	if e.Size == 0 {
		return nil
	}
	e = withRule(e, o.policy)
	e.Removable = false
	e.Note = note
	e = withHoldSnapshot(ctx, scope.Root, path, e, o.policy, tick)
	if e.PolicyHold == "" && knownRunningHold(note) {
		e.PolicyHold = note
	}
	return add(e)
}

func validateProfileCachePath(scope rules.Cleanup, path string) error {
	rel, err := filepath.Rel(scope.Root, path)
	name, _, ok := strings.Cut(rel, string(filepath.Separator))
	if err == nil && ok && validProfileName(scope, name) {
		for _, leaf := range scope.ProfileLeaves {
			cache := filepath.Join(scope.Root, name, leaf)
			if path != cache && (scope.WholeProfileLeaf || !within(cache, path)) {
				continue
			}
			if err := securePath(path); err != nil {
				return errors.New("应用缓存目录无法确认，已保留")
			}
			info, err := os.Lstat(cache)
			if err == nil && info.IsDir() {
				return nil
			}
			break
		}
	}
	return errors.New("应用缓存路径已变化，重新扫描")
}
