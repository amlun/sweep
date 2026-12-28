package ui

import (
	"path/filepath"
	"slices"
	"strings"
)

// Share case probes across all pages in one single-item operation.
func removedPathMatcher(paths []string, caseInsensitive func(string) bool) func(string) bool {
	const sep = string(filepath.Separator)
	roots := make([][]string, len(paths))
	for i, path := range paths {
		roots[i] = strings.Split(filepath.Clean(path), sep)
	}
	insensitive := make(map[string]bool)
	return func(path string) bool {
		path = filepath.Clean(path)
		return slices.ContainsFunc(roots, func(root []string) bool {
			rest := path
			for i, name := range root {
				part, tail, more := strings.Cut(rest, sep)
				if !more && i < len(root)-1 {
					return false
				}
				rest = tail
				if part == name {
					continue
				}
				if !strings.EqualFold(part, name) {
					return false
				}
				// The containing directory governs this name, even at a mount point.
				parent := strings.Join(root[:i], sep)
				if parent == "" {
					parent = sep
				}
				fold, known := insensitive[parent]
				if !known {
					fold = caseInsensitive(parent)
					insensitive[parent] = fold
				}
				if !fold {
					return false
				}
			}
			return true
		})
	}
}
