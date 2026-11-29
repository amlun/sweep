package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testEnvironment(t *testing.T) (map[string]string, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{
		"GITHUB_REF_NAME": "v0.2.0", "GITHUB_REPOSITORY": "amlun/sweep",
		"MYGO_UPDATER_PUBLIC_KEY":  base64.StdEncoding.EncodeToString(public),
		"MYGO_UPDATER_PRIVATE_KEY": base64.StdEncoding.EncodeToString(private),
	}, private
}

func TestReleaseRejectsInvalidSigningAndChannelConfiguration(t *testing.T) {
	for _, scenario := range []string{"valid", "missing-public", "missing-private", "mismatched-keys", "invalid-private", "bad-tag", "bad-repository", "rules-url-only", "rules-id-only", "bad-rule-key", "http-rules", "rules-with-spaces", "valid-rules", "offline-rules"} {
		t.Run(scenario, func(t *testing.T) {
			env, _ := testEnvironment(t)
			get := func(key string) string { return env[key] }
			switch scenario {
			case "missing-public":
				delete(env, "MYGO_UPDATER_PUBLIC_KEY")
			case "missing-private":
				delete(env, "MYGO_UPDATER_PRIVATE_KEY")
			case "mismatched-keys":
				other, _ := testEnvironment(t)
				env["MYGO_UPDATER_PUBLIC_KEY"] = other["MYGO_UPDATER_PUBLIC_KEY"]
			case "invalid-private":
				env["MYGO_UPDATER_PRIVATE_KEY"] = "INVALID-SECRET-DO-NOT-LOG"
			case "bad-tag":
				env["GITHUB_REF_NAME"] = "v0.2.0-beta.1"
			case "bad-repository":
				env["GITHUB_REPOSITORY"] = "https://github.com/amlun/sweep"
			case "rules-url-only":
				env["SWEEP_RULES_UPDATE_URL"] = "https://example.invalid/rules.json"
			case "rules-id-only":
				env["SWEEP_RULES_KEY_ID"] = "release-1"
			case "bad-rule-key", "http-rules", "rules-with-spaces", "valid-rules", "offline-rules":
				env["SWEEP_RULES_KEY_ID"] = "release-1"
				env["SWEEP_RULES_PUBLIC_KEY"] = strings.Repeat("ab", ed25519.PublicKeySize)
				env["SWEEP_RULES_UPDATE_URL"] = "https://example.invalid/rules.json"
				if scenario == "bad-rule-key" {
					env["SWEEP_RULES_PUBLIC_KEY"] = "incorrect-key"
				} else if scenario == "http-rules" {
					env["SWEEP_RULES_UPDATE_URL"] = "http://example.invalid/rules.json"
				} else if scenario == "rules-with-spaces" {
					env["SWEEP_RULES_UPDATE_URL"] = "https://example.invalid/my rules.json"
				} else if scenario == "offline-rules" {
					delete(env, "SWEEP_RULES_UPDATE_URL")
				}
			}
			config, err := loadRelease(get)
			valid := scenario == "valid" || scenario == "valid-rules" || scenario == "offline-rules"
			if (err == nil) != valid {
				t.Fatalf("unexpected validation result: %v", err)
			}
			if err != nil && strings.Contains(err.Error(), "INVALID-SECRET-DO-NOT-LOG") {
				t.Fatal("validation error disclosed a private key")
			}
			if scenario == "valid-rules" && !strings.Contains(config.ruleFlags, "UpdateURL=https://example.invalid/rules.json") {
				t.Fatal("valid rule feed was not linked")
			}
		})
	}
}

func TestReleaseConfigurationPreservesAppSettingsAndExcludesPrivateKeys(t *testing.T) {
	env, _ := testEnvironment(t)
	c, err := loadRelease(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	data, err := c.configure([]byte(`{"name":"Sweep","out":"build","macos":{"minimumSystemVersion":"13.0"}}`), "/tmp/test.keychain-db")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Name, Out, Version string
		Updates            struct {
			PublicKey, GitHub string
			Deltas            int
		}
		MacOS struct {
			MinimumSystemVersion string
			Notarize             struct{ KeychainProfile, Keychain string }
		}
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "Sweep" || got.Out != "build" || got.Version != "0.2.0" || got.Updates.PublicKey != c.publicKey || got.Updates.GitHub != "amlun/sweep" || got.Updates.Deltas != 0 || got.MacOS.MinimumSystemVersion != "13.0" || got.MacOS.Notarize.Keychain != "/tmp/test.keychain-db" {
		t.Fatalf("unexpected release configuration: %s", data)
	}
	if strings.Contains(string(data), env["MYGO_UPDATER_PRIVATE_KEY"]) {
		t.Fatal("private update key was written to application configuration")
	}
}

func TestReleaseUpdateAssetsRejectTamperingAndWrongArchitecture(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64"} {
		for _, scenario := range []string{"valid", "tampered", "wrong-url", "wrong-version", "wrong-size", "wrong-key", "missing-archive"} {
			t.Run(arch+"-"+scenario, func(t *testing.T) {
				env, private := testEnvironment(t)
				data := []byte("synthetic update archive")
				digest := sha256.Sum256(data)
				name := "sweep-0.2.0-darwin-" + arch + ".tar.gz"
				manifest := map[string]any{
					"version": "0.2.0", "size": len(data),
					"url":       "https://github.com/amlun/sweep/releases/download/v0.2.0/" + name,
					"signature": base64.StdEncoding.EncodeToString(ed25519.Sign(private, digest[:])),
				}
				switch scenario {
				case "tampered":
					data[0] ^= 1
				case "wrong-url":
					manifest["url"] = "https://example.invalid/wrong-architecture.tar.gz"
				case "wrong-version":
					manifest["version"] = "0.3.0"
				case "wrong-size":
					manifest["size"] = len(data) + 1
				case "wrong-key":
					other, _ := testEnvironment(t)
					env["MYGO_UPDATER_PUBLIC_KEY"] = other["MYGO_UPDATER_PUBLIC_KEY"]
				}
				dir := t.TempDir()
				if scenario != "missing-archive" {
					if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
						t.Fatal(err)
					}
				}
				encoded, _ := json.Marshal(manifest)
				if err := os.WriteFile(filepath.Join(dir, "update-darwin-"+arch+".json"), encoded, 0600); err != nil {
					t.Fatal(err)
				}
				err := verifyUpdate(dir, arch, env["GITHUB_REF_NAME"], env["GITHUB_REPOSITORY"], env["MYGO_UPDATER_PUBLIC_KEY"])
				if (err == nil) != (scenario == "valid") {
					t.Fatalf("unexpected asset verification result: %v", err)
				}
			})
		}
	}
}
