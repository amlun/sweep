// Package apps manages display indexes and reviewable macOS uninstall plans.
package apps

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/amlun/sweep/internal/scan"
)

const (
	maxPlistBytes   = 4 << 20
	metadataWorkers = 4
)

type metadata struct{ ID, Name, Version string }

// Enrich adds names and identifiers from each application's own Info.plist.
func Enrich(ctx context.Context, entries []scan.Entry) {
	if len(entries) == 0 || ctx.Err() != nil {
		return
	}
	var cursor atomic.Int64
	var wg sync.WaitGroup
	workers := min(metadataWorkers, len(entries))
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for {
				i := int(cursor.Add(1) - 1)
				if i >= len(entries) || ctx.Err() != nil {
					return
				}
				m, err := readMetadata(ctx, entries[i].Path)
				entries[i].Name = strings.TrimSuffix(entries[i].Name, ".app")
				if err != nil {
					continue
				}
				entries[i].BundleID = m.ID
				entries[i].Version = m.Version
				if m.Name != "" {
					entries[i].Name = m.Name
				}
			}
		}()
	}
	wg.Wait()
}

func readMetadata(ctx context.Context, bundle string) (metadata, error) {
	contents := filepath.Join(bundle, "Contents")
	cfi, err := os.Lstat(contents)
	if err != nil {
		return metadata{}, err
	}
	if cfi.Mode()&os.ModeSymlink != 0 || !cfi.IsDir() {
		return metadata{}, errors.New("linked or invalid Contents is not trusted")
	}
	path := filepath.Join(contents, "Info.plist")
	lfi, err := os.Lstat(path)
	if err != nil {
		return metadata{}, err
	}
	if !lfi.Mode().IsRegular() {
		return metadata{}, errors.New("Info.plist must be a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return metadata{}, err
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || !os.SameFile(lfi, fi) {
		f.Close()
		return metadata{}, errors.New("Info.plist must be a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPlistBytes+1))
	f.Close()
	if err != nil {
		return metadata{}, err
	}
	if len(data) > maxPlistBytes {
		return metadata{}, errors.New("Info.plist exceeds size limit")
	}
	if bytes.HasPrefix(data, []byte("bplist")) {
		data, err = decodeBinaryPlist(ctx, data)
		if err != nil {
			return metadata{}, err
		}
	}
	return parseMetadata(data)
}

func decodeBinaryPlist(ctx context.Context, data []byte) ([]byte, error) {
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(bounded, "/usr/bin/plutil", "-convert", "xml1", "-o", "-", "-")
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	cmd.Stdin = bytes.NewReader(data)
	output := &boundedBuffer{}
	cmd.Stdout = output
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}

type boundedBuffer struct{ bytes.Buffer }

func (b *boundedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > maxPlistBytes {
		return 0, errors.New("converted plist exceeds size limit")
	}
	return b.Buffer.Write(p)
}

func parseMetadata(data []byte) (metadata, error) {
	d := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	key := ""
	values := map[string]string{}
	for {
		t, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return metadata{}, err
		}
		switch t := t.(type) {
		case xml.StartElement:
			depth++
			if depth == 3 && t.Name.Local == "key" {
				if err = d.DecodeElement(&key, &t); err != nil {
					return metadata{}, err
				}
				depth--
			} else if depth == 3 {
				if t.Name.Local == "string" {
					var value string
					if err = d.DecodeElement(&value, &t); err != nil {
						return metadata{}, err
					}
					values[key] = strings.TrimSpace(value)
					depth--
				} else {
					if err = d.Skip(); err != nil {
						return metadata{}, err
					}
					depth--
				}
				key = ""
			}
		case xml.EndElement:
			depth--
		}
	}
	id := values["CFBundleIdentifier"]
	if !validID(id) {
		return metadata{}, errors.New("missing or invalid bundle identifier")
	}
	name := values["CFBundleDisplayName"]
	if name == "" {
		name = values["CFBundleName"]
	}
	version := values["CFBundleShortVersionString"]
	if version == "" {
		version = values["CFBundleVersion"]
	}
	return metadata{ID: id, Name: cleanLabel(name), Version: cleanLabel(version)}, nil
}

func cleanLabel(s string) string {
	out := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
	if len(out) > 160 {
		out = out[:160]
	}
	return string(out)
}

func validID(id string) bool {
	if len(id) < 3 || len(id) > 240 || !strings.Contains(id, ".") {
		return false
	}
	for _, part := range strings.Split(id, ".") {
		if part == "" {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}
