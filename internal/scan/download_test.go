package scan

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestIncompleteDownloadsStayClosedAndIdle(t *testing.T) {
	home := testDir(t)
	dir := filepath.Join(home, "Downloads")
	writeFile(t, filepath.Join(dir, "movie.crdownload"), "partial")
	writeFile(t, filepath.Join(dir, "song.part"), "partial")
	writeFile(t, filepath.Join(dir, "notes.pdf"), "document")
	writeFile(t, filepath.Join(dir, "folder.part/data"), "not a file")
	ageTree(t, dir)
	closed := func(context.Context, string) (bool, bool, error) { return false, true, nil }
	r := Run(context.Background(), Options{Mode: Deep, Home: home, OpenFile: closed, Process: idleOwners}, nil)
	got := map[string]Entry{}
	for _, e := range r.Entries {
		if e.RuleID == "downloads.incomplete" {
			got[e.Name] = e
		}
	}
	if len(got) != 2 || !got["movie.crdownload"].Removable || !got["song.part"].Removable {
		t.Fatalf("incomplete downloads: %+v", r.Entries)
	}
	open := map[string]bool{"movie.crdownload": true}
	probe := func(_ context.Context, path string) (bool, bool, error) {
		return open[filepath.Base(path)], true, nil
	}
	r = Run(context.Background(), Options{Mode: Deep, Home: home, OpenFile: probe, Process: idleOwners}, nil)
	var openDownload *Entry
	for i := range r.Entries {
		if r.Entries[i].Name == "movie.crdownload" {
			openDownload = &r.Entries[i]
		}
	}
	if openDownload == nil || openDownload.Removable || openDownload.PolicyKept() {
		t.Fatal("open download was offered for cleanup")
	}
	unknown := func(context.Context, string) (bool, bool, error) { return false, false, nil }
	r = Run(context.Background(), Options{Mode: Deep, Home: home, OpenFile: unknown, Process: idleOwners}, nil)
	for _, e := range r.Entries {
		if e.RuleID == "downloads.incomplete" && (e.Removable || e.PolicyKept()) {
			t.Fatal("unknown open state still offered a download")
		}
	}
	var calls int
	flip := func(context.Context, string) (bool, bool, error) {
		calls++
		return calls > 2, true, nil
	}
	r = Run(context.Background(), Options{Mode: Deep, Home: home, OpenFile: flip, Process: idleOwners}, nil)
	var partial []Entry
	for _, e := range r.Entries {
		if e.RuleID == "downloads.incomplete" {
			partial = append(partial, e)
		}
	}
	report := Recycle(context.Background(), partial, func(string) error {
		t.Fatal("download removed after it was opened")
		return nil
	})
	if len(partial) != 2 || report.Moved != 0 || len(report.Failed) != 2 {
		t.Fatalf("recycle did not recheck open files: listed=%d %+v", len(partial), report)
	}
}

func TestSymlinkIncompleteDownloadIsNotSelected(t *testing.T) {
	home, outside := testDir(t), testDir(t)
	writeFile(t, filepath.Join(outside, "secret"), "no")
	if err := os.Mkdir(filepath.Join(home, "Downloads"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(home, "Downloads/linked.crdownload")); err != nil {
		t.Fatal(err)
	}
	ageTree(t, filepath.Join(home, "Downloads"))
	closed := func(context.Context, string) (bool, bool, error) { return false, true, nil }
	r := Run(context.Background(), Options{Mode: Deep, Home: home, OpenFile: closed, Process: idleOwners}, nil)
	for _, e := range r.Entries {
		if e.RuleID == "downloads.incomplete" {
			t.Fatalf("symlink download selected: %+v", e)
		}
	}
}
