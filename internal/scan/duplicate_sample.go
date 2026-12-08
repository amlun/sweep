package scan

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"os"
)

const duplicateSampleThreshold = 1 << 20
const duplicateSampleBytes = 4 << 10

// Samples only exclude different files; a matching sample never authorizes a
// duplicate result. Full hashes and recycle-time verification remain required.
// The caller supplies one reusable buffer, so sampled IO is at most 12 KiB/file.
func sampleDuplicateFile(ctx context.Context, e Entry, buf []byte) ([32]byte, error) {
	var sum [32]byte
	if err := ctx.Err(); err != nil {
		return sum, err
	}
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
		return sum, errors.New("file changed before sampling")
	}
	h := sha256.New()
	buf = buf[:duplicateSampleBytes]
	for _, offset := range [...]int64{0, (fi.Size() - duplicateSampleBytes) / 2, fi.Size() - duplicateSampleBytes} {
		if err := ctx.Err(); err != nil {
			return sum, err
		}
		n, err := f.ReadAt(buf, offset)
		if err != nil {
			return sum, err
		}
		if n != len(buf) {
			return sum, io.ErrUnexpectedEOF
		}
		h.Write(buf)
	}
	fi, err = f.Stat()
	if err != nil {
		return sum, err
	}
	if !unchanged(e.info, fi) {
		return sum, errors.New("file changed while sampling")
	}
	if err := ctx.Err(); err != nil {
		return sum, err
	}
	h.Sum(sum[:0])
	return sum, nil
}

// The mask preserves the original group order and stores no additional Entry
// copies. Memory stays bounded by the existing duplicate candidate limit.
func duplicateSampleCandidates(ctx context.Context, group []Entry, r *Result, buf []byte, locate func(string)) ([]bool, error) {
	candidates := make([]bool, len(group))
	first := make(map[[32]byte]int)
	for i, e := range group {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Keep aliases eligible until a full hash succeeds. One path can fail
		// after sampling while another link still supplies the retained copy.
		locate(e.Path)
		sum, err := sampleDuplicateFile(ctx, e, buf)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			r.warnError(err)
			continue
		}
		if previous, ok := first[sum]; ok {
			candidates[previous], candidates[i] = true, true
		} else {
			first[sum] = i
		}
	}
	return candidates, nil
}
