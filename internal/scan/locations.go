package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// KnownLocationsScope selects a read-only inventory, not a filesystem scope.
const KnownLocationsScope = "known-locations"

func scanKnownLocations(ctx context.Context, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	return measureKnownLocations(ctx, o, r, tick, add, knownLocations)
}

var knownLocations = []struct{ name, path string }{
	{"iOS 设备备份", "Library/Application Support/MobileSync/Backup"},
	{"iOS 模拟器", "Library/Developer/CoreSimulator"},
	{"Xcode Archives", "Library/Developer/Xcode/Archives"},
	{"Docker 数据", "Library/Containers/com.docker.docker"},
	{"Docker 虚拟机", "Library/Group Containers/group.com.docker"},
	{"OrbStack 数据", "Library/Group Containers/HUAQ24HBR6.dev.orbstack"},
	{"OrbStack 存储", ".orbstack"}, {"Colima 数据", ".colima"}, {"Lima 数据", ".lima"},
	{"Homebrew 缓存", "Library/Caches/Homebrew"},
	{"pnpm store", "Library/pnpm/store"}, {"pnpm store（XDG）", ".local/share/pnpm/store"},
	{"Maven 缓存", ".m2/repository"}, {"conda 包缓存", ".conda/pkgs"},
	{"Miniconda 包缓存", "miniconda3/pkgs"}, {"Anaconda 包缓存", "anaconda3/pkgs"},
	{"NuGet 缓存", ".nuget/packages"},
	{"系统日志", "/private/var/log"}, {"系统资源库日志", "/Library/Logs"},
	{"90 天以上旧下载", "Downloads"},
}

func measureKnownLocations(ctx context.Context, o Options, r *Result, tick func(int64), add func(Entry) error, locations []struct{ name, path string }) error {
	for _, loc := range locations {
		if err := ctx.Err(); err != nil {
			return err
		}
		path := loc.path
		if !filepath.IsAbs(path) {
			path = filepath.Join(o.Home, path)
		}
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			continue
		}
		o.locate(path, "计量常见大占用")
		e := Entry{Path: path, Root: path, Name: loc.name, Directory: true, Category: "仅查看"}
		if err := securePath(path); err != nil {
			e.State = Unavailable
			e.Note = err.Error()
		} else {

			info, err := os.Lstat(path)
			e.State = Complete
			if err != nil || !info.IsDir() {
				e.State = Unavailable
			} else {
				measured := Result{}
				if loc.path != "Downloads" {
					e.Size = measureSpace(ctx, path, info, 0, &measured, tick, nil, map[string]struct{}{}).logical
				} else {
					cutoff := o.Now.AddDate(0, 0, -90)
					err = eachDir(ctx, path, func(de os.DirEntry) error {
						child := filepath.Join(path, de.Name())
						old, checkErr := checkOldLocationTree(ctx, child, cutoff)
						if checkErr != nil {
							measured.warnError(checkErr)
						}
						if old {
							fi, readErr := os.Lstat(child)
							if readErr != nil {
								measured.warnError(readErr)
								return nil
							}
							if !differentDevice(info, fi) {
								e.Size += measureSpace(ctx, child, fi, 0, &measured, tick, nil, map[string]struct{}{}).logical
							}
						}
						return nil
					})
				}
				if err != nil {
					e.State = Unavailable
					e.Note = err.Error()
				} else if measured.Skipped > 0 {
					e.State = Partial
				}
			}

		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := add(e); err != nil {
			return err
		}
	}
	return nil
}

// oldLocationTree is a convenience predicate; inventory uses the error too.
func oldLocationTree(ctx context.Context, path string, cutoff time.Time) bool {
	old, _ := checkOldLocationTree(ctx, path, cutoff)
	return old
}

// oldLocationLstat permits deterministic read-failure tests without changing permissions.
var oldLocationLstat = os.Lstat

var errLocationExcluded = errors.New("近期活动或链接")

func checkOldLocationTree(ctx context.Context, path string, cutoff time.Time) (bool, error) {
	info, err := oldLocationLstat(path)
	if err != nil {
		return false, err
	}
	if info.ModTime().After(cutoff) || info.Mode()&os.ModeSymlink != 0 {
		return false, nil
	}
	if !info.IsDir() {
		return info.Mode().IsRegular(), nil
	}
	err = walkProjectCheck(ctx, path, func(_ string, fi os.FileInfo) (bool, error) {
		if fi.ModTime().After(cutoff) || fi.Mode()&os.ModeSymlink != 0 {
			return false, errLocationExcluded
		}
		return fi.IsDir(), nil
	})
	if errors.Is(err, errLocationExcluded) {
		return false, nil
	}
	return err == nil, err
}
