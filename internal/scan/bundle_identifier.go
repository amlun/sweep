package scan

import (
	"bytes"
	"container/list"
	"context"
	"encoding/xml"
	"io"
	"os"
	"strings"
	"sync"
)

// Cache metadata, never process liveness. Each lookup stats the plist anew;
// unchanged includes device, inode, size, mtime and mode.
const maxBundleIdentifiers = 2 * maxRunningBundles

type bundleIdentifierEntry struct {
	path string
	info os.FileInfo
	id   string
}

const maxBundlePlistBytes = 4 << 20

// Read ordinary XML in process. Binary, legacy and ambiguous plists retain the
// platform reader, including its acceptance behavior. Never read special files.
func readBundleIdentifierWithFallback(ctx context.Context, bundle string, fallback func(context.Context, string) (string, bool)) (string, bool) {
	if ctx.Err() != nil {
		return "", false
	}
	path := bundle + "/Contents/Info.plist"
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	f, err := os.Open(path)
	if err == nil {
		info, statErr := f.Stat()
		if statErr == nil && info.Mode().IsRegular() && info.Size() <= maxBundlePlistBytes {
			data, readErr := io.ReadAll(io.LimitReader(f, maxBundlePlistBytes+1))
			f.Close()
			if ctx.Err() != nil {
				return "", false
			}
			if readErr == nil && len(data) <= maxBundlePlistBytes {
				if id, ok := xmlBundleIdentifier(data); ok && ctx.Err() == nil {
					return id, true
				}
			}
		} else {
			f.Close()
		}
	}
	if ctx.Err() != nil {
		return "", false
	}
	return fallback(ctx, bundle)
}

func xmlBundleIdentifier(data []byte) (string, bool) {
	d := xml.NewDecoder(bytes.NewReader(data))
	depth, roots, dicts := 0, 0, 0
	key, id := "", ""
	wantValue, found := false, false
	for {
		token, err := d.Token()
		if err == io.EOF {
			return id, roots == 1 && depth == 0 && found && looksLikeBundleID(id)
		}
		if err != nil {
			return "", false
		}
		switch t := token.(type) {
		case xml.StartElement:
			depth++
			if t.Name.Space != "" {
				return "", false
			}
			switch depth {
			case 1:
				roots++
				if roots != 1 || t.Name.Local != "plist" {
					return "", false
				}
			case 2:
				dicts++
				if dicts != 1 || t.Name.Local != "dict" {
					return "", false
				}
			case 3:
				if !wantValue {
					var ok bool
					if t.Name.Local != "key" {
						return "", false
					}
					key, ok = bundleXMLText(d)
					if !ok {
						return "", false
					}
					wantValue = true
				} else {
					if key == "CFBundleIdentifier" {
						if found || t.Name.Local != "string" {
							return "", false
						}
						var ok bool
						id, ok = bundleXMLText(d)
						if !ok {
							return "", false
						}
						id, found = strings.TrimSpace(id), true
					} else if d.Skip() != nil {
						return "", false
					}
					wantValue = false
				}
				depth--
			}
		case xml.EndElement:
			if depth == 2 && wantValue {
				return "", false
			}
			depth--
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return "", false
			}
		}
	}
}

func bundleXMLText(d *xml.Decoder) (string, bool) {
	var text strings.Builder
	for {
		token, err := d.Token()
		if err != nil {
			return "", false
		}
		switch t := token.(type) {
		case xml.CharData:
			text.Write(t)
		case xml.Comment:
		case xml.EndElement:
			return text.String(), true
		default:
			return "", false
		}
	}
}

type bundleIdentifierCache struct {
	mu      sync.Mutex
	entries map[string]*list.Element
	recent  list.List
}

func (c *bundleIdentifierCache) get(ctx context.Context, bundle string, read func(context.Context, string) (string, bool)) (string, bool) {
	if ctx.Err() != nil {
		return "", false
	}
	path := bundle + "/Contents/Info.plist"
	info, err := os.Stat(path)
	c.mu.Lock()
	if entry := c.entries[path]; entry != nil {
		cached := entry.Value.(bundleIdentifierEntry)
		if err == nil && unchanged(cached.info, info) && ctx.Err() == nil {
			c.recent.MoveToFront(entry)
			c.mu.Unlock()
			return cached.id, true
		}
		delete(c.entries, path)
		c.recent.Remove(entry)
	}
	c.mu.Unlock()
	if err != nil || ctx.Err() != nil {
		return "", false
	}
	// Do not hold the cache lock across a subprocess: runningBundleIDs keeps
	// its four independent workers, even when several plists need refreshing.
	id, ok := read(ctx, bundle)
	if !ok || !looksLikeBundleID(id) || ctx.Err() != nil {
		return "", false
	}
	after, err := os.Stat(path)
	if err != nil || !unchanged(info, after) || ctx.Err() != nil {
		return "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]*list.Element)
	}
	if old := c.entries[path]; old != nil {
		c.recent.Remove(old)
	}
	c.entries[path] = c.recent.PushFront(bundleIdentifierEntry{path: path, info: after, id: id})
	if c.recent.Len() > maxBundleIdentifiers {
		old := c.recent.Back()
		delete(c.entries, old.Value.(bundleIdentifierEntry).path)
		c.recent.Remove(old)
	}
	return id, true
}
