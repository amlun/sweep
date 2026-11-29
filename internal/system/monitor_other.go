//go:build !darwin

package system

import (
	"context"
	"time"
)

func ReadStatus(context.Context) RawSample {
	return RawSample{At: time.Now(), Errors: map[string]string{"cpu": "仅支持 macOS", "memory": "仅支持 macOS", "load": "仅支持 macOS", "disk": "仅支持 macOS", "network": "仅支持 macOS", "battery": "仅支持 macOS", "processes": "仅支持 macOS"}}
}
