package ui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/egoist/mygo"
	native "github.com/egoist/mygo/ui"
)

type startupRow struct {
	location string
	label    string
	count    int
	entry    int // -1 is a non-interactive section header
}

func startupLocation(home string, e scan.Entry) (directory, label string, order int) {
	directory = filepath.Dir(e.Path)
	if e.Path == "" && e.Root != "" {
		directory = filepath.Clean(e.Root)
	}
	switch directory {
	case filepath.Join(home, "Library", "LaunchAgents"):
		return directory, "用户启动项", 0
	case "/Library/LaunchAgents":
		return directory, "系统启动项", 1
	case "/Library/LaunchDaemons":
		return directory, "系统守护进程", 2
	default:
		return directory, directory, 3
	}
}

func (d *pageData) prepareStartup(home string) {
	if d.startupRows != nil {
		return
	}
	type group struct {
		directory, label string
		order            int
		indices          []int
	}
	groups := make([]group, 0, 3)
	byDirectory := make(map[string]int)
	for _, i := range d.visible {
		directory, label, order := startupLocation(home, d.result.Entries[i])
		g, ok := byDirectory[directory]
		if !ok {
			g = len(groups)
			byDirectory[directory] = g
			groups = append(groups, group{directory: directory, label: label, order: order})
		}
		groups[g].indices = append(groups[g].indices, i)
	}
	slices.SortFunc(groups, func(a, b group) int {
		if a.order != b.order {
			return a.order - b.order
		}
		return strings.Compare(a.directory, b.directory)
	})
	d.startupRows = make([]startupRow, 0, len(d.visible)+len(groups))
	for _, g := range groups {
		slices.SortFunc(g.indices, func(i, j int) int {
			a, b := d.result.Entries[i], d.result.Entries[j]
			if diff := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); diff != 0 {
				return diff
			}
			if diff := strings.Compare(a.Path, b.Path); diff != 0 {
				return diff
			}
			return i - j
		})
		d.startupRows = append(d.startupRows, startupRow{location: g.directory, label: g.label, count: len(g.indices), entry: -1})
		for _, i := range g.indices {
			d.startupRows = append(d.startupRows, startupRow{entry: i})
		}
	}
}

func (a *app) startupList(c *native.Context, d *pageData) {
	d.prepareStartup(a.home)
	p := a.palette
	d.list.Key = func(i int) any {
		row := d.startupRows[i]
		if row.entry < 0 {
			return "startup-section-" + row.location
		}
		return fmt.Sprintf("startup-entry-%s-%d", d.result.Entries[row.entry].Path, row.entry)
	}
	native.List(c, &d.list, len(d.startupRows), func(i int) {
		row := d.startupRows[i]
		if row.entry < 0 {
			native.Row(c).FillWidth().MinHeight(32).Padding(8, 14).Gap(8).AlignItems(native.Center).Children(func() {
				native.Text(c, i18n.Text(row.label)).MinWidth(0).FontSize(11).Bold().TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(row.location))
				native.Text(c, i18n.Text(fmt.Sprintf("%d 项", row.count))).FontSize(11).TextColor(p.muted)
			})
			return
		}
		e := d.result.Entries[row.entry]
		native.Row(c).FillWidth().MinHeight(68).Padding(11, 14).Gap(12).AlignItems(native.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
			item := a.startupItems[e.Path]
			if item.AppPath != "" {
				if bitmap := a.cachedFileIcon("startup:"+item.AppPath, item.AppPath); bitmap != nil {
					native.Image(c, bitmap).Size(24, 24).Shrink(0)
				} else {
					a.icon(c, "launch", 21, p.categoryColor(e.Category))
				}
			} else {
				a.icon(c, "launch", 21, p.categoryColor(e.Category))
			}
			native.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
				native.Text(c, i18n.Text(e.Name)).FillWidth().FontSize(13).Bold().MaxLines(1).Tooltip(i18n.Text(e.Name))
				native.Text(c, displayPath(e.Path, a.home)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(e.Path))
				if e.Note != "" {
					native.Text(c, i18n.Text(e.Note)).FillWidth().FontSize(11).TextColor(p.muted).MaxLines(2).Tooltip(i18n.Text(e.Note))
				}
			})
			if item.Known {
				on := item.Enabled
				if native.Switch(c.Key("startup-switch-"+e.Path), &on).Label(i18n.Text("启用 " + e.Name)).Disabled(!item.Mutable || a.startupPending || a.busy || a.choosingDirectory).Changed() {
					a.toggleStartup(e.Path, on)
				}
			}
			if native.Button(c.Key("reveal-"+e.Path), i18n.T("show")).FontSize(11).Border(0, native.Transparent).Background(native.Transparent).Tooltip(i18n.T("show_in_finder")).Disabled(a.busy).Clicked() {
				mygo.Shell.ShowItemInFolder(e.Path)
			}
		})
	}).Grow(1).MinHeight(0).FillWidth()
}
