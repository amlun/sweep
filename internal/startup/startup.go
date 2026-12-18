// Package startup reads launchd configurations and manages user GUI overrides.
package startup

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

const maxBytes = 1 << 20

var launchctl = command

type Item struct {
	Label, AppPath          string
	Known, Enabled, Mutable bool
}

// Problem is a read or launchd failure for one launch item. Err is a short
// cause and does not include the plist body.
type Problem struct {
	Path string
	Err  string
}
type config struct {
	Label, Program, BundleProgram string
	Arguments, IDs                []string
	Disabled                      bool
}
type node struct {
	XMLName  xml.Name
	Text     string `xml:",chardata"`
	Children []node `xml:",any"`
}

var validLabel = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,239}$`)

// Validate permits only direct regular plist children of the scan's three roots.
// Reject every symlink component, including redirected Library/LaunchAgents roots.
func Validate(home, path string) (bool, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Ext(path) != ".plist" {
		return false, errors.New("启动配置路径无效")
	}
	dir := filepath.Dir(path)
	user := dir == filepath.Join(home, "Library/LaunchAgents")
	if !user && dir != "/Library/LaunchAgents" && dir != "/Library/LaunchDaemons" {
		return false, errors.New("启动配置不在允许目录")
	}
	if err := noLinks(path); err != nil {
		return false, err
	}
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return false, errors.New("启动配置必须是普通文件")
	}
	return user, nil
}
func noLinks(path string) error {
	for p := path; p != "/" && p != "."; p = filepath.Dir(p) {
		fi, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return errors.New("启动配置或应用路径包含符号链接")
		}
	}
	return nil
}
func read(ctx context.Context, home, path string) (config, bool, error) {
	user, err := Validate(home, path)
	if err != nil {
		return config{}, false, err
	}
	before, err := os.Lstat(path)
	if err != nil {
		return config{}, false, err
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return config{}, false, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || !os.SameFile(before, fi) {
		return config{}, false, errors.New("启动配置已变化")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return config{}, false, err
	}
	if len(data) > maxBytes {
		return config{}, false, errors.New("启动配置过大")
	}
	if bytes.HasPrefix(data, []byte("bplist")) {
		data, err = convert(ctx, data)
		if err != nil {
			return config{}, false, err
		}
	}
	c, err := parse(data)
	if err != nil {
		return config{}, false, err
	}
	if c.Label == "" {
		c.Label = strings.TrimSuffix(filepath.Base(path), ".plist")
	}
	if !validLabel.MatchString(c.Label) {
		return config{}, false, errors.New("启动项 Label 无效")
	}
	return c, user, nil
}
func parse(data []byte) (config, error) {
	var root node
	if err := xml.Unmarshal(data, &root); err != nil {
		return config{}, errors.New("启动配置格式无效")
	}
	if root.XMLName.Local != "plist" || len(root.Children) != 1 || root.Children[0].XMLName.Local != "dict" {
		return config{}, errors.New("启动配置格式无效")
	}
	c := config{}
	nodes := root.Children[0].Children
	seen := map[string]bool{}
	for i := 0; i < len(nodes); i += 2 {
		if i+1 >= len(nodes) || nodes[i].XMLName.Local != "key" {
			return c, errors.New("启动配置键无效")
		}
		k, v := nodes[i].Text, nodes[i+1]
		if seen[k] {
			return c, errors.New("启动配置键重复")
		}
		seen[k] = true
		switch k {
		case "Label", "Program", "BundleProgram":
			if v.XMLName.Local != "string" {
				return c, errors.New("启动配置字段无效")
			}
			switch k {
			case "Label":
				if v.Text == "" {
					return c, errors.New("Label 不能为空")
				}
				c.Label = v.Text
			case "Program":
				c.Program = v.Text
			case "BundleProgram":
				c.BundleProgram = v.Text
			}
		case "ProgramArguments", "AssociatedBundleIdentifiers":
			var values []string
			if k == "AssociatedBundleIdentifiers" && v.XMLName.Local == "string" {
				values = []string{v.Text}
			} else {
				if v.XMLName.Local != "array" {
					return c, errors.New("启动配置数组无效")
				}
				for _, n := range v.Children {
					if n.XMLName.Local != "string" {
						return c, errors.New("启动配置数组字段无效")
					}
					values = append(values, n.Text)
				}
			}
			if k == "ProgramArguments" {
				c.Arguments = values
			} else {
				c.IDs = values
			}
		case "Disabled":
			if v.XMLName.Local != "true" && v.XMLName.Local != "false" {
				return c, errors.New("Disabled 字段无效")
			}
			c.Disabled = v.XMLName.Local == "true"
		}
	}
	return c, nil
}

// Resolve prefers Program, argv[0], BundleProgram, associated IDs, then the
// longest installed bundle ID matching Label/filename (helpers keep their owner).
// Paths are absolute, existing and symlink-free; no executable is ever run.
func Resolve(c config, path string, installed map[string]string) string {
	paths := []string{c.Program}
	if len(c.Arguments) > 0 {
		paths = append(paths, c.Arguments[0])
	}
	paths = append(paths, c.BundleProgram)
	for _, p := range paths {
		if app := appBundle(p); app != "" {
			return app
		}
	}
	for _, id := range c.IDs {
		if p := installed[strings.ToLower(id)]; appBundle(p) != "" {
			return p
		}
	}
	for _, label := range []string{c.Label, strings.TrimSuffix(filepath.Base(path), ".plist")} {
		best, p := "", ""
		for id, app := range installed {
			l := strings.ToLower(label)
			if (l == id || strings.HasPrefix(l, id+".")) && len(id) > len(best) && appBundle(app) != "" {
				best, p = id, app
			}
		}
		if p != "" {
			return p
		}
	}
	return ""
}
func appBundle(path string) string {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || noLinks(path) != nil {
		return ""
	}
	// Use the outer owning app rather than an embedded helper app.
	parts := strings.Split(path, string(filepath.Separator))
	p := "/"
	for _, part := range parts {
		p = filepath.Join(p, part)
		if strings.EqualFold(filepath.Ext(part), ".app") {
			if fi, err := os.Lstat(p); err == nil && fi.IsDir() {
				return p
			}
			return ""
		}
	}
	return ""
}

func domain(path string) string {
	if filepath.Dir(path) == "/Library/LaunchDaemons" {
		return "system"
	}
	return "gui/" + strconv.Itoa(os.Getuid())
}

// Inspect reads each domain once. Missing overrides use the plist Disabled
// default (never RunAtLoad); failed/invalid domain output stays undetermined.
func Inspect(ctx context.Context, home string, paths []string, installed map[string]string) map[string]Item {
	items, _ := InspectReport(ctx, home, paths, installed)
	return items
}

// InspectReport returns the same items as Inspect and the read or launchd
// failures that Inspect used to drop. A canceled context adds no problems.
func InspectReport(ctx context.Context, home string, paths []string, installed map[string]string) (map[string]Item, []Problem) {
	out := make(map[string]Item, len(paths))
	var problems []Problem
	states := map[string]map[string]bool{}
	tried := map[string]bool{}
	for _, p := range paths {
		if ctx.Err() != nil {
			break
		}
		c, user, err := read(ctx, home, p)
		if err != nil {
			problems = append(problems, Problem{Path: p, Err: startupCause(err)})
			continue
		}
		d := domain(p)
		if !tried[d] {
			tried[d] = true
			data, e := launchctl(ctx, "print-disabled", d)
			if e != nil {
				if ctx.Err() == nil {
					problems = append(problems, Problem{Path: d, Err: startupCause(e)})
				}
			} else if parsed, perr := parseDisabled(string(data)); perr != nil {
				problems = append(problems, Problem{Path: d, Err: startupCause(perr)})
			} else {
				states[d] = parsed
			}
		}
		item := Item{Label: c.Label, AppPath: Resolve(c, p, installed), Mutable: user}
		if overrides := states[d]; overrides != nil {
			disabled, ok := overrides[c.Label]
			if !ok {
				disabled = c.Disabled
			}
			item.Known = true
			item.Enabled = !disabled
		}
		out[p] = item
	}
	return out, problems
}

func startupCause(err error) string {
	var syntax *xml.SyntaxError
	if errors.As(err, &syntax) {
		return "launch item format is invalid"
	}
	return err.Error()
}

var overrideLine = regexp.MustCompile(`^"([A-Za-z0-9_.-]+)"\s*=>\s*(disabled|enabled|true|false)$`)

func parseDisabled(s string) (map[string]bool, error) {
	out := map[string]bool{}
	inBlock := false
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if !inBlock {
			if line == "disabled services = {" {
				inBlock = true
			}
			continue
		}
		if line == "}" {
			return out, nil
		}
		if line == "" {
			continue
		}
		m := overrideLine.FindStringSubmatch(line)
		if m == nil {
			return nil, errors.New("launchd 状态条目无效")
		}
		if _, ok := out[m[1]]; ok {
			return nil, errors.New("launchd 状态重复")
		}
		out[m[1]] = m[2] == "disabled" || m[2] == "true"
	}
	return nil, errors.New("launchd 状态格式无效")
}

// Set changes only the persistent override. Enabling does not launch/restart a
// job. Disabling also boots out a loaded job, without rewriting its plist.
func Set(ctx context.Context, home, path, label string, on bool) error {
	c, user, err := read(ctx, home, path)
	if err != nil {
		return err
	}
	if !user {
		return errors.New("系统启动项请在系统设置中管理")
	}
	if c.Label != label {
		return errors.New("启动配置已变化，请重新扫描")
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	action := "disable"
	if on {
		action = "enable"
	}
	target := domain(path) + "/" + label
	if _, err = launchctl(ctx, action, target); err != nil {
		return err
	}
	if !on {
		if _, err = launchctl(ctx, "print", target); err == nil {
			_, err = launchctl(ctx, "bootout", target)
			return err
		}
	}
	return nil
}
