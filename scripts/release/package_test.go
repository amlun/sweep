package main

import (
	"archive/zip"
	"context"
	"debug/macho"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// This opt-in test uses a synthetic app and disposable signing keys. It never
// launches Sweep, reads personal data, or uses a Developer ID or notary account.
func TestMygoReleasePackaging(t *testing.T) {
	if os.Getenv("SWEEP_PACKAGE_TEST") != "1" {
		t.Skip("set SWEEP_PACKAGE_TEST=1 to build temporary apps, DMGs and update archives")
	}
	if runtime.GOOS != "darwin" {
		t.Skip("DMG creation and ad-hoc signing require macOS")
	}
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	fixture := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum"} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fixture, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	main := "package main\nimport \"github.com/egoist/mygo\"\nfunc main() { _ = mygo.App.Version() }\n"
	if err := os.WriteFile(filepath.Join(fixture, "main.go"), []byte(main), 0644); err != nil {
		t.Fatal(err)
	}
	env, _ := testEnvironment(t)
	c, err := loadRelease(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	base := []byte(`{"name":"Sweep","slug":"sweep","identifier":"app.amlun.sweep.release-fixture","out":"build"}`)
	config, err := c.configure(base, filepath.Join(fixture, "unused-test.keychain-db"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fixture, "mygo.json"), config, 0644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "umask 022; exec \"$@\"", "sweep-package-test", "go", "tool", "mygo", "build", "-platform", "darwin/arm64,darwin/amd64", "-sign", "-", "-skip-notarize", fixture)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "MYGO_LDFLAGS=", "MYGO_UPDATER_PRIVATE_KEY="+env["MYGO_UPDATER_PRIVATE_KEY"])
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("mygo packaging failed: %v\n%s", err, out)
	}
	for _, arch := range []string{"arm64", "amd64"} {
		dir := filepath.Join(fixture, "build", "darwin-"+arch)
		if err := verifyUpdate(dir, arch, env["GITHUB_REF_NAME"], c.repository, c.publicKey); err != nil {
			t.Fatalf("%s generated update does not verify: %v", arch, err)
		}
		app := filepath.Join(dir, "Sweep.app")
		binary := filepath.Join(app, "Contents", "MacOS", "Sweep")
		m, err := macho.Open(binary)
		if err != nil {
			t.Fatal(err)
		}
		cpu := m.Cpu
		m.Close()
		want := macho.CpuArm64
		if arch == "amd64" {
			want = macho.CpuAmd64
		}
		if cpu != want {
			t.Fatalf("%s app has unexpected architecture %v", arch, cpu)
		}
		for _, check := range []struct {
			path string
			mode os.FileMode
		}{{app, 0755}, {filepath.Join(app, "Contents", "Info.plist"), 0644}} {
			info, err := os.Stat(check.path)
			if err != nil || info.Mode().Perm() != check.mode {
				t.Fatalf("unexpected permissions for %s: %v %v", check.path, info, err)
			}
		}
		commands := [][]string{
			{"codesign", "--verify", "--deep", "--strict", app},
			{"hdiutil", "verify", filepath.Join(dir, "sweep-"+c.version+"-"+arch+".dmg")},
			{"ditto", "-c", "-k", "--sequesterRsrc", "--keepParent", app, filepath.Join(dir, "Sweep.zip")},
		}
		for _, args := range commands {
			if out, err := exec.CommandContext(ctx, args[0], args[1:]...).CombinedOutput(); err != nil {
				t.Fatalf("%s failed: %v\n%s", args[0], err, out)
			}
		}
		z, err := zip.OpenReader(filepath.Join(dir, "Sweep.zip"))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, f := range z.File {
			if f.Name == "Sweep.app/Contents/MacOS/Sweep" {
				found = f.Mode().Perm()&0111 != 0
			}
		}
		z.Close()
		if !found {
			t.Fatal("ZIP did not preserve the executable app bundle")
		}
	}
}
