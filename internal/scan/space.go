package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
)

// scanSpace measures readable content without creating deletion fingerprints.
func scanSpace(ctx context.Context, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if o.Scope == "" || o.Scope == string(filepath.Separator) {
		return errors.New("请选择一个具体目录")
	}
	if err := securePath(o.Scope); err != nil {
		return err
	}
	root, err := os.Stat(o.Scope)
	if err != nil {
		return err
	}
	if !root.IsDir() {
		return errors.New("scope must be a directory")
	}
	index := newSpaceIndex(o.Scope, o.Limit)
	seen := make(map[string]struct{})
	var folderAllocated int64
	var folderKnown bool
	err = eachDir(ctx, o.Scope, func(de os.DirEntry) error {
		path := filepath.Join(o.Scope, de.Name())
		o.locate(path, "计量目录")
		fi, err := os.Lstat(path)
		if err != nil {
			r.warn(err.Error())
			e := Entry{Path: path, Root: o.Scope, Name: de.Name(), State: Unavailable, Note: err.Error()}
			return add(e)
		}
		if fi.Mode()&os.ModeSymlink != 0 || differentDevice(root, fi) {
			return nil
		}
		before := r.Skipped
		measured := measureSpace(ctx, path, fi, 0, r, tick, index, seen)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		state := Complete
		if r.Skipped > before {
			state = Partial
		}
		if !measured.readable {
			state = Unavailable
		}
		e := Entry{Path: path, Root: o.Scope, Name: de.Name(), Category: "空间占用", Size: measured.logical, Allocated: measured.allocated, AllocatedKnown: measured.known, Directory: fi.IsDir(), Modified: fi.ModTime(), State: state}
		if measured.known {
			folderAllocated += measured.share
			folderKnown = true
		}
		return add(e)
	})
	if ctx.Err() == nil {
		// The root reuses the original bounded result slice, so deep subtrees
		// cannot exhaust the index budget and hide top-level entries.
		r.Allocated, r.AllocatedKnown = folderAllocated, folderKnown
		index.rootResult = Result{Entries: r.Entries, Allocated: folderAllocated, AllocatedKnown: folderKnown, Skipped: r.Skipped, Warnings: r.Warnings, Truncated: r.Truncated}
		if err != nil && !errors.Is(err, errLimit) {
			index.rootResult.Skipped++ // Run records the root read failure in Result.
			index.rootResult.Warnings = append(append([]string(nil), r.Warnings...), err.Error())
		}
		r.Space = index
	}
	return err
}

// spaceMeasure separates logical length from allocated blocks. share is the
// amount a parent may add: a repeated device/inode contributes zero so hard
// links are not summed twice. allocated is what this path itself displays.
type spaceMeasure struct {
	logical, allocated, share int64
	known, readable           bool
}

func measureSpace(ctx context.Context, path string, fi os.FileInfo, depth int, r *Result, tick func(int64), index *SpaceIndex, seen map[string]struct{}) spaceMeasure {
	if ctx.Err() != nil {
		return spaceMeasure{}
	}
	if fi.Mode()&os.ModeSymlink != 0 || harmlessSpecial(fi.Mode()) {
		return spaceMeasure{known: true, readable: true}
	}
	if fi.Mode().IsRegular() {
		tick(fi.Size())
		alloc, known := fileAllocation(fi)
		share := alloc
		if known && hasMultipleLinks(fi) {
			if id := identity(fi); id != "" {
				if _, dup := seen[id]; dup {
					share = 0
				} else {
					seen[id] = struct{}{}
				}
			}
		}
		return spaceMeasure{logical: fi.Size(), allocated: alloc, share: share, known: known, readable: true}
	}
	if !fi.IsDir() {
		r.warn("不支持的文件类型：" + path)
		return spaceMeasure{}
	}
	if depth > 128 {
		r.warn("目录层级超过限制：" + path)
		return spaceMeasure{}
	}
	var measured spaceMeasure
	before := r.Skipped
	var directory *spaceDirectory
	if index != nil {
		directory = index.directory(path)
		if directory == nil {
			index = nil // Keep measuring after the retention budget is exhausted.
		}
	}
	err := eachDir(ctx, path, func(de os.DirEntry) error {
		measured.readable = true
		child := filepath.Join(path, de.Name())
		info, err := os.Lstat(child)
		if err != nil {
			r.warn(err.Error())
			if index != nil {
				index.add(directory, Entry{Name: de.Name(), State: Unavailable})
			}
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 || differentDevice(fi, info) {
			return nil
		}
		skipped := r.Skipped
		childMeasured := measureSpace(ctx, child, info, depth+1, r, tick, index, seen)
		measured.logical += childMeasured.logical
		if childMeasured.known {
			measured.allocated += childMeasured.share
			measured.known = true
		}
		measured.readable = measured.readable || childMeasured.readable
		if index != nil {
			state := Complete
			if r.Skipped > skipped {
				state = Partial
			}
			if !childMeasured.readable {
				state = Unavailable
			}
			index.add(directory, Entry{Name: de.Name(), Size: childMeasured.logical, Allocated: childMeasured.allocated, AllocatedKnown: childMeasured.known, State: state, Directory: info.IsDir()})
		}
		return ctx.Err()
	})
	if err != nil && ctx.Err() == nil {
		r.warn(err.Error())
	}
	if directory != nil {
		directory.skipped = r.Skipped - before
		directory.logical = measured.logical
		directory.allocated = measured.allocated
		directory.allocatedKnown = measured.known
	}
	if err == nil {
		measured.known = true // An empty or fully read directory has a real zero when nothing was allocated.
	}
	measured.share = measured.allocated
	measured.readable = measured.readable || err == nil
	return measured
}
