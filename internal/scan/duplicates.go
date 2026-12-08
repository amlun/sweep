package scan

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
)

func hashFile(ctx context.Context, e Entry, buf []byte) ([32]byte, error) {
	var sum [32]byte
	if err := securePath(e.Path); err != nil {
		return sum, err
	}
	f, err := os.Open(e.Path)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return sum, err
	}
	if !unchanged(e.info, fi) {
		return sum, errors.New("file changed during scan")
	}
	h := sha256.New()
	for {
		if err = ctx.Err(); err != nil {
			return sum, err
		}
		n, readErr := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return sum, readErr
		}
	}
	fi, err = f.Stat()
	if err != nil {
		return sum, err
	}
	if !unchanged(e.info, fi) {
		return sum, errors.New("file changed while hashing")
	}
	h.Sum(sum[:0])
	return sum, nil
}

func findDuplicates(ctx context.Context, bySize map[int64][]Entry, r *Result, add func(Entry) error, locate func(string)) error {
	sizes := make([]int64, 0, len(bySize))
	for size, group := range bySize {
		if len(group) >= 2 {
			sizes = append(sizes, size)
		}
	}
	slices.SortFunc(sizes, func(a, b int64) int {
		if a > b {
			return -1
		}
		if a < b {
			return 1
		}
		return 0
	})
	buf := make([]byte, 128<<10)
	for _, size := range sizes {
		group := bySize[size]
		// Retain an already shared inode before considering independent copies.
		// Removing one hard link cannot release that inode's storage.
		slices.SortFunc(group, func(a, b Entry) int {
			if hasMultipleLinks(a.info) != hasMultipleLinks(b.info) {
				if hasMultipleLinks(a.info) {
					return -1
				}
				return 1
			}
			return strings.Compare(a.Path, b.Path)
		})
		var sampled []bool
		if size >= duplicateSampleThreshold {
			var err error
			sampled, err = duplicateSampleCandidates(ctx, group, r, buf, locate)
			if err != nil {
				return err
			}
		}
		originals := make(map[[32]byte]*Entry)
		seen := make(map[string]bool)
		for i, e := range group {
			if err := ctx.Err(); err != nil {
				return err
			}
			if sampled != nil && !sampled[i] {
				continue
			}
			id := identity(e.info)
			if id != "" && seen[id] {
				continue
			}
			e.fingerprint = stamp(e.Path, e.info)
			locate(e.Path)
			sum, err := hashFile(ctx, e, buf)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				r.warnError(err)
				continue
			}
			if id != "" {
				seen[id] = true
			}
			e.digest = sum
			e.hashed = true
			e.Category = "重复文件"
			if keep, ok := originals[sum]; ok {
				// Hard links do not reclaim space and are not independent copies.
				if hasMultipleLinks(e.info) || os.SameFile(keep.info, e.info) {
					continue
				}
				e.Keep = keep
				e.Note = "保留：" + keep.Path
				if err := add(e); err != nil {
					return err
				}
			} else {
				copy := e
				originals[sum] = &copy
			}
		}
	}
	return nil
}
