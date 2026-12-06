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
	t.Setenv("GRPC_TLS_MODE", "")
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
	t.Setenv("GRPC_TLS_MODE", "")
	t.Setenv("JWT_PUBLIC_KEY_B64", "")
	if err := run(t.Context()); err == nil || !strings.Contains(err.Error(), "JWT_PUBLIC_KEY_B64") {
		t.Fatalf("run() error = %v, want JWT configuration error", err)
	}
}

func TestLedgerTLSRejectsMissingFiles(t *testing.T) {
	t.Setenv("GRPC_TLS_MODE", "tls")
	t.Setenv("GRPC_TLS_CERT_FILE", "")
	t.Setenv("GRPC_TLS_KEY_FILE", "")
	t.Setenv("GRPC_TLS_CA_FILE", "")
	if _, err := serverTransport(); err == nil {
		t.Fatal("serverTransport() accepted missing certificate and key")
	}
	if err := checkHealth(t.Context()); err == nil || !strings.Contains(err.Error(), "GRPC_TLS_CA_FILE") {
		t.Fatalf("checkHealth() error = %v, want missing CA error", err)
	}
}
