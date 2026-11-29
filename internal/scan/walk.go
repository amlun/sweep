package scan

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// securePath rejects links in every component, including the selected root.
func securePath(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("path must be absolute and clean")
	}
	current := string(filepath.Separator)
	for _, part := range strings.Split(strings.TrimPrefix(path, current), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		fi, err := os.Lstat(current)
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symbolic link: %s", current)
		}
	}
	return nil
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// eachDir reads fixed-size batches instead of materializing huge directories.
func eachDir(ctx context.Context, path string, fn func(os.DirEntry) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch, readErr := f.ReadDir(128)
		for _, de := range batch {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := fn(de); err != nil {
				return err
			}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

type treeSnapshot struct {
	size        int64
	newest      time.Time
	fingerprint [32]byte
}

// snapshot fingerprints metadata, not file contents; any newly added child
// changes the snapshot. Symlinks are fingerprinted but never followed.
func snapshot(ctx context.Context, path string, onFile func(int64), depth int) (treeSnapshot, error) {
	return snapshotOnDevice(ctx, path, onFile, depth, nil)
}

// Read each node's metadata once and check that same observation against its
// parent device. Revalidation still starts a new traversal with fresh Lstat
// calls; directory enumeration metadata is never reused as a removal snapshot.
func snapshotOnDevice(ctx context.Context, path string, onFile func(int64), depth int, parent os.FileInfo) (treeSnapshot, error) {
	var out treeSnapshot
	if depth > 128 {
		return out, errors.New("directory nesting exceeds safety limit")
	}
	if err := ctx.Err(); err != nil {
		return out, err
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return out, err
	}
	if parent != nil && differentDevice(parent, fi) {
		return out, errors.New("mount point excluded")
	}
	out.newest = fi.ModTime()
	out.fingerprint = stamp(path, fi)
	if fi.Mode()&os.ModeSymlink != 0 || harmlessSpecial(fi.Mode()) {
		return out, nil
	}
	if fi.Mode().IsRegular() {
		out.size = fi.Size()
		if onFile != nil {
			onFile(out.size)
		}
		return out, nil
	}
	if !fi.IsDir() {
		return out, errors.New("unsupported special file")
	}
	err = eachDir(ctx, path, func(de os.DirEntry) error {
		childPath := filepath.Join(path, de.Name())
		child, e := snapshotOnDevice(ctx, childPath, onFile, depth+1, fi)
		if e != nil {
			return e
		}
		out.size += child.size
		if child.newest.After(out.newest) {
			out.newest = child.newest
		}
		// Order-independent directory fingerprint, unaffected by ReadDir order.
		for i, b := range child.fingerprint {
			out.fingerprint[i] ^= b
		}
		return nil
	})
	return out, err
}

func stamp(path string, fi os.FileInfo) [32]byte {
	// Preserve the original byte representation. Typical paths fit on the
	// stack; append can still grow for long paths without truncating metadata.
	var storage [512]byte
	buf := append(storage[:0], path...)
	buf = append(buf, 0)
	buf = strconv.AppendInt(buf, fi.Size(), 10)
	buf = append(buf, 0)
	buf = strconv.AppendInt(buf, fi.ModTime().UnixNano(), 10)
	buf = append(buf, 0)
	buf = strconv.AppendUint(buf, uint64(fi.Mode()), 10)
	buf = append(buf, 0)
	buf = append(buf, identity(fi)...)
	return sha256.Sum256(buf)
}

func unchanged(before, after os.FileInfo) bool {
	return before != nil && after != nil && os.SameFile(before, after) && before.Size() == after.Size() && before.ModTime().Equal(after.ModTime()) && before.Mode() == after.Mode()
}

func harmlessSpecial(mode os.FileMode) bool {
	t := mode.Type()
	return t == os.ModeSocket || t == os.ModeNamedPipe
}
