package scan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

// RecycleReport records individual outcomes; failures never imply success.
type RecycleReport struct {
	Moved       int
	Removed     []string // paths actually handed to the trash adapter
	Bytes       int64
	Failed      []string
	Unprocessed int
	Canceled    bool
}

// Recycle revalidates snapshots then delegates to the OS trash adapter. It must
// only be called after explicit UI confirmation. It never permanently deletes.
func Recycle(ctx context.Context, entries []Entry, trash func(string) error) RecycleReport {
	report := RecycleReport{Unprocessed: len(entries)}
	if trash == nil {
		report.Failed = append(report.Failed, "missing trash adapter")
		return report
	}
	selected := make(map[string]bool)
	for _, e := range entries {
		selected[e.Path] = true
	}
	checks := newRecycleChecks()
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			report.Failed = append(report.Failed, fmt.Sprintf("%s：%v", e.Path, err))
			break
		}
		var err error
		// Refresh owner and application answers for every candidate. Keep the
		// separately expiring open-file list to avoid an lsof run per log file.
		clear(checks.owners)
		checks.bundles = nil
		if e.trash {
			err = errors.New("请使用永久删除确认")
		}
		if err == nil {
			err = validate(ctx, e, checks)
		}
		if err == nil && e.Keep != nil {
			if selected[e.Keep.Path] {
				err = errors.New("不能同时移除保留副本")
			} else {
				err = validate(ctx, *e.Keep, checks)
			}
		}
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			err = trash(e.Path)
		}
		if err == nil {
			err = trashCodexBundleCompanions(e, trash, &report)
		}
		if err != nil {
			report.Failed = append(report.Failed, fmt.Sprintf("%s：%v", e.Path, err))
			continue
		}
		report.Moved++
		report.Removed = append(report.Removed, e.Path)
		report.Unprocessed--
		report.Bytes += e.Size
	}
	report.Canceled = ctx.Err() != nil && report.Unprocessed > 0
	return report
}

// recycleChecks shares owner/application answers only within one candidate and
// its retained duplicate. The open-file list has a short independent expiry.
type recycleChecks struct {
	discovery bool
	owners    map[string]error
	bundles   *bundleLookup
	openFiles *openFileLookup
}

func newRecycleChecks() *recycleChecks {
	// Moving earlier items can take a while, so the open-file list expires
	// rather than being trusted for the whole call.
	return &recycleChecks{owners: map[string]error{}, openFiles: &openFileLookup{maxAge: 2 * time.Second}}
}

func validate(ctx context.Context, e Entry, c *recycleChecks) error {
	if !removalAuthorized(e) || !within(e.Root, e.Path) {
		return errors.New("not an approved candidate")
	}
	if err := securePath(e.Path); err != nil {
		return err
	}
	fi, err := os.Lstat(e.Path)
	if err != nil {
		return err
	}
	if !unchanged(e.info, fi) {
		return errors.New("文件已变化，重新扫描")
	}
	snap, err := snapshot(ctx, e.Path, nil, 0)
	if err != nil {
		return err
	}
	if snap.fingerprint != e.fingerprint {
		return errors.New("内容已变化，重新扫描")
	}
	if e.aiPolicy != nil {
		if err := e.aiPolicy.validate(ctx, e); err != nil && !acceptHold(e, err) {
			return err
		}
	}
	if e.policy != nil {
		if err := e.policy.validate(ctx, e, snap, c); err != nil && !acceptHold(e, err) {
			return err
		}
	} else if e.RuleID != "" {
		return errors.New("缺少规则扫描快照，重新扫描")
	}
	if e.hashed {
		sum, err := hashFile(ctx, e, make([]byte, 128<<10))
		if err != nil {
			return err
		}
		if sum != e.digest {
			return errors.New("文件内容已变化")
		}
	}
	return nil
}

// Capture creates a fresh removal snapshot beneath an explicitly approved root.
// Persisted display indexes cannot substitute for this live filesystem check.
func Capture(ctx context.Context, root, path, category string) (Entry, error) {
	return capture(ctx, root, path, category, nil)
}

func capture(ctx context.Context, root, path, category string, tick func(int64)) (Entry, error) {
	e, _, err := captureSnapshot(ctx, root, path, category, tick)
	return e, err
}

func captureSnapshot(ctx context.Context, root, path, category string, tick func(int64)) (Entry, treeSnapshot, error) {
	if !within(root, path) {
		return Entry{}, treeSnapshot{}, errors.New("path is outside the approved root")
	}
	if err := securePath(path); err != nil {
		return Entry{}, treeSnapshot{}, err
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return Entry{}, treeSnapshot{}, err
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return Entry{}, treeSnapshot{}, err
	}
	if differentDevice(rootInfo, fi) {
		return Entry{}, treeSnapshot{}, errors.New("mount point excluded")
	}
	snap, err := snapshot(ctx, path, tick, 0)
	if err != nil {
		return Entry{}, treeSnapshot{}, err
	}
	if err := securePath(path); err != nil {
		return Entry{}, treeSnapshot{}, err
	}
	after, err := os.Lstat(path)
	if err != nil {
		return Entry{}, treeSnapshot{}, err
	}
	if !unchanged(fi, after) {
		return Entry{}, treeSnapshot{}, errors.New("file changed while preparing removal")
	}
	return Entry{Path: path, Root: root, Name: fi.Name(), Category: category, Size: snap.size, Modified: fi.ModTime(), Removable: true, Directory: fi.IsDir(), info: fi, fingerprint: snap.fingerprint}, snap, nil
}

// Revalidate verifies a live snapshot without performing a mutation.
func Revalidate(ctx context.Context, e Entry) error { return validate(ctx, e, newRecycleChecks()) }
