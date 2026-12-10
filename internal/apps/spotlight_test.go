package apps

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

func TestSpotlightInstalledIndex(t *testing.T) {
	home := t.TempDir()
	finder := fixtureApp(t, filepath.Join(home, "System/Library/CoreServices"), "Finder", "com.apple.finder")
	outside := fixtureApp(t, filepath.Join(home, "External Disk/Custom Apps"), "Editor", "com.example.editor")
	library := fixtureApp(t, filepath.Join(home, "Library/Tools"), "Helper", "com.example.helper")
	for _, tc := range []struct {
		name               string
		probe, paths       []string
		probeErr, indexErr error
		wantOK             bool
	}{
		{name: "discovery includes custom locations with unknown coverage", probe: []string{finder.Path}, paths: []string{finder.Path, outside.Path, library.Path, outside.Path}, wantOK: true},
		{name: "Finder indexed but external app missing", probe: []string{finder.Path}, paths: []string{finder.Path}},
		{name: "disabled probe"},
		{name: "probe failed", probeErr: errors.New("mdfind failed")},
		{name: "probe timeout", probeErr: context.DeadlineExceeded},
		{name: "index failed", probe: []string{finder.Path}, indexErr: errors.New("mdfind failed")},
		{name: "index timeout", probe: []string{finder.Path}, indexErr: context.DeadlineExceeded},
		{name: "index empty", probe: []string{finder.Path}},
		{name: "index missing probe", probe: []string{finder.Path}, paths: []string{outside.Path}},
		{name: "unreadable metadata", probe: []string{finder.Path}, paths: []string{finder.Path, filepath.Join(home, "missing.app")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			ids, err := installedBundleIDsWithSearch(context.Background(), func(ctx context.Context, query string) ([]string, error) {
				calls++
				if !strings.Contains(query, "com.apple.application-bundle") {
					t.Fatal("query does not restrict application bundles")
				}
				if calls == 1 {
					return tc.probe, tc.probeErr
				}
				return tc.paths, tc.indexErr
			})
			if tc.wantOK {
				if err == nil || len(ids) != 3 {
					t.Fatalf("index: %v, %v", ids, err)
				}
				for _, id := range []string{"com.apple.finder", "com.example.editor", "com.example.helper"} {
					if _, ok := ids[id]; !ok {
						t.Fatalf("installed application missing: %s", id)
					}
				}
			} else if tc.name == "Finder indexed but external app missing" {
				if err == nil || len(ids) != 1 {
					t.Fatalf("missing external app accepted as complete: %v, %v", ids, err)
				}
			} else if err == nil || ids != nil {
				t.Fatalf("incomplete index accepted: %v, %v", ids, err)
			}
		})
	}
}

func TestSpotlightIndexHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := installedBundleIDsWithSearch(ctx, func(context.Context, string) ([]string, error) {
		t.Fatal("query started after cancellation")
		return nil, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	_, err = installedBundleIDsWithSearch(ctx, func(context.Context, string) ([]string, error) {
		calls++
		if calls == 2 {
			cancel()
		}
		return []string{"/not-read.app"}, nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSpotlightOutputIsBounded(t *testing.T) {
	var b spotlightBuffer
	if _, err := b.Write(bytes.Repeat([]byte{'x'}, maxSpotlightOutput)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Write([]byte{'x'}); err == nil || !b.tooLarge || b.Len() != maxSpotlightOutput {
		t.Fatal("output limit not enforced")
	}
}
