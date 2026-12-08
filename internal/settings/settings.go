// Package settings persists a small, private preference file, never scan results.
package settings

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
)

const maxConfigBytes = 1 << 20

// MaxProjectRoots bounds directories searched for build artifacts.
const MaxProjectRoots = 16

// Config contains user preferences.
type Config struct {
	Appearance      string            `json:"appearance"`
	CheckAppUpdates bool              `json:"checkAppUpdates"`
	MinSizeMB       int               `json:"minSizeMB"`
	OldDays         int               `json:"oldDays"`
	CacheDays       int               `json:"cacheDays"`
	ProtectedPaths  []string          `json:"protectedPaths,omitempty"`
	ProjectRoots    []string          `json:"projectRoots,omitempty"`
	ProjectIdleDays int               `json:"projectIdleDays"`
	AIPaths         map[string]string `json:"aiPaths,omitempty"`
}

// Defaults returns conservative scan thresholds.
func Defaults() Config {
	return Config{Appearance: "system", CheckAppUpdates: true, MinSizeMB: 100, OldDays: 180, CacheDays: 7, ProjectIdleDays: 30}
}

// Path locates the configuration beneath the platform user config directory.
func Path() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "Sweep", "settings.json"), nil
}

// Load falls back only on missing files, while exposing corrupt settings.
func Load(path string) (Config, error) {
	c := Defaults()
	lfi, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if !lfi.Mode().IsRegular() {
		return c, errors.New("settings must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() || !os.SameFile(lfi, fi) {
		if err != nil {
			return c, err
		}
		return c, errors.New("settings must be a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil {
		return c, err
	}
	if len(b) > maxConfigBytes {
		return c, errors.New("settings file exceeds size limit")
	}
	if err = json.Unmarshal(b, &c); err != nil {
		return Defaults(), err
	}
	if c.MinSizeMB < 1 || c.MinSizeMB > 102400 {
		c.MinSizeMB = 100
	}
	if c.OldDays < 1 || c.OldDays > 36500 {
		c.OldDays = 180
	}
	if c.CacheDays < 1 || c.CacheDays > 365 {
		c.CacheDays = 7
	}
	if c.Appearance != "light" && c.Appearance != "dark" {
		c.Appearance = "system"
	}
	if len(c.ProtectedPaths) > 1000 {
		return Defaults(), errors.New("too many protected paths")
	}
	deduped, err := cleanUnique(c.ProtectedPaths, "invalid protected path")
	if err != nil {
		return Defaults(), err
	}
	c.ProtectedPaths = deduped
	if c.ProjectIdleDays < 1 || c.ProjectIdleDays > 365 {
		c.ProjectIdleDays = 30
	}
	if len(c.ProjectRoots) > MaxProjectRoots {
		return Defaults(), errors.New("too many project roots")
	}
	roots, err := cleanUnique(c.ProjectRoots, "invalid project root")
	if err != nil {
		return Defaults(), err
	}
	c.ProjectRoots = roots
	if len(c.AIPaths) > 8 {
		return Defaults(), errors.New("too many AI storage locations")
	}
	for key, path := range c.AIPaths {
		if !slices.Contains([]string{"codex", "claude", "gemini", "cursor", "huggingface", "ollama", "lmstudio", "playwright"}, key) || !filepath.IsAbs(path) || filepath.Clean(path) != path || path == string(filepath.Separator) {
			return Defaults(), errors.New("invalid AI storage location")
		}
	}
	return c, nil
}

func cleanUnique(paths []string, invalid string) ([]string, error) {
	var out []string
	for _, p := range paths {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			return nil, errors.New(invalid)
		}
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// Save atomically replaces a preference file with owner-only permissions.
func Save(path string, c Config) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".settings-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err != nil {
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
