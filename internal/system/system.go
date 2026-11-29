// Package system exposes lightweight, on-demand platform facts.
package system

import "fmt"

// Disk describes filesystem capacity. Values are physical volume facts, not scan totals.
type Disk struct{ Total, Available uint64 }

// Bytes formats a logical size using decimal units as Finder does.
func Bytes(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	value := float64(n)
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	i := 0
	value /= 1000
	for value >= 1000 && i < len(units)-1 {
		value /= 1000
		i++
	}
	if value >= 100 {
		return fmt.Sprintf("%.0f %s", value, units[i])
	}
	return fmt.Sprintf("%.1f %s", value, units[i])
}
