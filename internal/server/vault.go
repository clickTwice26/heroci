package server

import (
	"context"
	"errors"
	"io/fs"
	"regexp"

	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/secrets"
	"github.com/clickTwice26/heroci/internal/store"
)

// secretName is the shape of a secret's name: an environment variable.
var secretName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// maxSecretSize keeps a mistaken paste (a whole file, a binary) out.
const maxSecretSize = 64 << 10

// vault stores and reads secrets: sealed in the database, opened only to
// hand them to a run.
type vault struct {
	db     *store.DB
	key    *secrets.Key
	keyErr error // why key is nil
}

// openVault loads the key. A missing key is not an error here: a server
// that uses no secrets needs none. A key that exists but is unsafe or
// damaged is, so the mistake is seen at startup.
func openVault(db *store.DB, keyFile string) (*vault, error) {
	key, err := secrets.LoadKey(keyFile)
	if errors.Is(err, fs.ErrNotExist) {
		return &vault{db: db, keyErr: errcode.New(errcode.SecretsKey, "no secrets key at %s", keyFile)}, nil
	}
	if err != nil {
		return nil, err
	}
	return &vault{db: db, key: key}, nil
}

func (v *vault) set(ctx context.Context, repo, name string, value []byte, by string) error {
	if v.key == nil {
		return v.keyErr
	}
	if err := checkSecretName(name); err != nil {
		return err
	}
	if len(value) == 0 || len(value) > maxSecretSize {
		return errcode.New(errcode.Usage, "a secret must have a value of at most %d KiB", maxSecretSize>>10)
	}
	sealed, err := v.key.Seal(repo, name, value)
	if err != nil {
		return err
	}
	return v.db.SetSecret(ctx, repo, name, sealed, by)
}

// resolve opens the named secrets of repo. Names that are not set are
// left out; the runner reports them.
func (v *vault) resolve(ctx context.Context, repo string, names []string) (map[string]string, error) {
	values := map[string]string{}
	if len(names) == 0 {
		return values, nil
	}
	sealed, err := v.db.SealedSecrets(ctx, repo, names)
	if err != nil || len(sealed) == 0 {
		return values, err
	}
	if v.key == nil {
		return nil, v.keyErr
	}
	for name, s := range sealed {
		value, err := v.key.Open(repo, name, s)
		if err != nil {
			return nil, err
		}
		values[name] = string(value)
	}
	return values, nil
}

func checkSecretName(name string) error {
	if !secretName.MatchString(name) || len(name) > 128 {
		return errcode.New(errcode.Usage, "%q is not a valid secret name: use letters, digits and _, like DATABASE_URL", name)
	}
	if len(name) >= 5 && name[:5] == "HERO_" {
		return errcode.New(errcode.Usage, "names starting with HERO_ are reserved for heroci")
	}
	return nil
}
