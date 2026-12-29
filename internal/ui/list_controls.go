package ui

import (
	"github.com/amlun/sweep/internal/i18n"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

// revealButton opens the item in its folder. The control is an icon;
// the name stays on the tooltip and accessibility label.
func (a *app) revealButton(c *native.Context, key, path string) {
	p := a.palette
	label := i18n.T("open_containing_folder")
	b := native.ButtonBase(c.Key(key)).Size(26, 26).Radius(6).
		Background(p.soft).Border(1, p.border).
		Label(label).Tooltip(label).Disabled(a.busy)
	b.Children(func() {
		a.icon(c, "reveal", 14, p.muted)
	})
	if b.Clicked() {
		mygo.Shell.ShowItemInFolder(path)
	}
}
