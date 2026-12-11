package service_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"testing"
	"time"

	"auth/internal/domain"
	"auth/internal/security"
	"auth/internal/service"

	"github.com/golang-jwt/jwt/v5"
)

const (
	testAccountID = "11111111-1111-4111-8111-111111111111"
	testUsername  = "demo-user"
	testPassword  = "demo-test-password"
)

func TestAuthRegisterAndLogin(t *testing.T) {
	auth, accounts, publicKey := newTestAuth(t)
	ctx := t.Context()
	account, err := auth.Register(ctx, " Demo-User ", testPassword)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if account.ID != testAccountID || account.Username != testUsername {
		t.Fatalf("registered account = (%q, %q), want (%q, %q)", account.ID, account.Username, testAccountID, testUsername)
	}
	if hash := accounts[testUsername].PasswordHash; hash == "" || hash == testPassword {
		t.Fatal("Register did not store a password hash")
	}

	signedToken, err := auth.Login(ctx, "DEMO-USER", testPassword)
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	claims := &jwt.RegisteredClaims{}
	token, err := jwt.ParseWithClaims(signedToken, claims, func(*jwt.Token) (any, error) {
		return publicKey, nil
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithIssuer("cashcraft-auth"),
		jwt.WithAudience("cashcraft-api"), jwt.WithExpirationRequired(), jwt.WithIssuedAt())
	if err != nil {
		t.Fatalf("verify access token: %v", err)
	}
	if token.Header["typ"] != "at+jwt" || claims.Subject != account.ID {
		t.Errorf("token type = %v, subject = %q; want at+jwt and %q", token.Header["typ"], claims.Subject, account.ID)
	}
	if claims.IssuedAt == nil {
		t.Fatal("access token has no iat claim")
	}
	if lifetime := claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time); lifetime != 900*time.Second {
		t.Errorf("token lifetime = %s, want 900s", lifetime)
	}
}

func TestAuthRegisterRejectsDuplicateUsername(t *testing.T) {
	auth, accounts, _ := newTestAuth(t)
	ctx := t.Context()
	original, err := auth.Register(ctx, testUsername, testPassword)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, err := auth.Register(ctx, " DEMO-USER ", "another-test-password"); !errors.Is(err, domain.ErrUsernameTaken) {
		t.Fatalf("duplicate registration error = %v, want ErrUsernameTaken", err)
	}
	if len(accounts) != 1 || accounts[testUsername] != original {
		t.Fatal("duplicate registration changed the stored accounts")
	}
}

func TestAuthLoginRejectsInvalidCredentials(t *testing.T) {
	auth, _, _ := newTestAuth(t)
	ctx := t.Context()
	if _, err := auth.Register(ctx, testUsername, testPassword); err != nil {
		t.Fatalf("Register: %v", err)
	}

	for _, tc := range []struct {
		name     string
		username string
		password string
	}{
		{"incorrect password", testUsername, "incorrect-test-password"},
		{"unknown account", "missing-user", testPassword},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token, err := auth.Login(t.Context(), tc.username, tc.password)
			if token != "" || !errors.Is(err, service.ErrInvalidCredentials) {
				t.Fatalf("Login issued a token: %t, error = %v; want no token and ErrInvalidCredentials", token != "", err)
			}
		})
	}
}

func newTestAuth(t *testing.T) (*service.Auth, accountStore, *rsa.PublicKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	issuer, err := security.NewTokenIssuer(base64.StdEncoding.EncodeToString(keyPEM))
	if err != nil {
		t.Fatalf("NewTokenIssuer: %v", err)
	}
	accounts := make(accountStore)
	auth, err := service.NewAuth(accounts, issuer)
	if err != nil {
		t.Fatalf("NewAuth: %v", err)
	}
	return auth, accounts, &key.PublicKey
}

type accountStore map[string]domain.Account

func (s accountStore) Create(_ context.Context, username, passwordHash string) (domain.Account, error) {
	if _, exists := s[username]; exists {
		return domain.Account{}, domain.ErrUsernameTaken
	}
	account := domain.Account{ID: testAccountID, Username: username, PasswordHash: passwordHash}
	s[username] = account
	return account, nil
}

func (s accountStore) FindByUsername(_ context.Context, username string) (domain.Account, error) {
	account, exists := s[username]
	if !exists {
		return domain.Account{}, domain.ErrAccountNotFound
	}
	return account, nil
}
