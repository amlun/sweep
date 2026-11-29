// Command release checks signing configuration and stages mygo update metadata.
// Private keys are read only from the environment and are never written or logged.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/amlun/sweep/internal/rules"
)

type releaseConfig struct {
	version, repository, publicKey, ruleFlags string
}

var versionPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func loadRelease(getenv func(string) string) (releaseConfig, error) {
	c := releaseConfig{repository: getenv("GITHUB_REPOSITORY")}
	tag := getenv("GITHUB_REF_NAME")
	if !versionPattern.MatchString(tag) {
		return c, errors.New("release tag must be vX.Y.Z")
	}
	c.version = strings.TrimPrefix(tag, "v")
	if !repositoryPattern.MatchString(c.repository) {
		return c, errors.New("GITHUB_REPOSITORY must be owner/repo")
	}
	c.publicKey = strings.TrimSpace(getenv("MYGO_UPDATER_PUBLIC_KEY"))
	public, err := parsePublicKey(c.publicKey)
	if err != nil {
		return c, err
	}
	private, err := base64.StdEncoding.DecodeString(strings.TrimSpace(getenv("MYGO_UPDATER_PRIVATE_KEY")))
	if err != nil || len(private) != ed25519.PrivateKeySize {
		return c, errors.New("MYGO_UPDATER_PRIVATE_KEY must contain a Base64 Ed25519 private key")
	}
	derived := ed25519.NewKeyFromSeed(private[:ed25519.SeedSize])
	if !bytes.Equal(private, derived) || !bytes.Equal(public, derived[ed25519.SeedSize:]) {
		return c, errors.New("application update signing keys do not match")
	}
	url := getenv("SWEEP_RULES_UPDATE_URL")
	id := getenv("SWEEP_RULES_KEY_ID")
	key := strings.TrimSpace(getenv("SWEEP_RULES_PUBLIC_KEY"))
	if _, _, err := rules.ParseChannel(url, id, key); err != nil {
		return c, fmt.Errorf("rules channel: %w", err)
	}
	// These values are passed as Go linker arguments, never as shell source.
	// URLs containing whitespace or quoting must use percent encoding.
	if strings.ContainsAny(url, " \t\r\n\"'`\\") {
		return c, errors.New("rules URL must percent-encode whitespace and quotes")
	}
	if id != "" {
		c.ruleFlags = "-X github.com/amlun/sweep/internal/rules.UpdateKeyID=" + id +
			" -X github.com/amlun/sweep/internal/rules.UpdatePublicKey=" + key
		if url != "" {
			c.ruleFlags += " -X github.com/amlun/sweep/internal/rules.UpdateURL=" + url
		}
	}
	return c, nil
}

func parsePublicKey(text string) (ed25519.PublicKey, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(text))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("MYGO_UPDATER_PUBLIC_KEY must contain a Base64 Ed25519 public key")
	}
	return ed25519.PublicKey(key), nil
}

func (c releaseConfig) configure(data []byte, keychain string) ([]byte, error) {
	var config map[string]any
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	if config == nil || keychain == "" {
		return nil, errors.New("missing mygo configuration or notarization keychain")
	}
	config["version"] = c.version
	config["updates"] = map[string]any{"publicKey": c.publicKey, "github": c.repository, "deltas": 0}
	macos, _ := config["macos"].(map[string]any)
	if macos == nil {
		macos = make(map[string]any)
	}
	macos["notarize"] = map[string]string{"keychainProfile": "sweep-notary", "keychain": keychain}
	config["macos"] = macos
	return json.MarshalIndent(config, "", "  ")
}

// verifyUpdate also checks the exact published URL: renaming only the manifest
// or its archive would otherwise ship a valid signature with a broken feed.
func verifyUpdate(dir, arch, tag, repository, publicKey string) error {
	if arch != "arm64" && arch != "amd64" || !versionPattern.MatchString(tag) || !repositoryPattern.MatchString(repository) {
		return errors.New("invalid update target, version or repository")
	}
	public, err := parsePublicKey(publicKey)
	if err != nil {
		return err
	}
	version := strings.TrimPrefix(tag, "v")
	name := "sweep-" + version + "-darwin-" + arch + ".tar.gz"
	data, err := os.ReadFile(filepath.Join(dir, "update-darwin-"+arch+".json"))
	if err != nil {
		return err
	}
	var manifest struct {
		Version, URL, Signature string
		Size                    int64
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return err
	}
	expectedURL := "https://github.com/" + repository + "/releases/download/" + tag + "/" + name
	if manifest.Version != version || manifest.URL != expectedURL || manifest.Size <= 0 || manifest.Size > 1<<30 {
		return errors.New("update manifest has an unexpected version, URL or archive size")
	}
	signature, err := base64.StdEncoding.DecodeString(manifest.Signature)
	if err != nil || len(signature) != ed25519.SignatureSize {
		return errors.New("invalid update archive signature")
	}
	f, err := os.Open(filepath.Join(dir, name))
	if err != nil {
		return err
	}
	defer f.Close()
	digest := sha256.New()
	n, err := io.Copy(digest, io.LimitReader(f, manifest.Size+1))
	if err != nil {
		return err
	}
	if n != manifest.Size || !ed25519.Verify(public, digest.Sum(nil), signature) {
		return errors.New("update archive size or signature does not match")
	}
	return nil
}

func run(args []string) error {
	if len(args) == 3 && args[0] == "verify" {
		return verifyUpdate(args[1], args[2], os.Getenv("GITHUB_REF_NAME"), os.Getenv("GITHUB_REPOSITORY"), os.Getenv("MYGO_UPDATER_PUBLIC_KEY"))
	}
	if len(args) != 1 && len(args) != 3 || len(args) == 0 || args[0] != "check" && args[0] != "configure" {
		return errors.New("usage: release check | configure <mygo.json> <keychain> | verify <assets-dir> <arch>")
	}
	c, err := loadRelease(os.Getenv)
	if err != nil {
		return err
	}
	if len(args) == 1 && args[0] == "check" {
		return nil
	}
	if len(args) != 3 || args[0] != "configure" {
		return errors.New("configure requires mygo.json and the notarization keychain")
	}
	data, err := os.ReadFile(args[1])
	if err != nil {
		return err
	}
	data, err = c.configure(data, args[2])
	if err != nil {
		return err
	}
	if err := os.WriteFile(args[1], append(data, '\n'), 0644); err != nil {
		return err
	}
	// stdout is captured as MYGO_LDFLAGS by the workflow. Never print private keys.
	fmt.Print(c.ruleFlags)
	return nil
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
