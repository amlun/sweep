package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/rules"
)

// cleanupPolicy is immutable after a scan; live checks are cached only while
// validating one candidate and its retained duplicate.
type cleanupPolicy struct {
	scope               rules.Cleanup
	version             string
	cutoff              time.Time
	protected           []string
	exact               string
	bundleID            string
	serviceWorkerOrigin string
	processes           []string
	probe               func(context.Context, []string) (running, known bool, err error)
	bundles             func(context.Context) (map[string]struct{}, bool, error)
	idle                bool
	openFile            func(context.Context, string) (open, known bool, err error)
	project             *projectCheck
	residualID          string
	installed           func(context.Context) (map[string]struct{}, error)
}

// Whole-directory rules keep their original validation scope, but the
// approved removal boundary must be a strict ancestor of the exact item.
func (p *cleanupPolicy) approvedRoot() string {
	if p.exact != "" && p.exact == p.scope.Root {
		return filepath.Dir(p.exact)
	}
	return p.scope.Root
}

func withRule(e Entry, p *cleanupPolicy) Entry {
	if p != nil {
		e.RuleID, e.RuleName, e.RuleVersion = p.scope.ID, p.scope.Name, p.version
		e.Note = p.scope.Reason
		e.policy = p
	}
	return e
}

func scanRuleScopes(ctx context.Context, o Options, r *Result, tick func(int64), add func(Entry) error) error {
	set := o.Rules
	if set == nil {
		var err error
		set, err = rules.Builtin()
		if err != nil {
			return err
		}
	}
	preserved, err := set.Protected(o.Home, string(o.Mode))
	if err != nil {
		return err
	}
	// Narrower scopes from every mode own their subtree, so a smart scan never
	// offers a tool cache whose owner check exists only in deep cleanup.
	var scopes []rules.Cleanup
	var owned []string
	for _, mode := range []Mode{Smart, Deep} {
		all, err := set.Cleanup(o.Home, string(mode), o.CacheDays)
		if err != nil {
			return err
		}
		if mode == o.Mode {
			scopes = all
		}
		for _, scope := range all {
			owned = append(owned, scope.Root)
		}
	}
	if scopes == nil {
		scopes, err = set.Cleanup(o.Home, string(o.Mode), o.CacheDays)
		if err != nil {
			return err
		}
	}
	var residuals []string
	if o.Mode == Deep {
		residuals, err = scanResiduals(ctx, o, set, r, add)
		if err != nil {
			return err
		}
	}
	r.RuleVersion = set.Version()
	o.bundles = &bundleLookup{fn: o.RunningBundles}
	if o.openFiles == nil {
		o.openFiles = &openFileLookup{}
	}
	for _, scope := range scopes {
		if err := ctx.Err(); err != nil {
			return err
		}
		rootInfo, statErr := os.Lstat(scope.Root)
		if errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		if scope.WholeCacheDir && statErr != nil {
			r.warnError(statErr)
			continue
		}
		if scope.WholeCacheDir && !rootInfo.IsDir() {
			continue
		}
		options := o
		options.CacheDays = scope.MinAgeDays
		options.ownedRoots = owned
		options.ProtectedPaths = slices.Clone(o.ProtectedPaths)
		// Residual protection includes whole unfinished roots, which may equal
		// or contain this scope's root rather than be strict descendants.
		options.ProtectedPaths = append(options.ProtectedPaths, residuals...)
		for _, item := range preserved {
			options.ProtectedPaths = append(options.ProtectedPaths, item.Path)
		}
		// The narrower scope owns its subtree. Generic scans must not produce
		// an ancestor candidate that bypasses the more specific policy.
		for _, root := range owned {
			if within(scope.Root, root) {
				options.ProtectedPaths = append(options.ProtectedPaths, root)
			}
		}
		options.policy = &cleanupPolicy{scope: scope, version: set.Version(), cutoff: o.Now.AddDate(0, 0, -scope.MinAgeDays), protected: options.ProtectedPaths, processes: scope.Processes, probe: o.Process, bundles: o.RunningBundles, idle: scope.Idle, openFile: o.OpenFile}
		if scope.Obsolete {
			if err := continueScan(ctx, r, scanObsoleteExtensions(ctx, scope, options, r, add)); err != nil {
				return err
			}
			continue
		}
		if scope.ProfileCache {
			if err := continueScan(ctx, r, scanProfileCaches(ctx, scope, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if scope.SandboxCaches {
			if err := continueScan(ctx, r, scanSandboxCaches(ctx, scope, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if scope.GroupCaches {
			if err := continueScan(ctx, r, scanGroupContainerCaches(ctx, scope, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if scope.ContainerCache {
			if err := continueScan(ctx, r, scanContainerCache(ctx, scope, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if scope.DiagnosticReports {
			if err := continueScan(ctx, r, scanDiagnosticReports(ctx, scope, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if scope.CrashReporter {
			if err := continueScan(ctx, r, scanCrashReporter(ctx, scope, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if strings.HasSuffix(scope.Root, "/obsidian/Service Worker/CacheStorage") {
			if err := continueScan(ctx, r, scanServiceWorkerCache(ctx, scope.Root, scope, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		var npxHold string
		if !scope.BrowserCache && !steamHTMLCacheRoot(scope.Root) && !codexBundleCacheRoot(scope.Root) && len(scope.Processes) > 0 {
			if _, err := os.Lstat(scope.Root); errors.Is(err, os.ErrNotExist) {
				continue
			}
			held, note, err := processHold(ctx, o, scope.Processes)
			if err != nil {
				return err
			}
			if held && npxCacheScope(scope.Root) {
				// The process hold belongs to each verified environment, never the root.
				npxHold = note
			} else if held {
				info, err := os.Lstat(scope.Root)
				if err != nil {
					r.warnError(err)
					continue
				}
				policy := *options.policy
				policy.exact = scope.Root
				entry := withRule(Entry{Path: scope.Root, Root: policy.approvedRoot(), Name: info.Name(), Category: scope.Category, Directory: info.IsDir(), Size: info.Size()}, &policy)
				entry.Note = note
				entry = withHoldSnapshot(ctx, entry.Root, scope.Root, entry, &policy, options.openFiles, tick)
				if err := add(entry); err != nil {
					return err
				}
				continue
			}
		}
		if scope.WholeCacheDir {
			options.policy.exact = scope.Root
			if err := continueScan(ctx, r, deepCandidate(ctx, options.policy.approvedRoot(), scope.Root, scope.Category, maxCleanupCandidateDepth, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if scope.Installers {
			if err := continueScan(ctx, r, scanInstallers(ctx, scope, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if scope.BrowserCache {
			if err := continueScan(ctx, r, scanBrowserProfiles(ctx, scope, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if steamHTMLCacheRoot(scope.Root) {
			if err := continueScan(ctx, r, scanSteamHTMLCache(ctx, scope, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if codexBundleCacheRoot(scope.Root) {
			if err := continueScan(ctx, r, scanCodexBundleCache(ctx, scope, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if scope.ChromiumCache {
			shared, err := chromiumSharedBlocks(ctx, scope.Root)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				r.warnError(err)
				continue
			}
			if shared {
				// Only this exact, engine-approved cache leaf may be recycled. A
				// parent boundary keeps the usual strict descendant validation.
				policy := *options.policy
				policy.scope.Root = filepath.Dir(scope.Root)
				policy.exact = scope.Root
				options.policy = &policy
				if err := continueScan(ctx, r, deepCandidate(ctx, policy.scope.Root, scope.Root, scope.Category, maxCleanupCandidateDepth, options, r, tick, add)); err != nil {
					return err
				}
				continue
			}
		}
		if o.Mode == Smart && !scope.BrowserCache {
			if err := continueScan(ctx, r, scanChildren(ctx, scope.Root, scope.Category, false, options, r, tick, add)); err != nil {
				return err
			}
			continue
		}
		if _, err := os.Lstat(scope.Root); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := securePath(scope.Root); err != nil {
			r.warnError(err)
			continue
		}
		err := eachDir(ctx, scope.Root, func(de os.DirEntry) error {
			path := filepath.Join(scope.Root, de.Name())
			if isCoveredByProtection(path, options.ProtectedPaths) || ownsNarrowerRoot(path, options.ownedRoots) {
				return nil
			}
			depth := 0
			// An npx entry is an execution environment, not independent cache
			// fragments. Snapshot it as a whole; never split a recent entry.
			if npxCacheScope(scope.Root) {
				if !de.IsDir() || containsProtectedDescendant(path, options.ProtectedPaths) || validateNpxCache(ctx, path) != nil {
					return nil
				}
				// The validated execution environment is the indivisible candidate;
				// deeper cache traversal must never split its package metadata.
				depth = maxCleanupCandidateDepth
			}
			if len(scope.Extensions) > 0 {
				if de.IsDir() || !slices.Contains(scope.Extensions, strings.ToLower(filepath.Ext(de.Name()))) {
					return nil
				}
				depth = 2
			}
			hold, note, err := options.holdRunningBundle(ctx, de.Name())
			if err != nil {
				return err
			}
			if npxHold != "" {
				hold, note = true, npxHold
			}
			if hold && !containsProtectedDescendant(path, options.ProtectedPaths) {
				entry := withRule(Entry{Path: path, Root: scope.Root, Name: de.Name(), Category: scope.Category, Directory: de.IsDir()}, options.policy)
				entry.Note = note
				entry = withHoldSnapshot(ctx, scope.Root, path, entry, options.policy, options.openFiles, tick)
				return add(entry)
			}
			return deepCandidate(ctx, scope.Root, path, scope.Category, depth, options, r, tick, add)
		})
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, errLimit) {
				return err
			}
			r.warnError(err)
		}
	}
	if o.Mode == Deep {
		return continueScan(ctx, r, scanProjects(ctx, o, set, r, tick, add))
	}
	return nil
}

func (p *cleanupPolicy) validate(ctx context.Context, e Entry, snap treeSnapshot, c *recycleChecks) error {
	if p.residualID != "" {
		if p.installed == nil {
			return errors.New("缺少应用归属检查")
		}
		ids, err := p.installed(ctx)
		if err != nil {
			return err
		}
		if !residualID(p.residualID, ids) {
			return errors.New("应用已重新安装或归属不明，已保留")
		}
	}
	if err := validateCacheDependencies(ctx, p.scope, e.Path, e.Directory); err != nil {
		return err
	}
	if p.scope.BrowserCache {
		if p.exact == "" {
			return errors.New("浏览器缓存必须整项清理")
		}
		if err := validateBrowserCachePath(p.scope, e.Path); err != nil {
			return err
		}
	}
	if steamHTMLCacheRoot(p.scope.Root) {
		if err := validateSteamHTMLCachePath(p.scope, e.Path); err != nil {
			return err
		}
	}
	if codexBundleCacheRoot(p.scope.Root) {
		if err := validateCodexBundleCache(ctx, p, e, c); err != nil {
			return err
		}
	}
	if p.scope.ContainerCache || p.scope.SandboxCaches || p.scope.GroupCaches || p.scope.DiagnosticReports || p.scope.CrashReporter {
		if err := validateAlignedCachePath(p.scope, e.Path); err != nil {
			return err
		}
	}
	if strings.HasSuffix(p.scope.Root, "/obsidian/Service Worker/CacheStorage") {
		if err := validateServiceWorkerCachePath(p.scope.Root, e.Path); err != nil {
			return err
		}
	}
	if p.scope.Installers {
		if err := validateInstaller(ctx, p.scope.Root, e.Path, e.info); err != nil {
			return err
		}
	}
	if p.project != nil {
		if err := p.project.validate(ctx, e.Path); err != nil {
			return err
		}
	}
	if npxCacheScope(p.scope.Root) {
		if filepath.Dir(e.Path) != p.scope.Root {
			return errors.New("npx 缓存路径已变化，已保留")
		}
		if err := validateNpxCache(ctx, e.Path); err != nil {
			return err
		}
	}
	if p.scope.Obsolete {
		if err := validateObsoleteExtension(ctx, p.scope.Root, e.Path); err != nil {
			return err
		}
	}
	if p.scope.ProfileCache {
		if err := validateProfileCachePath(p.scope, e.Path); err != nil {
			return err
		}
	}
	holds := holdScan{entry: e}
	if len(p.processes) > 0 {
		key := strings.Join(p.processes, "\x00")
		err, ok := c.owners[key]
		if !ok {
			probe := p.probe
			if probe == nil {
				probe = defaultProcess
			}
			running, known, probeErr := probe(ctx, p.processes)
			err = probeErr
			label := strings.Join(p.processes, "、")
			if err == nil && !known {
				err = PolicyHold("无法确认 " + label + " 是否在运行，已保留")
			} else if err == nil && running {
				err = PolicyHold(label + " 运行中，已保留")
			}
			c.owners[key] = err
		}
		if err := holds.keep(err); err != nil {
			return err
		}
	}
	// Scan-time holds for running applications are rechecked here. Exact
	// uninstall snapshots, editor extensions and project artifacts do not use
	// their first path component as an application's bundle identifier.
	if p.exact == "" && p.project == nil && !p.scope.Obsolete && !p.scope.Installers {
		if c.bundles == nil {
			c.bundles = &bundleLookup{fn: p.bundles}
		}
		if rel, err := filepath.Rel(p.scope.Root, e.Path); err == nil {
			name := strings.Split(rel, string(filepath.Separator))[0]
			if p.bundleID != "" {
				name = p.bundleID
			}
			if hold, note, err := holdBundle(ctx, c.bundles, name); err != nil {
				return err
			} else if hold {
				holds.keep(PolicyHold(note))
			}
		}
	}
	if p.idle {
		open, known, err := occupancyState(ctx, p, c.openFiles, e.Path)
		if err != nil {
			return err
		}
		if known && open {
			return errors.New(fileInUseText)
		}
		if !known {
			holds.keep(PolicyHold(fileUnknownText))
		}
	}
	if IsProtected(e.Path, p.protected) || e.Override && containsProtectedDescendant(e.Path, p.protected) {
		return errors.New("条目已受保护")
	}
	if e.Root != p.approvedRoot() || e.RuleID != p.scope.ID || e.RuleVersion != p.version || p.exact != "" && e.Path != p.exact {
		return errors.New("条目不再符合清理规则，重新扫描")
	}
	if !p.cutoff.IsZero() && snap.newest.After(p.cutoff) {
		if !c.discovery && !strings.Contains(e.PolicyHold, retentionHoldText) {
			return errors.New("条目不再符合清理规则，重新扫描")
		}
		holds.keep(PolicyHold(retentionHoldText))
	}
	if len(p.scope.Extensions) > 0 && (e.Directory || !p.scope.Installers && filepath.Dir(e.Path) != p.scope.Root || !slices.Contains(p.scope.Extensions, strings.ToLower(filepath.Ext(e.Path)))) {
		return errors.New("文件类型不符合清理规则")
	}
	if p.serviceWorkerOrigin != "" && (filepath.Dir(e.Path) != p.serviceWorkerOrigin || serviceWorkerOriginKept(p.serviceWorkerOrigin)) {
		return errors.New("缓存来源无法确认，已保留")
	}
	return holds.err()
}

// BindUserProtection copies user-protected paths into an entry's removal policy.
// A protected descendant blocks recycling its parent. The returned entry does
// not share policy state with the input.
func BindUserProtection(e Entry, paths []string) Entry {
	if e.policy == nil || len(paths) == 0 {
		return e
	}
	policy := *e.policy
	policy.protected = append(append([]string(nil), e.policy.protected...), paths...)
	e.policy = &policy
	return e
}

// CaptureRelated attaches rule provenance to a fresh, exact uninstall snapshot.
func CaptureRelated(ctx context.Context, related rules.Related, version string) (Entry, error) {
	e, err := Capture(ctx, related.Root, related.Path, related.Category)
	if err != nil {
		return Entry{}, err
	}
	return withRule(e, &cleanupPolicy{scope: rules.Cleanup{ID: related.ID, Name: related.Name, Category: related.Category, Reason: related.Reason, Root: related.Root}, version: version, exact: related.Path}), nil
}
