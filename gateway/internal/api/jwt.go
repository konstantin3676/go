package api

import (
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

type TokenVerifier struct {
	key    *rsa.PublicKey
	parser *jwt.Parser
}

func NewTokenVerifier(encodedKey string) (*TokenVerifier, error) {
	pem, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil {
		return nil, errors.New("JWT_PUBLIC_KEY_B64 must contain a base64-encoded RSA public PEM key")
	}
	key, err := jwt.ParseRSAPublicKeyFromPEM(pem)
	if err != nil || key.N.BitLen() < 2048 {
		return nil, errors.New("JWT_PUBLIC_KEY_B64 must contain an RSA public PEM key of at least 2048 bits")
	}
	return &TokenVerifier{key: key, parser: jwt.NewParser(
		jwt.WithValidMethods([]string{"RS256"}), jwt.WithStrictDecoding(), jwt.WithJSONNumber(),
		jwt.WithIssuer("cashcraft-auth"), jwt.WithAudience("cashcraft-api"),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithLeeway(30*time.Second),
	)}, nil
}

func (v *TokenVerifier) verifyBearer(values []string) (string, bool) {
	if v == nil || len(values) != 1 || len(values[0]) > 8192 {
		return "", false
	}
	scheme, encoded, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || encoded == "" || strings.ContainsAny(encoded, " \t\r\n,") {
		return "", false
	}
	claims := jwt.MapClaims{}
	token, err := v.parser.ParseWithClaims(encoded, claims, func(token *jwt.Token) (any, error) {
		if token.Header["typ"] != "at+jwt" {
			return nil, errors.New("invalid access token type")
		}
		return v.key, nil
	})
	if err != nil || !token.Valid {
		return "", false
	}
	issuedAt, iatOK := claims["iat"].(json.Number)
	expiresAt, expOK := claims["exp"].(json.Number)
	if !iatOK || !expOK {
		return "", false
	}
	if nbf, present := claims["nbf"]; present {
		if _, ok := nbf.(json.Number); !ok {
			return "", false
		}
	}
	iat, iatErr := issuedAt.Float64()
	exp, expErr := expiresAt.Float64()
	if iatErr != nil || expErr != nil || exp <= iat || exp-iat > 900 {
		return "", false
	}
	subject, err := claims.GetSubject()
	owner, uuidErr := uuid.Parse(subject)
	if err != nil || uuidErr != nil || !strings.EqualFold(subject, owner.String()) {
		return "", false
	}
	return owner.String(), true
}
