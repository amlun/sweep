package scan

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Evidence directories are deliberately tiny allowlists. Read one bounded
// batch and compare directory identity/mtime, rather than materializing an
// unknown directory or following links in its path.
func readEvidenceDirectory(path string, limit int) ([]os.DirEntry, bool) {
	if securePath(path) != nil {
		return nil, false
	}
	before, err := os.Lstat(path)
	if err != nil || !before.IsDir() {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !unchanged(before, opened) {
		return nil, false
	}
	entries, err := f.ReadDir(limit + 1)
	if err != nil && err != io.EOF || len(entries) > limit {
		return nil, false
	}
	after, err := f.Stat()
	if err != nil || !unchanged(before, after) {
		return nil, false
	}
	current, err := os.Lstat(path)
	if err != nil || !unchanged(before, current) {
		return nil, false
	}
	return entries, true
}

func taggedProjectCache(artifact string) bool {
	return artifact == ".ruff_cache" || artifact == ".pytest_cache" || artifact == ".mypy_cache"
}

// pytest's cache API can hold plugin or user data (including database dumps).
// Only its small, recognized built-in cache layout is eligible as a whole.
// A custom d/ directory, plugin key, extra file or unknown format retains it.
func pytestCacheEvidence(path string) bool {
	entries, ok := readEvidenceDirectory(path, 4)
	if !ok {
		return false
	}
	values := false
	for _, entry := range entries {
		child := filepath.Join(path, entry.Name())
		switch entry.Name() {
		case "CACHEDIR.TAG": // Signature already checked by projectToolEvidence.
		case "README.md":
			data, ok := readProjectEvidence(child, 4096)
			if !ok || !bytes.HasPrefix(data, []byte("# pytest cache directory #\n")) {
				return false
			}
		case ".gitignore":
			data, ok := readProjectEvidence(child, 4096)
			if !ok || strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")) != "# Created by pytest automatically.\n*" {
				return false
			}
		case "v":
			if !entry.IsDir() {
				return false
			}
			dirs, ok := readEvidenceDirectory(child, 1)
			if !ok || len(dirs) != 1 || dirs[0].Name() != "cache" || !dirs[0].IsDir() {
				return false
			}
			files, ok := readEvidenceDirectory(filepath.Join(child, "cache"), 3)
			if !ok || len(files) == 0 {
				return false
			}
			budget := int64(maxProjectManifestBytes)
			for _, file := range files {
				data, ok := readProjectEvidence(filepath.Join(child, "cache", file.Name()), budget)
				if !ok || !pytestCachePayload(file.Name(), data) {
					return false
				}
				budget -= int64(len(data))
			}
			values = true
		default:
			return false
		}
	}
	return values
}

func pytestCachePayload(name string, data []byte) bool {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return false
	}
	switch name {
	case "nodeids":
		var ids []string
		if data[0] != '[' || json.Unmarshal(data, &ids) != nil {
			return false
		}
		for _, id := range ids {
			if id == "" {
				return false
			}
		}
		return true
	case "lastfailed":
		var failures map[string]json.RawMessage
		if data[0] != '{' || json.Unmarshal(data, &failures) != nil {
			return false
		}
		for id, value := range failures {
			if id == "" || !bytes.Equal(bytes.TrimSpace(value), []byte("true")) && !bytes.Equal(bytes.TrimSpace(value), []byte("false")) {
				return false
			}
		}
		return true
	case "stepwise":
		// Older pytest used a nullable node ID. Empty legacy list states contain
		// no payload; non-empty lists or future object keys remain untouched.
		if bytes.Equal(data, []byte("null")) {
			return true
		}
		if data[0] == '"' {
			var id string
			return json.Unmarshal(data, &id) == nil && id != ""
		}
		if data[0] == '[' {
			var ids []string
			return json.Unmarshal(data, &ids) == nil && len(ids) == 0
		}
		var fields map[string]json.RawMessage
		if json.Unmarshal(data, &fields) != nil || len(fields) != 3 {
			return false
		}
		for _, key := range []string{"last_failed", "last_test_count", "last_cache_date_str"} {
			if _, ok := fields[key]; !ok {
				return false
			}
		}
		var state struct {
			LastFailed    *string `json:"last_failed"`
			LastTestCount *int64  `json:"last_test_count"`
			Date          string  `json:"last_cache_date_str"`
		}
		if json.Unmarshal(data, &state) != nil || state.LastTestCount != nil && *state.LastTestCount < 0 || state.LastFailed != nil && strings.TrimSpace(*state.LastFailed) == "" {
			return false
		}
		if _, err := time.Parse("2006-01-02T15:04:05.999999999", state.Date); err == nil {
			return true
		}
		_, err := time.Parse(time.RFC3339Nano, state.Date)
		return err == nil
	default:
		return false
	}
}
