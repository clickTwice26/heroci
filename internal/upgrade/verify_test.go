package upgrade

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"testing"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// release signs a SHA256SUMS listing binary, as the release process does.
func release(t *testing.T, binary []byte) (key string, sums, sig []byte, priv ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(binary)
	sums = []byte("0000  hero_darwin_arm64\n" + hex.EncodeToString(sum[:]) + "  hero_linux_amd64\n")
	sig = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(priv, sums)) + "\n")
	return base64.StdEncoding.EncodeToString(pub), sums, sig, priv
}

func TestVerify(t *testing.T) {
	binary := []byte("new hero")
	key, sums, sig, _ := release(t, binary)
	if err := Verify(key, sums, sig, "hero_linux_amd64", binary); err != nil {
		t.Fatalf("a good release: %v", err)
	}

	otherKey, _, _, _ := release(t, binary)
	tampered := append([]byte{}, sums...)
	tampered[0] = 'f'
	bad := map[string]func() error{
		"no key":          func() error { return Verify("", sums, sig, "hero_linux_amd64", binary) },
		"other key":       func() error { return Verify(otherKey, sums, sig, "hero_linux_amd64", binary) },
		"changed sums":    func() error { return Verify(key, tampered, sig, "hero_linux_amd64", binary) },
		"changed binary":  func() error { return Verify(key, sums, sig, "hero_linux_amd64", []byte("evil")) },
		"other platform":  func() error { return Verify(key, sums, sig, "hero_linux_arm64", binary) },
		"garbage sig":     func() error { return Verify(key, sums, []byte("!!"), "hero_linux_amd64", binary) },
		"wrong-file line": func() error { return Verify(key, sums, sig, "hero_darwin_arm64", binary) },
	}
	for name, verify := range bad {
		if code, _ := errcode.Of(verify()); code != errcode.Upgrade {
			t.Errorf("%s: accepted", name)
		}
	}
}
