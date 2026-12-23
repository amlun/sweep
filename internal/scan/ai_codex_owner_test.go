package scan

import (
	"context"
	"path/filepath"
	"slices"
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
			for _, e := range scan() {
				if e.Removable || (e.PolicyHold == "") != (state == "unknown") {
					t.Fatalf("wrong hold: %+v", e)
				}
			}
		})
	}
}
