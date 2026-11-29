package settings

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"syscall"
	"testing"
	"time"
)

func TestSaveRoundTripAndPrivatePermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "settings.json")
	c := Defaults()
	c.Appearance = "dark"
	c.ProtectedPaths = []string{filepath.Join(t.TempDir(), "keep")}
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || !reflect.DeepEqual(got, c) {
		t.Fatalf("got %+v err=%v", got, err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %v", fi.Mode())
	}
}

func TestStartupUpdatePreferenceDefaultsAndPersistsOptOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"appearance":"dark"}`), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil || !c.CheckAppUpdates {
		t.Fatalf("existing settings lost the startup update default: %+v %v", c, err)
	}
	c.CheckAppUpdates = false
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	c, err = Load(path)
	if err != nil || c.CheckAppUpdates {
		t.Fatalf("startup update opt-out was not retained: %+v %v", c, err)
	}
}

func TestLoadInvalidValuesAndCorruptJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("{\"minSizeMB\":-1,\"oldDays\":0,\"cacheDays\":-1}"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil || !reflect.DeepEqual(c, Defaults()) {
		t.Fatalf("got %+v err=%v", c, err)
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(path); err == nil {
		t.Fatal("corrupt configuration ignored")
	}
	oversized := make([]byte, (1<<20)+16)
	for i := range oversized {
		oversized[i] = ' '
	}
	copy(oversized, "{}")
	if err := os.WriteFile(path, oversized, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Load(path); err == nil {
		t.Fatal("oversized configuration accepted")
	}
}

func TestLoadRejectsNonRegularFIFOAndDeduplicatesProtectedPaths(t *testing.T) {
	dir := t.TempDir()
	dupPath := filepath.Join(dir, "dup.json")
	keep := filepath.Join(dir, "keep")
	raw := `{"appearance":"dark","minSizeMB":100,"oldDays":180,"cacheDays":7,"protectedPaths":["` + keep + `","` + keep + `"]}`
	if err := os.WriteFile(dupPath, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(dupPath)
	if err != nil || len(cfg.ProtectedPaths) != 1 || cfg.ProtectedPaths[0] != keep {
		t.Fatalf("duplicate protected paths not deduplicated: %+v err=%v", cfg, err)
	}

	fifo := filepath.Join(dir, "settings.pipe")
	if err := syscall.Mkfifo(fifo, 0600); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := Load(fifo)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("FIFO accepted as settings file")
		}
	case <-time.After(200 * time.Millisecond):
		if w, err := os.OpenFile(fifo, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
		t.Fatal("settings.Load blocked on FIFO")
	}
}

func TestProjectRootsAreValidatedAndIdleDaysDefaulted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	write := func(v any) {
		t.Helper()
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if Defaults().ProjectIdleDays != 30 {
		t.Fatal("project idle days default is not 30")
	}
	write(map[string]any{"projectRoots": []string{"/Users/demo/Projects", "/Users/demo/Projects", "/Users/demo/work"}, "projectIdleDays": 0})
	c, err := Load(path)
	if err != nil || len(c.ProjectRoots) != 2 || c.ProjectIdleDays != 30 {
		t.Fatalf("roots not deduplicated or idle days not defaulted: %+v %v", c, err)
	}
	write(map[string]any{"projectIdleDays": 400})
	if c, _ := Load(path); c.ProjectIdleDays != 30 {
		t.Fatalf("out-of-range idle days kept: %d", c.ProjectIdleDays)
	}
	write(map[string]any{"projectRoots": []string{"relative/projects"}})
	if _, err := Load(path); err == nil {
		t.Fatal("relative project root accepted")
	}
	write(map[string]any{"projectRoots": []string{"/Users/demo/a/../b"}})
	if _, err := Load(path); err == nil {
		t.Fatal("non-clean project root accepted")
	}
	var exact []string
	for i := range MaxProjectRoots {
		exact = append(exact, fmt.Sprintf("/Users/demo/p%d", i))
	}
	write(map[string]any{"projectRoots": exact})
	if c, err := Load(path); err != nil || len(c.ProjectRoots) != MaxProjectRoots {
		t.Fatalf("max project roots rejected: %+v %v", c, err)
	}
	var many []string
	for i := range MaxProjectRoots + 1 {
		many = append(many, fmt.Sprintf("/Users/demo/p%d", i))
	}
	write(map[string]any{"projectRoots": many})
	if _, err := Load(path); err == nil {
		t.Fatal("too many project roots accepted")
	}
}
