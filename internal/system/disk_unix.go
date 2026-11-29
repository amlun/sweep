//go:build darwin || linux

package system

import "syscall"

// DiskAt returns capacity of the filesystem containing path.
func DiskAt(path string) (Disk, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(path, &s); err != nil {
		return Disk{}, err
	}
	return Disk{Total: uint64(s.Blocks) * uint64(s.Bsize), Available: uint64(s.Bavail) * uint64(s.Bsize)}, nil
}
