package ui

import (
	"github.com/amlun/sweep/internal/i18n"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

// revealButton keeps Finder access visible as a compact control without
// changing the surrounding list theme.
func (a *app) revealButton(c *native.Context, key, path string) {
	p := a.palette
	b := native.Button(c.Key(key), i18n.T("show")).
		FontSize(11).Height(26).PaddingX(8).Radius(6).
		Background(p.soft).Border(1, p.border).TextColor(p.text).
		Tooltip(i18n.T("show_in_finder")).Disabled(a.busy)
	if b.Clicked() {
		mygo.Shell.ShowItemInFolder(path)
	}
}
