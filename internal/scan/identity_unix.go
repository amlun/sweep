//go:build darwin || linux

package scan

import (
	"fmt"
	"os"
	"strconv"
	"syscall"
)

func identity(fi os.FileInfo) string {
	if s, ok := fi.Sys().(*syscall.Stat_t); ok {
		return fmt.Sprintf("%d:%d", s.Dev, s.Ino)
	}
	return ""
}

// Keep identity's decimal dev:inode representation without fmt's boxing and
// intermediate string allocations on every snapshot node.
func appendIdentity(buf []byte, fi os.FileInfo) []byte {
	if s, ok := fi.Sys().(*syscall.Stat_t); ok {
		if s.Dev < 0 {
			buf = strconv.AppendInt(buf, int64(s.Dev), 10)
		} else {
			buf = strconv.AppendUint(buf, uint64(s.Dev), 10)
		}
		buf = append(buf, ':')
		buf = strconv.AppendUint(buf, uint64(s.Ino), 10)
	}
	return buf
}

func differentDevice(a, b os.FileInfo) bool {
	x, xok := a.Sys().(*syscall.Stat_t)
	y, yok := b.Sys().(*syscall.Stat_t)
	return xok && yok && x.Dev != y.Dev
}

func hasMultipleLinks(fi os.FileInfo) bool {
	s, ok := fi.Sys().(*syscall.Stat_t)
	return ok && s.Nlink > 1
}

func ownedByCurrentUser(fi os.FileInfo) bool {
	s, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(s.Uid) == os.Getuid()
}

// fileAllocation reports st_blocks in bytes. The count is 512-byte units on Darwin and Linux.
func fileAllocation(fi os.FileInfo) (int64, bool) {
	s, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || !fi.Mode().IsRegular() || s.Blocks < 0 {
		return 0, false
	}
	return int64(s.Blocks) * 512, true
}
