package security

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	passwordMemory      = 19 * 1024 // KiB
	passwordIterations  = 2
	passwordParallelism = 1
	passwordSaltSize    = 16
	passwordKeySize     = 32
)

var (
	passwordPrefix = fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$",
		argon2.Version, passwordMemory, passwordIterations, passwordParallelism)
	passwordEncoding = base64.RawStdEncoding.Strict()
	errPasswordHash  = errors.New("invalid password hash")
)

func HashPassword(password string) (string, error) {
	salt := make([]byte, passwordSaltSize)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := deriveKey(password, salt)
	return passwordPrefix + passwordEncoding.EncodeToString(salt) + "$" + passwordEncoding.EncodeToString(key), nil
}

func VerifyPassword(password, hash string) (bool, error) {
	// Accept only the supported parameter set so a stored hash cannot change the work factor.
	encoded, ok := strings.CutPrefix(hash, passwordPrefix)
	if !ok {
		return false, errPasswordHash
	}
	encodedSalt, encodedKey, ok := strings.Cut(encoded, "$")
	if !ok || len(encodedSalt) != passwordEncoding.EncodedLen(passwordSaltSize) ||
		len(encodedKey) != passwordEncoding.EncodedLen(passwordKeySize) {
		return false, errPasswordHash
	}
	salt, err := passwordEncoding.DecodeString(encodedSalt)
	if err != nil || len(salt) != passwordSaltSize {
		return false, errPasswordHash
	}
	key, err := passwordEncoding.DecodeString(encodedKey)
	if err != nil || len(key) != passwordKeySize {
		return false, errPasswordHash
	}
	return subtle.ConstantTimeCompare(key, deriveKey(password, salt)) == 1, nil
}

func deriveKey(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, passwordIterations, passwordMemory, passwordParallelism, passwordKeySize)
}
