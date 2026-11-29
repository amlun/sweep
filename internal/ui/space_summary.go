package ui

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/amlun/sweep/internal/scan"
	"github.com/amlun/sweep/internal/system"
)

type spaceBucket struct {
	Label string
	Count int
	Bytes int64
}

func spaceKind(e scan.Entry) string {
	if e.Directory {
		return "文件夹"
	}
	switch strings.ToLower(filepath.Ext(e.Name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".heic", ".webp", ".tif", ".tiff":
		return "图片"
	case ".mov", ".mp4", ".m4v", ".mkv":
		return "视频"
	case ".mp3", ".m4a", ".aac", ".wav", ".aiff":
		return "音频"
	case ".dmg", ".pkg", ".zip", ".gz", ".tgz", ".tar", ".iso", ".xip":
		return "安装包"
	case ".pdf", ".txt", ".md", ".doc", ".docx", ".pages", ".rtf":
		return "文档"
	default:
		return "其他"
	}
}

func spaceBuckets(entries []scan.Entry, visible []int, now time.Time) (kinds, ages []spaceBucket) {
	kindOrder := []string{"文件夹", "图片", "视频", "音频", "安装包", "文档", "其他"}
	ageOrder := []string{"30 天内", "一年内", "一年以上"}
	kindCount := map[string]*spaceBucket{}
	ageCount := map[string]*spaceBucket{}
	for _, label := range kindOrder {
		item := spaceBucket{Label: label}
		kindCount[label] = &item
	}
	for _, label := range ageOrder {
		item := spaceBucket{Label: label}
		ageCount[label] = &item
	}
	recent, year := now.AddDate(0, 0, -30), now.AddDate(-1, 0, 0)
	for _, i := range visible {
		e := &entries[i]
		if e.State == scan.Unavailable {
			continue
		}
		kind := kindCount[spaceKind(*e)]
		kind.Count++
		kind.Bytes = addSpaceBytes(kind.Bytes, e.Size)
		if e.Modified.IsZero() {
			continue
		}
		age := e.Modified
		label := "一年以上"
		if !age.Before(recent) {
			label = "30 天内"
		} else if !age.Before(year) {
			label = "一年内"
		}
		item := ageCount[label]
		item.Count++
		item.Bytes = addSpaceBytes(item.Bytes, e.Size)
	}
	for _, label := range kindOrder {
		if kindCount[label].Count > 0 {
			kinds = append(kinds, *kindCount[label])
		}
	}
	for _, label := range ageOrder {
		if ageCount[label].Count > 0 {
			ages = append(ages, *ageCount[label])
		}
	}
	return kinds, ages
}

func spaceHeadline(logical, allocated int64, known, partial bool) string {
	line := "逻辑 " + system.Bytes(logical)
	if known {
		line += " · 占用 " + system.Bytes(allocated)
	}
	if partial {
		line += " +"
	}
	return line
}

func visibleLogical(entries []scan.Entry, visible []int) (int64, bool) {
	var total int64
	partial := false
	for _, i := range visible {
		e := &entries[i]
		if e.State == scan.Unavailable {
			continue
		}
		total = addSpaceBytes(total, e.Size)
		partial = partial || e.State == scan.Partial
	}
	return total, partial
}

func joinBuckets(items []spaceBucket, limit int) string {
	if len(items) == 0 {
		return ""
	}
	if limit > len(items) {
		limit = len(items)
	}
	parts := make([]string, 0, limit)
	for _, item := range items[:limit] {
		parts = append(parts, item.Label+" "+system.Bytes(item.Bytes))
	}
	return strings.Join(parts, " · ")
}
