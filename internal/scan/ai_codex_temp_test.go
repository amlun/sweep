package scan

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	codexDesktopTempDirHook = func(context.Context) string { return "" }
	codexInstalledAppHook = func(home string) (string, bool) {
		return readCodexAppVersion(context.Background(), filepath.Join(home, "Applications", "Codex.app"))
	}
	os.Exit(m.Run())
}

func useCodexDesktopTempDir(t *testing.T, dir string) {
	t.Helper()
	prev := codexDesktopTempDirHook
	codexDesktopTempDirHook = func(context.Context) string { return dir }
	t.Cleanup(func() { codexDesktopTempDirHook = prev })
}

func writeCodexDesktopTemp(t *testing.T, dir, name, content string, age bool) string {
	t.Helper()
	path := filepath.Join(dir, name)
	writeFile(t, path, content)
	if age {
		old := time.Now().AddDate(0, 0, -30)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func codexDesktopTempEntries(r Result) map[string]Entry {
	found := map[string]Entry{}
	for _, e := range r.Entries {
		if e.AI != nil && e.AI.Action == AIActionCleanup && e.AI.Evidence == codexDesktopTempEvidence {
			found[e.Path] = e
		}
	}
	return found
}

func TestCodexDesktopTempBecomesSelectableWhenOldAndIdle(t *testing.T) {
	home := testDir(t)
	temp := testDir(t)
	useCodexDesktopTempDir(t, temp)
	path := writeCodexDesktopTemp(t, temp, ".com.openai.codex.Ab12Cd", "resource-copy", true)
	r := Run(context.Background(), sessionOptions(home), nil)
	found := codexDesktopTempEntries(r)
	e, ok := found[path]
	if !ok || len(found) != 1 {
		t.Fatalf("old idle temp copy was not listed: %+v", found)
	}
	if !e.Removable || e.AI.Kind != AIOutput || e.AI.Tool != "Codex" || e.AI.IncludedIn != "" || e.AI.Action != AIActionCleanup {
		t.Fatalf("candidate was not an individual cleanup item: %+v", e)
	}
	if r.Bytes < e.Size {
		t.Fatalf("temp copy was omitted from the AI total: bytes=%d size=%d", r.Bytes, e.Size)
	}
	if e.AI.Impact == "" || e.Root != temp {
		t.Fatalf("missing review text or temp root: %+v", e)
	}
	trash := filepath.Join(testDir(t), "trashed")
	report := Recycle(context.Background(), []Entry{e}, func(candidate string) error { return os.Rename(candidate, trash) })
	if report.Moved != 1 {
		t.Fatalf("old idle temp copy was not recycled: %+v", report)
	}
}

func TestCodexDesktopTempPolicyAndSafetyHolds(t *testing.T) {
	for _, scenario := range []string{"recent", "running-process", "running-bundle", "unknown-process", "unknown-bundle", "open", "protected", "changed"} {
		t.Run(scenario, func(t *testing.T) {
			home := testDir(t)
			temp := testDir(t)
			useCodexDesktopTempDir(t, temp)
			path := writeCodexDesktopTemp(t, temp, ".com.openai.codex.Zz9Yy8", "resource-copy", scenario != "recent")
			opts := sessionOptions(home)
			switch scenario {
			case "running-process":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return true, true, nil }
			case "running-bundle":
				opts.RunningBundles = func(context.Context) (map[string]struct{}, bool, error) {
					return map[string]struct{}{"com.openai.codex": {}}, true, nil
				}
			case "unknown-process":
				opts.Process = func(context.Context, []string) (bool, bool, error) { return false, false, nil }
			case "unknown-bundle":
				opts.RunningBundles = func(context.Context) (map[string]struct{}, bool, error) { return nil, false, nil }
			case "open":
				opts.OpenFile = func(context.Context, string) (bool, bool, error) { return true, true, nil }
			case "protected":
				opts.ProtectedPaths = []string{path}
			}
			found := codexDesktopTempEntries(Run(context.Background(), opts, nil))
			e, ok := found[path]
			if !ok {
				t.Fatalf("missing temp candidate: %+v", found)
			}
			switch scenario {
			case "recent", "running-process", "running-bundle", "unknown-process", "unknown-bundle":
				if e.Removable || !e.PolicyKept() {
					t.Fatalf("policy hold was not selectable after confirmation: %+v", e)
				}
				if scenario == "recent" && !strings.Contains(e.PolicyHold, "仍在保留期限内") {
					t.Fatalf("retention reason missing: %+v", e)
				}
				if (scenario == "running-process" || scenario == "running-bundle") && !strings.Contains(e.PolicyHold, "运行中") {
					t.Fatalf("running reason missing: %+v", e)
				}
				if (scenario == "unknown-process" || scenario == "unknown-bundle") && !strings.Contains(e.PolicyHold, "状态未知") {
					t.Fatalf("unknown-state reason missing: %+v", e)
				}
				report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("unconfirmed temp copy recycled"); return nil })
				if report.Moved != 0 {
					t.Fatalf("unconfirmed temp copy moved: %+v", report)
				}
				e.Override = true
				trash := filepath.Join(testDir(t), "trashed")
				report = Recycle(context.Background(), []Entry{e}, func(candidate string) error { return os.Rename(candidate, trash) })
				if report.Moved != 1 {
					t.Fatalf("confirmed temp copy was not recycled: %+v", report)
				}
			case "changed":
				if !e.Removable {
					t.Fatalf("old idle temp copy was not removable: %+v", e)
				}
				writeFile(t, path, "changed")
				report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("changed temp copy recycled"); return nil })
				if report.Moved != 0 || len(report.Failed) != 1 {
					t.Fatalf("changed temp copy was not rejected: %+v", report)
				}
			default:
				if e.Removable || e.PolicyKept() || e.PolicyHold != "" {
					t.Fatalf("safety hold became overridable: %+v", e)
				}
				if e.Note == "" {
					t.Fatalf("safety hold had no reason: %+v", e)
				}
			}
		})
	}
}

func shortTempDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "sw")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestCodexDesktopTempIgnoresUnsafeAndUnrelatedSiblings(t *testing.T) {
	home := testDir(t)
	temp := shortTempDir(t)
	useCodexDesktopTempDir(t, temp)
	keep := writeCodexDesktopTemp(t, temp, ".com.openai.codex.Keep01", "keep", true)
	for _, name := range []string{
		"codex-clipboard-image.png",
		"com.openai.codex.Ab12Cd",
		"codex-artifact-session-1",
		"cursor-agent-logs-501",
		".com.openai.codex.short",
		".com.openai.codex.toolong",
		".com.openai.codex.Ab12C!",
		"T",
	} {
		writeCodexDesktopTemp(t, temp, name, "sibling", true)
	}
	if err := os.Mkdir(filepath.Join(temp, ".com.openai.codex.Dir001"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(temp, ".tmpAb12Cd"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(keep, filepath.Join(temp, ".com.openai.codex.Link01")); err != nil {
		t.Fatal(err)
	}
	hard := writeCodexDesktopTemp(t, temp, ".com.openai.codex.Hard01", "hard", true)
	if err := os.Link(hard, filepath.Join(temp, "hard-alias")); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(temp, ".com.openai.codex.Sock01")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Logf("skipping unix socket fixture: %v", err)
	} else {
		t.Cleanup(func() { ln.Close() })
	}
	found := codexDesktopTempEntries(Run(context.Background(), sessionOptions(home), nil))
	if len(found) != 1 || found[keep].Path != keep || !found[keep].Removable {
		t.Fatalf("unsafe or unrelated siblings became candidates: %+v", found)
	}
}

func TestCodexDesktopTempSkipsInvalidRootAndDoesNotReadRealTemp(t *testing.T) {
	home := testDir(t)
	fixture := testDir(t)
	writeCodexDesktopTemp(t, fixture, ".com.openai.codex.Ab12Cd", "should-not-scan", true)
	if found := codexDesktopTempEntries(Run(context.Background(), sessionOptions(home), nil)); len(found) != 0 {
		t.Fatalf("scan listed temp copies without the test hook: %+v", found)
	}
	link := filepath.Join(testDir(t), "T")
	if err := os.Symlink(fixture, link); err != nil {
		t.Fatal(err)
	}
	for _, root := range []string{"", "relative/T", filepath.Join(fixture, "missing"), link} {
		useCodexDesktopTempDir(t, root)
		if found := codexDesktopTempEntries(Run(context.Background(), sessionOptions(home), nil)); len(found) != 0 {
			t.Fatalf("invalid temp root %q produced candidates: %+v", root, found)
		}
	}
}

func TestDarwinUserTempDirShape(t *testing.T) {
	if !darwinUserTempDirShape("/private/var/folders/xx/yyyy/T") {
		t.Fatal("canonical Darwin user temp dir was rejected")
	}
	for _, path := range []string{
		"/private/var/folders/xx/yyyy/T/sub/T",
		"/private/var/folders/xx/yyyy/C/T",
		"/private/var/folders/xx/yyyy/C",
		"/private/var/folders/xx/T",
		"/private/var/folders/T",
		"/var/folders/xx/yyyy/T",
		"/private/tmp/T",
	} {
		if darwinUserTempDirShape(path) {
			t.Fatalf("non-canonical temp root %q matched the Darwin shape", path)
		}
	}
}

func TestAcceptDarwinUserTempDirRejectsRedirectedRoots(t *testing.T) {
	home := testDir(t)
	outside := filepath.Join(home, "T")
	if err := os.Mkdir(outside, 0700); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(home, "sub", "T")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		"",
		"T",
		"/tmp",
		"/tmp/T",
		"/private/tmp",
		"/private/tmp/T",
		home,
		outside,
		nested,
		"/private/var/folders/xx/yyyy/T",
		"/private/var/folders/xx/yyyy/T/sub/T",
		"/private/var/folders/xx/yyyy/C/T",
		"/private/var/folders/xx/yyyy/C",
		"/private/var/folders/xx/yyyy/T/../C",
		" /private/var/folders/xx/yyyy/T",
	} {
		if got := acceptDarwinUserTempDir(raw); got != "" {
			t.Fatalf("redirected temp root %q accepted as %q", raw, got)
		}
	}
}

func TestCodexDesktopTempRecycleRefreshesBundleState(t *testing.T) {
	home := testDir(t)
	temp := testDir(t)
	useCodexDesktopTempDir(t, temp)
	path := writeCodexDesktopTemp(t, temp, ".com.openai.codex.Ab12Cd", "resource-copy", true)
	running := false
	known := true
	opts := sessionOptions(home)
	opts.RunningBundles = func(context.Context) (map[string]struct{}, bool, error) {
		if !known {
			return nil, false, nil
		}
		if running {
			return map[string]struct{}{"com.openai.codex": {}}, true, nil
		}
		return nil, true, nil
	}
	found := codexDesktopTempEntries(Run(context.Background(), opts, nil))
	e, ok := found[path]
	if !ok || !e.Removable {
		t.Fatalf("idle temp copy was not removable at scan: %+v", found)
	}
	running = true
	report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("temp copy recycled after Codex started"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("recycle reused the scan-time bundle cache: %+v", report)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("still-used temp copy was moved: %v", err)
	}
	running = false
	known = false
	report = Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("temp copy recycled with unknown bundle state"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("unknown recycle-time bundle state was not kept: %+v", report)
	}
}

func TestCodexDesktopTempUnrelatedSiblingsDoNotStarveLaterAIScans(t *testing.T) {
	home := testDir(t)
	temp := testDir(t)
	useCodexDesktopTempDir(t, temp)
	model := makeLMModel(t, home, "model.gguf", 0)
	keep := writeCodexDesktopTemp(t, temp, ".com.openai.codex.Keep01", "keep", true)
	for i := 0; i < 24; i++ {
		writeCodexDesktopTemp(t, temp, fmt.Sprintf("unrelated-%02d", i), "sibling", true)
	}
	for i := 0; i < 20; i++ {
		writeCodexDesktopTemp(t, temp, fmt.Sprintf(".com.openai.codex.M%05d", i), "match", true)
	}
	previous := maxAIMeasureNodes
	maxAIMeasureNodes = 16
	t.Cleanup(func() { maxAIMeasureNodes = previous })
	result := Run(context.Background(), sessionOptions(home), nil)
	found := codexDesktopTempEntries(result)
	if found[keep].Path != keep || len(found) < 2 {
		t.Fatalf("matching temp copies missing after a crowded temp directory: %+v", found)
	}
	models := modelChildren(result, "LM Studio")
	if len(models) == 0 {
		t.Fatalf("later model scan was skipped after listing Darwin temp siblings: %+v", result.Entries)
	}
	seen := false
	for _, entry := range models {
		if entry.Path == model {
			seen = true
			break
		}
	}
	if !seen {
		t.Fatalf("LM Studio model missing after temp listing: %+v", models)
	}
}

func TestCodexDesktopTempKeepsFileWhenTempRootCannotBeConfirmed(t *testing.T) {
	home := testDir(t)
	temp := testDir(t)
	useCodexDesktopTempDir(t, temp)
	path := writeCodexDesktopTemp(t, temp, ".com.openai.codex.Ab12Cd", "resource-copy", true)
	found := codexDesktopTempEntries(Run(context.Background(), sessionOptions(home), nil))
	e, ok := found[path]
	if !ok || !e.Removable {
		t.Fatalf("idle temp copy was not removable at scan: %+v", found)
	}
	codexDesktopTempDirHook = func(context.Context) string { return "" }
	report := Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("temp copy recycled without a confirmed temp root"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("unconfirmed temp root still recycled: %+v", report)
	}
	if _, err := os.Lstat(path); err != nil {
		t.Fatalf("temp copy was moved after root lookup failed: %v", err)
	}
	other := testDir(t)
	codexDesktopTempDirHook = func(context.Context) string { return other }
	report = Recycle(context.Background(), []Entry{e}, func(string) error { t.Fatal("temp copy recycled after temp root changed"); return nil })
	if report.Moved != 0 || len(report.Failed) != 1 {
		t.Fatalf("changed temp root still recycled: %+v", report)
	}
}

func TestLibraryCachesCodexStaysOutOfGenericCleanup(t *testing.T) {
	home := testDir(t)
	codex := filepath.Join(home, "Library/Caches/Codex")
	inside := filepath.Join(codex, "blob")
	helper := filepath.Join(home, "Library/Caches/CodexHelper")
	other := filepath.Join(home, "Library/Caches/com.example.editor")
	writeFile(t, inside, "unverified")
	writeFile(t, filepath.Join(helper, "data"), "helper")
	writeFile(t, filepath.Join(other, "data"), "ordinary")
	writeFile(t, filepath.Join(home, "Library/Caches/Codex Something/data"), "spaced")
	bundle := filepath.Join(home, "Library/Caches/com.openai.codex")
	fsCache := filepath.Join(bundle, "fsCachedData")
	cacheDB := filepath.Join(bundle, "Cache.db")
	sparkle := filepath.Join(bundle, "org.sparkle-project.Sparkle/Installation")
	writeFile(t, filepath.Join(fsCache, "entry"), "fs-cache")
	writeFile(t, cacheDB, "cache-db")
	writeFile(t, filepath.Join(sparkle, "update"), "pending")
	helperBundle := filepath.Join(home, "Library/Caches/com.openai.codex.helper")
	chat := filepath.Join(home, "Library/Caches/com.openai.chat")
	writeFile(t, filepath.Join(helperBundle, "data"), "helper-bundle")
	writeFile(t, filepath.Join(chat, "data"), "chat")
	ageTree(t, filepath.Join(home, "Library/Caches"))
	opts := Options{Mode: Smart, Home: home, Process: idleOwners, OpenFile: func(context.Context, string) (bool, bool, error) { return false, true, nil },
		RunningBundles: func(context.Context) (map[string]struct{}, bool, error) { return nil, true, nil }}
	for _, mode := range []Mode{Smart, Deep} {
		opts.Mode = mode
		found := map[string]Entry{}
		for _, e := range Run(context.Background(), opts, nil).Entries {
			found[e.Path] = e
			if e.Path == codex || e.Path == inside || strings.HasPrefix(e.Path, codex+string(filepath.Separator)) {
				t.Fatalf("%s offered Codex cache: %+v", mode, e)
			}
			if e.Path == bundle {
				t.Fatalf("%s offered Codex bundle cache root: %+v", mode, e)
			}
			if e.Path == sparkle || strings.HasPrefix(e.Path, sparkle+string(filepath.Separator)) {
				if e.Removable {
					t.Fatalf("%s offered pending Sparkle staging: %+v", mode, e)
				}
			}
		}
		if e, ok := found[fsCache]; !ok || e.RuleID != "codex.bundle-cache" {
			t.Fatalf("%s did not list Codex fsCachedData: %+v", mode, found[fsCache])
		}
		if e, ok := found[cacheDB]; !ok || e.RuleID != "codex.bundle-cache" {
			t.Fatalf("%s did not list Codex Cache.db: %+v", mode, found[cacheDB])
		}
		if _, ok := found[helper]; !ok {
			t.Fatalf("%s skipped sibling CodexHelper: %+v", mode, found)
		}
		if _, ok := found[other]; !ok {
			t.Fatalf("%s skipped ordinary cache: %+v", mode, found)
		}
		if _, ok := found[filepath.Join(home, "Library/Caches/Codex Something")]; !ok {
			t.Fatalf("%s treated Codex Something as Codex: %+v", mode, found)
		}
		if _, ok := found[helperBundle]; !ok {
			t.Fatalf("%s skipped sibling com.openai.codex.helper: %+v", mode, found)
		}
		if _, ok := found[chat]; !ok {
			t.Fatalf("%s skipped sibling com.openai.chat: %+v", mode, found)
		}
	}
}
