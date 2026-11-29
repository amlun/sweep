//go:build darwin

package scan

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"syscall"
	"testing"
)

func orderedFixture(t *testing.T) string {
	t.Helper()
	root := testDir(t)
	for i := 0; i < 1600; i++ {
		writeFile(t, filepath.Join(root, fmt.Sprintf("file-%04d", (i*37)%1600)), "data")
	}
	writeFile(t, filepath.Join(root, "nested/file"), "nested")
	return root
}

func TestOrderedBulkPrototypeOrderFallbackAndBounds(t *testing.T) {
	root := orderedFixture(t)
	var want []string
	if err := eachDir(context.Background(), root, func(de os.DirEntry) error { want = append(want, de.Name()); return nil }); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"native", "reverse", "unsupported", "negative-count", "oversized-count", "malformed", "partial-error", "late-error", "incomplete", "different-order"} {
		t.Run(mode, func(t *testing.T) {
			r := &orderedBulkPrototype{}
			reads := 0
			var descriptor *os.File
			r.read = func(ctx context.Context, f *os.File, buf []byte) (int32, error) {
				reads++
				descriptor = f
				switch mode {
				case "unsupported":
					return -1, syscall.ENOTSUP
				case "negative-count":
					return -1, nil
				case "oversized-count":
					return int32(len(buf)), nil
				case "malformed":
					clear(buf)
					return 1, nil
				case "late-error":
					if reads > 1 {
						return -1, syscall.EIO
					}
				}
				n, err := readBulkPrototypeBatch(ctx, f, buf)
				if err != nil || n == 0 {
					return n, err
				}
				offsets := []int{0}
				for i := int32(0); i < n; i++ {
					pos := offsets[len(offsets)-1]
					offsets = append(offsets, pos+int(binary.LittleEndian.Uint32(buf[pos:])))
				}
				switch mode {
				case "reverse":
					copyOf := append([]byte(nil), buf[:offsets[len(offsets)-1]]...)
					out := 0
					for i := int(n) - 1; i >= 0; i-- {
						out += copy(buf[out:], copyOf[offsets[i]:offsets[i+1]])
					}
				case "partial-error":
					if n < 2 {
						t.Fatal("fixture did not produce multiple records")
					}
					binary.LittleEndian.PutUint32(buf[offsets[1]:], 0)
				case "incomplete":
					binary.LittleEndian.PutUint32(buf[16:], 0)
				case "different-order":
					// Deliberately skip the first native batch; authoritative names must
					// still all be delivered, with ordinary Lstat for every cache miss.
					if reads == 1 {
						return readBulkPrototypeBatch(ctx, f, buf)
					}
				}
				return n, nil
			}
			var got []string
			err := r.each(context.Background(), root, 0, func(e bulkPrototypeEntry) error {
				got = append(got, e.name)
				info, err := os.Lstat(filepath.Join(root, e.name))
				if err != nil {
					return err
				}
				if e.complete && !e.matches(info) {
					return fmt.Errorf("wrong cached metadata: %s", e.name)
				}
				return nil
			})
			if err != nil || !slices.Equal(got, want) {
				t.Fatalf("authoritative order lost: count=%d want=%d err=%v", len(got), len(want), err)
			}
			if r.hits+r.misses != len(want) || r.calls > (len(want)+127)/128 {
				t.Fatalf("unbounded work/counters: %+v", r)
			}
			if mode == "native" && r.hits == 0 {
				t.Fatal("native path was not exercised")
			}
			if mode == "unsupported" || mode == "malformed" || mode == "partial-error" {
				if r.hits != 0 {
					t.Fatal("invalid batch leaked hints")
				}
			}
			if descriptor == nil {
				t.Fatal("bulk descriptor not exercised")
			}
			if _, err := descriptor.Stat(); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("descriptor not closed: %v", err)
			}
		})
	}
}

func TestOrderedBulkPrototypeLimitsMatchCurrent(t *testing.T) {
	root := orderedFixture(t)
	for _, limit := range []int{1, 127, 128, 129, 777, 1601, 2000} {
		for _, threshold := range []int64{1, 5, 100} {
			opts := Options{Mode: Large, Scope: root, MinSize: threshold, Limit: limit}
			want := Run(context.Background(), opts, nil)
			got, _, err := scanOrderedBulkPrototype(context.Background(), opts)
			if err != nil && !errors.Is(err, errLimit) {
				t.Fatal(err)
			}
			got.Duration, want.Duration = 0, 0
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("results differ: limit=%d minSize=%d entries=%d/%d visited=%d/%d", limit, threshold, len(got.Entries), len(want.Entries), got.Visited, want.Visited)
			}
			for _, e := range got.Entries {
				if err := Revalidate(context.Background(), e); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

func TestOrderedBulkPrototypeStopsAndInvalidatesDirectory(t *testing.T) {
	for _, mode := range []string{"cancel", "callback-error", "replace-directory"} {
		t.Run(mode, func(t *testing.T) {
			root := orderedFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			r := &orderedBulkPrototype{}
			var descriptor *os.File
			r.read = func(ctx context.Context, f *os.File, b []byte) (int32, error) {
				descriptor = f
				return readBulkPrototypeBatch(ctx, f, b)
			}
			stop := errors.New("stop")
			calls, secondBatchHints := 0, 0
			err := r.each(ctx, root, 0, func(e bulkPrototypeEntry) error {
				calls++
				if calls == 1 {
					switch mode {
					case "cancel":
						cancel()
					case "callback-error":
						return stop
					case "replace-directory":
						if err := os.Rename(root, root+"-moved"); err != nil {
							return err
						}
						t.Cleanup(func() { os.RemoveAll(root + "-moved") })
						if err := os.Mkdir(root, 0700); err != nil {
							return err
						}
					}
				}
				if calls > 128 && e.complete {
					secondBatchHints++
				}
				return nil
			})
			if mode == "cancel" && (!errors.Is(err, context.Canceled) || calls != 1) {
				t.Fatalf("cancel ignored: %v calls=%d", err, calls)
			}
			if mode == "callback-error" && (!errors.Is(err, stop) || calls != 1) {
				t.Fatalf("callback error ignored: %v", err)
			}
			if mode == "replace-directory" && (err != nil || secondBatchHints != 0 || calls != 1601) {
				t.Fatalf("replacement not invalidated: %v hints=%d calls=%d", err, secondBatchHints, calls)
			}
			if descriptor == nil {
				t.Fatal("native call not exercised")
			}
			if _, err := descriptor.Stat(); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("descriptor leaked: %v", err)
			}
		})
	}
}
