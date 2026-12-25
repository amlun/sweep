package scan

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCodexDesktopHoldsAndRefresh(t *testing.T) {
	for _, state := range []string{"codex", "Codex", "ChatGPT", "bundle", "unknown"} {
		t.Run(state, func(t *testing.T) {
			home := testDir(t)
			log := filepath.Join(home, ".codex/log/codex-run.log")
			snapshot := filepath.Join(home, ".codex/shell_snapshots", codexSnapshotName)
			session := sessionFixture(t, home, "Codex", "session-a")
			writeFile(t, log, "temporary")
			ageTree(t, filepath.Dir(log))
			writeSnapshot(t, snapshot, time.Now().AddDate(0, 0, -30))
			o := sessionOptions(home)
			active := false
			probes := 0
			o.Process = func(_ context.Context, names []string) (bool, bool, error) {
				return active && slices.Contains(names, state), true, nil
			}
			o.RunningBundles = func(context.Context) (map[string]struct{}, bool, error) {
				probes++
				if active && state == "bundle" {
					return map[string]struct{}{"COM.OpenAI.Codex": {}}, true, nil
				}
				return nil, !active || state != "unknown", nil
			}
			scan := func() []Entry {
				var rows []Entry
				for _, e := range Run(t.Context(), o, nil).Entries {
					if e.Path == log || e.Path == session || e.Path == snapshot {
						rows = append(rows, e)
					}
				}
				if len(rows) != 3 {
					t.Fatalf("missing rows: %+v", rows)
				}
				return rows
			}
			idle := scan()
			for _, e := range idle {
				if !e.Removable {
					t.Fatalf("idle item held: %+v", e)
				}
			}
			active = true
			probes = 0
			Recycle(t.Context(), idle, func(path string) error { t.Fatalf("moved %s", path); return nil })
			if probes != 3 {
				t.Fatalf("recycle bundle probes = %d", probes)
			}
			wantReason := "运行中"
			if state == "unknown" {
				wantReason = "Codex 状态未知，已保留"
			}
			held := scan()
			for _, e := range held {
				if state == "unknown" && e.Path == session {
					if e.Removable || e.PolicyHold != "" || e.Note != wantReason {
						t.Fatalf("session must be held without override: %+v", e)
					}
					continue
				}
				if e.Removable || !strings.Contains(e.PolicyHold, wantReason) {
					t.Fatalf("wrong hold: %+v", e)
				}
			}
			Recycle(t.Context(), held, func(path string) error { t.Fatalf("moved without confirmation: %s", path); return nil })
		})
	}
}

func TestCodexSessionUnknownProcessBlocksConfirmedRecycle(t *testing.T) {
	home := testDir(t)
	sessionFixture(t, home, "Codex", "session-a")
	o := sessionOptions(home)
	known := true
	o.Process = func(context.Context, []string) (bool, bool, error) {
		return false, known, nil
	}
	o.RunningBundles = func(context.Context) (map[string]struct{}, bool, error) {
		return map[string]struct{}{"com.openai.codex": {}}, true, nil
	}
	rows := sessionRows(Run(t.Context(), o, nil))
	if len(rows) != 1 || !strings.Contains(rows[0].PolicyHold, "运行中") {
		t.Fatalf("expected confirmable running session: %+v", rows)
	}
	rows[0].Override = true
	known = false
	Recycle(t.Context(), rows, func(path string) error { t.Fatalf("moved %s", path); return nil })
	rows = sessionRows(Run(t.Context(), o, nil))
	if len(rows) != 1 || rows[0].Removable || rows[0].PolicyHold != "" || rows[0].AI.Action == AIActionSession || rows[0].Note != codexDesktopTempOwner {
		t.Fatalf("unknown process must block selection even with a running bundle: %+v", rows)
	}
}
