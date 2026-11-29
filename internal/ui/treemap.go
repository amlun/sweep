package ui

import (
	"math"
	"slices"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/scan"

	native "github.com/egoist/mygo/ui"
)

const spaceTileLimit = 48

type spaceTile struct {
	entry   int // -1 is the combined small-item tile, never a filesystem path
	bytes   int64
	weight  float64
	partial bool
	rect    native.Rect // proportions of the map's content area
}

type spaceReview struct {
	dirty       bool
	tiles       []spaceTile
	others      []int
	row         int
	focusedPath string
	aggregate   bool
	bytes       int64
	weight      float64
	withoutArea int
	headline    string
	insight     string
}

func addSpaceBytes(total, size int64) int64 {
	if size > math.MaxInt64-total {
		return math.MaxInt64
	}
	return total + size
}

// prepareSpace only runs after results or filters change. It creates no
// filesystem work: the map and list share the same read-only measurement.
func (d *pageData) prepareSpace() {
	s := &d.space
	if !s.dirty && s.tiles != nil {
		return
	}
	s.dirty = false
	s.tiles = make([]spaceTile, 0, spaceTileLimit)
	s.others = nil
	s.bytes, s.weight, s.withoutArea = 0, 0, 0
	s.row = -1
	indices := make([]int, 0, len(d.visible))
	for row, i := range d.visible {
		e := &d.result.Entries[i]
		if e.Path == s.focusedPath {
			s.row = row
		}
		if e.Size <= 0 || e.State == scan.Unavailable {
			s.withoutArea++
			continue
		}
		indices = append(indices, i)
		s.bytes = addSpaceBytes(s.bytes, e.Size)
		s.weight += float64(e.Size)
	}
	if s.row < 0 {
		s.focusedPath = ""
	}
	slices.SortFunc(indices, func(i, j int) int {
		a, b := &d.result.Entries[i], &d.result.Entries[j]
		if a.Size > b.Size {
			return -1
		}
		if a.Size < b.Size {
			return 1
		}
		return strings.Compare(a.Path, b.Path)
	})
	var other spaceTile
	other.entry = -1
	for position, i := range indices {
		e := &d.result.Entries[i]
		if len(s.tiles) >= spaceTileLimit-1 || float64(e.Size)/s.weight < .003 {
			// Remaining entries form a sorted suffix. Keep that view instead
			// of allocating another growing slice of the same indices.
			if len(s.others) == 0 {
				s.others = indices[position:]
			}
			other.bytes = addSpaceBytes(other.bytes, e.Size)
			other.weight += float64(e.Size)
			other.partial = other.partial || e.State == scan.Partial
			continue
		}
		s.tiles = append(s.tiles, spaceTile{entry: i, bytes: e.Size, weight: float64(e.Size), partial: e.State == scan.Partial})
	}
	if len(s.others) > 0 {
		s.tiles = append(s.tiles, other)
	} else {
		s.aggregate = false
	}
	layoutSpaceTiles(s.tiles, native.Rect{W: 1, H: 1})
	s.headline, s.insight = d.spaceText(time.Now())
}

// layoutSpaceTiles independently bisects weighted content. Each split uses
// the longer side and the closest balanced prefix. No byte sums use int64,
// so large logical measurements cannot overflow the geometry.
func layoutSpaceTiles(tiles []spaceTile, rect native.Rect) {
	if len(tiles) == 0 {
		return
	}
	if len(tiles) == 1 {
		tiles[0].rect = rect
		return
	}
	var total float64
	for _, tile := range tiles {
		total += tile.weight
	}
	if total <= 0 {
		return
	}
	split, prefix, distance := 1, tiles[0].weight, math.Inf(1)
	var sum float64
	for i := 1; i < len(tiles); i++ {
		sum += tiles[i-1].weight
		if diff := math.Abs(total/2 - sum); diff < distance {
			split, prefix, distance = i, sum, diff
		}
	}
	first, second := rect, rect
	ratio := float32(prefix / total)
	if rect.W >= rect.H {
		first.W = rect.W * ratio
		second.X += first.W
		second.W -= first.W
	} else {
		first.H = rect.H * ratio
		second.Y += first.H
		second.H -= first.H
	}
	layoutSpaceTiles(tiles[:split], first)
	layoutSpaceTiles(tiles[split:], second)
}

func (d *pageData) focusSpaceEntry(i int) {
	d.space.aggregate = false
	d.space.focusedPath = d.result.Entries[i].Path
	d.space.row = slices.Index(d.visible, i)
	d.list.Selected = &d.space.row
	d.list.Choose(d.space.row)
	d.list.ScrollIntoView(d.space.row)
}

func (d *pageData) focusedSpaceEntry() (scan.Entry, bool) {
	s := &d.space
	if !s.aggregate && s.row >= 0 && s.row < len(d.visible) {
		e := d.result.Entries[d.visible[s.row]]
		if e.Path == s.focusedPath {
			return e, true
		}
	}
	return scan.Entry{}, false
}
