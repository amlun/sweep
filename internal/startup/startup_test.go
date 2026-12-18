package startup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func fixture(t *testing.T, home, name, body string) string {
	t.Helper()
	p := filepath.Join(home, "Library/LaunchAgents", name+".plist")
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`<plist><dict>`+body+`</dict></plist>`), 0600); err != nil {
		t.Fatal(err)
	}
	return p
}
func TestResolution(t *testing.T) {
	home := tempDir(t)
	app := filepath.Join(home, "Editor.app")
	exe := filepath.Join(app, "Contents/MacOS/editor")
	if err := os.MkdirAll(filepath.Dir(exe), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, nil, 0600); err != nil {
		t.Fatal(err)
	}
	index := map[string]string{"com.example.editor": app}
	for _, tc := range []struct {
		name string
		c    config
		want string
	}{
		{"program", config{Program: exe}, app}, {"arguments", config{Arguments: []string{exe, "--helper"}}, app}, {"bundle", config{BundleProgram: exe}, app},
		{"associated", config{IDs: []string{"com.example.editor"}}, app}, {"helper", config{Label: "com.example.editor.helper"}, app}, {"filename", config{}, app}, {"unresolved", config{Program: "relative"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "unknown.plist"
			if tc.name == "filename" {
				name = "com.example.editor.helper.plist"
			}
			if got := Resolve(tc.c, name, index); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
	link := filepath.Join(app, "Contents/MacOS/link")
	if err := os.Symlink(exe, link); err != nil {
		t.Fatal(err)
	}
	if got := Resolve(config{Program: link}, "x", nil); got != "" {
		t.Fatal("followed executable symlink")
	}
}
func TestSafetyAndPlist(t *testing.T) {
	home := tempDir(t)
	p := fixture(t, home, "com.example.job", `<key>Label</key><string>com.example.real</string><key>RunAtLoad</key><false/>`)
	c, user, err := read(context.Background(), home, p)
	if err != nil || !user || c.Label != "com.example.real" {
		t.Fatalf("%+v %v %v", c, user, err)
	}
	for _, path := range []string{filepath.Join(home, "outside.plist"), p + "/../x.plist"} {
		if _, err := Validate(home, path); err == nil {
			t.Fatal("accepted outside path")
		}
	}
	link := filepath.Join(filepath.Dir(p), "link.plist")
	if err := os.Symlink(p, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Validate(home, link); err == nil {
		t.Fatal("accepted symlink")
	}
	redirected := tempDir(t)
	if err := os.MkdirAll(filepath.Join(redirected, "Library"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(p), filepath.Join(redirected, "Library/LaunchAgents")); err != nil {
		t.Fatal(err)
	}
	if _, err := Validate(redirected, filepath.Join(redirected, "Library/LaunchAgents", filepath.Base(p))); err == nil {
		t.Fatal("accepted redirected root")
	}
	missing := fixture(t, home, "safe.job", "")
	c, _, err = read(context.Background(), home, missing)
	if err != nil || c.Label != "safe.job" {
		t.Fatal(c, err)
	}
	for _, body := range []string{`<key>Label</key><string>bad/job</string>`, `<key>Label</key><array/>`, `<key>Label</key><string>one</string><key>Label</key><string>two</string>`} {
		bad := fixture(t, home, "bad", body)
		if _, _, err := read(context.Background(), home, bad); err == nil {
			t.Fatal("accepted malformed label")
		}
	}
}
func TestOverridesAndToggle(t *testing.T) {
	home := tempDir(t)
	p := fixture(t, home, "com.example.job", `<key>Label</key><string>com.example.job</string><key>Disabled</key><true/>`)
	old := launchctl
	t.Cleanup(func() { launchctl = old })
	var calls [][]string
	disabled := true
	fail := false
	launchctl = func(ctx context.Context, args ...string) ([]byte, error) {
		calls = append(calls, args)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		switch args[0] {
		case "print-disabled":
			value := "false"
			if disabled {
				value = "true"
			}
			return []byte("disabled services = {\n\"com.example.job\" => " + value + "\n}"), nil
		case "enable":
			if fail {
				return nil, errors.New("denied")
			}
			disabled = false
		case "disable":
			disabled = true
		}
		return nil, nil
	}
	item := Inspect(context.Background(), home, []string{p}, nil)[p]
	if !item.Known || item.Enabled || !item.Mutable {
		t.Fatal(item)
	}
	if err := Set(context.Background(), home, p, item.Label, true); err != nil {
		t.Fatal(err)
	}
	if !Inspect(context.Background(), home, []string{p}, nil)[p].Enabled {
		t.Fatal("not enabled")
	}
	calls = nil
	if err := Set(context.Background(), home, p, item.Label, false); err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, c := range calls {
		actions = append(actions, c[0])
		if !strings.HasPrefix(c[1], "gui/") {
			t.Fatal(c)
		}
	}
	if !reflect.DeepEqual(actions, []string{"disable", "print", "bootout"}) {
		t.Fatal(calls)
	}
	fail = true
	if err := Set(context.Background(), home, p, item.Label, true); err == nil {
		t.Fatal("failure hidden")
	}
	if Inspect(context.Background(), home, []string{p}, nil)[p].Enabled {
		t.Fatal("failure changed state")
	}
	calls = nil
	if err := Set(context.Background(), home, p, "other.label", true); err == nil || len(calls) > 0 {
		t.Fatal("changed label accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Set(ctx, home, p, item.Label, true); err == nil {
		t.Fatal("canceled mutation accepted")
	}
	if domain("/Library/LaunchAgents/a.plist") != domain(p) || domain("/Library/LaunchDaemons/a.plist") != "system" {
		t.Fatal("wrong domains")
	}
	launchctl = func(context.Context, ...string) ([]byte, error) { return nil, errors.New("unavailable") }
	if Inspect(context.Background(), home, []string{p}, nil)[p].Known {
		t.Fatal("invented state")
	}
}
func TestParseDisabled(t *testing.T) {
	for _, s := range []string{
		"", "garbage", "login item associations = {\n}",
		"disabled services = {", "disabled services = {\n\"job\" => enabled",
		"disabled services = {\nunknown\n}",
		"disabled services = {\n\"job\" => unknown\n}",
		"disabled services = {\njob => disabled\n}",
		"disabled services = {\n\"job\" = enabled\n}",
		"disabled services = {\n\"job\" => false\n\"job\" => true\n}",
		"disabled services = {\n\"job\" => enabled\n\"job\" => disabled\n}",
	} {
		if m, err := parseDisabled(s); err == nil || m != nil {
			t.Fatalf("accepted %q", s)
		}
	}
	for _, tc := range []struct {
		name, output string
		want         map[string]bool
	}{
		{"keywords", "disabled services = {\n\t\"one\"=> disabled\n\t\"two\"  =>\tenabled\n}", map[string]bool{"one": true, "two": false}},
		{"booleans", "disabled services = {\n \"one\" => true\n \"two\" => false\n}", map[string]bool{"one": true, "two": false}},
		{"keywords with associations", "disabled services = {\n\t\"job\" => enabled\n}\nlogin item associations = {\n\t\"job\" => \"com.example.app\"\n}", map[string]bool{"job": false}},
		{"booleans with associations", "disabled services = {\n\t\"job\" => true\n}\nlogin item associations = {\n\t\"job\" => \"com.example.app\"\n}", map[string]bool{"job": true}},
		{"empty", "disabled services = {\n}", map[string]bool{}},
		{"malformed later section", "disabled services = {\n\"job\" => disabled\n}\nlogin item associations = {\nunknown", map[string]bool{"job": true}},
		{"CRLF", "disabled services = {\r\n\t\"job\" => enabled\r\n}\r\n", map[string]bool{"job": false}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, err := parseDisabled(tc.output)
			if err != nil || !reflect.DeepEqual(m, tc.want) {
				t.Fatal(m, err)
			}
		})
	}
}

func TestInspectDomainOutput(t *testing.T) {
	home := tempDir(t)
	p := fixture(t, home, "com.example.job", `<key>Disabled</key><true/>`)
	old := launchctl
	t.Cleanup(func() { launchctl = old })
	for _, tc := range []struct {
		name, output   string
		known, enabled bool
	}{
		{"enabled keyword", "disabled services = {\n\"com.example.job\" => enabled\n}\nlogin item associations = {\n\"com.example.job\" => \"com.example.app\"\n}", true, true},
		{"disabled keyword", "disabled services = {\n\"com.example.job\" => disabled\n}\nlogin item associations = {\n\"com.example.job\" => \"com.example.app\"\n}", true, false},
		{"malformed block", "disabled services = {\n\"com.example.job\" => enabled\nunknown\n}", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			launchctl = func(_ context.Context, args ...string) ([]byte, error) {
				if !reflect.DeepEqual(args, []string{"print-disabled", domain(p)}) {
					t.Fatal(args)
				}
				return []byte(tc.output), nil
			}
			item := Inspect(context.Background(), home, []string{p}, nil)[p]
			if item.Known != tc.known || item.Enabled != tc.enabled {
				t.Fatal(item)
			}
		})
	}
}

func TestInspectReportKeepsReadAndLaunchdErrors(t *testing.T) {
	home := tempDir(t)
	bad := fixture(t, home, "bad", `<key>Label</key><string>bad/job</string>`)
	good := fixture(t, home, "com.example.job", `<key>Label</key><string>com.example.job</string>`)
	broken := filepath.Join(home, "Library/LaunchAgents/broken.plist")
	if err := os.WriteFile(broken, []byte("not a plist token=secret"), 0600); err != nil {
		t.Fatal(err)
	}
	old := launchctl
	t.Cleanup(func() { launchctl = old })
	launchctl = func(context.Context, ...string) ([]byte, error) {
		return nil, errors.New("launchctl denied")
	}
	items, problems := InspectReport(context.Background(), home, []string{bad, broken, good}, nil)
	if _, ok := items[bad]; ok || items[good].Known {
		t.Fatalf("items = %+v", items)
	}
	got := map[string]string{}
	for _, problem := range problems {
		got[problem.Path] = problem.Err
	}
	if got[bad] != "启动项 Label 无效" {
		t.Fatalf("label error = %q", got[bad])
	}
	if got[broken] != "启动配置格式无效" {
		t.Fatalf("format error = %q", got[broken])
	}
	if !strings.Contains(got[domain(good)], "launchctl denied") {
		t.Fatalf("problems = %+v", problems)
	}
	for _, problem := range problems {
		if strings.Contains(problem.Err, "not a plist") || strings.Contains(problem.Err, "bad/job") {
			t.Fatalf("problem copied file contents: %+v", problem)
		}
	}
}

func TestSetRefusesNonUserAgents(t *testing.T) {
	home := tempDir(t)
	old := launchctl
	t.Cleanup(func() { launchctl = old })
	launchctl = func(context.Context, ...string) ([]byte, error) {
		t.Fatal("launchctl must not run for refused paths")
		return nil, nil
	}
	for _, path := range []string{
		filepath.Join(home, "Documents", "com.example.plist"),
		filepath.Join(home, "Library/LaunchAgents", "escape", "com.example.plist"),
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`<plist><dict><key>Label</key><string>com.example</string></dict></plist>`), 0600); err != nil {
			t.Fatal(err)
		}
		if err := Set(context.Background(), home, path, "com.example", true); err == nil {
			t.Fatalf("accepted %s", path)
		}
	}
}
