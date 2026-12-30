package scan

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/amlun/sweep/internal/rules"
)

const (
	codexBundleCacheID          = "com.openai.codex"
	codexSparkleDir             = "org.sparkle-project.Sparkle"
	codexSparklePendingText     = "Sparkle 更新待安装，已保留"
	codexSparkleProgressText    = "Sparkle 更新进行中，已保留"
	codexSparkleUnknownText     = "无法确认 Sparkle 更新状态，已保留"
	codexSparkleRunningText     = "Codex 或 Sparkle 更新程序运行中，已保留"
	codexBundleCachePathChanged = "Codex 缓存路径已变化，已保留"
	maxCodexSparkleNodes        = 5000
	maxCodexSparkleZipBytes     = 512 << 20
)

var (
	codexBundleCacheDBNames   = []string{"Cache.db", "Cache.db-wal", "Cache.db-shm", "Cache.db-journal"}
	codexSparkleUpdaterOwners = []string{"Autoupdate"}
	codexInstalledAppHook     func(home string) (string, bool)
	errCodexSparkleSkip       = errors.New("codex sparkle candidate skipped")
	errCodexSparkleTreeLimit  = errors.New("sparkle staging exceeds scan limit")
)

func codexBundleCacheRoot(root string) bool {
	return strings.HasSuffix(root, "/Library/Caches/com.openai.codex")
}

func scanCodexBundleCache(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	if err := securePath(scope.Root); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
	info, err := os.Lstat(scope.Root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	if err := offerCodexBundleCacheLeaf(ctx, scope, o, r, tick, add, filepath.Join(scope.Root, "fsCachedData")); err != nil {
		return err
	}
	if err := offerCodexBundleCacheDB(ctx, scope, o, r, tick, add); err != nil {
		return err
	}
	sparkle := filepath.Join(scope.Root, codexSparkleDir)
	for _, name := range []string{"Installation", "PersistentDownloads"} {
		if err := scanCodexSparkleChildren(ctx, scope, o, r, tick, add, filepath.Join(sparkle, name)); err != nil {
			return err
		}
	}
	return nil
}

func offerCodexBundleCacheLeaf(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error, path string) error {
	fi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		r.warnError(err)
		return nil
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	policy := *o.policy
	policy.exact = path
	options := o
	options.policy = &policy
	return offerCleanupPath(ctx, scope, options, r, tick, add, path)
}

func offerCodexBundleCacheDB(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	primary, _, size, ok := codexBundleCacheDBGroup(scope.Root)
	if !ok {
		return nil
	}
	if IsProtected(primary, o.ProtectedPaths) {
		return nil
	}
	policy := *o.policy
	policy.exact = primary
	e, snap, err := captureSnapshot(ctx, policy.approvedRoot(), primary, scope.Category, tick)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
	e.Size += size
	if e.Size == 0 {
		return nil
	}
	e = withRule(e, &policy)
	checks := newRecycleChecks()
	checks.bundles, checks.openFiles = o.bundles, o.openFiles
	checks.discovery = true
	if err := policy.validate(ctx, e, snap, checks); err != nil {
		e.Removable = false
		e.Note = err.Error()
		e.PolicyHold, _ = holdReason(err)
	}
	return add(e)
}

func scanCodexSparkleChildren(ctx context.Context, scope rules.Cleanup, o Options, r *Result, tick func(int64), add func(Entry) error, dir string) error {
	if err := securePath(dir); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.warnError(err)
		}
		return nil
	}
	err := eachDir(ctx, dir, func(de os.DirEntry) error {
		path := filepath.Join(dir, de.Name())
		if !oneDirectoryName(de.Name()) {
			return nil
		}
		policy := *o.policy
		policy.exact = path
		options := o
		options.policy = &policy
		return offerCleanupPath(ctx, scope, options, r, tick, add, path)
	})
	if ctx.Err() != nil || errors.Is(err, errLimit) {
		return err
	}
	if err != nil {
		r.warnError(err)
	}
	return nil
}

func validateCodexBundleCache(ctx context.Context, p *cleanupPolicy, e Entry, c *recycleChecks) error {
	if err := validateCodexBundleCachePath(p.scope, e.Path); err != nil {
		return err
	}
	if err := validateCodexBundleCompanions(ctx, p, e, c); err != nil {
		return err
	}
	if !codexSparkleStagingPath(p.scope.Root, e.Path) {
		return holdCodexBundleOwners(ctx, p, false)
	}
	state, err := classifyCodexSparkleItem(ctx, p.scope.Root, e.Path)
	if err != nil {
		return err
	}
	switch state {
	case codexSparklePending:
		return errors.New(codexSparklePendingText)
	case codexSparkleInProgress:
		return errors.New(codexSparkleProgressText)
	case codexSparkleUnknown:
		return errors.New(codexSparkleUnknownText)
	}
	if err := holdCodexBundleOwners(ctx, p, true); err != nil {
		return err
	}
	return holdCodexSparkleUpdater(ctx, p)
}

func validateCodexBundleCachePath(scope rules.Cleanup, path string) error {
	rel, err := filepath.Rel(scope.Root, path)
	if err != nil {
		return errors.New(codexBundleCachePathChanged)
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) == 1 && (parts[0] == "fsCachedData" || codexBundleCacheDBName(parts[0])) {
		return nil
	}
	if len(parts) == 3 && parts[0] == codexSparkleDir && (parts[1] == "Installation" || parts[1] == "PersistentDownloads") && oneDirectoryName(parts[2]) {
		return nil
	}
	return errors.New(codexBundleCachePathChanged)
}

func validateCodexBundleCompanions(ctx context.Context, p *cleanupPolicy, e Entry, c *recycleChecks) error {
	if !codexBundleCacheDBName(filepath.Base(e.Path)) {
		return nil
	}
	_, companions, _, _ := codexBundleCacheDBGroup(p.scope.Root)
	for _, path := range companions {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := securePath(path); err != nil {
			return errors.New(codexBundleCachePathChanged)
		}
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() {
			return errors.New(codexBundleCachePathChanged)
		}
		if p.idle {
			open, known, occErr := occupancyState(ctx, p, c.openFiles, path)
			if occErr != nil {
				return occErr
			}
			if known && open {
				return errors.New(fileInUseText)
			}
			if !known {
				return PolicyHold(fileUnknownText)
			}
		}
	}
	return nil
}

func holdCodexBundleOwners(ctx context.Context, p *cleanupPolicy, hard bool) error {
	probe := p.probe
	if probe == nil {
		probe = defaultProcess
	}
	running, known, err := probe(ctx, p.processes)
	if err != nil {
		return err
	}
	bundles := p.bundles
	if bundles == nil {
		bundles = defaultRunningBundles
	}
	ids, bundleKnown, bundleErr := bundles(ctx)
	if bundleErr != nil {
		return bundleErr
	}
	unknown := !known || !bundleKnown
	active := running
	for id := range ids {
		if strings.EqualFold(id, codexBundleCacheID) {
			active = true
			break
		}
	}
	if !unknown && !active {
		return nil
	}
	reason := strings.Join(p.processes, "、") + " 运行中，已保留"
	if unknown {
		reason = "无法确认 " + strings.Join(p.processes, "、") + " 是否在运行，已保留"
	}
	if hard {
		return errors.New(codexSparkleRunningText)
	}
	return PolicyHold(reason)
}

func holdCodexSparkleUpdater(ctx context.Context, p *cleanupPolicy) error {
	probe := p.probe
	if probe == nil {
		probe = defaultProcess
	}
	running, known, err := probe(ctx, codexSparkleUpdaterOwners)
	if err != nil {
		return err
	}
	if !known || running {
		return errors.New(codexSparkleRunningText)
	}
	return nil
}

func trashCodexBundleCompanions(e Entry, trash func(string) error, report *RecycleReport) error {
	if e.policy == nil || !codexBundleCacheRoot(e.policy.scope.Root) || !codexBundleCacheDBName(filepath.Base(e.Path)) {
		return nil
	}
	for _, name := range codexBundleCacheDBNames {
		path := filepath.Join(e.policy.scope.Root, name)
		if path == e.Path {
			continue
		}
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := trash(path); err != nil {
			return err
		}
		report.Removed = append(report.Removed, path)
	}
	return nil
}

func codexBundleCacheDBGroup(root string) (primary string, companions []string, extra int64, ok bool) {
	var present []string
	for _, name := range codexBundleCacheDBNames {
		path := filepath.Join(root, name)
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		present = append(present, path)
		if primary != "" {
			extra += fi.Size()
		}
		if primary == "" {
			primary = path
		}
	}
	if primary == "" {
		return "", nil, 0, false
	}
	for _, path := range present {
		if path != primary {
			companions = append(companions, path)
		}
	}
	return primary, companions, extra, true
}

func codexBundleCacheDBName(name string) bool {
	for _, item := range codexBundleCacheDBNames {
		if name == item {
			return true
		}
	}
	return false
}

func codexSparkleStagingPath(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	return len(parts) == 3 && parts[0] == codexSparkleDir && (parts[1] == "Installation" || parts[1] == "PersistentDownloads")
}

type codexSparkleState int

const (
	codexSparkleUnknown codexSparkleState = iota
	codexSparklePending
	codexSparkleInProgress
	codexSparkleLeftover
)

func classifyCodexSparkleItem(ctx context.Context, root, path string) (codexSparkleState, error) {
	home := filepath.Dir(filepath.Dir(filepath.Dir(root)))
	installed, installedOK := installedCodexVersion(ctx, home)
	staged, inProgress, found, err := inspectCodexSparkleItem(ctx, path)
	if err != nil {
		if errors.Is(err, errCodexSparkleTreeLimit) || errors.Is(err, errCodexSparkleSkip) {
			return codexSparkleUnknown, nil
		}
		return codexSparkleUnknown, err
	}
	if inProgress {
		return codexSparkleInProgress, nil
	}
	if !found || !installedOK {
		return codexSparkleUnknown, nil
	}
	cmp, ok := compareDottedVersion(staged, installed)
	if !ok {
		return codexSparkleUnknown, nil
	}
	if cmp > 0 {
		return codexSparklePending, nil
	}
	return codexSparkleLeftover, nil
}

func inspectCodexSparkleItem(ctx context.Context, path string) (version string, inProgress, found bool, err error) {
	nodes := 0
	var versions []string
	walk := func(current string, info os.FileInfo) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		nodes++
		if nodes > maxCodexSparkleNodes {
			return errCodexSparkleTreeLimit
		}
		name := info.Name()
		if sparkleDownloadInProgress(name) {
			inProgress = true
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errCodexSparkleSkip
		}
		if info.IsDir() && strings.HasSuffix(strings.ToLower(name), ".app") {
			if v, ok := readCodexAppVersion(ctx, current); ok {
				versions = append(versions, v)
				found = true
			}
			return filepath.SkipDir
		}
		if info.Mode().IsRegular() && strings.HasSuffix(strings.ToLower(name), ".zip") {
			if v, ok := readCodexZipVersion(current); ok {
				versions = append(versions, v)
				found = true
			}
		}
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", false, false, err
	}
	if err := walk(path, info); err != nil && !errors.Is(err, filepath.SkipDir) {
		return "", inProgress, found, err
	}
	if info.IsDir() {
		err = filepath.Walk(path, func(current string, fi os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if current == path {
				return nil
			}
			return walk(current, fi)
		})
		if err != nil {
			return "", inProgress, found, err
		}
	}
	if len(versions) == 0 {
		return "", inProgress, found, nil
	}
	version = versions[0]
	for _, item := range versions[1:] {
		if item != version {
			return "", inProgress, false, nil
		}
	}
	return version, inProgress, found, nil
}

func sparkleDownloadInProgress(name string) bool {
	lower := strings.ToLower(name)
	return strings.HasSuffix(lower, ".download") || strings.HasSuffix(lower, ".tmp") || strings.HasSuffix(lower, ".partial") || strings.HasSuffix(lower, ".crdownload")
}

func installedCodexVersion(ctx context.Context, home string) (string, bool) {
	if codexInstalledAppHook != nil {
		return codexInstalledAppHook(home)
	}
	for _, app := range []string{filepath.Join(home, "Applications", "Codex.app"), "/Applications/Codex.app"} {
		if version, ok := readCodexAppVersion(ctx, app); ok {
			return version, true
		}
	}
	return "", false
}

func readCodexAppVersion(ctx context.Context, app string) (string, bool) {
	if ctx.Err() != nil {
		return "", false
	}
	id, version, ok := readCodexPlistVersion(filepath.Join(app, "Contents", "Info.plist"))
	if ok && strings.EqualFold(id, codexBundleCacheID) && version != "" {
		return version, true
	}
	return readCodexAppVersionFallback(ctx, app)
}

func readCodexPlistVersion(path string) (string, string, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBundlePlistBytes {
		return "", "", false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > maxBundlePlistBytes {
		return "", "", false
	}
	return xmlBundleVersion(data)
}

func xmlBundleVersion(data []byte) (string, string, bool) {
	d := xml.NewDecoder(bytes.NewReader(data))
	depth, roots, dicts := 0, 0, 0
	key, id, short, build := "", "", "", ""
	wantValue := false
	for {
		token, err := d.Token()
		if err == io.EOF {
			version := short
			if version == "" {
				version = build
			}
			return id, version, roots == 1 && depth == 0 && looksLikeBundleID(id) && version != ""
		}
		if err != nil {
			return "", "", false
		}
		switch t := token.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Space != "" {
				return "", "", false
			}
			switch depth {
			case 1:
				roots++
				if roots != 1 || t.Name.Local != "plist" {
					return "", "", false
				}
			case 2:
				dicts++
				if dicts != 1 || t.Name.Local != "dict" {
					return "", "", false
				}
			case 3:
				if !wantValue {
					if t.Name.Local != "key" {
						return "", "", false
					}
					var ok bool
					key, ok = bundleXMLText(d)
					if !ok {
						return "", "", false
					}
					wantValue = true
				} else {
					switch key {
					case "CFBundleIdentifier", "CFBundleShortVersionString", "CFBundleVersion":
						if t.Name.Local != "string" {
							return "", "", false
						}
						value, ok := bundleXMLText(d)
						if !ok {
							return "", "", false
						}
						value = strings.TrimSpace(value)
						switch key {
						case "CFBundleIdentifier":
							id = value
						case "CFBundleShortVersionString":
							short = value
						case "CFBundleVersion":
							build = value
						}
					default:
						if d.Skip() != nil {
							return "", "", false
						}
					}
					wantValue = false
				}
				depth--
			}
		case xml.EndElement:
			if depth == 2 && wantValue {
				return "", "", false
			}
			depth--
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return "", "", false
			}
		}
	}
}

func readCodexZipVersion(path string) (string, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxCodexSparkleZipBytes {
		return "", false
	}
	zr, err := zip.OpenReader(path)
	if err != nil {
		return "", false
	}
	defer zr.Close()
	var version string
	found := false
	for _, file := range zr.File {
		name := strings.ReplaceAll(file.Name, "\\", "/")
		if !strings.HasSuffix(name, ".app/Contents/Info.plist") || file.UncompressedSize64 > uint64(maxBundlePlistBytes) {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			return "", false
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, maxBundlePlistBytes+1))
		rc.Close()
		if readErr != nil || len(data) > maxBundlePlistBytes {
			return "", false
		}
		id, v, ok := xmlBundleVersion(data)
		if !ok || !strings.EqualFold(id, codexBundleCacheID) {
			continue
		}
		if found && v != version {
			return "", false
		}
		version, found = v, true
	}
	return version, found
}

func compareDottedVersion(a, b string) (int, bool) {
	as, aok := dottedVersionParts(a)
	bs, bok := dottedVersionParts(b)
	if !aok || !bok {
		return 0, false
	}
	n := max(len(as), len(bs))
	for i := 0; i < n; i++ {
		av, bv := 0, 0
		if i < len(as) {
			av = as[i]
		}
		if i < len(bs) {
			bv = bs[i]
		}
		if av < bv {
			return -1, true
		}
		if av > bv {
			return 1, true
		}
	}
	return 0, true
}

func dottedVersionParts(version string) ([]int, bool) {
	if version == "" {
		return nil, false
	}
	parts := strings.Split(version, ".")
	out := make([]int, 0, len(parts))
	for _, part := range parts {
		if part == "" {
			return nil, false
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}
