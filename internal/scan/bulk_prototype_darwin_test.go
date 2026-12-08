//go:build darwin

package scan

// Experimental validation only. No production scanner calls this backend.
// Directories/symlinks and incomplete metadata require Lstat. A retained file
// always gets a fresh Lstat before its normal removal fingerprint is captured.

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

const bulkCommon = uint32(unix.ATTR_CMN_NAME | unix.ATTR_CMN_DEVID | unix.ATTR_CMN_OBJTYPE | unix.ATTR_CMN_MODTIME | unix.ATTR_CMN_ACCESSMASK | unix.ATTR_CMN_FLAGS | unix.ATTR_CMN_FILEID | unix.ATTR_CMN_RETURNED_ATTRS)
const bulkFiles = uint32(unix.ATTR_FILE_LINKCOUNT | unix.ATTR_FILE_ALLOCSIZE | unix.ATTR_FILE_DATALENGTH)
const bulkMountStatus uint32 = 4 // ATTR_DIR_MOUNTSTATUS, from sys/attr.h.
const bulkCommonSize = 76        // Through file ID, with 4-byte attribute alignment.

var bulkPrototypeAPI struct {
	once  sync.Once
	get   func(int32, *unix.Attrlist, unsafe.Pointer, uintptr, uint64) int32
	errno func() *int32
	err   error
}

func loadBulkPrototype() error {
	bulkPrototypeAPI.once.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			bulkPrototypeAPI.err = err
			return
		}
		addr, err := purego.Dlsym(lib, "getattrlistbulk")
		if err != nil {
			bulkPrototypeAPI.err = err
			return
		}
		purego.RegisterFunc(&bulkPrototypeAPI.get, addr)
		addr, err = purego.Dlsym(lib, "__error")
		if err != nil {
			bulkPrototypeAPI.err = err
			return
		}
		purego.RegisterFunc(&bulkPrototypeAPI.errno, addr)
		// Keep the library loaded while the registered functions can be used.
	})
	return bulkPrototypeAPI.err
}

type bulkPrototypeEntry struct {
	name                              string
	device                            int32
	kind, access, flags, links, mount uint32
	inode                             uint64
	modified                          time.Time
	size, allocated                   int64
	complete                          bool
}

// PACK_INVAL_ATTRS fixes offsets within each applicable attribute group, not
// across file/directory groups. Returned masks still determine validity.
// ATTR_CMN_ERROR is the documented exception to ordinary attribute ordering.
func parseBulkPrototypeEntry(record []byte) (bulkPrototypeEntry, error) {
	var e bulkPrototypeEntry
	if len(record) < 28 || int(binary.LittleEndian.Uint32(record)) != len(record) {
		return e, errors.New("invalid bulk record length")
	}
	common := binary.LittleEndian.Uint32(record[4:])
	dirs := binary.LittleEndian.Uint32(record[12:])
	files := binary.LittleEndian.Uint32(record[16:])
	if common&unix.ATTR_CMN_RETURNED_ATTRS == 0 {
		return e, errors.New("missing returned attribute bitmap")
	}
	if common&unix.ATTR_CMN_ERROR != 0 {
		if code := binary.LittleEndian.Uint32(record[24:]); code != 0 {
			return e, syscall.Errno(code)
		}
	}
	if common&unix.ATTR_CMN_NAME == 0 {
		return e, errors.New("missing entry name")
	}
	if len(record) < bulkCommonSize || common&bulkCommon != bulkCommon {
		return e, errors.New("incomplete common attributes: fallback required")
	}
	e.kind = binary.LittleEndian.Uint32(record[40:])
	// Directory and file groups are mutually exclusive, including when
	// PACK_INVAL_ATTRS is set. Keep their record layouts separate.
	fixed := bulkCommonSize + 20
	if e.kind == 2 {
		fixed = bulkCommonSize + 4
	}
	if len(record) < fixed {
		return e, errors.New("truncated bulk attributes")
	}
	start := int64(28) + int64(int32(binary.LittleEndian.Uint32(record[28:])))
	n := int64(binary.LittleEndian.Uint32(record[32:]))
	if start < int64(fixed) || n < 2 || start > int64(len(record))-n {
		return e, errors.New("invalid bulk name reference")
	}
	name := record[start : start+n]
	if name[len(name)-1] != 0 {
		return e, errors.New("unterminated bulk name")
	}
	e.name = string(name[:len(name)-1])
	if e.name == "." || e.name == ".." || strings.ContainsAny(e.name, "/\x00") {
		return e, errors.New("unsafe bulk name")
	}
	e.device = int32(binary.LittleEndian.Uint32(record[36:]))
	sec := int64(binary.LittleEndian.Uint64(record[44:]))
	nsec := int64(binary.LittleEndian.Uint64(record[52:]))
	if nsec < 0 || nsec >= 1e9 {
		return e, errors.New("invalid bulk modification time")
	}
	e.modified = time.Unix(sec, nsec)
	e.access = binary.LittleEndian.Uint32(record[60:])
	e.flags = binary.LittleEndian.Uint32(record[64:])
	e.inode = binary.LittleEndian.Uint64(record[68:])
	if e.kind == 2 {
		e.mount = binary.LittleEndian.Uint32(record[76:])
	} else {
		e.links = binary.LittleEndian.Uint32(record[76:])
		e.allocated = int64(binary.LittleEndian.Uint64(record[80:]))
		e.size = int64(binary.LittleEndian.Uint64(record[88:]))
	}
	e.complete = common&bulkCommon == bulkCommon && files&bulkFiles == bulkFiles && e.kind == 1 && e.flags&unix.SF_FIRMLINK == 0
	if e.size < 0 || e.allocated < 0 || dirs&bulkMountStatus != 0 && e.mount != 0 {
		e.complete = false
	}
	return e, nil
}

func (e bulkPrototypeEntry) matches(info os.FileInfo) bool {
	s, ok := info.Sys().(*syscall.Stat_t)
	return ok && e.complete && info.Mode().IsRegular() && e.size == info.Size() && e.modified.Equal(info.ModTime()) && e.device == s.Dev && e.inode == s.Ino && e.access&07777 == uint32(s.Mode)&07777 && e.flags == s.Flags && e.links == uint32(s.Nlink) && e.allocated == s.Blocks*512
}

type bulkPrototypeReader struct {
	buffers [129][]byte
	calls   int
}

func (r *bulkPrototypeReader) each(ctx context.Context, path string, depth int, visit func(bulkPrototypeEntry) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if depth < 0 || depth >= len(r.buffers) {
		return errors.New("bulk nesting limit")
	}
	if err := loadBulkPrototype(); err != nil {
		return err
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	if r.buffers[depth] == nil {
		r.buffers[depth] = make([]byte, 64<<10)
	}
	buf := r.buffers[depth]
	for {
		n, callErr := readBulkPrototypeBatch(ctx, f, buf)
		r.calls++
		if callErr != nil {
			return callErr
		}
		if n == 0 {
			return nil
		}
		if n < 0 || int(n) > len(buf)/28 {
			return errors.New("invalid bulk entry count")
		}
		offset := 0
		for i := int32(0); i < n; i++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			if len(buf)-offset < 4 {
				return errors.New("truncated bulk buffer")
			}
			length := int(binary.LittleEndian.Uint32(buf[offset:]))
			if length < 28 || length > len(buf)-offset {
				return errors.New("invalid bulk entry length")
			}
			entry, err := parseBulkPrototypeEntry(buf[offset : offset+length])
			if err != nil {
				return err
			}
			if err := visit(entry); err != nil {
				return err
			}
			offset += length
		}
	}
}

// Both prototypes use exactly the same native call and packed-record parser.
func readBulkPrototypeBatch(ctx context.Context, f *os.File, buf []byte) (int32, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	attrs := unix.Attrlist{Bitmapcount: 5, Commonattr: bulkCommon | unix.ATTR_CMN_ERROR, Dirattr: bulkMountStatus, Fileattr: bulkFiles}
	runtime.LockOSThread()
	n := bulkPrototypeAPI.get(int32(f.Fd()), &attrs, unsafe.Pointer(&buf[0]), uintptr(len(buf)), uint64(unix.FSOPT_PACK_INVAL_ATTRS))
	var err error
	if n < 0 {
		err = syscall.Errno(*bulkPrototypeAPI.errno())
	}
	runtime.UnlockOSThread()
	runtime.KeepAlive(buf)
	runtime.KeepAlive(f)
	return n, err
}

// Prototype only: complete Large scans below the default result limit.
// Truncation, callbacks, unavailable attributes and partial errors require a
// deliberate production fallback policy before this can replace Run.
func scanBulkPrototype(ctx context.Context, o Options) (Result, int, error) {
	if o.Mode != Large || o.Limit != 0 || o.MinSize <= 0 {
		return Result{}, 0, errors.New("prototype requires an explicit large-file threshold and default limit")
	}
	var reader bulkPrototypeReader
	result, err := scanBulkPrototypeUsing(ctx, o, reader.each)
	return result, reader.calls, err
}

// Test harness for comparing enumerators; this is not a production scanner.
func scanBulkPrototypeUsing(ctx context.Context, o Options, each func(context.Context, string, int, func(bulkPrototypeEntry) error) error) (Result, error) {
	var result Result
	if o.Limit <= 0 {
		o.Limit = 20000
	}
	if err := validScope(o.Scope, o.Home); err != nil {
		return result, err
	}
	rootInfo, err := os.Stat(o.Scope)
	if err != nil {
		return result, err
	}
	rootDevice := rootInfo.Sys().(*syscall.Stat_t).Dev
	var walk func(string, int) error
	walk = func(dir string, depth int) error {
		return each(ctx, dir, depth, func(e bulkPrototypeEntry) error {
			if strings.HasPrefix(e.name, ".") {
				return nil
			}
			path := filepath.Join(dir, e.name)
			if isCoveredByProtection(path, o.ProtectedPaths) {
				return nil
			}
			var info os.FileInfo
			if !e.complete {
				var err error
				info, err = os.Lstat(path)
				if err != nil {
					return err
				}
				if info.Mode()&os.ModeSymlink != 0 || differentDevice(rootInfo, info) {
					return nil
				}
				if info.IsDir() {
					if fileScanProtectedDirectory(path, o.Home) || strings.EqualFold(filepath.Ext(e.name), ".app") {
						return nil
					}
					return walk(path, depth+1)
				}
				if !info.Mode().IsRegular() {
					return nil
				}
				e.size = info.Size()
			} else if e.device != rootDevice {
				return nil
			}
			result.Visited++
			result.Bytes += e.size
			if e.size < o.MinSize {
				return nil
			}
			if len(result.Entries) >= o.Limit {
				result.Truncated = true
				return errLimit
			}
			if info == nil {
				info, err = os.Lstat(path)
				if err != nil {
					return err
				}
				if !e.matches(info) {
					return errors.New("bulk candidate changed: fallback required")
				}
			}
			result.Entries = append(result.Entries, Entry{Path: path, Root: o.Scope, Name: e.name, Category: "大型文件", Size: info.Size(), Modified: info.ModTime(), Removable: true, info: info, fingerprint: stamp(path, info)})
			return nil
		})
	}
	err = walk(o.Scope, 0)
	slices.SortStableFunc(result.Entries, func(a, b Entry) int {
		if a.Size != b.Size {
			if a.Size > b.Size {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	return result, err
}
