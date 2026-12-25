package module

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
)

const (
	vaultSchema = `
CREATE TABLE IF NOT EXISTS module_vault (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    salt BLOB NOT NULL
);
`

	// sealedMark starts what Seal returns, so that another way of sealing can be told
	// apart from it later.
	sealedMark = "v1:"

	// stretching is how often the password is hashed into the key. A person chose it,
	// so whoever has a copy of the database must pay for each guess.
	stretching = 600_000
	keyBytes   = 32
	saltBytes  = 16
)

// ErrSealed is returned by Vault.Open for what it cannot read: the operator set
// another password since, or somebody changed it.
var ErrSealed = errors.New("sealed with another password")

// Vault encrypts the keys that a module keeps in the database, such as one that
// the operator types on the website. A copy of the database alone does not give
// them away.
type Vault struct {
	lock func() (cipher.AEAD, error)
}

// openVault makes a Vault of password, or none when it is empty.
func openVault(ctx context.Context, database *sql.DB, password string) (*Vault, error) {
	if password == "" {
		return nil, nil //nolint:nilnil // Host.Vault is nil in a bot without a password.
	}

	_, err := database.ExecContext(ctx, vaultSchema)
	if err != nil {
		return nil, fmt.Errorf("create the table of the vault: %w", err)
	}

	fresh := make([]byte, saltBytes)
	_, _ = rand.Read(fresh) // It never fails.

	_, err = database.ExecContext(ctx, `INSERT OR IGNORE INTO module_vault (id, salt) VALUES (1, ?)`, fresh)
	if err != nil {
		return nil, fmt.Errorf("keep the salt of the vault: %w", err)
	}

	var salt []byte

	err = database.QueryRowContext(ctx, `SELECT salt FROM module_vault`).Scan(&salt)
	if err != nil {
		return nil, fmt.Errorf("read the salt of the vault: %w", err)
	}

	// The key takes a moment to make, and most runs never need it.
	return &Vault{lock: sync.OnceValues(func() (cipher.AEAD, error) { return lockOf(password, salt) })}, nil
}

func lockOf(password string, salt []byte) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, password, salt, stretching, keyBytes)
	if err != nil {
		return nil, fmt.Errorf("make the key of the vault: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("make the vault: %w", err)
	}

	lock, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, fmt.Errorf("make the vault: %w", err)
	}

	return lock, nil
}

// Seal encrypts secret for the database. Only Open with the same use reads it, so
// one row cannot stand in for another. Name the use after the module and the row.
func (v *Vault) Seal(use, secret string) (string, error) {
	lock, err := v.lock()
	if err != nil {
		return "", err
	}

	sealed := lock.Seal(nil, nil, []byte(secret), []byte(use)) //nolint:gosec // the lock draws a random nonce itself.

	return sealedMark + base64.StdEncoding.EncodeToString(sealed), nil
}

// Open reads what Seal returned for use. It fails with ErrSealed when the password
// is another one now, and the module then asks for the secret again.
func (v *Vault) Open(use, sealed string) (string, error) {
	lock, err := v.lock()
	if err != nil {
		return "", err
	}

	encoded, isMarked := strings.CutPrefix(sealed, sealedMark)

	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || !isMarked {
		return "", ErrSealed
	}

	secret, err := lock.Open(nil, nil, raw, []byte(use))
	if err != nil {
		return "", ErrSealed
	}

	return string(secret), nil
}
