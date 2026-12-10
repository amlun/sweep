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

const (
	maxProjectDepth = 8
	maxGitignore    = 64 << 10
)

// maxProjectDirs is a variable only so tests can exercise the budget.
var maxProjectDirs = 200000

var errProjectBudget = errors.New("项目目录过多，已停止继续查找构建产物")

// ValidProjectRoot applies the boundary of user-chosen scan scopes and also
// refuses the home directory and every directory that contains it.
func ValidProjectRoot(root, home string) error {
	if home != "" {
		root, home := filepath.Clean(root), filepath.Clean(home)
		if strings.EqualFold(root, home) || pathBelow(root, home) {
			return errors.New("请选择具体的项目目录，不能是整个家目录或它的上级目录")
		}
	}
	return validScope(root, home)
}

// projectCheck re-verifies that an artifact still belongs to an idle project
// under the same rule; scan and Recycle share it.
type projectCheck struct {
	rule      rules.Project
	root      string
	cutoff    time.Time
	rules     map[string]rules.Project
	cache     map[string]error // scan-only source activity results, never bound to a removal policy
	workspace *aiWorktreeIdentity
}

// belongs reports whether path is the rule's artifact inside a project whose
// evidence files are present. Marker searches never leave the registered root.
func (c projectCheck) belongs(path string) bool {
	if filepath.Base(path) != c.rule.Artifact || !within(c.root, path) {
		return false
	}
	if len(c.rule.Contains) > 0 && !anyRegular(path, c.rule.Contains) {
		return false
	}
	project := filepath.Dir(path)
	for _, group := range c.rule.Markers {
		if !c.markerFound(project, group) {
			return false
		}
	}
	return (!c.rule.GitIgnored || gitIgnores(project, c.rule.Artifact)) && projectToolEvidence(path, c.rule.Artifact)
}

func (c projectCheck) markerFound(project string, names []string) bool {
	for dir := project; ; dir = filepath.Dir(dir) {
		if anyRegular(dir, names) {
			return true
		}
		if !c.rule.MarkerInAncestor || dir == c.root || !within(c.root, dir) {
			return false
		}
	}
}

func anyRegular(dir string, names []string) bool {
	for _, name := range names {
		if fi, err := os.Lstat(filepath.Join(dir, name)); err == nil && fi.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// gitIgnores accepts only an exact top-level entry; patterns are not
// interpreted, and any negation mentioning the artifact counts as not ignored,
// so an unusual .gitignore leaves the artifact listed out.
func gitIgnores(project, artifact string) bool {
	path := filepath.Join(project, ".gitignore")
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxGitignore {
		return false
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) > maxGitignore {
		return false
	}
	ignored := false
	for line := range strings.SplitSeq(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "!") && strings.Contains(line, artifact) {
			return false
		}
		switch line {
		case artifact, artifact + "/", "/" + artifact, "/" + artifact + "/":
			ignored = true
		}
	}
	return ignored
}

// coveredRoot reports whether roots[i] repeats an earlier root or lies below
// another one, so each artifact path is walked, and listed, only once.
func coveredRoot(roots []string, i int) bool {
	for j, other := range roots {
		if j == i {
			continue
		}
		if strings.EqualFold(other, roots[i]) && j < i || pathBelow(other, roots[i]) {
			return true
		}
	}
	return false
}

type projectWalk struct {
	ctx      context.Context
	o        Options
	r        *Result
	tick     func(int64)
	add      func(Entry) error
	root     string
	rootInfo os.FileInfo
	rules    map[string]rules.Project
	// protected also covers preserve rules and home's system folders, so a
	// root that slipped past ValidProjectRoot still cannot reach them.
	protected []string
	cutoff    time.Time
	version   string
	held      map[string]bool // owner answer per rule; a failed probe counts as held
	busyWarn  *bool
	visited   *int
	activity  map[string]error
}

func scanProjects(ctx context.Context, o Options, set *rules.Set, r *Result, tick func(int64), add func(Entry) error) error {
	seen := map[string]bool{}
	addEntry := add
	add = func(e Entry) error {
		if seen[e.Path] {
			return nil
		}
		seen[e.Path] = true
		return addEntry(e)
	}
	o.ProjectRoots = DefaultProjectRoots(o.Home, o.ProjectRoots)
	if len(set.Projects(string(Deep))) == 0 {
		return nil
	}
	var valid []string
	for _, root := range o.ProjectRoots {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := os.Lstat(root); errors.Is(err, os.ErrNotExist) {
			r.warn("项目目录不存在：" + root)
			continue
		}
		if err := ValidProjectRoot(root, o.Home); err != nil {
			r.warn("项目目录不可用：" + root + "：" + err.Error())
			continue
		}
		valid = append(valid, filepath.Clean(root))
	}
	if err := walkProjects(ctx, o, set, r, tick, add, valid); err != nil {
		return err
	}
	o.ProjectRoots = valid
	return scanAIWorktrees(ctx, o, aiDefaultPaths(o.Home), r, tick, func(e Entry) error {
		if e.Category != rules.ProjectCategory {
			return nil
		}
		e.AI = nil
		return add(e)
	})
}

// walkProjects expects roots that already passed ValidProjectRoot.
func walkProjects(ctx context.Context, o Options, set *rules.Set, r *Result, tick func(int64), add func(Entry) error, valid []string) error {
	projects := set.Projects(string(Deep))
	days := o.ProjectIdleDays
	if days < 1 {
		days = 30
	}
	byName := make(map[string]rules.Project, len(projects))
	for _, p := range projects {
		byName[p.Artifact] = p
	}
	preserved, err := set.Protected(o.Home, string(Deep))
	if err != nil {
		return err
	}
	protected := slices.Clone(o.ProtectedPaths)
	for _, p := range preserved {
		protected = append(protected, p.Path)
	}
	for _, name := range []string{"Library", "Applications", ".Trash"} {
		protected = append(protected, filepath.Join(o.Home, name))
	}
	visited := 0
	busyWarn := false
	held := map[string]bool{}
	activity := map[string]error{}
	for i, root := range valid {
		if err := ctx.Err(); err != nil {
			return err
		}
		if coveredRoot(valid, i) {
			continue
		}
		info, err := os.Stat(root)
		if err != nil {
			r.warnError(err)
			continue
		}
		w := &projectWalk{ctx: ctx, o: o, r: r, tick: tick, add: add, root: root, rootInfo: info, rules: byName, protected: protected, cutoff: o.Now.AddDate(0, 0, -days), version: set.Version(), held: held, busyWarn: &busyWarn, visited: &visited, activity: activity}
		if err := w.dir(root, 0); err != nil {
			if errors.Is(err, errProjectBudget) {
				r.warn(err.Error())
				r.Truncated = true
				return nil
			}
			return err
		}
	}
	return nil
}

func (w *projectWalk) dir(path string, depth int) error {
	if err := w.ctx.Err(); err != nil {
		return err
	}
	if isCoveredByProtection(path, w.protected) {
		return nil
	}
	if *w.visited >= maxProjectDirs {
		return errProjectBudget
	}
	*w.visited++
	w.o.locate(path, "检查构建产物")
	err := eachDir(w.ctx, path, func(de os.DirEntry) error {
		name := de.Name()
		if !de.IsDir() || name == ".git" || strings.EqualFold(filepath.Ext(name), ".app") {
			return nil
		}
		child := filepath.Join(path, name)
		if rule, ok := w.rules[name]; ok {
			if matched, err := w.artifact(child, rule); err != nil || matched {
				return err
			}
		}
		if name == "node_modules" || strings.HasPrefix(name, ".") || depth+1 >= maxProjectDepth {
			return nil
		}
		info, err := de.Info()
		if err != nil {
			w.r.warnError(err)
			return nil
		}
		if differentDevice(w.rootInfo, info) {
			return nil
		}
		return w.dir(child, depth+1)
	})
	if err != nil && w.ctx.Err() == nil && !errors.Is(err, errProjectBudget) && !errors.Is(err, errLimit) {
		w.r.warnError(err)
		return nil
	}
	return err
}

// artifact lists path when the rule's evidence holds and the project is idle.
// matched reports whether path is this rule's artifact at all, so the walk
// never searches inside one.
func (w *projectWalk) artifact(path string, rule rules.Project) (bool, error) {
	check := projectCheck{rule: rule, root: w.root, cutoff: w.cutoff, rules: w.rules, cache: w.activity}
	if !check.belongs(path) {
		return false, nil
	}
	if IsProtected(path, w.protected) {
		return true, nil
	}
	if err := check.validate(w.ctx, path); err != nil {
		if w.ctx.Err() != nil {
			return true, w.ctx.Err()
		}
		if errors.Is(err, errProjectActive) || errors.Is(err, errProjectEvidence) {
			return true, nil
		}
		if !errors.Is(err, errProjectTracked) && !errors.Is(err, errProjectNestedGit) {
			w.r.warn(err.Error())
		}
		e := withRule(Entry{Path: path, Root: w.root, Name: filepath.Base(filepath.Dir(path)) + " / " + rule.Artifact, Category: rules.ProjectCategory, Directory: true}, &cleanupPolicy{scope: rules.Cleanup{ID: rule.ID, Name: rule.Name, Reason: rule.Reason}, version: w.version})
		e.Note = err.Error()
		return true, w.add(e)
	}
	if err := securePath(path); err != nil {
		w.r.warn(err.Error())
		return true, nil
	}
	fi, err := os.Lstat(path)
	if err != nil || differentDevice(w.rootInfo, fi) {
		return true, nil
	}
	if len(rule.Processes) > 0 {
		held, ok := w.held[rule.ID]
		if !ok {
			var err error
			held, _, err = processHold(w.ctx, w.o, rule.Processes)
			if w.ctx.Err() != nil {
				return true, w.ctx.Err()
			}
			if err != nil {
				w.r.warn("无法确认 " + strings.Join(rule.Processes, "、") + " 是否在运行，已保留全部" + rule.Name + "：" + err.Error())
				held = true
			}
			w.held[rule.ID] = held
		}
		if held {
			return true, nil
		}
	}
	snap, err := snapshot(w.ctx, path, w.tick, 0)
	if err != nil {
		if w.ctx.Err() != nil {
			return true, w.ctx.Err()
		}
		w.r.warnError(err)
		return true, nil
	}
	if snap.size == 0 || snap.newest.After(w.cutoff) {
		return true, nil
	}
	check.cache = nil // Execution must inspect current source activity and Git state.
	policy := &cleanupPolicy{scope: rules.Cleanup{ID: rule.ID, Name: rule.Name, Category: rules.ProjectCategory, Reason: rule.Reason, Root: w.root}, version: w.version, cutoff: w.cutoff, protected: w.protected, processes: rule.Processes, probe: w.o.Process, idle: rule.Idle, openFile: w.o.OpenFile, project: &check}
	if rule.Idle {
		busy, err := fileBusy(w.ctx, policy, w.o.openFiles, path)
		if err != nil {
			if w.ctx.Err() != nil {
				return true, w.ctx.Err()
			}
			if !*w.busyWarn {
				*w.busyWarn = true
				w.r.warn("无法确认构建产物是否仍被打开，已保留相关目录：" + err.Error())
			}
			return true, nil
		}
		if busy {
			return true, nil
		}
	}
	project := filepath.Base(filepath.Dir(path))
	e := withRule(Entry{Path: path, Root: w.root, Name: project + " / " + rule.Artifact, Category: rules.ProjectCategory, Size: snap.size, Modified: fi.ModTime(), Directory: true, Removable: true, info: fi, fingerprint: snap.fingerprint}, policy)
	e.Note = rule.Reason + " · 项目 " + project
	return true, w.add(e)
}

// DefaultProjectRoots merges existing conventional directories with explicit roots.
// Case-sensitive filesystems may contain both dev and Dev; identity, rather than
// spelling alone, decides whether those roots are duplicates.
func DefaultProjectRoots(home string, registered []string) []string {
	roots := slices.Clone(registered)
	for _, name := range []string{"Projects", "dev", "Dev", "GitHub", "Code", "Developer", "src", "workspace", "repos"} {
		path := filepath.Join(home, name)
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() {
			continue
		}
		duplicate := false
		for _, other := range roots {
			if fi, err := os.Lstat(other); err == nil && os.SameFile(info, fi) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			roots = append(roots, path)
		}
	}
	return roots
}
