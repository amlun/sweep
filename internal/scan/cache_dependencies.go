package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/amlun/sweep/internal/rules"
)

var errSharedCacheBlocks = errors.New("shared cache blocks")

// Chromium's block backend keeps references to data_* and external f_* files in
// one index. No member is independent, even when its own mtime is old.
func chromiumSharedBlocks(ctx context.Context, path string) (bool, error) {
	if err := securePath(path); err != nil {
		return false, err
	}
	err := eachDir(ctx, path, func(de os.DirEntry) error {
		if strings.HasPrefix(strings.ToLower(de.Name()), "data_") {
			return errSharedCacheBlocks
		}
		return nil
	})
	if errors.Is(err, errSharedCacheBlocks) {
		return true, nil
	}
	return false, err
}

func cacheHex(s string, length int) bool {
	if len(s) != length {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// A Simple Cache stream-0 file can stand alone. Stream 2 and sparse payloads
// cannot: retain the entry when they exist, rather than recycle a partial set.
// WebKit similarly pairs a record with a -blob hard link. The shared Blobs tree
// remains protected separately, including when a record is recently accessed.
func cacheCompanionHold(ctx context.Context, scope rules.Cleanup, path string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	name := filepath.Base(path)
	var companions []string
	if scope.ChromiumCache {
		if strings.HasPrefix(name, "todelete_") {
			return true, nil
		}
		if len(name) == 18 && cacheHex(name[:16], 16) && name[16] == '_' {
			switch name[17] {
			case '1', 's':
				return true, nil
			case '0':
				companions = []string{path[:len(path)-1] + "1", path[:len(path)-1] + "s"}
			}
		}
	} else if scope.BrowserCache {
		if strings.HasSuffix(name, "-blob") {
			return true, nil
		}
		if cacheHex(name, 40) {
			companions = []string{path + "-blob"}
		}
	}
	for _, other := range companions {
		if _, err := os.Lstat(other); !errors.Is(err, os.ErrNotExist) {
			return true, err
		}
	}
	return false, nil
}

func validateCacheDependencies(ctx context.Context, scope rules.Cleanup, path string, directory bool) error {
	if !scope.BrowserCache && !scope.ChromiumCache {
		return nil
	}
	if browserCacheMetadataFragment(scope, path) {
		return errors.New("缓存索引和共享数据不能单独清理，已保留")
	}
	if !directory {
		held, err := cacheCompanionHold(ctx, scope, path)
		if err != nil {
			return err
		}
		if held {
			return errors.New("缓存条目包含关联文件，已保留")
		}
	}
	if scope.ChromiumCache {
		for parent := filepath.Dir(path); parent == scope.Root || within(scope.Root, parent); parent = filepath.Dir(parent) {
			shared, err := chromiumSharedBlocks(ctx, parent)
			if err != nil {
				return err
			}
			if shared {
				return errors.New("共享缓存必须按完整目录清理，已保留")
			}
		}
	}
	return nil
}
