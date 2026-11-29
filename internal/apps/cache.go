package apps

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/amlun/sweep/internal/scan"
)

// Index is a display-only cache. It deliberately stores no removal fingerprints.
type Index struct {
	Version   int
	ScannedAt time.Time
	Entries   []CachedApp
}
type CachedApp struct {
	Path, Name, BundleID, Version string
	Size                          int64
	Modified                      time.Time
}

func CachePath() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Sweep", "applications.json"), nil
}

func SaveIndex(path string, entries []scan.Entry, at time.Time) error {
	index := Index{Version: 1, ScannedAt: at}
	if len(entries) > 5000 {
		return errors.New("application index exceeds limit")
	}
	for _, e := range entries {
		index.Entries = append(index.Entries, CachedApp{Path: e.Path, Name: e.Name, BundleID: e.BundleID, Version: e.Version, Size: e.Size, Modified: e.Modified})
	}
	data, err := json.Marshal(index)
	if err != nil {
		return err
	}
	if len(data) > 8<<20 {
		return errors.New("application index exceeds size limit")
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".applications-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func LoadIndex(path, home string) ([]scan.Entry, time.Time, error) {
	lfi, err := os.Lstat(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	if !lfi.Mode().IsRegular() {
		return nil, time.Time{}, errors.New("application index must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || !os.SameFile(lfi, fi) {
		if err != nil {
			return nil, time.Time{}, err
		}
		return nil, time.Time{}, errors.New("application index must be a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
	if err != nil {
		return nil, time.Time{}, err
	}
	if len(data) > 8<<20 {
		return nil, time.Time{}, errors.New("application index exceeds size limit")
	}
	var index Index
	if err = json.Unmarshal(data, &index); err != nil {
		return nil, time.Time{}, err
	}
	if index.Version != 1 || len(index.Entries) > 5000 || index.ScannedAt.IsZero() {
		return nil, time.Time{}, errors.New("invalid application index")
	}
	entries := make([]scan.Entry, 0, len(index.Entries))
	seen := make(map[string]bool)
	for _, e := range index.Entries {
		root, allowed := scan.ApplicationRoot(e.Path, []string{"/Applications", filepath.Join(home, "Applications")})
		if !allowed || e.Size < 0 || seen[e.Path] {
			continue
		}
		if e.BundleID != "" && !validID(e.BundleID) {
			continue
		}
		seen[e.Path] = true
		entries = append(entries, scan.Entry{Path: e.Path, Root: root, Name: cleanLabel(e.Name), BundleID: e.BundleID, Version: cleanLabel(e.Version), Size: e.Size, Modified: e.Modified, Directory: true, Removable: true, Category: "应用程序"})
	}
	return entries, index.ScannedAt, nil
}
