package ui

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/journal"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

func TestFeedbackCopy(t *testing.T) {
	defer i18n.Set(i18n.Chinese)
	i18n.Set(i18n.English)
	en := map[string]string{
		"feedback":               "Feedback",
		"feedback_detail":        "Save local logs and basic system info to a file you can send.",
		"export_feedback":        "Export feedback…",
		"export_feedback_title":  "Export feedback",
		"feedback_archive":       "Feedback archive",
		"feedback_saved":         "Feedback saved",
		"feedback_export_failed": "Could not export feedback: ",
	}
	for key, want := range en {
		got := i18n.T(key)
		if got != want {
			t.Errorf("en %s = %q", key, got)
		}
		for _, r := range got {
			if unicode.Is(unicode.Han, r) {
				t.Errorf("en %s contains Chinese: %q", key, got)
			}
		}
	}
	i18n.Set(i18n.Chinese)
	if got := i18n.T("export_feedback"); got != "导出反馈…" {
		t.Fatalf("zh export = %q", got)
	}
	if got := i18n.T("feedback_detail"); !strings.Contains(got, "本机日志") {
		t.Fatalf("zh detail = %q", got)
	}
}

func TestExportFeedbackPackagesLogs(t *testing.T) {
	home := "/Users/ada"
	dir := t.TempDir()
	logs, err := journal.Open(dir, home)
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(home)
	a.logs = logs
	a.version = "0.1.0"
	a.page = settingsPage
	a.logScan(page(scan.Smart), home+"/Library/Caches", scan.Result{
		Visited: 4, Skipped: 1, PermissionDenied: true, Duration: 1500 * time.Millisecond,
		Warnings: []string{"open " + home + "/Library/Caches/App: operation not permitted token=supersecret"},
	})
	var opts mygo.SaveDialogOptions
	var complete func(string, error)
	a.saveDialog = func(o mygo.SaveDialogOptions, done func(string, error)) {
		opts = o
		complete = done
	}
	v := native.NewTester(a.view, 1120, 760)
	if err := v.Click(i18n.T("export_feedback")); err != nil {
		t.Fatalf("click export: %v\ntexts: %v", err, v.Texts())
	}
	if !a.choosingDirectory || opts.DefaultPath != "Sweep-feedback.zip" || opts.Title != i18n.T("export_feedback_title") {
		t.Fatalf("dialog = %+v choosing=%t", opts, a.choosingDirectory)
	}
	if len(opts.Filters) != 1 || len(opts.Filters[0].Extensions) != 1 || opts.Filters[0].Extensions[0] != "zip" {
		t.Fatalf("filters = %+v", opts.Filters)
	}
	complete("", nil)
	if a.choosingDirectory || a.message != "" {
		t.Fatalf("cancel changed the page: choosing=%t message=%q", a.choosingDirectory, a.message)
	}
	if err := v.Click(i18n.T("export_feedback")); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "Sweep-feedback.zip")
	complete(dest, nil)
	if a.choosingDirectory || a.message != i18n.T("feedback_saved") {
		t.Fatalf("export message = %q choosing=%t", a.message, a.choosingDirectory)
	}
	files := unzipFeedback(t, dest)
	env := files["environment.txt"]
	for _, want := range []string{"app: Sweep", "version: 0.1.0", "locale: zh"} {
		if !strings.Contains(env, want) {
			t.Fatalf("environment missing %q: %s", want, env)
		}
	}
	if strings.Contains(env, home) || strings.Contains(env, "supersecret") {
		t.Fatalf("environment leaked data: %s", env)
	}
	logText := files["logs/sweep.log"]
	for _, want := range []string{"scan.finish", "mode=smart", "scope=~/Library/Caches", "permission_denied=true", "scan.warning", "open ~/Library/Caches/App: operation not permitted token=[redacted]"} {
		if !strings.Contains(logText, want) {
			t.Fatalf("log missing %q: %s", want, logText)
		}
	}
	if strings.Contains(logText, "supersecret") || strings.Contains(logText, home) {
		t.Fatalf("log leaked data: %s", logText)
	}
	if err := v.Click(i18n.T("export_feedback")); err != nil {
		t.Fatal(err)
	}
	complete(filepath.Join(dir, "inside.zip"), nil)
	if !strings.HasPrefix(a.message, i18n.T("feedback_export_failed")) {
		t.Fatalf("inside log dir message = %q", a.message)
	}
}

func TestOperationLogsNameTheItemAndCause(t *testing.T) {
	home := "/Users/ada"
	dir := t.TempDir()
	logs, err := journal.Open(dir, home)
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(home)
	a.logs = logs
	a.version = "0.1.0"
	a.configProblem = "settings must be a regular file token=supersecret"
	a.configPath = home + "/Library/Application Support/Sweep/settings.json"
	a.noteStartup()
	a.logRecycle(page(scan.Deep), scan.RecycleReport{
		Moved: 1,
		Failed: []string{
			home + "/Library/Caches/Demo：file changed",
		},
	})
	failed := make([]string, maxLoggedFailures+1)
	for i := range failed {
		failed[i] = fmt.Sprintf("%s/item-%d：permission denied", home, i)
	}
	failed[maxLoggedFailures] = home + "/unique-omitted-path：permission denied"
	a.logItemErrors("trash.item", failed)
	a.noteMonitor(system.Status{Errors: map[string]string{"cpu": "sysctl: operation not permitted", "disk": "iostat: exit status 1"}})
	a.noteMonitor(system.Status{Errors: map[string]string{"disk": "iostat: exit status 1", "cpu": "sysctl: operation not permitted"}})
	a.noteMonitor(system.Status{})

	text := readAppLog(t, dir)
	for _, want := range []string{
		"info startup",
		"version=0.1.0",
		"error settings.load",
		`item="~/Library/Application Support/Sweep/settings.json"`,
		"token=[redacted]",
		"info recycle.finish",
		"page=deep",
		"error recycle.item",
		"item=~/Library/Caches/Demo",
		`error="file changed"`,
		"error trash.item",
		"item=~/item-0",
		"omitted=1",
		"error monitor.sample",
		"metric=cpu",
		"operation not permitted",
		"metric=disk",
		"info monitor.recovered",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("log missing %q", want)
		}
	}
	if strings.Contains(text, "supersecret") || strings.Contains(text, "unique-omitted-path") || strings.Count(text, "monitor.sample") != 2 {
		t.Fatalf("log leaked, repeated, or kept the omitted item:\n%s", text)
	}
}

func readAppLog(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "sweep.log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func unzipFeedback(t *testing.T, path string) map[string]string {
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
	return out
}
