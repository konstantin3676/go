package security

import (
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const AccessTokenLifetime = 900 * time.Second

type TokenIssuer struct {
	key *rsa.PrivateKey
}

func NewTokenIssuer(encodedKey string) (*TokenIssuer, error) {
	if encodedKey == "" {
		return nil, errors.New("JWT_PRIVATE_KEY_B64 is required")
	}
	pemKey, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil {
		return nil, errors.New("JWT_PRIVATE_KEY_B64 must contain a base64-encoded PEM key")
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM(pemKey)
	if err != nil || key.N.BitLen() < 2048 || key.Validate() != nil {
		return nil, errors.New("JWT_PRIVATE_KEY_B64 must contain a valid RSA private key of at least 2048 bits")
	}
	return &TokenIssuer{key: key}, nil
}

func (i *TokenIssuer) Issue(accountID string) (string, error) {
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.RegisteredClaims{
		Issuer:    "cashcraft-auth",
		Subject:   accountID,
		Audience:  jwt.ClaimStrings{"cashcraft-api"},
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(AccessTokenLifetime)),
	})
	token.Header["typ"] = "at+jwt"
	return token.SignedString(i.key)
}
