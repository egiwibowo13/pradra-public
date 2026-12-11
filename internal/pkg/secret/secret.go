// Package secret encrypts small secret values at rest with AES-256-GCM. It is
// used by the connector module (P-085) to store external-system credentials in
// the database ciphertext-only: the connection config a user sees never carries
// the password, and the audit log never sees it either.
//
// The key is 32 bytes, supplied as base64 via AIFORGE_CONNECTOR_SECRET_KEY.
// When no key is configured the connector service refuses to store secrets with
// a clear configuration error rather than persisting them in the clear — the
// same nil-safe posture the storage-backed modules take.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
)

// KeySize is the required key length in bytes (AES-256).
const KeySize = 32

// Box seals and opens secret values with a single symmetric key. It is safe for
// concurrent use.
type Box struct {
	aead cipher.AEAD
}

// NewBox builds a Box from a 32-byte key.
func NewBox(key []byte) (*Box, error) {
	if len(key) != KeySize {
		return nil, fmt.Errorf("secret: key must be %d bytes, got %d", KeySize, len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secret: new cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secret: new gcm: %w", err)
	}
	return &Box{aead: aead}, nil
}

// NewBoxFromBase64 decodes a base64 (standard, padded) 32-byte key and builds a
// Box. An empty string returns (nil, nil) so callers can treat "no key
// configured" as an optional feature rather than a fatal error.
func NewBoxFromBase64(s string) (*Box, error) {
	if s == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("secret: decode key: %w", err)
	}
	return NewBox(key)
}

// ErrMalformed is returned when a ciphertext is too short to contain a nonce.
var ErrMalformed = errors.New("secret: malformed ciphertext")

// Seal encrypts plaintext and returns nonce||ciphertext. A fresh random nonce is
// generated per call, so encrypting the same value twice yields different bytes.
func (b *Box) Seal(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("secret: nonce: %w", err)
	}
	// Seal appends the ciphertext to nonce, so the nonce is the prefix.
	return b.aead.Seal(nonce, nonce, plaintext, nil), nil
}

// Open reverses Seal, authenticating and decrypting nonce||ciphertext.
func (b *Box) Open(sealed []byte) ([]byte, error) {
	ns := b.aead.NonceSize()
	if len(sealed) < ns {
		return nil, ErrMalformed
	}
	nonce, ct := sealed[:ns], sealed[ns:]
	pt, err := b.aead.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, fmt.Errorf("secret: open: %w", err)
	}
	return pt, nil
}
