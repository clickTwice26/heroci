package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/clickTwice26/heroci/internal/errcode"
)

// keySize is the length of an AES-256 key.
const keySize = 32

// Key seals and opens secrets.
type Key struct {
	aead cipher.AEAD
}

// GenerateKeyFile writes a new random key to path, readable only by its
// owner. It never overwrites a file: replacing a key makes every stored
// secret unreadable.
func GenerateKeyFile(path string) error {
	raw := make([]byte, keySize)
	if _, err := rand.Read(raw); err != nil {
		return fmt.Errorf("generate key: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // the user names where the key goes
	if errors.Is(err, fs.ErrExist) {
		return errcode.New(errcode.SecretsKey, "%s already exists; a new key would make every stored secret unreadable", path)
	}
	if err != nil {
		return errcode.Wrap(errcode.SecretsKey, err, "create %s", path)
	}
	_, err = f.WriteString(base64.StdEncoding.EncodeToString(raw) + "\n")
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return errcode.Wrap(errcode.SecretsKey, err, "write %s", path)
	}
	return nil
}

// LoadKey reads a key written by GenerateKeyFile. The file must not be
// readable by group or others.
func LoadKey(path string) (*Key, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, errcode.Wrap(errcode.SecretsKey, err, "secrets key")
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, errcode.New(errcode.SecretsKey, "%s is readable by others (mode %v); run chmod 600 %s", path, info.Mode().Perm(), path)
	}
	data, err := os.ReadFile(path) //nolint:gosec // the path comes from the server's own config
	if err != nil {
		return nil, errcode.Wrap(errcode.SecretsKey, err, "read secrets key")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(raw) != keySize {
		return nil, errcode.New(errcode.SecretsKey, "%s is not a heroci secrets key (want %d base64-encoded bytes)", path, keySize)
	}
	return newKey(raw)
}

func newKey(raw []byte) (*Key, error) {
	block, err := aes.NewCipher(raw)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Key{aead: aead}, nil
}

// Seal encrypts the value of secret name of repo. The result holds a
// random nonce followed by the ciphertext.
func (k *Key) Seal(repo, name string, value []byte) ([]byte, error) {
	nonce := make([]byte, k.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("nonce: %w", err)
	}
	return k.aead.Seal(nonce, nonce, value, slot(repo, name)), nil
}

// Open decrypts what Seal returned for the same repo and name.
func (k *Key) Open(repo, name string, sealed []byte) ([]byte, error) {
	n := k.aead.NonceSize()
	if len(sealed) < n {
		return nil, errcode.New(errcode.SecretsKey, "secret %s of %s is damaged", name, repo)
	}
	value, err := k.aead.Open(nil, sealed[:n], sealed[n:], slot(repo, name))
	if err != nil {
		return nil, errcode.New(errcode.SecretsKey, "secret %s of %s does not open with this key: was the key replaced?", name, repo)
	}
	return value, nil
}

// slot is the additional data that binds a sealed value to where it is
// stored.
func slot(repo, name string) []byte {
	return []byte("heroci secret v1\x00" + repo + "\x00" + name)
}
