// Package secret encrypts device CMC keys with Fernet, the scheme the Django
// app used (cryptography.fernet), so existing encrypted keys stay readable.
package secret

import (
	"fmt"
	"time"

	"github.com/fernet/fernet-go"
)

type Box struct{ key *fernet.Key }

func New(encoded string) (*Box, error) {
	k, err := fernet.DecodeKey(encoded)
	if err != nil {
		return nil, fmt.Errorf("ENCRYPTION_KEY: %w", err)
	}
	return &Box{key: k}, nil
}

func (b *Box) Encrypt(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	tok, err := fernet.EncryptAndSign([]byte(plain), b.key)
	return string(tok), err
}

// Decrypt returns the plain value, or an error when the token does not
// verify (wrong key or tampered value).
func (b *Box) Decrypt(token string) (string, error) {
	if token == "" {
		return "", nil
	}
	msg := fernet.VerifyAndDecrypt([]byte(token), 0*time.Second, []*fernet.Key{b.key})
	if msg == nil {
		return "", fmt.Errorf("secret: value does not decrypt with ENCRYPTION_KEY")
	}
	return string(msg), nil
}
