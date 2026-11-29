package scan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxApplicationDepth = 8
	maxApplicationNodes = 10000
)

var errApplicationLimit = errors.New("应用目录条目超过扫描上限")

// ApplicationRoot checks installation boundaries, excluding nested helper bundles
// and hidden directories. Discovery, display indexes and uninstall use this rule.
func ApplicationRoot(path string, roots []string) (string, bool) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !strings.EqualFold(filepath.Ext(path), ".app") {
		return "", false
	}
	for _, root := range roots {
		if !filepath.IsAbs(root) || filepath.Clean(root) != root || !within(root, path) {
			continue
		}
		rel, _ := filepath.Rel(root, path)
		parts := strings.Split(rel, string(filepath.Separator))
		if len(parts) > maxApplicationDepth+1 {
			continue
		}
		valid := true
		for i, part := range parts {
			if strings.HasPrefix(part, ".") || i < len(parts)-1 && strings.EqualFold(filepath.Ext(part), ".app") {
				valid = false
				break
			}
		}
		if valid {
			return root, true
		}
	}
	return "", false
}

// WalkApplications discovers bundles without entering them or following links.
// An incomplete discovery returns an error; it cannot establish exclusive data
// ownership. visit may return an error to stop early (for example a result limit).
func WalkApplications(ctx context.Context, roots []string, visit func(root, path string) error) error {
	nodes := 0
	var incomplete, visitErr error
	remember := func(err error) {
		if incomplete == nil {
			incomplete = err
		}
	}
	var walk func(root, dir string, device os.FileInfo, depth int) error
	walk = func(root, dir string, device os.FileInfo, depth int) error {
		if err := securePath(dir); err != nil {
			remember(err)
			return nil
		}
		err := eachDir(ctx, dir, func(de os.DirEntry) error {
			nodes++
			if nodes > maxApplicationNodes {
				return errApplicationLimit
			}
			info, err := de.Info()
			if err != nil {
				remember(err)
				return nil
			}
			path := filepath.Join(dir, de.Name())
			// Hidden directories and directory links are not installation roots,
			// but skipping them cannot prove that no other copy shares the identifier.
			if strings.HasPrefix(de.Name(), ".") || info.Mode()&os.ModeSymlink != 0 {
				if strings.EqualFold(filepath.Ext(de.Name()), ".app") || mayContainApplications(info, path) {
					remember(fmt.Errorf("应用归属未确认：%s", path))
				}
				return nil
			}
			if !info.IsDir() {
				return nil
			}
			if differentDevice(device, info) {
				remember(fmt.Errorf("应用目录包含跨卷位置：%s", path))
				return nil
			}
			if strings.EqualFold(filepath.Ext(de.Name()), ".app") {
				visitErr = visit(root, path)
				return visitErr
			}
			if depth >= maxApplicationDepth {
				remember(fmt.Errorf("应用目录层级超过扫描上限：%s", path))
				return nil
			}
			return walk(root, path, device, depth+1)
		})
		if err != nil && (ctx.Err() != nil || visitErr != nil || errors.Is(err, errApplicationLimit)) {
			return err
		}
		if err != nil {
			remember(err)
		}
		return nil
	}
	for _, root := range roots {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := securePath(root); err != nil {
			remember(err)
			continue
		}
		info, err := os.Stat(root)
		if err != nil {
			remember(err)
			continue
		}
		if err := walk(root, root, info, 0); err != nil {
			return errors.Join(incomplete, err)
		}
	}
	return incomplete
}

func mayContainApplications(info os.FileInfo, path string) bool {
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Stat(path)
		return err == nil && target.IsDir()
	}
	return info.IsDir()
}

func scanApplications(ctx context.Context, roots []string, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	return WalkApplications(ctx, roots, func(root, path string) error {
		o.locate(path, "计量应用")
		if IsProtected(path, o.ProtectedPaths) {
			return nil
		}
		e, err := capture(ctx, root, path, "应用程序", tick)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.warnError(err)
			return nil
		}
		return add(e)
	})
}
