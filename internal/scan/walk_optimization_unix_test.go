//go:build darwin || linux

package scan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

type differentDeviceInfo struct {
	os.FileInfo
	stat syscall.Stat_t
}

func (i differentDeviceInfo) Sys() any { return &i.stat }

func TestSnapshotChecksTheDeviceOfFreshMetadata(t *testing.T) {
	root := testDir(t)
	path := filepath.Join(root, "file")
	writeFile(t, path, "keep")
	info, err := os.Lstat(root)
	if err != nil {
		t.Fatal(err)
	}
	stat := *info.Sys().(*syscall.Stat_t)
	stat.Dev ^= 1
	parent := differentDeviceInfo{FileInfo: info, stat: stat}
	_, err = snapshotOnDevice(context.Background(), path, func(int64) { t.Fatal("cross-device file counted") }, 0, parent)
	if err == nil || !strings.Contains(err.Error(), "mount point excluded") {
		t.Fatalf("cross-device snapshot accepted: %v", err)
	}
}
