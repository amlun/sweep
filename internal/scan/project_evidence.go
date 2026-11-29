package scan

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxProjectManifestBytes = 1 << 20
const cacheDirectorySignature = "Signature: 8a477f597d28d172789f06886806bc55"

// These extra checks belong to the engine, not a downloaded rule pack. A name
// alone is not enough to recognize the newly supported tool artifacts. belongs
// runs them again before recycling, independently of the artifact fingerprint.
func projectToolEvidence(path, artifact string) bool {
	if taggedProjectCache(artifact) {
		tag, ok := readProjectEvidence(filepath.Join(path, "CACHEDIR.TAG"), 4096)
		if !ok || !bytes.HasPrefix(tag, []byte(cacheDirectorySignature)) {
			return false
		}
	}
	switch artifact {
	case ".ruff_cache", ".mypy_cache":
		return true
	case ".pytest_cache":
		return pytestCacheEvidence(path)
	case ".parcel-cache":
		return anyRegular(path, []string{"data.mdb"}) && projectDeclaresTool(filepath.Dir(path), "parcel", "@parcel/core")
	case ".svelte-kit":
		return anyRegular(path, []string{"tsconfig.json"}) && anyRegular(filepath.Dir(path), []string{"svelte.config.js", "svelte.config.ts"}) && projectDeclaresTool(filepath.Dir(path), "@sveltejs/kit")
	default:
		return true
	}
}

func projectDeclaresTool(project string, tools ...string) bool {
	data, ok := readProjectEvidence(filepath.Join(project, "package.json"), maxProjectManifestBytes)
	if !ok {
		return false
	}
	manifest, ok := jsonObject(data)
	if !ok {
		return false
	}
	for _, field := range []string{"dependencies", "devDependencies", "optionalDependencies"} {
		deps, ok := optionalStringMap(manifest, field)
		if !ok {
			return false
		}
		for _, tool := range tools {
			if strings.TrimSpace(deps[tool]) != "" {
				return true
			}
		}
	}
	return false
}

func jsonObject(data []byte) (map[string]json.RawMessage, bool) {
	var object map[string]json.RawMessage
	if json.Unmarshal(data, &object) != nil || object == nil {
		return nil, false
	}
	return object, true
}

func rawJSONObject(data json.RawMessage) (map[string]json.RawMessage, bool) {
	return jsonObject(data)
}

func requiredStringMap(object map[string]json.RawMessage, key string) (map[string]string, bool) {
	data, ok := object[key]
	if !ok {
		return nil, false
	}
	var values map[string]string
	if json.Unmarshal(data, &values) != nil || values == nil {
		return nil, false
	}
	return values, true
}

func optionalStringMap(object map[string]json.RawMessage, key string) (map[string]string, bool) {
	data, ok := object[key]
	if !ok {
		return nil, true
	}
	var values map[string]string
	if json.Unmarshal(data, &values) != nil || values == nil {
		return nil, false
	}
	return values, true
}

// Bounded, non-following evidence reads mirror the existing obsolete-extension
// manifest checks. Unreadable, oversized, replaced or changing files retain the
// artifact. Configuration is never evaluated or imported as executable code.
func readProjectEvidence(path string, limit int64) ([]byte, bool) {
	if securePath(path) != nil {
		return nil, false
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() > limit {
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
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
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
	return data, true
}
