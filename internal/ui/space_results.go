package ui

import (
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/i18n"
	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
	"github.com/egoist/mygo"

	native "github.com/egoist/mygo/ui"
)

// A real path and a synthetic summary must never share control state,
// even when their display names match.
type spaceTileKey struct {
	path      string
	aggregate bool
}

func spaceSize(e scan.Entry) string {
	if e.State == scan.Unavailable {
		return "不可读取"
	}
	label := system.Bytes(e.Size)
	if e.State == scan.Partial {
		label += " +"
	}
	return label
}

func spaceAllocation(e scan.Entry) string {
	label := spaceSize(e)
	if e.AllocatedKnown {
		label += " · 占用 " + system.Bytes(e.Allocated)
	}
	return label
}

func (a *app) spaceResults(c *native.Context, d *pageData) {
	d.prepareSpace()
	native.Row(c).FillWidth().Grow(1).MinHeight(0).Children(func() {
		a.spaceDirectoryList(c, d)
		native.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			a.spaceSummary(c, d)
			native.Box(c).FillWidth().Grow(1).MinHeight(0).Padding(10, 0, 12, 14).Children(func() { a.spaceMap(c, d) })
			a.spaceDetail(c, d)
		})
	})
}

// spaceText runs from prepareSpace, so frames reuse it instead of copying and
// bucketing every visible entry.
func (d *pageData) spaceText(now time.Time) (headline, insight string) {
	logical, partial := visibleLogical(d.result.Entries, d.visible)
	partial = partial || d.result.Skipped > 0 || d.result.Truncated
	known := d.result.AllocatedKnown && strings.TrimSpace(d.query) == ""
	headline = spaceHeadline(logical, d.result.Allocated, known, partial)
	kinds, ages := spaceBuckets(d.result.Entries, d.visible, now)
	insight = joinBuckets(kinds, 3)
	if agesText := joinBuckets(ages, 3); agesText != "" {
		if insight != "" {
			insight += "  ·  "
		}
		insight += agesText
	}
	if d.space.withoutArea > 0 {
		if insight != "" {
			insight += "  ·  "
		}
		insight += fmt.Sprintf("%d 项无面积", d.space.withoutArea)
	}
	return headline, insight
}

func (a *app) spaceSummary(c *native.Context, d *pageData) {
	p := a.palette
	headline, insight := d.space.headline, d.space.insight
	native.Column(c).FillWidth().Padding(14, 0, 0, 16).Gap(5).Children(func() {
		native.Text(c, i18n.Text(headline)).FillWidth().MinWidth(0).FontSize(13).Bold().MaxLines(1).Tooltip(i18n.T("current_folder_tile_area_follows_logical_size_allocated_usage_de"))
		if insight != "" {
			native.Text(c, i18n.Text(insight)).FillWidth().FontSize(10).TextColor(p.muted).MaxLines(1).Tooltip(i18n.Text(insight))
		}
	})
}

func (a *app) spaceDirectoryList(c *native.Context, d *pageData) {
	p := a.palette
	s := &d.space
	d.list.Key = func(row int) any { return d.result.Entries[d.visible[row]].Path }
	d.list.Label = func(row int) string { return d.result.Entries[d.visible[row]].Name }
	d.list.Selected = &s.row
	list := native.List(c, &d.list, len(d.visible)).Width(268).Shrink(0).FillHeight().MinHeight(0).
		BorderWidth(0, 1, 0, 0).BorderColor(p.border).Disabled(a.busy).Rows(func(item native.ListRow) {
		row := item.Index
		e := d.result.Entries[d.visible[row]]
		background := p.canvas
		if item.Selected() {
			background = p.wash(p.blue)
		}
		native.Row(c).Key("space-row-"+e.Path).FillWidth().Height(58).Padding(8, 12).Gap(10).AlignItems(native.Center).Background(background).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Transition(colorTransition).Children(func() {
			symbol := "file"
			if e.Directory {
				symbol = "folder"
			}
			a.icon(c, symbol, 17, p.categoryColor(e.Category))
			native.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				native.Text(c, i18n.Text(e.Name)).FillWidth().FontSize(12).TextColor(p.text).MaxLines(1).Tooltip(i18n.Text(e.Path))
				native.Text(c, displayPath(e.Path, a.home)).FillWidth().FontSize(10).TextColor(p.muted).MaxLines(1).TruncateMiddle().Tooltip(i18n.Text(e.Path))
			})
			native.Column(c).Shrink(0).AlignItems(native.End).Gap(3).Children(func() {
				native.Text(c, i18n.Text(spaceSize(e))).FontSize(11).TextColor(p.muted)
				label := "未计量"
				if e.State != scan.Unavailable {
					label = "0%"
					if s.weight > 0 {
						label = fmt.Sprintf("%.1f%%", float64(e.Size)/s.weight*100)
					}
					if e.State == scan.Partial {
						label += " · 部分计量"
					}
				}
				native.Text(c, i18n.Text(label)).FontSize(10).TextColor(p.muted)
			})
		})
	})
	if list.Changed() && s.row >= 0 && s.row < len(d.visible) {
		s.aggregate = false
		s.focusedPath = d.result.Entries[d.visible[s.row]].Path
	}
	if list.Submitted() {
		if e, ok := d.focusedSpaceEntry(); ok && e.Directory {
			a.openSpace(e.Path)
		}
	}
}

func (a *app) spaceMap(c *native.Context, d *pageData) {
	s, p := &d.space, a.palette
	native.Box(c).Fill().MinWidth(0).MinHeight(0).Clip().Role(native.RoleListBox).Label(i18n.T("space_map")).
		FocusGroup(native.Horizontal | native.Vertical).Children(func() {
		if len(s.tiles) == 0 {
			label := "暂无已计量容量"
			if len(d.visible) == 0 {
				label = "没有匹配项目"
			}
			native.Column(c).Fill().Center().Gap(8).Children(func() {
				a.icon(c, "space", 24, p.muted)
				native.Text(c, i18n.Text(label)).FontSize(12).TextColor(p.muted)
			})
			return
		}
		for _, tile := range s.tiles {
			title, path, label := fmt.Sprintf("其他 %d 项", len(s.others)), "", "空间图 小项汇总"
			selected := s.aggregate
			if tile.entry >= 0 {
				e := d.result.Entries[tile.entry]
				title, path, label = e.Name, e.Path, "空间图 "+e.Name
				selected = !s.aggregate && s.focusedPath == path
			} else if !selected && s.row >= 0 && s.row < len(d.visible) {
				selected = slices.Contains(s.others, d.visible[s.row])
			}
			size := system.Bytes(tile.bytes)
			if tile.partial {
				size += " +"
			}
			detail := title + " · " + size
			if path != "" {
				detail = path + "\n" + size
			} else {
				detail += "\n小项合并展示，点击定位目录列表"
			}
			if tile.partial {
				detail += "\n部分计量，实际大小可能更大"
			}
			// Percentage positions use the current layout, so resizing needs no
			// measurement frame or reallocation of the map's geometry.
			gap := float32(2)
			if tile.rect.W < .015 || tile.rect.H < .015 {
				gap = 0 // a gap must not consume the entire area of a small tail
			}
			native.Box(c.Key(spaceTileKey{path: path, aggregate: tile.entry < 0})).Absolute().LeftPercent(tile.rect.X * 100).TopPercent(tile.rect.Y * 100).
				WidthPercent(tile.rect.W * 100).HeightPercent(tile.rect.H * 100).MinWidth(0).MinHeight(0).Padding(gap).Children(func() {
				color := spaceTileColor(p, path)
				b := native.ButtonBase(c).Fill().MinWidth(0).MinHeight(0).Padding(0).Radius(3).Clip().Role(native.RoleListItem).RoleDescription(i18n.T("usage_tiles")).Label(i18n.Text(label)).Tooltip(i18n.Text(detail)).
					AccessSelected(selected).Disabled(a.busy).Background(color).Border(0, native.Transparent).Transition(colorTransition)
				if selected {
					b.Border(2, p.accent)
				} else if b.Hovered() {
					b.Background(color.Mix(p.tint, .3)).BorderColor(p.accent)
				}
				b.Draw(func(painter *native.Painter, r native.Rect) {
					if r.W < 96 || r.H < 42 {
						return // full names remain in the accessible label and tooltip
					}
					painter.Clip(native.Rect{X: r.X + 10, Y: r.Y + 10, W: max(0, r.W-20), H: max(0, r.H-20)}, 0, func() {
						painter.Text(r.X+10, r.Y+10, title, 12, p.text)
						if r.H >= 62 {
							painter.Text(r.X+10, r.Y+30, size, 11, p.muted)
						}
					})
				})
				if b.Clicked() {
					if tile.entry >= 0 {
						d.focusSpaceEntry(tile.entry)
					} else {
						s.aggregate, s.focusedPath = true, ""
						d.list.ScrollTo(slices.Index(d.visible, s.others[0]), native.Start)
					}
					// Synchronize previously drawn sibling highlights once.
					c.AnimationFrame()
				}
				if b.DoubleClicked() && tile.entry >= 0 {
					if e := d.result.Entries[tile.entry]; e.Directory {
						a.openSpace(e.Path)
					}
				}
			})
		}
	})
}

func spaceTileColor(p palette, path string) native.Color {
	h := fnv.New32a()
	_, _ = h.Write([]byte(path))
	// The map uses a quiet categorical palette. Teal is reserved for the
	// selected outline rather than tinting every file with the action color.
	colors := []native.Color{native.Hex("#e2e5e8"), native.Hex("#e9e4dc"), native.Hex("#dfe9e3"), native.Hex("#e8e2ec"), native.Hex("#dfe7ee"), native.Hex("#eee1dc"), native.Hex("#e8eadb")}
	if p.card.R < 128 {
		colors = []native.Color{native.Hex("#363b42"), native.Hex("#423e37"), native.Hex("#33433e"), native.Hex("#413a47"), native.Hex("#323f4a"), native.Hex("#483a35"), native.Hex("#3d4232")}
	}
	return colors[h.Sum32()%uint32(len(colors))]
}

func (a *app) spaceDetail(c *native.Context, d *pageData) {
	p := a.palette
	e, ok := d.focusedSpaceEntry()
	height := float32(118)
	if ok && e.Note != "" {
		height += 28
	}
	native.Column(c).FillWidth().Height(height).Shrink(0).Padding(12, 0, 12, 16).Gap(7).BorderWidth(1, 0, 0, 0).BorderColor(p.border).Children(func() {
		if !ok {
			label, hint := "选择项目查看详情", "单击图块定位 · 双击目录打开"
			if d.space.aggregate {
				label = fmt.Sprintf("其他 %d 项", len(d.space.others))
				hint = "小项已合并，可在左侧列表逐项查看"
			}
			native.Text(c, i18n.Text(label)).FontSize(12).TextColor(p.muted)
			native.Text(c, i18n.Text(hint)).FontSize(10).TextColor(p.muted)
			return
		}
		native.Row(c).FillWidth().Gap(10).AlignItems(native.Center).Children(func() {
			native.Text(c, i18n.Text(spaceAllocation(e))).Grow(1).MinWidth(0).FontSize(12).Bold().MaxLines(1).Tooltip(i18n.T("logical_size_sums_file_lengths_allocated_usage_uses_512_byte_blo"))
		})
		native.Text(c, displayPath(e.Path, a.home)).FillWidth().MinWidth(0).FontSize(11).TextColor(p.muted).MaxLines(2).Tooltip(i18n.Text(e.Path + "\n" + e.Note))
		if e.Note != "" {
			native.Text(c, i18n.Text(e.Note)).FillWidth().MinWidth(0).FontSize(11).TextColor(p.muted).MaxLines(2).Tooltip(i18n.Text(e.Note))
		}
		native.Row(c).FillWidth().Gap(8).Children(func() {
			if e.Directory {
				if native.Button(c, i18n.T("open")).Label(i18n.T("open_selected_folder")).Height(27).FontSize(11).Disabled(a.busy).Clicked() {
					a.openSpace(e.Path)
				}
			}
			if native.Button(c, i18n.T("show_in_finder")).Height(27).FontSize(11).Disabled(a.busy).Clicked() {
				mygo.Shell.ShowItemInFolder(e.Path)
			}
		})
	})
}
