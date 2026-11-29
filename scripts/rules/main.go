// rules signs an existing pack with a maintainer-owned Ed25519 PKCS#8 key.
package main

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"flag"
	"fmt"
	"os"

	"github.com/amlun/sweep/internal/rules"
)

func main() {
	pack := flag.String("pack", "internal/rules/builtin.json", "path to rule pack")
	keyPath := flag.String("key", "", "Ed25519 PKCS#8 PEM private key outside the repository")
	keyID := flag.String("key-id", "", "trusted publisher key identifier")
	sequence := flag.Uint64("sequence", 0, "strictly increasing release sequence")
	summary := flag.String("summary", "", "release change summary")
	out := flag.String("out", "", "new artifact path (will not overwrite)")
	flag.Parse()
	if err := run(*pack, *keyPath, *keyID, *sequence, *summary, *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(packPath, keyPath, keyID string, sequence uint64, summary, out string) error {
	if keyPath == "" || out == "" {
		return fmt.Errorf("-key and -out are required")
	}
	keyData, err := os.ReadFile(keyPath)
	if err != nil {
		return err
	}
	block, _ := pem.Decode(keyData)
	if block == nil || block.Type != "PRIVATE KEY" {
		return fmt.Errorf("key must be an Ed25519 PKCS#8 PEM private key")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return err
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return fmt.Errorf("key must use Ed25519")
	}
	data, err := os.ReadFile(packPath)
	if err != nil {
		return err
	}
	signed, err := rules.Sign(data, sequence, summary, keyID, key)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err := f.Write(signed); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Println("Signed rule artifact:", out)
	fmt.Println("Public key (hex):", hex.EncodeToString(key.Public().(ed25519.PublicKey)))
	return nil
}
