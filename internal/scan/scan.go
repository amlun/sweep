package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const maxDuplicateCandidates = 200000

var errLimit = errors.New("result limit reached")

// continueScan records a local scan error and keeps later work going.
// Cancellation and the result limit still stop the scan.
func continueScan(ctx context.Context, r *Result, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, errLimit) {
		return err
	}
	if r != nil {
		r.warnError(err)
	}
	return nil
}

// Run performs bounded, cancellable discovery. No files are modified.
func Run(ctx context.Context, opts Options, progress func(Progress)) Result {
	start := time.Now()
	if opts.Now.IsZero() {
		opts.Now = start
	}
	if opts.Limit <= 0 {
		opts.Limit = 20000
	}
	opts.Limit = min(opts.Limit, 100000)
	if opts.MinSize <= 0 {
		opts.MinSize = 100_000_000
	}
	if opts.OldDays <= 0 {
		opts.OldDays = 180
	}
	if opts.CacheDays <= 0 {
		opts.CacheDays = 7
	}
	r := Result{}
	last := time.Time{}
	path, phase := opts.Scope, "扫描中"
	emit := func(force bool) {
		if progress != nil && (force || time.Since(last) >= 150*time.Millisecond) {
			progress(Progress{Files: r.Visited, Bytes: r.Bytes, Phase: phase, Path: path, Candidates: len(r.Entries), Elapsed: time.Since(start)})
			last = time.Now()
		}
	}
	opts.location = func(current, stage string) {
		path, phase = current, stage
		emit(false)
	}
	tick := func(size int64) {
		r.Visited++
		r.Bytes += size
		emit(false)
	}
	add := func(e Entry) error {
		if len(r.Entries) >= opts.Limit {
			r.Truncated = true
			return errLimit
		}
		r.Entries = append(r.Entries, e)
		return nil
	}
	var err error
	switch opts.Mode {
	case Smart, Deep:
		err = scanRuleScopes(ctx, opts, &r, tick, add)
	case AI:
		err = scanAI(ctx, opts, &r, tick, add)
	case Trash:
		var root string
		root, err = trashRoot(opts.Home)
		if err == nil {
			err = scanChildren(ctx, root, "废纸篓", false, opts, &r, tick, func(e Entry) error { e.trash = true; return add(e) })
		}
	case Applications:
		err = scanApplications(ctx, []string{"/Applications", filepath.Join(opts.Home, "Applications")}, opts, &r, tick, add)
	case Startup:
		for _, root := range []string{filepath.Join(opts.Home, "Library/LaunchAgents"), "/Library/LaunchAgents", "/Library/LaunchDaemons"} {
			if e := scanChildren(ctx, root, "启动配置", true, opts, &r, tick, add); e != nil {
				err = e
				break
			}
		}
	case Large, Old, Duplicates, Space:
		if opts.Mode == Space {
			if opts.Scope == KnownLocationsScope {
				err = scanKnownLocations(ctx, opts, &r, tick, add)
			} else {
				err = scanSpace(ctx, opts, &r, tick, add)
			}
		} else if err = validScope(opts.Scope, opts.Home); err == nil {
			err = scanFiles(ctx, opts, &r, tick, add)
		}
	default:
		err = errors.New("unknown scan mode")
	}
	if ctx.Err() != nil {
		r.Canceled = true
		r.Space = nil
	} else if err != nil && !errors.Is(err, errLimit) {
		r.warnError(err)
	}
	slices.SortStableFunc(r.Entries, func(a, b Entry) int {
		if a.Size > b.Size {
			return -1
		}
		if a.Size < b.Size {
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	r.Duration = time.Since(start)
	if !r.Canceled {
		emit(true)
	}
	return r
}

func validScope(root, home string) error {
	if root == "" || root == string(filepath.Separator) {
		return errors.New("请选择具体目录")
	}
	if err := securePath(root); err != nil {
		return err
	}
	fi, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return errors.New("scope must be a directory")
	}
	if strings.HasPrefix(filepath.Base(root), ".") {
		return errors.New("该位置受保护")
	}
	if h := filepath.Clean(home); home != "" && pathBelow(h, root) {
		for _, part := range strings.Split(root[len(h)+1:], string(filepath.Separator)) {
			if strings.HasPrefix(part, ".") {
				return errors.New("该位置受保护")
			}
		}
	}
	for _, part := range strings.Split(strings.TrimPrefix(root, string(filepath.Separator)), string(filepath.Separator)) {
		if strings.EqualFold(filepath.Ext(part), ".app") {
			return errors.New("请使用应用管理")
		}
	}
	blockedRoots := []string{"/System", "/bin", "/sbin", "/usr", "/Library", "/Applications"}
	if home != "" {
		blockedRoots = append(blockedRoots, filepath.Join(home, "Library"), filepath.Join(home, "Applications"), filepath.Join(home, ".Trash"))
	}
	for _, blocked := range blockedRoots {
		if strings.EqualFold(root, blocked) || pathBelow(blocked, root) {
			return errors.New("该位置受保护")
		}
	}
	return nil
}

func scanChildren(ctx context.Context, root, category string, readOnly bool, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := securePath(root); err != nil {
		r.warnError(err)
		return nil
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return err
	}
	err = eachDir(ctx, root, func(de os.DirEntry) error {
		if o.Mode == Startup && !strings.HasSuffix(de.Name(), ".plist") {
			return nil
		}
		path := filepath.Join(root, de.Name())
		o.locate(path, "检查"+category)
		if !readOnly && (IsProtected(path, o.ProtectedPaths) || ownsNarrowerRoot(path, o.ownedRoots)) {
			return nil
		}
		if hold, note, err := o.holdRunningBundle(ctx, de.Name()); err != nil {
			return err
		} else if hold {
			entry := withRule(Entry{Path: path, Root: root, Name: de.Name(), Category: category, Directory: de.IsDir()}, o.policy)
			entry.Note = note
			entry = withHoldSnapshot(ctx, root, path, entry, o.policy, tick)
			return add(entry)
		}
		fi, err := os.Lstat(path)
		if err != nil {
			r.warnError(err)
			return nil
		}
		if fi.Mode()&os.ModeSymlink != 0 || differentDevice(rootInfo, fi) {
			if o.Mode == Trash {
				r.warn("链接或跨卷条目已保留：" + path)
			}
			return nil
		}
		snap, err := snapshot(ctx, path, tick, 0)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.warnError(err)
			return nil
		}
		if snap.size == 0 {
			return nil
		}
		e := Entry{Path: path, Root: root, Name: de.Name(), Category: category, Size: snap.size, Modified: fi.ModTime(), Removable: !readOnly, Directory: fi.IsDir(), info: fi, fingerprint: snap.fingerprint}
		e = withRule(e, o.policy)
		if o.policy != nil && o.policy.idle {
			open, known, err := occupancyState(ctx, o.policy, o.openFiles, path)
			if err != nil {
				return err
			}
			if known && open || !known {
				return add(applyOccupancy(e, open, known))
			}
		}
		if o.policy != nil && !readOnly && snap.newest.After(o.Now.AddDate(0, 0, -o.CacheDays)) {
			e = holdRecent(e)
		}
		return add(e)
	})
	if err != nil && !errors.Is(err, errLimit) && ctx.Err() == nil {
		r.warnError(err)
		return nil
	}
	return err
}

func scanFiles(ctx context.Context, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	rootInfo, err := os.Stat(o.Scope)
	if err != nil {
		return err
	}
	candidates := make(map[int64][]Entry)
	count := 0
	var oldCutoff time.Time
	if o.Mode == Old {
		oldCutoff = o.Now.AddDate(0, 0, -o.OldDays)
	}
	var walk func(string, int) error
	walk = func(dir string, depth int) error {
		o.locate(dir, "检查文件")
		if depth > 128 {
			r.warn("目录层级超过限制")
			return nil
		}
		return eachDir(ctx, dir, func(de os.DirEntry) error {
			path := filepath.Join(dir, de.Name())
			if isCoveredByProtection(path, o.ProtectedPaths) {
				return nil
			}
			// Keep hidden state, actual resource directories and app internals.
			// A personal folder named Library is ordinary user content.
			if strings.HasPrefix(de.Name(), ".") || de.IsDir() && (fileScanProtectedDirectory(path, o.Home) || strings.EqualFold(filepath.Ext(de.Name()), ".app")) {
				return nil
			}
			// path is already built. DirEntry.Info constructs the same path
			// again on Unix before performing the same non-following Lstat.
			fi, err := os.Lstat(path)
			if err != nil {
				r.warn(err.Error())
				return nil
			}
			if fi.Mode()&os.ModeSymlink != 0 || differentDevice(rootInfo, fi) {
				return nil
			}
			if fi.IsDir() {
				err = walk(path, depth+1)
				if err != nil && !errors.Is(err, errLimit) && ctx.Err() == nil {
					r.warn(err.Error())
					return nil
				}
				return err
			}
			if !fi.Mode().IsRegular() {
				return nil
			}
			tick(fi.Size())
			// Compute fingerprints only for retained candidates, keeping broad
			// scans cheap when most files are below the selected threshold.
			if o.Mode == Large && fi.Size() < o.MinSize {
				return nil
			}
			if o.Mode == Old && !fi.ModTime().Before(oldCutoff) {
				return nil
			}
			if o.Mode == Duplicates && fi.Size() == 0 {
				return nil
			}
			switch o.Mode {
			case Large:
				e := Entry{Path: path, Root: o.Scope, Name: de.Name(), Category: "大型文件", Size: fi.Size(), Modified: fi.ModTime(), Removable: true, info: fi, fingerprint: stamp(path, fi)}
				return add(e)
			case Old:
				e := Entry{Path: path, Root: o.Scope, Name: de.Name(), Category: "陈旧文件", Size: fi.Size(), Modified: fi.ModTime(), Removable: true, info: fi, fingerprint: stamp(path, fi)}
				return add(e)
			case Duplicates:
				if count >= maxDuplicateCandidates {
					r.Truncated = true
					return errLimit
				}
				count++
				candidates[fi.Size()] = append(candidates[fi.Size()], Entry{Path: path, Root: o.Scope, Name: de.Name(), Size: fi.Size(), Modified: fi.ModTime(), Removable: true, info: fi})
			}
			return nil
		})
	}
	err = walk(o.Scope, 0)
	if o.Mode == Duplicates && ctx.Err() == nil && (err == nil || errors.Is(err, errLimit)) {
		return findDuplicates(ctx, candidates, r, add, func(path string) { o.locate(path, "比对文件内容") })
	}
	return err
}

func fileScanProtectedDirectory(path, home string) bool {
	for _, root := range []string{"/System", "/bin", "/sbin", "/usr", "/Library", "/Applications"} {
		if strings.EqualFold(path, root) {
			return true
		}
	}
	return home != "" && (strings.EqualFold(path, filepath.Join(home, "Library")) || strings.EqualFold(path, filepath.Join(home, "Applications")))
}
