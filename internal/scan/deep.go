package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Explore several levels before measuring a whole subtree. A fresh sibling
// should not hide an older cache directory nested beside it.
const maxCleanupCandidateDepth = 4

// isCoveredByProtection reports whether path itself or an ancestor is protected.
func isCoveredByProtection(path string, protected []string) bool {
	for _, p := range protected {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			continue
		}
		if strings.EqualFold(path, p) || p == string(filepath.Separator) || path == string(filepath.Separator) || pathBelow(p, path) {
			return true
		}
	}
	return false
}

func ownsNarrowerRoot(path string, owned []string) bool {
	for _, root := range owned {
		if pathBelow(path, root) {
			return true
		}
	}
	return false
}

// containsProtectedDescendant reports whether a protected path is strictly below path.
func containsProtectedDescendant(path string, protected []string) bool {
	for _, p := range protected {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			continue
		}
		if pathBelow(path, p) {
			return true
		}
	}
	return false
}

// IsProtected also protects an ancestor candidate that contains a protected path.
func IsProtected(path string, protected []string) bool {
	if isCoveredByProtection(path, protected) {
		return true
	}
	for _, p := range protected {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			continue
		}
		if pathBelow(path, p) {
			return true
		}
	}
	return false
}

func pathBelow(root, path string) bool {
	if len(path) <= len(root) || path[len(root)] != filepath.Separator {
		return false
	}
	// Default APFS compares names without regard to case. Do not resolve links.
	return strings.EqualFold(path[:len(root)], root)
}

func deepCandidate(ctx context.Context, root, path, category string, depth int, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	o.locate(path, "检查"+category)
	if isCoveredByProtection(path, o.ProtectedPaths) {
		return nil
	}
	if err := securePath(path); err != nil {
		r.warnError(err)
		return nil
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		r.warnError(err)
		return nil
	}
	_, entries, err := deepTree(ctx, root, path, category, depth, rootInfo, o, tick)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		r.warnError(err)
		return nil
	}
	for _, entry := range entries {
		if err := securePath(entry.Path); err != nil {
			r.warnError(err)
			continue
		}
		if err := add(entry); err != nil {
			return err
		}
	}
	return nil
}

// deepTree fingerprints each file once. It retains at most Limit+1 candidates,
// replacing child candidates with their parent only when the entire parent is old.
func deepTree(ctx context.Context, root, path, category string, depth int, rootInfo os.FileInfo, o Options, tick func(int64)) (treeSnapshot, []Entry, error) {
	var snap treeSnapshot
	if err := ctx.Err(); err != nil {
		return snap, nil, err
	}
	if isCoveredByProtection(path, o.ProtectedPaths) {
		return snap, nil, nil
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return snap, nil, err
	}
	if differentDevice(rootInfo, fi) {
		return snap, nil, errors.New("mount point excluded")
	}
	if fi.Mode()&os.ModeSymlink != 0 || harmlessSpecial(fi.Mode()) {
		snap, err = snapshot(ctx, path, nil, depth)
		return snap, nil, err
	}
	var entries []Entry
	if !fi.IsDir() {
		if !fi.Mode().IsRegular() {
			return snap, nil, errors.New("unsupported special file")
		}
		snap = treeSnapshot{size: fi.Size(), newest: fi.ModTime(), fingerprint: stamp(path, fi)}
		tick(fi.Size())
	} else if depth >= maxCleanupCandidateDepth {
		// Keep checking volume boundaries inside this subtree too. A mounted
		// directory below a cache root must not be swept with its parent.
		snap, err = snapshotOnDevice(ctx, path, tick, depth, rootInfo)
	} else {
		snap.newest = fi.ModTime()
		snap.fingerprint = stamp(path, fi)
		sharedBlocks := false
		err = eachDir(ctx, path, func(de os.DirEntry) error {
			if o.policy != nil && o.policy.scope.ChromiumCache && strings.HasPrefix(strings.ToLower(de.Name()), "data_") {
				sharedBlocks = true
			}
			child, candidates, e := deepTree(ctx, root, filepath.Join(path, de.Name()), category, depth+1, rootInfo, o, tick)
			if e != nil {
				return e
			}
			snap.size += child.size
			if child.newest.After(snap.newest) {
				snap.newest = child.newest
			}
			for i, b := range child.fingerprint {
				snap.fingerprint[i] ^= b
			}
			room := max(0, o.Limit+1-len(entries))
			entries = append(entries, candidates[:min(room, len(candidates))]...)
			return nil
		})
		if sharedBlocks {
			entries = nil // A block-file store is one unit, including external f_* files.
		}
	}
	if err != nil {
		return snap, nil, err
	}
	if fi.IsDir() {
		after, err := os.Lstat(path)
		if err != nil {
			return snap, nil, err
		}
		if !unchanged(fi, after) {
			return snap, nil, errors.New("file changed while scanning")
		}
	}
	recent := snap.newest.After(o.Now.AddDate(0, 0, -o.CacheDays))
	if snap.size > 0 && !IsProtected(path, o.ProtectedPaths) && (!recent || len(entries) == 0) {
		if o.policy != nil && browserCacheMetadataFragment(o.policy.scope, path) {
			return snap, entries, nil
		}
		if o.policy != nil && !fi.IsDir() {
			held, err := cacheCompanionHold(ctx, o.policy.scope, path)
			if err != nil {
				return snap, nil, err
			}
			if held {
				return snap, entries, nil
			}
		}
		entry := withRule(Entry{Path: path, Root: root, Name: fi.Name(), Category: category, Note: "已超过保留期限", Size: snap.size, Modified: fi.ModTime(), Directory: fi.IsDir(), Removable: true, info: fi, fingerprint: snap.fingerprint}, o.policy)
		if o.policy != nil && o.policy.idle {
			open, known, err := occupancyState(ctx, o.policy, o.openFiles, path)
			if err != nil {
				return snap, nil, err
			}
			if known && open || !known {
				entries = []Entry{applyOccupancy(entry, open, known)}
				return snap, entries, nil
			}
		}
		if recent {
			entry = holdRecent(entry)
		}
		entries = []Entry{entry}
	}
	return snap, entries, nil
}
