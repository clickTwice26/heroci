package upgrade

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// Release files: the binary for one platform, the checksums of every
// file of the release, and the signature of the checksums.
const (
	SumsFile = "SHA256SUMS"
	SigFile  = "SHA256SUMS.sig" // base64 of the 64-byte Ed25519 signature
)

// AssetName is the binary of a release for a platform.
func AssetName(goos, goarch string) string { return "hero_" + goos + "_" + goarch }

// Verify checks that sums is signed by the release key (base64 of the
// 32-byte Ed25519 public key) and lists binary under name.
func Verify(releaseKey string, sums, sig []byte, name string, binary []byte) error {
	key, err := base64.StdEncoding.DecodeString(releaseKey)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return errcode.New(errcode.Upgrade, "this hero has no valid release key, so it cannot check a download: upgrade with --binary")
	}
	signature, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || !ed25519.Verify(key, sums, signature) {
		return errcode.New(errcode.Upgrade, "%s is not signed by the heroci release key: refusing it", SumsFile)
	}
	want, ok := checksum(sums, name)
	if !ok {
		return errcode.New(errcode.Upgrade, "%s does not list %s", SumsFile, name)
	}
	got := sha256.Sum256(binary)
	if hex.EncodeToString(got[:]) != want {
		return errcode.New(errcode.Upgrade, "%s does not match its checksum: the download is damaged or was changed", name)
	}
	return nil
}

// checksum finds name in a sha256sum-format file ("<hex>  <name>").
func checksum(sums []byte, name string) (string, bool) {
	scanner := bufio.NewScanner(bytes.NewReader(sums))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == name {
			return strings.ToLower(fields[0]), true
		}
	}
	return "", false
}
