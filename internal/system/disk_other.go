//go:build !darwin && !linux

package system

import "errors"

func DiskAt(string) (Disk, error) {
	return Disk{}, errors.New("disk information is available on macOS and Linux")
}
