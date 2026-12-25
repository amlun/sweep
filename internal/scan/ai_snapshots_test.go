package scan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const codexSnapshotName = "01a27280-0eb7-7cd0-a251-3ade1460906a.1797217324733319447.sh"
const snapshotScript = "# Snapshot file\nexport TEST=1\n"

func writeSnapshot(t *testing.T, path string, stamp time.Time) {
	t.Helper()
	writeFile(t, path, snapshotScript)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

func TestAISnapshotsCustomRootsAndTrash(t *testing.T) {
	home := testDir(t)
	o := sessionOptions(home)
	o.AIPaths = map[string]string{"codex": filepath.Join(home, "custom-codex"), "claude": filepath.Join(home, "custom-claude")}
	want := map[string]string{
		filepath.Join(o.AIPaths["codex"], "shell_snapshots", codexSnapshotName):                        "Codex",
		filepath.Join(o.AIPaths["claude"], "shell-snapshots/snapshot-zsh-1797217324733-ab3d5f.sh"):     "Claude Code",
		filepath.Join(o.AIPaths["claude"], "shell-snapshots/snapshot-bash-1797217324733-012abc-42.sh"): "Claude Code",
	}
	old := time.Now().AddDate(0, 0, -10)
	for path := range want {
		writeSnapshot(t, path, old)
	}
	writeSnapshot(t, filepath.Join(home, ".codex/shell_snapshots", codexSnapshotName), old)
	var probes []string
	o.Process = func(_ context.Context, names []string) (bool, bool, error) {
		probes = append(probes, strings.Join(names, ","))
		return false, true, nil
	}
	r := Run(t.Context(), o, nil)
	if len(r.Entries) != len(want) || r.Bytes != int64(len(want)*len(snapshotScript)) {
		t.Fatalf("unexpected inventory: %+v", r)
	}
	for _, e := range r.Entries {
		if !e.Removable || e.Directory || e.AI == nil || e.AI.Kind != AIArtifact || e.AI.Tool != want[e.Path] || e.AI.IncludedIn != "" || e.aiPolicy == nil {
			t.Fatalf("unexpected snapshot: %+v", e)
		}
		if data, err := os.ReadFile(e.Path); err != nil || string(data) != snapshotScript {
			t.Fatal("scan changed snapshot")
		}
	}
	report := Recycle(t.Context(), r.Entries, func(path string) error { delete(want, path); return nil })
	if report.Moved != 3 || len(want) != 0 || len(probes) != 5 || strings.Join(probes[:2], "/") != "codex,Codex,ChatGPT/claude,Claude" {
		t.Fatalf("unexpected trash or probes: %+v %v", report, probes)
	}
}

func TestAISnapshotsRefuseUnknownLayouts(t *testing.T) {
	home := testDir(t)
	dir := filepath.Join(home, ".codex/shell_snapshots")
	old := time.Now().AddDate(0, 0, -30)
	for _, name := range []string{"other.sh", codexSnapshotName + ".bak", "nested/" + codexSnapshotName, "snapshot-sh-1797217324733-123456.sh"} {
		writeSnapshot(t, filepath.Join(dir, name), old)
	}
	bad := filepath.Join(dir, "f"+codexSnapshotName[1:])
	writeFile(t, bad, "# Snapshot file extra\n")
	if err := os.Symlink(filepath.Join(dir, "other.sh"), filepath.Join(dir, codexSnapshotName)); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(home, ".claude/other")
	writeSnapshot(t, filepath.Join(target, "snapshot-sh-1797217324733-123456.sh"), old)
	if err := os.Symlink(target, filepath.Join(home, ".claude/shell-snapshots")); err != nil {
		t.Fatal(err)
	}
	if r := Run(t.Context(), sessionOptions(home), nil); len(r.Entries) != 0 {
		t.Fatalf("unexpected rows: %+v", r)
	}
}

func TestAISnapshotHoldsAndRevalidation(t *testing.T) {
	for _, reason := range []string{"recent", "cutoff", "hardlink", "running", "unknown owner", "open", "unknown open", "protected", "header", "replacement", "cancel"} {
		t.Run(reason, func(t *testing.T) {
			home := testDir(t)
			path := filepath.Join(home, ".codex/shell_snapshots", codexSnapshotName)
			o := sessionOptions(home)
			o.Now = time.Now().Truncate(time.Second)
			o.CacheDays = 1
			if reason == "cutoff" {
				o.CacheDays = 14
			}
			old := o.Now.AddDate(0, 0, -30)
			writeSnapshot(t, path, old)
			changed := false
			o.Process = func(context.Context, []string) (bool, bool, error) {
				return changed && reason == "running", !changed || reason != "unknown owner", nil
			}
			o.OpenFile = func(context.Context, string) (bool, bool, error) {
				return changed && reason == "open", !changed || reason != "unknown open", nil
			}
			r := Run(t.Context(), o, nil)
			if len(r.Entries) != 1 || !r.Entries[0].Removable {
				t.Fatalf("missing candidate: %+v", r)
			}
			changed = true
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch reason {
			case "recent":
				writeSnapshot(t, path, o.Now.AddDate(0, 0, -6))
			case "cutoff":
				writeSnapshot(t, path, o.Now.AddDate(0, 0, -14))
			case "hardlink":
				if err := os.Link(path, filepath.Join(home, "alias")); err != nil {
					t.Fatal(err)
				}
			case "protected":
				o.ProtectedPaths = []string{filepath.Dir(path)}
			case "header":
				writeFile(t, path, "!"+snapshotScript[1:])
				if err := os.Chtimes(path, old, old); err != nil {
					t.Fatal(err)
				}
			case "replacement":
				if err := os.Rename(path, path+".old"); err != nil {
					t.Fatal(err)
				}
				writeSnapshot(t, path, old)
			case "cancel":
				cancel()
			}
			if reason != "protected" {
				report := Recycle(ctx, r.Entries, func(string) error { t.Fatal("unexpected trash call"); return nil })
				if report.Moved != 0 || report.Unprocessed != 1 {
					t.Fatalf("unexpected report: %+v", report)
				}
			}
			if _, err := os.Lstat(path); err != nil {
				t.Fatal(err)
			}
			if reason == "header" || reason == "replacement" || reason == "cancel" {
				return
			}
			held := Run(t.Context(), o, nil)
			if len(held.Entries) != 1 || held.Entries[0].Removable || held.Entries[0].Note == "" {
				t.Fatalf("expected read-only snapshot: %+v", held)
			}
		})
	}
}

func TestAISnapshotChangedDuringRecycleProbe(t *testing.T) {
	for _, change := range []string{"replacement", "hardlink", "header"} {
		t.Run(change, func(t *testing.T) {
			home := testDir(t)
			path := filepath.Join(home, ".codex/shell_snapshots", codexSnapshotName)
			old := time.Now().AddDate(0, 0, -30).Truncate(time.Second)
			writeSnapshot(t, path, old)
			o := sessionOptions(home)
			recycling, mutated := false, false
			o.OpenFile = func(_ context.Context, candidate string) (bool, bool, error) {
				if recycling && candidate == path && !mutated {
					switch change {
					case "replacement":
						if err := os.Rename(path, path+".old"); err != nil {
							t.Fatal(err)
						}
						writeSnapshot(t, path, old)
					case "hardlink":
						if err := os.Link(path, filepath.Join(home, "alias")); err != nil {
							t.Fatal(err)
						}
					case "header":
						writeFile(t, path, "!"+snapshotScript[1:])
						if err := os.Chtimes(path, old, old); err != nil {
							t.Fatal(err)
						}
					}
					mutated = true
				}
				return false, true, nil
			}
			r := Run(t.Context(), o, nil)
			if len(r.Entries) != 1 || !r.Entries[0].Removable {
				t.Fatalf("missing candidate: %+v", r)
			}
			recycling = true
			report := Recycle(t.Context(), r.Entries, func(string) error { t.Fatal("changed snapshot reached Trash"); return nil })
			if !mutated || report.Moved != 0 || len(report.Failed) != 1 || report.Unprocessed != 1 {
				t.Fatalf("mutation during probe was not rejected: %+v", report)
			}
			if _, err := os.Lstat(path); err != nil {
				t.Fatal(err)
			}
		})
	}
}
