package journal

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDirUsesSystemLogFolderOnDarwin(t *testing.T) {
	got, err := dirFor("darwin", "/Users/ada", "/Users/ada/Library/Application Support")
	if err != nil {
		t.Fatal(err)
	}
	if got != "/Users/ada/Library/Logs/Sweep" {
		t.Fatalf("dir = %s", got)
	}
	got, err = dirFor("linux", "/home/ada", "/home/ada/.config")
	if err != nil {
		t.Fatal(err)
	}
	if got != "/home/ada/.config/Sweep/logs" {
		t.Fatalf("dir = %s", got)
	}
	if _, err := dirFor("darwin", "", ""); err == nil {
		t.Fatal("missing home was accepted")
	}
}

func TestRecordRedactsSecretsPathsAndFileBodies(t *testing.T) {
	home := "/Users/ada"
	logs := openTestLog(t, home)
	logs.now = func() time.Time { return time.Date(2026, 12, 18, 8, 15, 4, 123000000, time.UTC) }
	err := logs.Record("error", "scan.warning",
		F("mode", "smart"),
		F("scope", home+"/Library/Caches"),
		F("error", "open "+home+"/Library/Caches/App: permission denied token=supersecret"),
		F("token", "should-not-appear"),
		F("content", strings.Repeat("BODY", 2000)),
	)
	if err != nil {
		t.Fatal(err)
	}
	text := readLog(t, logs.dir)
	want := `2026-12-18T08:15:04.123Z error scan.warning mode=smart scope=~/Library/Caches error="open ~/Library/Caches/App: permission denied token=[redacted]"`
	if !strings.Contains(text, want) {
		t.Fatalf("log = %q", text)
	}
	for _, leaked := range []string{"supersecret", "should-not-appear", "BODYBODY", "/Users/ada", "content="} {
		if strings.Contains(text, leaked) {
			t.Fatalf("log leaked %q in %q", leaked, text)
		}
	}
	if err := logs.Record("info", "scan.finish", F("error", "open /Users/adam/notes: permission denied")); err != nil {
		t.Fatal(err)
	}
	text = readLog(t, logs.dir)
	if !strings.Contains(text, "open /Users/adam/notes: permission denied") {
		t.Fatalf("longer home prefix was rewritten: %s", text)
	}
	if err := logs.Record("info", "startup", F("error", "Bearer abc.def ghp_abcdefghijklmnopqrstuvwxyz")); err != nil {
		t.Fatal(err)
	}
	text = readLog(t, logs.dir)
	if strings.Contains(text, "abc.def") || strings.Contains(text, "ghp_") {
		t.Fatalf("token survived: %s", text)
	}
	if !strings.Contains(text, "Bearer [redacted]") || !strings.Contains(text, "[redacted]") {
		t.Fatalf("redaction markers missing: %s", text)
	}
}

func TestRecordRotatesAndRefusesSymlinks(t *testing.T) {
	logs := openTestLog(t, "/Users/ada")
	marker := "first-marker-unique"
	if err := logs.Record("info", "startup", F("marker", marker)); err != nil {
		t.Fatal(err)
	}
	pad := strings.Repeat("x", 200)
	for i := 0; i < 1200; i++ {
		if err := logs.Record("info", "tick", F("n", "1"), F("pad", pad)); err != nil {
			t.Fatal(err)
		}
	}
	backup := filepath.Join(logs.dir, "sweep.log.1")
	if _, err := os.Stat(backup); err != nil {
		t.Fatal("expected a rotated log", err)
	}
	old, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(old, []byte(marker)) {
		t.Fatal("rotation dropped the previous log")
	}
	for i := 0; i < 1200; i++ {
		if err := logs.Record("info", "tick", F("n", "2"), F("pad", pad)); err != nil {
			t.Fatal(err)
		}
	}
	old, err = os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(old, []byte(marker)) {
		t.Fatal("second rotation kept the oldest log")
	}
	current, err := os.ReadFile(filepath.Join(logs.dir, "sweep.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(current, []byte("n=2")) {
		t.Fatal("current log lost the newest records")
	}
	info, err := os.Stat(filepath.Join(logs.dir, "sweep.log"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("log mode = %o", info.Mode().Perm())
	}

	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("token=supersecret"), 0600); err != nil {
		t.Fatal(err)
	}
	linkDir := t.TempDir()
	link := filepath.Join(linkDir, "sweep.log")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}
	linked, err := Open(linkDir, "/Users/ada")
	if err != nil {
		t.Fatal(err)
	}
	if err := linked.Record("info", "startup", F("marker", "wrote")); err == nil {
		t.Fatal("symlink log was accepted")
	}
	body, err := os.ReadFile(secret)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "token=supersecret" {
		t.Fatalf("write followed the symlink: %q", body)
	}
}

func TestExportPackagesLogsAndSystemInfoOnly(t *testing.T) {
	home := "/Users/ada"
	logs := openTestLog(t, home)
	if err := logs.Record("error", "recycle.item",
		F("page", "smart"),
		F("item", home+"/Library/Caches/Demo"),
		F("error", "permission denied token=supersecret"),
	); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "Sweep-feedback.zip")
	err := logs.Export(dest, Info{App: "Sweep", Version: "0.1.0", OS: "darwin", Arch: "arm64", Locale: "zh"})
	if err != nil {
		t.Fatal(err)
	}
	files := unzip(t, dest)
	env := files["environment.txt"]
	for _, want := range []string{"app: Sweep", "version: 0.1.0", "os: darwin", "arch: arm64", "locale: zh"} {
		if !strings.Contains(env, want) {
			t.Fatalf("environment missing %q: %s", want, env)
		}
	}
	for _, banned := range []string{"/Users/ada", "supersecret", "HOME", "USER", "token="} {
		if strings.Contains(env, banned) {
			t.Fatalf("environment leaked %q: %s", banned, env)
		}
	}
	logText := files["logs/sweep.log"]
	if !strings.Contains(logText, "recycle.item") || !strings.Contains(logText, "item=~/Library/Caches/Demo") || !strings.Contains(logText, "error=\"permission denied token=[redacted]\"") {
		t.Fatalf("exported log = %q", logText)
	}
	if strings.Contains(logText, "supersecret") || strings.Contains(logText, "/Users/ada") {
		t.Fatalf("exported log leaked data: %q", logText)
	}
	if _, ok := files["logs/sweep.log.1"]; ok {
		t.Fatal("missing rotated log was packaged")
	}

	inside := filepath.Join(logs.dir, "feedback.zip")
	if err := logs.Export(inside, Info{}); err == nil {
		t.Fatal("export into the log directory was accepted")
	}
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("private file body"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(logs.dir, "sweep.log.1")); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(logs.dir, "notes.txt")
	if err := os.WriteFile(other, []byte("not a log"), 0600); err != nil {
		t.Fatal(err)
	}
	dest = filepath.Join(t.TempDir(), "again.zip")
	if err := logs.Export(dest, Info{Version: "0.1.0"}); err != nil {
		t.Fatal(err)
	}
	files = unzip(t, dest)
	blob := files["environment.txt"] + files["logs/sweep.log"] + files["logs/sweep.log.1"]
	if strings.Contains(blob, "private file body") || strings.Contains(blob, "not a log") {
		t.Fatalf("export included extra files: %#v", files)
	}
	if !strings.Contains(files["environment.txt"], "sweep.log.1 skipped") {
		t.Fatalf("environment = %s", files["environment.txt"])
	}
	info, err := os.Stat(dest)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("export mode = %o", info.Mode().Perm())
	}
}

func TestExportWithoutLogsStillWritesSystemInfo(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "Sweep-feedback.zip")
	if err := Export("", dest, Info{OS: "linux", Arch: "amd64", Locale: "en"}); err != nil {
		t.Fatal(err)
	}
	files := unzip(t, dest)
	env := files["environment.txt"]
	if !strings.Contains(env, "version: unknown") || !strings.Contains(env, "logs: unavailable") {
		t.Fatalf("environment = %s", env)
	}
	if len(files) != 1 {
		t.Fatalf("files = %#v", files)
	}
}

func openTestLog(t *testing.T, home string) *Logger {
	t.Helper()
	logs, err := Open(t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	return logs
}

func readLog(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "sweep.log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func unzip(t *testing.T, path string) map[string]string {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out := map[string]string{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(io.LimitReader(rc, 1<<20))
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(b)
	}
	if err := r.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		t.Fatal(err)
	}
	return out
}
