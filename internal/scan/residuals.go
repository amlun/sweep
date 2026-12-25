package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/amlun/sweep/internal/rules"
)

// maxResidualNodes is a variable only so tests can exercise the budget.
var maxResidualNodes = 20000

var errResidualBudget = errors.New("residual node budget reached")

// residualID rejects shared namespaces and platform services rather than
// inferring ownership from a vendor prefix alone.
func residualID(id string, installed map[string]struct{}) bool {
	lower := strings.ToLower(id)
	if !looksLikeBundleID(id) || strings.HasPrefix(lower, "com.apple.") || strings.HasPrefix(lower, "group.") || strings.HasPrefix(lower, "system.") || strings.HasPrefix(lower, "org.freedesktop.") || lower == "app.amlun.sweep" {
		return false
	}
	for owner := range installed {
		owner = strings.ToLower(owner)
		if lower == owner || strings.HasPrefix(lower, owner+".") || strings.HasPrefix(owner, lower+".") {
			return false
		}
	}
	return true
}

func scanResiduals(ctx context.Context, o Options, set *rules.Set, r *Result, add func(Entry) error) ([]string, error) {
	if o.InstalledBundleIDs == nil {
		return nil, nil
	}
	installed, err := o.InstalledBundleIDs(ctx)
	uncertain := err != nil
	if err != nil {
		r.warn("无法确认已安装应用：" + err.Error())
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	preserved, err := set.Protected(o.Home, "uninstall")
	if err != nil {
		return nil, err
	}
	protected := append([]string(nil), o.ProtectedPaths...)
	for _, p := range preserved {
		protected = append(protected, p.Path)
	}
	var owned []string
	nodes := 0
	dirs := []string{"Caches", "Application Support", "Containers", "Logs"}
	for i, dir := range dirs {
		if uncertain && (dir == "Caches" || dir == "Logs") {
			// Regenerable locations retain their normal age and idle checks.
			continue
		}
		root := filepath.Join(o.Home, "Library", dir)
		if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err := securePath(root); err != nil {
			r.warnError(err)
			continue
		}
		err := eachDir(ctx, root, func(de os.DirEntry) error {
			nodes++
			if nodes > maxResidualNodes {
				r.Truncated = true
				return errResidualBudget
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			path, id := filepath.Join(root, de.Name()), de.Name()
			if !de.IsDir() || !residualID(id, installed) || IsProtected(path, protected) {
				return nil
			}
			// Exact uninstall capabilities also exclude protected shared data layouts.
			related, err := set.Uninstall(o.Home, id)
			if err != nil {
				return err
			}
			allowed := false
			for _, item := range related {
				if item.Path == path {
					allowed = true
				}
			}
			if !allowed {
				return nil
			}
			owned = append(owned, path) // Generic cache/log rules must not bypass a failed residual check.
			o.locate(path, "检查已卸载应用残留")
			e, err := capture(ctx, root, path, "应用残留", nil)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				r.warnError(err)
				return nil
			}
			if uncertain {
				e.Removable = false
				e.Category = "应用数据"
				e.Note = "无法确认应用是否仍安装，已保留"
				e.BundleID = id
				return add(e)
			}
			p := &cleanupPolicy{scope: rules.Cleanup{ID: "application.residual", Name: "已卸载应用残留", Root: root, Reason: "未找到对应应用"}, version: set.Version(), protected: protected, idle: true, openFile: o.OpenFile, bundles: o.RunningBundles, residualID: id, installed: func(context.Context) (map[string]struct{}, error) { return installed, nil }}
			e = withRule(e, p)
			e.BundleID = id
			if err := p.validate(ctx, e, treeSnapshot{}, newRecycleChecks()); err != nil {
				return nil
			}
			p.installed = o.InstalledBundleIDs // Every execution candidate refreshes the live index.
			return add(e)
		})
		if errors.Is(err, errResidualBudget) {
			// Generic cache/log rules must not bypass a failed residual check.
			// Protect the unfinished root and every root not yet enumerated.
			for _, remaining := range dirs[i:] {
				if uncertain && (remaining == "Caches" || remaining == "Logs") {
					continue
				}
				owned = append(owned, filepath.Join(o.Home, "Library", remaining))
			}
			return owned, nil
		}
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, errLimit) {
				return owned, err
			}
			// An unreadable residual root must not skip later cleanup rules.
			// Protect the unfinished range so generic rules cannot bypass it.
			r.warnError(err)
			owned = append(owned, root)
			continue
		}
	}
	return owned, nil
}
