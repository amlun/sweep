package scan

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type bundleLookup struct {
	once  sync.Once
	fn    func(context.Context) (map[string]struct{}, bool, error)
	ids   map[string]struct{}
	known bool
	err   error
}

func (b *bundleLookup) get(ctx context.Context) (map[string]struct{}, bool, error) {
	if b == nil {
		return nil, true, nil
	}
	b.once.Do(func() {
		fn := b.fn
		if fn == nil {
			fn = defaultRunningBundles
		}
		b.ids, b.known, b.err = fn(ctx)
	})
	return b.ids, b.known, b.err
}

// maxRunningBundles bounds Info.plist reads per scan. A typical session runs
// 60+ distinct bundles, most of them system agents.
const maxRunningBundles = 256

// runningBundleIDs resolves the outermost .app of each executable path.
// User applications are read before /System agents, so the bound drops
// system agents first instead of late-started applications.
func runningBundleIDs(ctx context.Context, comms []string, read func(context.Context, string) (string, bool)) (map[string]struct{}, bool) {
	var bundles, system []string
	seen := make(map[string]struct{})
	for _, line := range comms {
		bundle := appBundlePath(strings.TrimSpace(line))
		if bundle == "" {
			continue
		}
		if _, ok := seen[bundle]; ok {
			continue
		}
		seen[bundle] = struct{}{}
		if strings.HasPrefix(bundle, "/System/") {
			system = append(system, bundle)
		} else {
			bundles = append(bundles, bundle)
		}
	}
	bundles = append(bundles, system...)
	complete := len(bundles) <= maxRunningBundles
	bundles = bundles[:min(len(bundles), maxRunningBundles)]
	ids := make(map[string]struct{})
	var unreadable atomic.Bool
	var mu sync.Mutex
	var wg sync.WaitGroup
	work := make(chan string)
	for range min(4, len(bundles)) {
		wg.Go(func() {
			for bundle := range work {
				if id, ok := read(ctx, bundle); ok {
					mu.Lock()
					ids[id] = struct{}{}
					mu.Unlock()
				} else {
					unreadable.Store(true)
				}
			}
		})
	}
	for _, bundle := range bundles {
		if ctx.Err() != nil {
			break
		}
		work <- bundle
	}
	close(work)
	wg.Wait()
	return ids, complete && !unreadable.Load() && ctx.Err() == nil
}

// appBundlePath returns the absolute outermost .app containing an executable.
// Relative names would resolve against the working directory, so they are ignored.
func appBundlePath(path string) string {
	if !strings.HasPrefix(path, "/") {
		return ""
	}
	for start := 1; start < len(path); {
		end := len(path)
		if next := strings.IndexByte(path[start:], '/'); next >= 0 {
			end = start + next
		}
		if end-start >= len(".app") && strings.EqualFold(path[end-len(".app"):end], ".app") {
			return path[:end]
		}
		start = end + 1
	}
	return ""
}

func looksLikeBundleID(name string) bool {
	parts := strings.Split(name, ".")
	if len(parts) < 3 {
		return false
	}
	for _, part := range parts {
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

func (o Options) holdRunningBundle(ctx context.Context, name string) (bool, string, error) {
	return holdBundle(ctx, o.bundles, name)
}

func holdBundle(ctx context.Context, bundles *bundleLookup, name string) (bool, string, error) {
	if !looksLikeBundleID(name) {
		return false, "", nil
	}
	ids, known, err := bundles.get(ctx)
	if err != nil {
		return false, "", err
	}
	var reasons []string
	if !known {
		reasons = append(reasons, "无法确认应用运行状态，已保留")
	}
	for id := range ids {
		if strings.EqualFold(id, name) {
			reasons = append(reasons, name+" 运行中，已保留")
			break
		}
	}
	return len(reasons) > 0, strings.Join(reasons, "\n"), nil
}

// openFileLookup lists the user's open files once per scan, and at most every
// maxAge during Recycle. One lsof run takes ~0.2 s; probing every candidate
// took that per directory.
type openFileLookup struct {
	mu     sync.Mutex
	fn     func(context.Context) ([]string, bool, error)
	maxAge time.Duration // zero keeps the first list for the lookup's lifetime
	loaded bool
	at     time.Time
	paths  []string // sorted, case-folded absolute paths
	known  bool
	err    error
}

// open reports whether path or anything below it is held open. Default APFS
// ignores case, so both sides are folded; over-matching only keeps more.
func (l *openFileLookup) open(ctx context.Context, path string) (bool, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.loaded || l.maxAge > 0 && time.Since(l.at) > l.maxAge {
		fn := l.fn
		if fn == nil {
			fn = defaultOpenFiles
		}
		paths, known, err := fn(ctx)
		for i, p := range paths {
			paths[i] = strings.ToLower(p)
		}
		slices.Sort(paths)
		l.paths, l.known, l.err, l.at, l.loaded = paths, known, err, time.Now(), true
	}
	if l.err != nil || !l.known {
		return false, false, l.err
	}
	// lsof prints control characters as ^X, which a literal caret could also
	// produce, so such names cannot be matched with certainty.
	if strings.ContainsFunc(path, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return false, false, nil
	}
	key := strings.ToLower(path)
	if _, found := slices.BinarySearch(l.paths, key); found {
		return true, true, nil
	}
	prefix := key + "/"
	i, _ := slices.BinarySearch(l.paths, prefix)
	return i < len(l.paths) && strings.HasPrefix(l.paths[i], prefix), true, nil
}

// parseOpenFiles reads lsof -Fn output; sockets and pipes are not paths.
func parseOpenFiles(text string) []string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "n/") {
			out = append(out, unescapeLsof(line[1:]))
		}
	}
	return out
}

var lsofEscapes = map[byte]byte{'\\': '\\', 't': '\t', 'n': '\n', 'r': '\r', 'f': '\f', 'b': '\b'}

// unescapeLsof reverses lsof's name escaping under LC_ALL=C: bytes >= 0x80
// as \xHH, backslash as \\, and \t \n \r \f \b.
func unescapeLsof(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		if c, ok := lsofEscapes[s[i+1]]; ok {
			b.WriteByte(c)
			i++
			continue
		}
		if s[i+1] == 'x' && i+3 < len(s) {
			if v, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// fileBusy prefers an injected per-path probe, otherwise the shared list.
func fileBusy(ctx context.Context, p *cleanupPolicy, files *openFileLookup, path string) (bool, error) {
	probe := p.openFile
	if probe == nil {
		if files == nil {
			files = &openFileLookup{}
		}
		probe = files.open
	}
	open, known, err := probe(ctx, path)
	if err != nil {
		return false, err
	}
	return !known || open, nil
}

const (
	fileInUseText   = "文件仍在使用，已保留"
	fileUnknownText = "无法确认文件占用，已保留"
)

func occupancyState(ctx context.Context, p *cleanupPolicy, files *openFileLookup, path string) (open, known bool, err error) {
	probe := p.openFile
	if probe == nil {
		if files == nil {
			files = &openFileLookup{}
		}
		probe = files.open
	}
	return probe(ctx, path)
}

// appendAIOccupancy records an unknown occupancy as a confirmable hold.
// A file that is actually open, or a probe error, stays a hard block.
func appendAIOccupancy(ctx context.Context, openFile func(context.Context, string) (bool, bool, error), files *openFileLookup, path, inUse string, reasons []string) ([]string, error) {
	open, known, err := occupancyState(ctx, &cleanupPolicy{openFile: openFile}, files, path)
	if err != nil {
		return reasons, err
	}
	if known && open {
		return reasons, errors.New(inUse)
	}
	if !known {
		reasons = append(reasons, fileUnknownText)
	}
	return reasons, nil
}

func checkOccupancy(ctx context.Context, e Entry, files *openFileLookup) Entry {
	if e.policy == nil || !e.policy.idle {
		return e
	}
	open, known, err := occupancyState(ctx, e.policy, files, e.Path)
	if err != nil {
		e.Removable = false
		e.PolicyHold = ""
		e.Note = err.Error()
		return e
	}

	if known && open {
		e.Removable = false
		e.Note = fileInUseText
		e.PolicyHold = ""
		return e
	}
	if !known {
		if e.PolicyHold != "" {
			return HoldForPolicy(e, e.PolicyHold+"\n"+fileUnknownText)
		}
		return HoldForPolicy(e, fileUnknownText)
	}
	return e
}

// processPattern matches an argument list containing one of names as a whole
// argument or path base name. Interpreted tools (npm, pip, brew.rb) and JVM
// daemons report their interpreter as the process name, so only their
// arguments identify them. The expression is valid POSIX ERE for pgrep -f.
func processPattern(names []string) string {
	return "(^|[/ ])" + processAlternatives(names) + "( |$)"
}

func processAlternatives(names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = regexp.QuoteMeta(name)
		// Python tools may run as python3.13 -m pytest/mypy. Match only
		// numeric minor versions, preserving executable-name boundaries.
		if name == "python3" {
			quoted[i] = `python3(\.[0-9]+)?`
		}
		if name == "python" {
			quoted[i] = `(python|Python)`
		}
	}
	return "(" + strings.Join(quoted, "|") + ")"
}

func processHold(ctx context.Context, o Options, names []string) (bool, string, error) {
	if len(names) == 0 {
		return false, "", nil
	}
	probe := o.Process
	if probe == nil {
		probe = defaultProcess
	}
	running, known, err := probe(ctx, names)
	if err != nil {
		return false, "", err
	}
	label := strings.Join(names, "、")
	if !known {
		return true, "无法确认 " + label + " 是否在运行，已保留", nil
	}
	if running {
		return true, label + " 运行中，已保留", nil
	}
	return false, "", nil
}
