package scan

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

func npxCacheScope(root string) bool {
	return filepath.Base(root) == "_npx" && filepath.Base(filepath.Dir(root)) == ".npm"
}

// libnpmexec names execution environments with a 16-digit hexadecimal key and
// writes _npx.packages to package.json. Unknown/older layouts stay untouched.
func npxCacheEvidence(path string) bool {
	name := filepath.Base(path)
	if len(name) != 16 {
		return false
	}
	for _, c := range name {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	entries, ok := readEvidenceDirectory(path, 4)
	if !ok {
		return false
	}
	modules := false
	for _, entry := range entries {
		switch entry.Name() {
		case "package.json", "package-lock.json", "concurrency.lock":
			if !entry.Type().IsRegular() {
				return false
			}
		case "node_modules":
			if !entry.IsDir() {
				return false
			}
			modules = true
		default:
			return false
		}
	}
	if !modules {
		return false
	}
	data, ok := readProjectEvidence(filepath.Join(path, "package.json"), maxProjectManifestBytes)
	if !ok {
		return false
	}
	manifest, ok := jsonObject(data)
	if !ok {
		return false
	}
	dependencies, ok := requiredStringMap(manifest, "dependencies")
	if !ok || len(dependencies) == 0 {
		return false
	}
	npxData, ok := manifest["_npx"]
	if !ok {
		return false
	}
	npx, ok := rawJSONObject(npxData)
	if !ok {
		return false
	}
	packagesData, ok := npx["packages"]
	if !ok {
		return false
	}
	var packages []string
	if json.Unmarshal(packagesData, &packages) != nil || len(packages) == 0 {
		return false
	}
	for _, pkg := range packages {
		if strings.TrimSpace(pkg) == "" {
			return false
		}
	}
	for name, version := range dependencies {
		if strings.TrimSpace(name) == "" || strings.TrimSpace(version) == "" {
			return false
		}
	}
	lockData, ok := readProjectEvidence(filepath.Join(path, "package-lock.json"), maxProjectManifestBytes)
	if !ok {
		return false
	}
	lock, ok := jsonObject(lockData)
	if !ok {
		return false
	}
	versionData, ok := lock["lockfileVersion"]
	if !ok {
		return false
	}
	var version int
	if json.Unmarshal(versionData, &version) != nil || version != 2 && version != 3 {
		return false
	}
	packagesData, ok = lock["packages"]
	if !ok {
		return false
	}
	lockPackages, ok := rawJSONObject(packagesData)
	if !ok {
		return false
	}
	rootData, ok := lockPackages[""]
	if !ok {
		return false
	}
	root, ok := rawJSONObject(rootData)
	if !ok {
		return false
	}
	lockDependencies, ok := requiredStringMap(root, "dependencies")
	return ok && maps.Equal(lockDependencies, dependencies)
}

// Package trees can contain local Git checkouts. A cache label is not authority
// to recycle those sources. Use the same bounded, cancellable, non-following
// traversal as project safety and repeat it during removal validation.
func validateNpxCache(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !npxCacheEvidence(path) {
		return errors.New("npx 缓存内容无法确认，已保留")
	}
	bounded, cancel := context.WithTimeout(ctx, projectCheckTimeout)
	defer cancel()
	if err := walkProjectCheck(bounded, path, func(child string, info os.FileInfo) (bool, error) {
		if strings.EqualFold(info.Name(), ".git") {
			return false, errProjectNestedGit
		}
		if info.Mode().IsRegular() && hasMultipleLinks(info) {
			return false, errors.New("npx 缓存内容无法确认，已保留")
		}
		return info.IsDir(), nil
	}); err != nil {
		return err
	}
	return projectTrackedFiles(bounded, path)
}
