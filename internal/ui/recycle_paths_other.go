//go:build !darwin

package ui

// Without a volume query, preserve selections whose spelling differs.
func directoryCaseInsensitive(string) bool { return false }
