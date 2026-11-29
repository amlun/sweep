package ui

import (
	"github.com/amlun/sweep/internal/system"

	native "github.com/egoist/mygo/ui"
)

// processIcon shares the applications page's bounded cache and worker. Bundle
// paths, rather than PIDs, keep helper processes deduplicated and PID reuse safe.
func (a *app) processIcon(c *native.Context, row system.Process) {
	if row.AppPath != "" {
		if bitmap := a.cachedFileIcon("process:"+row.AppPath, row.AppPath); bitmap != nil {
			native.Image(c, bitmap).Size(24, 24).Shrink(0)
			return
		}
	}
	native.Box(c).Size(24, 24).Shrink(0).Background(a.palette.soft).Radius(6).Center().Children(func() {
		a.icon(c, "apps", 14, a.palette.muted)
	})
}
