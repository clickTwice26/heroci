package oidc

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// verify checks a token Sign made with jwk and returns its claims.
func verify(t *testing.T, token string, jwk JWK) map[string]any {
	t.Helper()
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		t.Fatalf("token %q", token)
	}
	enc := base64.RawURLEncoding
	dec := func(s string) []byte {
		b, err := enc.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	pub := &rsa.PublicKey{N: new(big.Int).SetBytes(dec(jwk.N)), E: int(new(big.Int).SetBytes(dec(jwk.E)).Int64())}
	sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], dec(parts[2])); err != nil {
		t.Fatalf("signature: %v", err)
	}
	var header map[string]string
	if err := json.Unmarshal(dec(parts[0]), &header); err != nil || header["kid"] != jwk.Kid || header["alg"] != "RS256" {
		t.Errorf("header = %v, %v", header, err)
	}
	var claims map[string]any
	if err := json.Unmarshal(dec(parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	return claims
}

func TestKeyIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "oidc", "signing-key.pem")
	k1, err := LoadOrCreateKey(path)
	if err != nil {
		t.Fatal(err)
	}
	k2, err := LoadOrCreateKey(path)
	if err != nil || k2.ID != k1.ID || k1.ID == "" {
		t.Fatalf("second load: %v, %v", k2, err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm()&0o077 != 0 {
		t.Errorf("key file: %v, %v", fi, err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("left behind: %v", entries)
	}
	if err := os.WriteFile(path, []byte("junk"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadOrCreateKey(path); err == nil {
		t.Error("a broken key was accepted")
	}
}

func TestSign(t *testing.T) {
	key, err := LoadOrCreateKey(filepath.Join(t.TempDir(), "k.pem"))
	if err != nil {
		t.Fatal(err)
	}
	token, err := key.Sign(map[string]any{"sub": "x"})
	if err != nil || verify(t, token, key.JWK())["sub"] != "x" {
		t.Errorf("Sign = %q, %v", token, err)
	}
}
