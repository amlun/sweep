//go:build darwin

package scan

// Test-only feasibility experiment. ReadDir remains authoritative for order,
// errors and cancellation; the independent bulk descriptor supplies hints only.
// Do not use these hints for directory snapshots or removal validation.

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

type orderedBulkPrototype struct {
	buffers             [129][]byte
	caches              [129]map[string]bulkPrototypeEntry
	calls, hits, misses int
	// Injection is local to the reader, never a global native function override.
	read func(context.Context, *os.File, []byte) (int32, error)
}

func (r *orderedBulkPrototype) each(ctx context.Context, path string, depth int, visit func(bulkPrototypeEntry) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	// Open an independent enumeration stream on the same directory. dup would
	// share the offset and corrupt ReadDir's authoritative traversal.
	var bulk *os.File
	var opened os.FileInfo
	if depth >= 0 && depth < len(r.buffers) && loadBulkPrototype() == nil {
		if info, statErr := f.Stat(); statErr == nil && info.IsDir() {
			if fd, openErr := unix.Openat(int(f.Fd()), ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0); openErr == nil {
				bulk = os.NewFile(uintptr(fd), path)
				defer bulk.Close()
				opened = info
			}
		}
	}
	var cache map[string]bulkPrototypeEntry
	var buf []byte
	if bulk != nil {
		if r.buffers[depth] == nil {
			r.buffers[depth] = make([]byte, 64<<10)
		}
		buf = r.buffers[depth]
		if r.caches[depth] == nil {
			r.caches[depth] = make(map[string]bulkPrototypeEntry, 128)
		}
		cache = r.caches[depth]
		clear(cache)
		defer clear(cache)
	}
	read := r.read
	if read == nil {
		read = readBulkPrototypeBatch
	}
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch, readErr := f.ReadDir(128)
		if bulk != nil {
			// Renaming/replacing the directory invalidates every prefetched hint.
			// This is still a measurement, not a stable snapshot of a changing tree.
			current, statErr := os.Lstat(path)
			if statErr != nil || !os.SameFile(opened, current) {
				clear(cache)
				bulk.Close()
				bulk = nil
			}
		}
		need := false
		for _, de := range batch {
			if _, ok := cache[de.Name()]; !ok {
				need = true
				break
			}
		}
		if need && bulk != nil {
			// At most ONE 64 KiB prefetch per ReadDir batch. Never accumulate an
			// entire directory if the APIs return different enumeration orders.
			clear(cache)
			n, bulkErr := read(ctx, bulk, buf)
			r.calls++
			if bulkErr == nil && (n < 0 || int(n) > len(buf)/28) {
				bulkErr = errors.New("invalid bulk count")
			}
			offset := 0
			for i := int32(0); bulkErr == nil && i < n; i++ {
				if err := ctx.Err(); err != nil {
					return err
				}
				if len(buf)-offset < 4 {
					bulkErr = io.ErrUnexpectedEOF
					break
				}
				size := int(binary.LittleEndian.Uint32(buf[offset:]))
				if size < 28 || size > len(buf)-offset {
					bulkErr = io.ErrUnexpectedEOF
					break
				}
				e, parseErr := parseBulkPrototypeEntry(buf[offset : offset+size])
				if parseErr != nil {
					bulkErr = parseErr
					break
				}
				if _, exists := cache[e.name]; exists {
					bulkErr = errors.New("duplicate bulk name")
					break
				}
				cache[e.name] = e
				offset += size
			}
			if bulkErr != nil || n == 0 {
				// Failed batches must not leak partially parsed hints. Fallback does
				// not rewind ReadDir, repeat callbacks, or suppress its own errors.
				clear(cache)
				bulk.Close()
				bulk = nil
			}
		}
		for _, de := range batch {
			if err := ctx.Err(); err != nil {
				return err
			}
			e, ok := cache[de.Name()]
			delete(cache, de.Name())
			if ok && e.complete && de.Type().IsRegular() {
				r.hits++
			} else {
				r.misses++
				e = bulkPrototypeEntry{name: de.Name()}
			}
			if err := visit(e); err != nil {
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

// The production scanner never calls this entry point.
func scanOrderedBulkPrototype(ctx context.Context, o Options) (Result, *orderedBulkPrototype, error) {
	r := new(orderedBulkPrototype)
	result, err := scanBulkPrototypeUsing(ctx, o, r.each)
	return result, r, err
}
