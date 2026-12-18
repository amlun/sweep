package apps

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/amlun/sweep/internal/rules"
	"github.com/amlun/sweep/internal/scan"
)

// Target is an individually reviewable part of an application uninstall.
type Target struct {
	Entry              scan.Entry
	Selected, Personal bool
	Protected          bool
}
type Group struct {
	Application scan.Entry
	BundleID    string
	Targets     []Target
	Warnings    []string
}
type Plan struct {
	Groups []Group
	roots  []string
}
type Outcome struct {
	RemovedApps []string
	Moved       int
	Bytes       int64
	Failed      []string
	Unprocessed int
	Canceled    bool
}

// Prepare recaptures applications, derives exact identifier-based paths and
// never accepts cached deletion snapshots or fuzzy name matches.
func Prepare(ctx context.Context, home string, selected []scan.Entry) (Plan, error) {
	return prepare(ctx, home, selected, []string{"/Applications", filepath.Join(home, "Applications")})
}

// PrepareWithRules pins the same active rules as cleanup scans for this plan.
func PrepareWithRules(ctx context.Context, home string, selected []scan.Entry, set *rules.Set, protected []string) (Plan, error) {
	return prepareWithRules(ctx, home, selected, []string{"/Applications", filepath.Join(home, "Applications")}, set, protected)
}

func prepare(ctx context.Context, home string, selected []scan.Entry, roots []string) (Plan, error) {
	set, err := rules.Builtin()
	if err != nil {
		return Plan{}, err
	}
	return prepareWithRules(ctx, home, selected, roots, set, nil)
}

func prepareWithRules(ctx context.Context, home string, selected []scan.Entry, roots []string, set *rules.Set, protected []string) (Plan, error) {
	plan := Plan{roots: append([]string(nil), roots...)}
	if set == nil {
		return plan, errors.New("缺少规则快照")
	}
	preserved, err := set.Protected(home, "uninstall")
	if err != nil {
		return plan, err
	}
	owners, ownershipErr, _ := uninstallOwners(ctx, roots)
	seen := make(map[string]bool)
	for _, cached := range selected {
		if ctx.Err() != nil {
			return plan, ctx.Err()
		}
		if seen[cached.Path] {
			continue
		}
		seen[cached.Path] = true
		root, allowed := scan.ApplicationRoot(cached.Path, roots)
		if !allowed {
			return plan, errors.New("应用不在允许的安装目录中")
		}
		app, err := scan.Capture(ctx, root, cached.Path, "应用程序")
		if err != nil {
			return plan, fmt.Errorf("%s：%w", cached.Name, err)
		}
		if !app.Directory {
			return plan, errors.New("应用包已变化，请刷新列表")
		}
		m, metaErr := readMetadata(ctx, app.Path)
		if cached.BundleID != "" && (metaErr != nil || m.ID != cached.BundleID) {
			return plan, errors.New("应用标识已变化，请刷新列表")
		}
		if strings.HasPrefix(strings.ToLower(m.ID), "com.apple.") || m.ID == "app.amlun.sweep" {
			return plan, errors.New("不支持卸载系统应用或 Sweep 自身")
		}
		if scan.IsProtected(app.Path, protected) {
			return plan, fmt.Errorf("%s 已受保护", app.Name)
		}
		if executable, err := os.Executable(); err == nil {
			executable, _ = filepath.EvalSymlinks(executable)
			if strings.HasPrefix(executable, app.Path+string(filepath.Separator)) {
				return plan, errors.New("不能卸载当前运行的 Sweep")
			}
		}
		app.Name = strings.TrimSuffix(cached.Name, ".app")
		app.BundleID = m.ID
		app.Version = m.Version
		if m.Name != "" {
			app.Name = m.Name
		}
		group := Group{Application: app, BundleID: m.ID, Targets: []Target{{Entry: app, Selected: true}}}
		if metaErr != nil {
			group.Warnings = append(group.Warnings, "读不到应用标识，只卸载本体")
		} else if ownershipErr != nil {
			group.Warnings = append(group.Warnings, "无法确认唯一副本，关联文件保留："+ownershipErr.Error())
		} else if len(owners[strings.ToLower(m.ID)]) != 1 || owners[strings.ToLower(m.ID)][0] != app.Path {
			group.Warnings = append(group.Warnings, "还有同标识应用，关联文件保留")
		} else {
			related, err := set.Uninstall(home, m.ID)
			if err != nil {
				return plan, err
			}
			agents := userLaunchAgents(ctx, home, m.ID, owners)
			related = append(related, agents...)
			related = append(related, userPersonalAssociations(ctx, home, m.ID, owners)...)
			related = append(related, userBundleResiduals(ctx, home, m.ID, owners)...)
			if len(agents) > 0 {
				group.Warnings = append(group.Warnings, "启动项移入废纸篓后，注销或重启才会停止")
			}
			seen := map[string]struct{}{app.Path: {}}
			for _, rule := range related {
				if _, err := os.Lstat(rule.Path); errors.Is(err, os.ErrNotExist) {
					continue
				}
				kept := false
				for _, item := range preserved {
					if scan.IsProtected(rule.Path, []string{item.Path}) {
						group.Warnings = append(group.Warnings, item.Reason)
						kept = true
						break
					}
				}
				if kept {
					continue
				}
				target, err := scan.CaptureRelated(ctx, rule, set.Version())
				if err != nil {
					group.Warnings = append(group.Warnings, fmt.Sprintf("%s：%v", rule.Category, err))
					continue
				}
				target = scan.BindUserProtection(target, protected)
				userProtected := scan.IsProtected(target.Path, protected)
				if userProtected {
					target.Category += " · 已保护"
				}
				if _, dup := seen[target.Path]; dup {
					continue
				}
				seen[target.Path] = struct{}{}
				// Attributed leftovers are selected with the app. Protected paths stay off.
				group.Targets = append(group.Targets, Target{Entry: target, Selected: !userProtected, Personal: rule.Personal, Protected: userProtected})
			}
		}
		if cask := homebrewCask(ctx, app.Path); cask != "" {
			group.Warnings = append(group.Warnings, "Homebrew cask："+cask+"，不改安装记录")
		}
		// System-wide services stay in place. Mention them; do not remove them.
		for _, dir := range []string{"/Library/LaunchAgents", "/Library/LaunchDaemons"} {
			if systemHelperExists(ctx, dir, m.ID) {
				group.Warnings = append(group.Warnings, "还有系统级启动项，需要厂商卸载器")
			}
		}
		if privilegedHelperExists(ctx, m.ID) {
			group.Warnings = append(group.Warnings, "还有系统级辅助工具，需要厂商卸载器")
		}
		plan.Groups = append(plan.Groups, group)
	}
	return plan, nil
}

// Replaceable in package tests; Spotlight results are positive evidence, never
// proof of global coverage. Keep paths to distinguish duplicate copies.
var uninstallApplicationSearch = func(ctx context.Context) ([]string, error) {
	return spotlightSearch(ctx, "kMDItemContentType == 'com.apple.application-bundle' && kMDItemCFBundleIdentifier != ''")
}

// The errors separately describe root enumeration and extra discovery. Review
// may still offer optional associations when extra discovery fails; execution
// preserves all related files on either error, including possible shared data.
func uninstallOwners(ctx context.Context, roots []string) (map[string][]string, error, error) {
	owners, err := installedOwners(ctx, roots)
	if err != nil {
		return owners, err, err
	}
	paths, searchErr := uninstallApplicationSearch(ctx)
	seen := make(map[string]bool)
	for _, copies := range owners {
		for _, path := range copies {
			seen[path] = true
		}
	}
	for _, path := range paths {
		if ctx.Err() != nil {
			return owners, ctx.Err(), ctx.Err()
		}
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || !strings.EqualFold(filepath.Ext(path), ".app") {
			searchErr = errors.New("应用索引包含无效路径")
			continue
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		m, err := readMetadata(ctx, path)
		if err != nil {
			searchErr = err
			continue
		}
		id := strings.ToLower(m.ID)
		owners[id] = append(owners[id], path)
	}
	return owners, nil, searchErr
}

func installedOwners(ctx context.Context, roots []string) (map[string][]string, error) {
	var paths []string
	if err := scan.WalkApplications(ctx, roots, func(_, path string) error {
		paths = append(paths, path)
		return nil
	}); err != nil {
		return nil, err
	}
	ids := make([]string, len(paths))
	errs := make([]error, len(paths))
	if len(paths) > 0 {
		var cursor atomic.Int64
		var wg sync.WaitGroup
		workers := min(metadataWorkers, len(paths))
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for {
					i := int(cursor.Add(1) - 1)
					if i >= len(paths) || ctx.Err() != nil {
						return
					}
					m, err := readMetadata(ctx, paths[i])
					ids[i], errs[i] = m.ID, err
				}
			}()
		}
		wg.Wait()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	owners := make(map[string][]string)
	for i, id := range ids {
		if errs[i] != nil {
			return nil, fmt.Errorf("%s：%w", paths[i], errs[i])
		}
		if id != "" {
			owners[strings.ToLower(id)] = append(owners[strings.ToLower(id)], paths[i])
		}
	}
	return owners, nil
}

func hasRunningBundle(output, bundle string) bool {
	cleaned := filepath.Clean(bundle)
	if cleaned == "" || cleaned == "." || cleaned == string(filepath.Separator) {
		return false
	}
	prefix := cleaned + string(filepath.Separator)
	for _, line := range strings.Split(output, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), prefix) {
			return true
		}
	}
	return false
}

// Execute applies only checked targets from a reviewed plan. The application
// bundle must remain selected. A failed/stale bundle blocks its related files.
func Execute(ctx context.Context, plan Plan, trash func(string) error, running func(string) (bool, error)) Outcome {
	var out Outcome
	checkOwnership := false
	for _, group := range plan.Groups {
		for i, target := range group.Targets {
			if target.Selected && !target.Protected {
				out.Unprocessed++
				checkOwnership = checkOwnership || i > 0
			}
		}
	}
	var owners map[string][]string
	var ownershipErr, discoveryErr error
	if checkOwnership {
		// A new installation may have appeared while the review was open.
		owners, ownershipErr, discoveryErr = uninstallOwners(ctx, plan.roots)
	}
	for _, group := range plan.Groups {
		if err := ctx.Err(); err != nil {
			out.Failed = append(out.Failed, group.Application.Name+"："+err.Error())
			break
		}
		if len(group.Targets) == 0 || !group.Targets[0].Selected {
			out.Failed = append(out.Failed, group.Application.Name+"：未选择应用本体")
			continue
		}
		if err := scan.Revalidate(ctx, group.Application); err != nil {
			out.Failed = append(out.Failed, group.Application.Name+"："+err.Error())
			continue
		}
		if running != nil {
			on, err := running(group.Application.Path)
			if err != nil || on {
				message := "请先退出应用"
				if err != nil {
					message = "无法确认应用运行状态：" + err.Error()
				}
				out.Failed = append(out.Failed, group.Application.Name+"："+message)
				continue
			}
		}
		// Move the app first. If it cannot be moved, none of its data is touched.
		r := scan.Recycle(ctx, []scan.Entry{group.Application}, trash)
		out.Moved += r.Moved
		out.Bytes += r.Bytes
		out.Failed = append(out.Failed, r.Failed...)
		if r.Moved == 0 {
			continue
		}
		out.RemovedApps = append(out.RemovedApps, group.Application.Path)
		shared := ownershipErr != nil || discoveryErr != nil || len(owners[strings.ToLower(group.BundleID)]) != 1 || owners[strings.ToLower(group.BundleID)][0] != group.Application.Path
		warnedShared := false
		for _, target := range group.Targets[1:] {
			if !target.Selected || target.Protected {
				continue
			}
			if shared {
				if !warnedShared {
					out.Failed = append(out.Failed, group.Application.Name+"：应用归属已变化或无法确认，关联文件已保留")
					warnedShared = true
				}
				continue
			}
			if target.Entry.RuleID == "uninstall.derived-personal" && associationHasOtherOwner(strings.TrimSuffix(filepath.Base(target.Entry.Path), ".plist"), group.BundleID, owners) {
				out.Failed = append(out.Failed, target.Entry.Path+"：关联数据归属已变化，已保留")
				continue
			}
			if target.Entry.RuleID == "uninstall.launch-agent" && launchAgentHasOtherOwner(filepath.Base(target.Entry.Path), group.BundleID, owners) {
				out.Failed = append(out.Failed, target.Entry.Path+"：启动项归属已变化，已保留")
				continue
			}
			if target.Entry.RuleID == "uninstall.bundle-residual" && associationHasOtherOwner(residualStem(filepath.Base(target.Entry.Path)), group.BundleID, owners) {
				out.Failed = append(out.Failed, target.Entry.Path+"：关联数据归属已变化，已保留")
				continue
			}
			if err := ctx.Err(); err != nil {
				out.Failed = append(out.Failed, target.Entry.Path+"："+err.Error())
				break
			}
			r = scan.Recycle(ctx, []scan.Entry{target.Entry}, trash)
			out.Moved += r.Moved
			out.Bytes += r.Bytes
			out.Failed = append(out.Failed, r.Failed...)
		}
	}
	out.Unprocessed -= out.Moved
	out.Canceled = ctx.Err() != nil && out.Unprocessed > 0
	return out
}

// InstalledBundleIDs returns known owners and an error when global coverage
// cannot be established. The display cache never establishes application absence.
func InstalledBundleIDs(ctx context.Context, home string) (map[string]struct{}, error) {
	if runtime.GOOS != "darwin" {
		owners, err := installedOwners(ctx, []string{"/Applications", filepath.Join(home, "Applications")})
		if err != nil {
			return nil, err
		}
		ids := make(map[string]struct{}, len(owners))
		for id := range owners {
			ids[id] = struct{}{}
		}
		return ids, errors.New("无法确认所有应用位置的安装状态")
	}
	ids, err := installedBundleIDsWithSearch(ctx, spotlightSearch)
	indexErr := err
	if ids == nil {
		ids = make(map[string]struct{})
	}
	owners, err := installedOwners(ctx, []string{"/Applications", filepath.Join(home, "Applications")})
	if err != nil {
		return nil, err
	}
	for id := range owners {
		ids[id] = struct{}{}
	}
	return ids, indexErr
}
