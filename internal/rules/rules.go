// Package rules loads declarative cleanup knowledge within fixed engine capabilities.
package rules

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const maxPackBytes = 256 << 10

//go:embed builtin.json
var builtin []byte

var loadBuiltin = sync.OnceValues(func() (*Set, error) { return Load(builtin) })

// Builtin returns the immutable rule set shipped with the application.
func Builtin() (*Set, error) { return loadBuiltin() }

type target struct {
	Base string `json:"base"`
	Path string `json:"path"`
}

type rule struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Modes      []string `json:"modes"`
	Target     target   `json:"target"`
	Category   string   `json:"category,omitempty"`
	Reason     string   `json:"reason"`
	BundleIDs  []string `json:"bundleIDs,omitempty"`
	MinAgeDays int      `json:"minAgeDays,omitempty"`
	Extensions []string `json:"extensions,omitempty"`
	Personal   bool     `json:"personal,omitempty"`
	Processes  []string `json:"processes,omitempty"`
	Obsolete   bool     `json:"obsoleteExtensions,omitempty"`
	Idle       bool     `json:"idleFile,omitempty"`

	Artifact         string     `json:"artifact,omitempty"`
	Markers          [][]string `json:"markers,omitempty"`
	MarkerInAncestor bool       `json:"markerInAncestor,omitempty"`
	Contains         []string   `json:"contains,omitempty"`
	Activity         []string   `json:"activity,omitempty"`
	GitIgnored       bool       `json:"gitignored,omitempty"`
}

type pack struct {
	SchemaVersion int    `json:"schemaVersion"`
	Version       string `json:"version"`
	Rules         []rule `json:"rules"`
}

// Set has no mutable exported fields; callers receive resolved value copies.
type Set struct{ pack pack }

func (s *Set) Version() string { return s.pack.Version }

type capability struct {
	path               string
	cleanup, uninstall bool
	personal           bool
}

// ProjectCategory groups build artifacts found under user project roots.
const ProjectCategory = "构建产物"

var bases = map[string]capability{
	"user_caches":          {"Library/Caches", true, true, false},
	"user_logs":            {"Library/Logs", true, true, false},
	"derived_data":         {"Library/Developer/Xcode/DerivedData", true, false, false},
	"developer_cache":      {".cache", true, false, false},
	"npm":                  {".npm", true, false, false},
	"downloads":            {"Downloads", true, false, false},
	"gradle_caches":        {".gradle/caches", true, false, false},
	"cargo_registry_cache": {".cargo/registry/cache", true, false, false},
	"bun_install_cache":    {".bun/install/cache", true, false, false},
	"vscode_extensions":    {".vscode/extensions", true, false, false},
	"cursor_extensions":    {".cursor/extensions", true, false, false},
	"preferences":          {"Library/Preferences", false, true, true},
	"saved_state":          {"Library/Saved Application State", false, true, false},
	"http_storage":         {"Library/HTTPStorages", false, true, false},
	"application_support":  {"Library/Application Support", false, true, true},
	"containers":           {"Library/Containers", false, true, true},
	"webkit":               {"Library/WebKit", false, true, true},
	"project_roots":        {"", true, false, false},
}

// Load validates a rule pack without reading the filesystem or executing code.
// No user import or network update path is enabled by this API alone.
func Load(data []byte) (*Set, error) {
	if len(data) > maxPackBytes {
		return nil, errors.New("rule pack exceeds size limit")
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	var p pack
	if err := d.Decode(&p); err != nil {
		return nil, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, errors.New("rule pack contains trailing data")
	}
	if p.SchemaVersion != 1 || !identifier(p.Version) || len(p.Rules) == 0 || len(p.Rules) > 512 {
		return nil, errors.New("unsupported or invalid rule pack")
	}
	seen := make(map[string]bool)
	artifacts := make(map[string]bool)
	for _, r := range p.Rules {
		if seen[r.ID] {
			return nil, fmt.Errorf("duplicate rule id: %s", r.ID)
		}
		seen[r.ID] = true
		if err := validate(r); err != nil {
			return nil, fmt.Errorf("%s: %w", r.ID, err)
		}
		if r.Artifact != "" {
			if artifacts[r.Artifact] {
				return nil, fmt.Errorf("duplicate artifact: %s", r.Artifact)
			}
			artifacts[r.Artifact] = true
		}
	}
	return &Set{pack: p}, nil
}

func validate(r rule) error {
	base, ok := bases[r.Target.Base]
	if !ok || !identifier(r.ID) || !label(r.Name, 120) || !label(r.Reason, 500) || len(r.Modes) == 0 || len(r.Modes) > 3 {
		return errors.New("invalid identity, description, mode or base")
	}
	path := r.Target.Path
	plain := strings.ReplaceAll(path, "{bundle_id}", "com.example.app")
	if path != "" && (filepath.IsAbs(plain) || filepath.Clean(plain) != plain || plain == "." || plain == ".." || strings.HasPrefix(plain, "../") || strings.ContainsAny(plain, "\\*?[]{}$~\x00\r\n")) {
		return errors.New("target must be a clean relative path without patterns")
	}
	if len(path) > 300 || strings.Count(path, "{bundle_id}") > 1 || len(r.BundleIDs) > 16 {
		return errors.New("target exceeds limits")
	}
	for _, id := range r.BundleIDs {
		if !bundleID(id) {
			return errors.New("invalid bundle id")
		}
	}
	if r.Kind != "uninstall" && len(r.BundleIDs) > 0 && !strings.Contains(path, "{bundle_id}") {
		return errors.New("cleanup and preserve bundle ids require a path placeholder")
	}
	modes := make(map[string]bool)
	for _, mode := range r.Modes {
		if modes[mode] || mode != "smart" && mode != "deep" && mode != "uninstall" {
			return errors.New("unknown or repeated mode")
		}
		modes[mode] = true
	}
	project := r.Target.Base == "project_roots"
	if !project && (r.Artifact != "" || len(r.Markers) > 0 || r.MarkerInAncestor || len(r.Contains) > 0 || len(r.Activity) > 0 || r.GitIgnored) {
		return errors.New("project fields require the project_roots base")
	}
	if project != (r.Category == ProjectCategory) {
		return errors.New("build artifacts must come from project roots")
	}
	if project {
		return validateProject(r)
	}
	switch r.Kind {
	case "cleanup":
		if !base.cleanup || modes["uninstall"] || r.Personal || r.MinAgeDays < 0 || r.MinAgeDays > 365 || !slices.Contains([]string{"应用缓存", "日志文件", "开发缓存", "安装包", "下载文件"}, r.Category) {
			return errors.New("cleanup exceeds engine capabilities")
		}
		if strings.Contains(path, "{bundle_id}") && len(r.BundleIDs) == 0 {
			return errors.New("application cleanup requires exact bundle ids")
		}
		if (r.Target.Base == "developer_cache" || r.Target.Base == "npm") && path == "" {
			return errors.New("developer cleanup must name a cache subdirectory")
		}
		if r.Target.Base == "downloads" && (len(r.Extensions) == 0 || modes["smart"] || path != "") {
			return errors.New("downloads cleanup must select direct files")
		}
		if r.Target.Base == "downloads" && r.Category == "安装包" && !sameExtensions(r.Extensions, ".dmg", ".pkg", ".mpkg", ".xip", ".iso") {
			return errors.New("downloads cleanup must select direct installer files")
		}
		if r.Target.Base == "downloads" && r.Category == "下载文件" && (!r.Idle || !sameExtensions(r.Extensions, ".crdownload", ".download", ".part", ".partial")) {
			return errors.New("incomplete downloads must be idle files of a known partial type")
		}
		npxPath := strings.ToLower(path)
		if r.Target.Base == "npm" && strings.HasPrefix(npxPath, "_npx/") {
			return errors.New("npx execution caches cannot target an environment or its fragments")
		}
		npxCache := r.Target.Base == "npm" && npxPath == "_npx"
		if npxCache && (path != "_npx" || len(r.Modes) != 1 || !modes["deep"] || !r.Idle) {
			return errors.New("npx execution caches require their exact root, deep mode and open-file checks")
		}
		if npxCache {
			for _, owner := range []string{"npm", "npx", "node", "bun"} {
				if !slices.Contains(r.Processes, owner) {
					return errors.New("npx execution caches require their known owner processes")
				}
			}
		}
		if r.Idle && r.Category != "下载文件" && r.Category != "日志文件" && !npxCache {
			return errors.New("idle file checks are only for incomplete downloads, logs and npx execution caches")
		}
		if len(r.Extensions) > 12 || len(r.Extensions) > 0 && r.Target.Base != "downloads" {
			return errors.New("extension selection is only supported for downloads")
		}
		if err := validateProcesses(r.Processes); err != nil {
			return err
		}
		fixedCache := r.Target.Base == "gradle_caches" || r.Target.Base == "cargo_registry_cache" || r.Target.Base == "bun_install_cache"
		if fixedCache && (path != "" || len(r.Processes) == 0) {
			return errors.New("rebuildable tool cache must stay on its own root and name an owner process")
		}
		editorBase := r.Target.Base == "vscode_extensions" || r.Target.Base == "cursor_extensions"
		if editorBase && (path != "" || !r.Obsolete) || r.Obsolete && !editorBase {
			return errors.New("obsolete extension cleanup must use its own extensions directory")
		}
		for _, ext := range r.Extensions {
			if !slices.Contains([]string{".dmg", ".pkg", ".mpkg", ".xip", ".iso", ".crdownload", ".download", ".part", ".partial"}, ext) {
				return errors.New("unsupported download extension")
			}
		}
	case "preserve":
		if path == "" || r.MinAgeDays != 0 || len(r.Extensions) > 0 || r.Personal || len(r.Processes) > 0 || r.Obsolete || r.Idle {
			return errors.New("preserve requires an exact path")
		}
		if strings.Contains(path, "{bundle_id}") && len(r.BundleIDs) == 0 {
			return errors.New("application preservation requires exact bundle ids")
		}
	case "uninstall":
		if !base.uninstall || path == "" || len(r.Modes) != 1 || !modes["uninstall"] || !label(r.Category, 120) || r.MinAgeDays != 0 || len(r.Extensions) > 0 || len(r.Processes) > 0 || r.Obsolete || r.Idle {
			return errors.New("uninstall exceeds engine capabilities")
		}
		if len(r.BundleIDs) == 0 && (!strings.HasPrefix(path, "{bundle_id}") || strings.Contains(path, "/")) {
			return errors.New("generic uninstall requires an exact identifier-based name")
		}
		if (base.personal || strings.HasSuffix(path, ".binarycookies")) && !r.Personal {
			return errors.New("personal data must remain unselected by default")
		}
	default:
		return errors.New("unknown rule kind")
	}
	return nil
}

func sameExtensions(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[string]bool{}
	for _, ext := range got {
		seen[ext] = true
	}
	for _, ext := range want {
		if !seen[ext] {
			return false
		}
	}
	return true
}

func validateProcesses(names []string) error {
	if len(names) > 4 {
		return errors.New("too many owner processes")
	}
	seen := make(map[string]bool)
	for _, name := range names {
		if seen[name] || len(name) > 64 || !identifier(name) {
			return errors.New("owner process must be an executable name")
		}
		seen[name] = true
	}
	return nil
}

// artifactNames is fixed in the engine: a signed pack must not be able to
// turn source directories into artifacts, so new names need an app release.
var artifactNames = []string{"node_modules", "target", ".build", "build", ".gradle", ".next", ".nuxt", ".pytest_cache", ".mypy_cache", "__pycache__", ".venv", "venv", "Pods", ".ruff_cache", ".parcel-cache", ".svelte-kit"}

// These known caches must not lose their live-use checks through a rule-pack
// edit. The lists are fixed engine capabilities, like artifactNames itself.
var projectCacheOwners = map[string][]string{
	".pytest_cache": {"pytest", "py.test", "python", "python3"},
	".mypy_cache":   {"mypy", "dmypy", "python", "python3"},
	".ruff_cache":   {"ruff", "ruff-lsp"},
	".parcel-cache": {"parcel", "node", "bun"},
	".svelte-kit":   {"vite", "node", "bun"},
}

func validateProject(r rule) error {
	if r.Kind != "cleanup" || r.Target.Path != "" || len(r.Modes) != 1 || r.Modes[0] != "deep" || r.MinAgeDays != 0 || r.Obsolete || r.Personal || len(r.Extensions) > 0 || len(r.BundleIDs) > 0 {
		return errors.New("project artifacts are deep cleanup of an exact directory name")
	}
	if !slices.Contains(artifactNames, r.Artifact) {
		return errors.New("artifact name is not supported by this engine")
	}
	if len(r.Markers) == 0 && len(r.Contains) == 0 || len(r.Markers) > 3 || len(r.Contains) > 4 || len(r.Activity) > 12 || r.MarkerInAncestor && len(r.Markers) == 0 {
		return errors.New("project evidence exceeds engine capabilities")
	}
	names := slices.Concat(r.Contains, r.Activity)
	for _, group := range r.Markers {
		if len(group) == 0 || len(group) > 8 {
			return errors.New("marker groups need one to eight file names")
		}
		names = append(names, group...)
	}
	for _, name := range names {
		if !fileName(name) {
			return errors.New("project markers must be exact file names")
		}
	}
	if owners := projectCacheOwners[r.Artifact]; len(owners) > 0 {
		if !r.Idle {
			return errors.New("known project caches require open-file checks")
		}
		for _, owner := range owners {
			if !slices.Contains(r.Processes, owner) {
				return errors.New("known project caches require their owner processes")
			}
		}
	}
	return validateProcesses(r.Processes)
}

func fileName(s string) bool {
	return len(s) <= 64 && identifier(s) && s != "." && s != ".."
}

func identifier(s string) bool {
	if len(s) == 0 || len(s) > 100 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func bundleID(s string) bool {
	if len(s) < 3 || len(s) > 240 || !strings.Contains(s, ".") {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if part == "" {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}

func label(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= limit && !strings.ContainsAny(s, "\x00\r\n")
}

func resolve(home string, t target, id string) (string, string, error) {
	if !filepath.IsAbs(home) || filepath.Clean(home) != home || home == string(filepath.Separator) {
		return "", "", errors.New("invalid home directory")
	}
	if t.Base == "project_roots" {
		return "", "", errors.New("project rules have no home path")
	}
	root := filepath.Join(home, bases[t.Base].path)
	return root, filepath.Join(root, strings.ReplaceAll(t.Path, "{bundle_id}", id)), nil
}

// Cleanup is one resolved scan scope. Filesystem validation remains in scan.
type Cleanup struct {
	ID, Name, Category, Reason, Root string
	MinAgeDays                       int
	Extensions                       []string
	Processes                        []string
	Obsolete                         bool
	Idle                             bool
}

func (s *Set) Cleanup(home, mode string, userDays int) ([]Cleanup, error) {
	var out []Cleanup
	seen := make(map[string]bool)
	for _, r := range s.pack.Rules {
		if r.Kind != "cleanup" || r.Target.Base == "project_roots" || !slices.Contains(r.Modes, mode) {
			continue
		}
		for _, id := range expansionIDs(r) {
			_, path, err := resolve(home, r.Target, id)
			if err != nil {
				return nil, err
			}
			key := path
			if len(r.Extensions) > 0 {
				exts := slices.Clone(r.Extensions)
				slices.Sort(exts)
				key += "\x00" + strings.Join(exts, ",")
			}
			if seen[key] {
				return nil, fmt.Errorf("duplicate cleanup scope: %s", path)
			}
			seen[key] = true
			out = append(out, Cleanup{r.ID, r.Name, r.Category, r.Reason, path, max(r.MinAgeDays, userDays), slices.Clone(r.Extensions), slices.Clone(r.Processes), r.Obsolete, r.Idle})
		}
	}
	return out, nil
}

type Protection struct{ ID, Path, Reason string }

func (s *Set) Protected(home, mode string) ([]Protection, error) {
	var out []Protection
	for _, r := range s.pack.Rules {
		if r.Kind != "preserve" || r.Target.Base == "project_roots" || !slices.Contains(r.Modes, mode) {
			continue
		}
		for _, id := range expansionIDs(r) {
			_, path, err := resolve(home, r.Target, id)
			if err != nil {
				return nil, err
			}
			out = append(out, Protection{r.ID, path, r.Reason})
		}
	}
	return out, nil
}

func expansionIDs(r rule) []string {
	if strings.Contains(r.Target.Path, "{bundle_id}") {
		return r.BundleIDs
	}
	return []string{""}
}

type Related struct {
	ID, Name, Category, Reason, Root, Path string
	Personal                               bool
}

func (s *Set) Uninstall(home, id string) ([]Related, error) {
	if !bundleID(id) {
		return nil, errors.New("invalid bundle id")
	}
	var out []Related
	seen := make(map[string]int)
	for _, r := range s.pack.Rules {
		if r.Kind != "uninstall" || len(r.BundleIDs) > 0 && !slices.Contains(r.BundleIDs, id) {
			continue
		}
		root, path, err := resolve(home, r.Target, id)
		if err != nil {
			return nil, err
		}
		if i, ok := seen[path]; ok {
			out[i].Personal = out[i].Personal || r.Personal
			continue
		}
		seen[path] = len(out)
		out = append(out, Related{r.ID, r.Name, r.Category, r.Reason, root, path, r.Personal})
	}
	return out, nil
}

// Project is a build-artifact rule. Roots come from user settings, so the
// engine applies it to each registered directory instead of a home path.
type Project struct {
	ID, Name, Reason, Artifact string
	Markers                    [][]string
	MarkerInAncestor           bool
	Contains, Activity         []string
	GitIgnored, Idle           bool
	Processes                  []string
}

func (s *Set) Projects(mode string) []Project {
	var out []Project
	for _, r := range s.pack.Rules {
		if r.Kind != "cleanup" || r.Target.Base != "project_roots" || !slices.Contains(r.Modes, mode) {
			continue
		}
		markers := make([][]string, len(r.Markers))
		for i, group := range r.Markers {
			markers[i] = slices.Clone(group)
		}
		out = append(out, Project{
			ID: r.ID, Name: r.Name, Reason: r.Reason, Artifact: r.Artifact,
			Markers: markers, MarkerInAncestor: r.MarkerInAncestor,
			Contains: slices.Clone(r.Contains), Activity: slices.Clone(r.Activity),
			GitIgnored: r.GitIgnored, Idle: r.Idle, Processes: slices.Clone(r.Processes),
		})
	}
	return out
}
