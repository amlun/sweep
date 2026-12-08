package ui

import (
	"context"
	"errors"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	native "github.com/egoist/mygo/ui"
)

func TestSoftwareUpdateNeedsConfirmationAndHonorsCancellation(t *testing.T) {
	for _, scenario := range []string{"decline", "dialog-error", "cancel-before-dialog", "cancel-after-dialog", "cancel-download", "install-error", "success", "cancel-after-staging"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			confirmed, installed := false, false
			failure := errors.New("fixture failure")
			if scenario == "cancel-before-dialog" {
				cancel()
			}
			candidate := &softwareUpdate{version: "0.2.0", install: func(ctx context.Context) error {
				installed = true
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 10*time.Minute {
					t.Fatal("update download has no bounded lifetime")
				}
				switch scenario {
				case "install-error":
					return failure
				case "cancel-download":
					cancel()
					return ctx.Err()
				case "cancel-after-staging":
					cancel()
				}
				return nil
			}}
			ready, err := prepareSoftwareUpdate(ctx, candidate, func() (bool, error) {
				confirmed = true
				if scenario == "dialog-error" {
					return false, failure
				}
				if scenario == "cancel-after-dialog" {
					cancel()
				}
				return scenario != "decline", nil
			})
			wantInstall := scenario == "success" || scenario == "cancel-after-staging" || scenario == "cancel-download" || scenario == "install-error"
			wantReady := scenario == "success" || scenario == "cancel-after-staging"
			if installed != wantInstall || ready != wantReady || confirmed != (scenario != "cancel-before-dialog") {
				t.Fatalf("unexpected update flow: confirmed=%t installed=%t ready=%t err=%v", confirmed, installed, ready, err)
			}
			wantError := scenario != "decline" && !wantReady
			if (err != nil) != wantError {
				t.Fatalf("unexpected update error: %v", err)
			}
		})
	}
}

func TestSoftwareUpdateFailureRetainsRetryAndSuccessRequiresRestart(t *testing.T) {
	candidate := &softwareUpdate{version: "0.2.0"}
	s := softwareUpdateState{}
	s.checked(candidate, nil)
	s.checked(nil, errors.New("offline"))
	if s.candidate != candidate {
		t.Fatal("failed recheck discarded a previously offered version")
	}
	s.installed(false, errors.New("signature rejected"))
	if s.ready || s.candidate != candidate {
		t.Fatal("failed installation reported success or removed the retry")
	}
	s.installed(true, nil)
	if !s.ready || s.candidate != nil {
		t.Fatal("staged update did not enter the restart state")
	}
}

func TestSoftwareUpdateDoesNotInterruptOtherOperations(t *testing.T) {
	for _, busy := range []bool{false, true} {
		a := newApp("/Users/demo")
		a.busy = busy
		a.software.ctx, a.software.stop = context.WithCancel(context.Background())
		a.software.enabled = true
		a.software.candidate = &softwareUpdate{version: "0.2.0", install: func(context.Context) error {
			t.Fatal("installation started without user confirmation")
			return nil
		}}
		if busy {
			a.installSoftwareUpdate()
			a.checkSoftwareUpdate()
			if a.software.checking || a.software.installing {
				t.Fatal("update interrupted another operation")
			}
		}
		a.stopSoftwareUpdates()
		a.installSoftwareUpdate()
		a.checkSoftwareUpdate()
		if a.software.checking || a.software.installing {
			t.Fatal("update started after window shutdown")
		}
	}
}

func TestSoftwareUpdateControlsFitSettings(t *testing.T) {
	for _, appearance := range []string{"light", "dark"} {
		for _, size := range [][2]int{{960, 680}, {1120, 760}} {
			for _, state := range []string{"disabled", "available", "checking", "installing", "ready"} {
				t.Run(fmt.Sprintf("%s-%s-%d", appearance, state, size[0]), func(t *testing.T) {
					a := newApp("/Users/demo")
					a.page = settingsPage
					a.config.Appearance = appearance
					a.software.currentVersion = "0.1.0"
					a.software.enabled = state != "disabled"
					a.software.checked(&softwareUpdate{version: "0.2.0"}, nil)
					label := "检查新版本"
					switch state {
					case "checking":
						a.software.checking = true
						label = "停止检查"
					case "installing":
						a.busy, a.software.installing = true, true
						label = "停止下载"
					case "ready":
						a.software.installed(true, nil)
						label = "重启 Sweep"
					case "available":
						label = "下载更新"
					default:
						a.software.candidate = nil
						label = "打开下载页"
					}
					v := native.NewTester(a.view, size[0], size[1])
					bounds, ok := v.Find(label)
					if !ok || bounds.W <= 0 || bounds.H <= 0 || bounds.X < 192 || bounds.Y < 0 || bounds.X+bounds.W > float32(size[0]) || bounds.Y+bounds.H > float32(size[1]) {
						t.Fatalf("software update control %q is clipped: %+v", label, bounds)
					}
					if !v.HasText("启动时检查新版本") {
						t.Fatal("startup update preference is missing")
					}
					if dir := os.Getenv("SWEEP_SNAPSHOT_DIR"); dir != "" && (state == "available" || state == "ready") {
						if err := os.MkdirAll(dir, 0700); err != nil {
							t.Fatal(err)
						}
						file, err := os.Create(filepath.Join(dir, fmt.Sprintf("updates-%s-%s-%d.png", appearance, state, size[0])))
						if err != nil {
							t.Fatal(err)
						}
						err = png.Encode(file, v.Image())
						file.Close()
						if err != nil {
							t.Fatal(err)
						}
					}
					v.Advance(time.Second)
					if v.FramePending() {
						t.Fatal("software update UI requests frames while idle")
					}
				})
			}
		}
	}
}
