//go:build !darwin && !linux

package scan

import "os"

func identity(os.FileInfo) string                     { return "" }
func appendIdentity(buf []byte, _ os.FileInfo) []byte { return buf }
func differentDevice(os.FileInfo, os.FileInfo) bool   { return false }
func hasMultipleLinks(os.FileInfo) bool               { return false }
func ownedByCurrentUser(os.FileInfo) bool             { return false }
func fileAllocation(os.FileInfo) (int64, bool)        { return 0, false }
