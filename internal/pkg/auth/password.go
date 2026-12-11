package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// argon2id parameters (OWASP-recommended defaults). Tuned for a control plane:
// memory 64 MiB, 3 iterations, 2 threads, 32-byte key.
const (
	argonMemory     = 64 * 1024
	argonIterations = 3
	argonThreads    = 2
	argonKeyLen     = 32
	argonSaltLen    = 16
)

// HashPassword returns an argon2id hash of password in the standard PHC string
// format: $argon2id$v=19$m=...,t=...,p=...$<salt>$<hash>.
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: read salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, argonIterations, argonMemory, argonThreads, argonKeyLen)
	return encodeHash(salt, key), nil
}

// ComparePassword reports whether password matches the argon2id hash. It
// returns nil on a match and a non-nil error otherwise. Constant-time
// comparison is used for the key check.
func ComparePassword(hashed, password string) error {
	salt, key, params, err := decodeHash(hashed)
	if err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	other := argon2.IDKey([]byte(password), salt, params.iterations, params.memory, params.threads, uint32(len(key)))
	if subtle.ConstantTimeCompare(key, other) != 1 {
		return errors.New("auth: password does not match")
	}
	return nil
}

type argonParams struct {
	memory     uint32
	iterations uint32
	threads    uint8
}

func encodeHash(salt, key []byte) string {
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s",
		argonMemory, argonIterations, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key))
}

func decodeHash(encoded string) (salt, key []byte, params argonParams, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 {
		return nil, nil, argonParams{}, errors.New("malformed hash")
	}
	if parts[1] != "argon2id" {
		return nil, nil, argonParams{}, errors.New("unsupported hash algorithm")
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil {
		return nil, nil, argonParams{}, fmt.Errorf("parse version: %w", err)
	}
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &params.memory, &params.iterations, &params.threads); err != nil {
		return nil, nil, argonParams{}, fmt.Errorf("parse params: %w", err)
	}
	if salt, err = base64.RawStdEncoding.DecodeString(parts[4]); err != nil {
		return nil, nil, argonParams{}, fmt.Errorf("decode salt: %w", err)
	}
	if key, err = base64.RawStdEncoding.DecodeString(parts[5]); err != nil {
		return nil, nil, argonParams{}, fmt.Errorf("decode key: %w", err)
	}
	return salt, key, params, nil
}
