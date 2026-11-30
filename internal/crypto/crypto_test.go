package crypto

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMasterKeyAndAESRoundTrip(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")

	key1, err := LoadOrGenerateMasterKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrGenerateMasterKey: %v", err)
	}
	if len(key1) != 32 {
		t.Fatalf("expected 32 bytes, got %d", len(key1))
	}
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat key: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 mode, got %v", info.Mode().Perm())
	}

	key2, err := LoadOrGenerateMasterKey(keyPath)
	if err != nil || string(key1) != string(key2) {
		t.Fatalf("reloading master key mismatch: %v", err)
	}

	c, err := NewCipher(key1)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	secret := "APP_KEY=base64:abcdef123456\nDB_PASSWORD=super!secret"
	enc, err := c.Encrypt(secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if enc == secret {
		t.Fatalf("ciphertext equals plaintext")
	}
	dec, err := c.Decrypt(enc)
	if err != nil || dec != secret {
		t.Fatalf("Decrypt got %q, err=%v", dec, err)
	}

	// Tamper check
	tampered := enc[:len(enc)-2] + "AA"
	if _, err := c.Decrypt(tampered); err == nil {
		t.Fatalf("expected error on tampered ciphertext")
	}
}

func TestGenerateEd25519Keypair(t *testing.T) {
	pub, priv, err := GenerateEd25519Keypair("larapanel-test")
	if err != nil {
		t.Fatalf("GenerateEd25519Keypair: %v", err)
	}
	if !strings.HasPrefix(pub, "ssh-ed25519 ") || !strings.HasSuffix(pub, "larapanel-test") {
		t.Fatalf("unexpected public key: %q", pub)
	}
	if !strings.Contains(priv, "BEGIN OPENSSH PRIVATE KEY") {
		t.Fatalf("unexpected private key PEM")
	}
}
