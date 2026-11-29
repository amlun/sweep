package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/amlun/sweep/internal/rules"
)

func TestSigningToolCreatesVerifiableArtifactWithoutOverwriting(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	keyPath, out := filepath.Join(dir, "test-key.pem"), filepath.Join(dir, "signed.json")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run("../../internal/rules/builtin.json", keyPath, "test", rules.BuiltinSequence+1, "Test only", out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rules.Verify(data, map[string]ed25519.PublicKey{"test": public}); err != nil {
		t.Fatal(err)
	}
	if err := run("../../internal/rules/builtin.json", keyPath, "test", rules.BuiltinSequence+2, "Do not replace", out); err == nil {
		t.Fatal("signer overwrote an existing artifact")
	}
}
