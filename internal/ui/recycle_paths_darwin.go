package ui

import (
	"path/filepath"

	"golang.org/x/sys/unix"
)

func directoryCaseInsensitive(dir string) bool {
	const pcCaseSensitive = 11 // _PC_CASE_SENSITIVE in Darwin's sys/unistd.h
	for {
		sensitive, err := unix.Pathconf(dir, pcCaseSensitive)
		// Only an explicit zero permits folding. Preserve checks on unknown volumes.
		if err != unix.ENOENT {
			return err == nil && sensitive == 0
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
