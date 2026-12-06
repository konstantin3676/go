package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"strings"
	"testing"
)

func TestRunStopsOnInitializationError(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	publicKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)})
	t.Setenv("JWT_PUBLIC_KEY_B64", base64.StdEncoding.EncodeToString(publicKey))
	t.Setenv("DATABASE_URL", "postgres://postgres:postgres@localhost:5432/cashapp?sslmode=disable")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err = run(ctx)
	if !errors.Is(err, context.Canceled) || !strings.HasPrefix(err.Error(), "initialize Ledger:") {
		t.Fatalf("run() error = %v, want Ledger initialization error", err)
	}
}

func TestRunRejectsMissingPublicKey(t *testing.T) {
	t.Setenv("JWT_PUBLIC_KEY_B64", "")
	if err := run(t.Context()); err == nil || !strings.Contains(err.Error(), "JWT_PUBLIC_KEY_B64") {
		t.Fatalf("run() error = %v, want JWT configuration error", err)
	}
}
