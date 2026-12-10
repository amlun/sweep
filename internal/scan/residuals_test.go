package scan

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/amlun/sweep/internal/rules"
)

func TestResidualNodeBudgetContinuesDeepScan(t *testing.T) {
	old := maxResidualNodes
	maxResidualNodes = 1
	t.Cleanup(func() { maxResidualNodes = old })
	dirs := []string{"Caches", "Application Support", "Containers", "Logs"}
	for i, unfinished := range dirs {
		t.Run(unfinished, func(t *testing.T) {
			home := testDir(t)
			for _, dir := range dirs[i:] {
				// Roots before unfinished are absent, so each case exhausts
				// the budget in a different root without relying on ReadDir order.
				for _, id := range []string{"com.example.first", "com.example.second"} {
					writeFile(t, filepath.Join(home, "Library", dir, id, "data"), "old")
				}
			}
			writeFile(t, filepath.Join(home, "Downloads/setup.dmg"), "installer")
			project := filepath.Join(home, "Projects/web")
			makeProject(t, project, "package.json", "node_modules/dependency/index.js")
			projectGit(t, project, "init", "--quiet")
			ageTree(t, home)
			opts := projectOptions(home)
			// Fail the residual's occupancy check. Its path must remain owned
			// even though it was not added as a residual candidate.
			opts.InstalledBundleIDs = func(context.Context) (map[string]struct{}, error) { return nil, nil }
			// Keep the project and installer probes idle.
			opts.OpenFile = func(_ context.Context, path string) (bool, bool, error) {
				return within(filepath.Join(home, "Library"), path), true, nil
			}
			r := Run(context.Background(), opts, nil)
			if !r.Truncated || r.Canceled {
				t.Fatalf("expected partial residual scan: %+v", r)
			}
			installer, artifact := false, false
			for _, e := range r.Entries {
				if within(filepath.Join(home, "Library"), e.Path) {
					t.Fatalf("generic rule bypassed residual check: %+v", e)
				}
				installer = installer || e.Path == filepath.Join(home, "Downloads/setup.dmg") && e.Removable
				artifact = artifact || e.Path == filepath.Join(project, "node_modules") && e.Removable
			}
			if !installer || !artifact {
				t.Fatalf("later deep scans missing: %+v", r.Entries)
			}
		})
	}
}

func TestResidualBudgetKeepsOwnedPathsAndCompletedRoots(t *testing.T) {
	old := maxResidualNodes
	maxResidualNodes = 1
	t.Cleanup(func() { maxResidualNodes = old })
	home := testDir(t)
	checked := filepath.Join(home, "Library/Caches/com.example.removed")
	writeFile(t, filepath.Join(checked, "data"), "old")
	writeFile(t, filepath.Join(home, "Library/Application Support/com.example.unchecked/data"), "old")
	opts := projectOptions(home)
	opts.InstalledBundleIDs = func(context.Context) (map[string]struct{}, error) { return nil, nil }
	set, err := rules.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	r := Result{}
	var candidates []Entry
	owned, err := scanResiduals(context.Background(), opts, set, &r, func(e Entry) error {
		candidates = append(candidates, e)
		return nil
	})
	if err != nil || !r.Truncated || len(candidates) != 1 || candidates[0].Path != checked {
		t.Fatalf("lost checked residual: result=%+v candidates=%+v err=%v", r, candidates, err)
	}
	want := []string{checked}
	for _, dir := range []string{"Application Support", "Containers", "Logs"} {
		want = append(want, filepath.Join(home, "Library", dir))
	}
	if !slices.Equal(owned, want) {
		t.Fatalf("wrong protected paths: got %v want %v", owned, want)
	}
}

func TestResidualGlobalResultLimitStopsDeepScan(t *testing.T) {
	home := testDir(t)
	for _, id := range []string{"com.example.first", "com.example.second"} {
		writeFile(t, filepath.Join(home, "Library/Caches", id, "data"), "old")
	}
	opts := projectOptions(home)
	opts.InstalledBundleIDs = func(context.Context) (map[string]struct{}, error) { return nil, nil }
	opts.Limit = 1
	writeFile(t, filepath.Join(home, "Downloads/setup.dmg"), "old")
	ageTree(t, home)
	r := Run(context.Background(), opts, nil)
	if !r.Truncated || len(r.Entries) != 1 || r.Entries[0].RuleID != "application.residual" {
		t.Fatalf("global result limit ignored: %+v", r)
	}
	calls := 0
	err := scanRuleScopes(context.Background(), opts, &Result{}, func(int64) {}, func(Entry) error {
		calls++
		return errLimit
	})
	if !errors.Is(err, errLimit) || calls != 1 {
		t.Fatalf("global limit swallowed: calls=%d err=%v", calls, err)
	}
}
