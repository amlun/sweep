package scan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const maxTrashNodes = 100000

// EmptyReport records completed top-level items and actual removed file bytes.
// A failed item may have been partially emptied; it remains in the review list.
type EmptyReport struct {
	Removed  []string
	Files    int64
	Bytes    int64
	Failed   []string
	Canceled bool
}

type trashNode struct {
	name     string
	info     os.FileInfo
	children []trashNode
}

func trashRoot(home string) (string, error) {
	if !filepath.IsAbs(home) || filepath.Clean(home) != home || home == string(filepath.Separator) {
		return "", errors.New("invalid home directory")
	}
	return filepath.Join(home, ".Trash"), nil
}

// EmptyTrash permanently removes only reviewed snapshots from the user's Trash.
// Call only after explicit confirmation that this action cannot be undone.
func EmptyTrash(ctx context.Context, home string, entries []Entry, protected []string, progress func(Progress)) EmptyReport {
	var report EmptyReport
	rootPath, err := trashRoot(home)
	if err == nil {
		err = securePath(rootPath)
	}
	if err != nil {
		report.Failed = append(report.Failed, err.Error())
		return report
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		report.Failed = append(report.Failed, err.Error())
		return report
	}
	defer root.Close()
	seen := map[string]bool{}
	checks := newRecycleChecks()
	for _, entry := range entries {
		if ctx.Err() != nil {
			report.Canceled = true
			break
		}
		if seen[entry.Path] {
			continue
		}
		seen[entry.Path] = true
		err = func() error {
			if !entry.trash || entry.Root != rootPath || filepath.Dir(entry.Path) != rootPath || filepath.Clean(entry.Path) != entry.Path {
				return errors.New("不是经过扫描的废纸篓条目")
			}
			if IsProtected(entry.Path, protected) {
				return errors.New("条目已受保护")
			}
			if err := validate(ctx, entry, checks); err != nil {
				return err
			}
			opened, err := root.Stat(".")
			if err != nil {
				return err
			}
			current, err := os.Lstat(rootPath)
			if err != nil {
				return err
			}
			if !os.SameFile(opened, current) {
				return errors.New("废纸篓目录已变化，请重新扫描")
			}
			count := 0
			node, err := inventoryTrash(ctx, root, filepath.Base(entry.Path), opened, 0, &count)
			if err != nil {
				return err
			}
			// Revalidate after inventory so no unreviewed children enter the plan.
			if err := validate(ctx, entry, checks); err != nil {
				return err
			}
			return removeTrashNode(ctx, root, node, &report, progress)
		}()
		if err != nil {
			report.Failed = append(report.Failed, fmt.Sprintf("%s：%v", entry.Name, err))
			if ctx.Err() != nil {
				report.Canceled = true
				break
			}
			continue
		}
		report.Removed = append(report.Removed, entry.Path)
	}
	return report
}

func inventoryTrash(ctx context.Context, root *os.Root, name string, device os.FileInfo, depth int, count *int) (trashNode, error) {
	var node trashNode
	if err := ctx.Err(); err != nil {
		return node, err
	}
	if depth > 128 || *count >= maxTrashNodes {
		return node, errors.New("条目超过安全处理上限，请使用 Finder 清理")
	}
	(*count)++
	info, err := root.Lstat(name)
	if err != nil {
		return node, err
	}
	if differentDevice(device, info) {
		return node, errors.New("mount point excluded")
	}
	node = trashNode{name: name, info: info}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode().IsRegular() || harmlessSpecial(info.Mode()) {
		return node, nil
	}
	if !info.IsDir() {
		return node, errors.New("unsupported special file")
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return node, err
	}
	defer dir.Close()
	opened, err := dir.Stat(".")
	if err != nil {
		return node, err
	}
	if !unchanged(info, opened) {
		return node, errors.New("directory changed during review")
	}
	f, err := dir.Open(".")
	if err != nil {
		return node, err
	}
	defer f.Close()
	for {
		if err := ctx.Err(); err != nil {
			return node, err
		}
		batch, readErr := f.ReadDir(128)
		for _, de := range batch {
			child, err := inventoryTrash(ctx, dir, de.Name(), device, depth+1, count)
			if err != nil {
				return node, err
			}
			node.children = append(node.children, child)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return node, readErr
		}
	}
	return node, nil
}

// Remove only inventoried names; Remove on nonempty directories preserves new
// children added after review. Each directory handle remains anchored in Trash.
func removeTrashNode(ctx context.Context, root *os.Root, node trashNode, report *EmptyReport, progress func(Progress)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	current, err := root.Lstat(node.name)
	if err != nil {
		return err
	}
	if !unchanged(node.info, current) {
		return errors.New("文件已变化，请重新扫描")
	}
	if node.info.IsDir() {
		dir, err := root.OpenRoot(node.name)
		if err != nil {
			return err
		}
		defer dir.Close()
		opened, err := dir.Stat(".")
		if err != nil {
			return err
		}
		if !unchanged(node.info, opened) {
			return errors.New("目录已变化，请重新扫描")
		}
		for _, child := range node.children {
			if err := removeTrashNode(ctx, dir, child, report, progress); err != nil {
				return err
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		current, err = root.Lstat(node.name)
		if err != nil {
			return err
		}
		if !os.SameFile(node.info, current) || node.info.Mode() != current.Mode() {
			return errors.New("目录已被替换")
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := root.Remove(node.name); err != nil {
		return err
	}
	report.Files++
	if node.info.Mode().IsRegular() {
		report.Bytes += node.info.Size()
	}
	if progress != nil {
		progress(Progress{Phase: "清理废纸篓", Files: report.Files, Bytes: report.Bytes})
	}
	return nil
}
