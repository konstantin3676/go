package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"strings"
	"testing"
	"time"

	"gateway/internal/api"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestRunStopsOnInitializationError(t *testing.T) {
	t.Setenv("GRPC_TLS_MODE", "")
	t.Setenv("REQUEST_TIMEOUT", "")
	t.Setenv("LEDGER_ADDR", "localhost:50051")
	t.Setenv("GATEWAY_PORT", "")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	t.Setenv("JWT_PUBLIC_KEY_B64", "")
	if err := run(ctx); err == nil || !strings.HasPrefix(err.Error(), "initialize Gateway JWT verification:") {
		t.Fatalf("run() error = %v, want missing public key error", err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	public := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)})
	t.Setenv("JWT_PUBLIC_KEY_B64", base64.StdEncoding.EncodeToString(public))
	err = run(ctx)
	if status.Code(err) != codes.Canceled || !strings.HasPrefix(err.Error(), "check Ledger at localhost:50051:") {
		t.Fatalf("run() error = %v, want Ledger readiness error", err)
	}
}

func TestGRPCTransportRejectsInvalidTLSConfiguration(t *testing.T) {
	for _, mode := range []string{"tls", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("GRPC_TLS_MODE", mode)
			t.Setenv("GRPC_TLS_CA_FILE", "")
			if _, err := grpcTransport("ledger"); err == nil {
				t.Fatal("grpcTransport() accepted invalid TLS configuration")
			}
		})
	}
}

func TestRequestTimeout(t *testing.T) {
	for _, tc := range []struct {
		value   string
		want    time.Duration
		invalid bool
	}{
		{"", api.DefaultRequestTimeout, false},
		{"50ms", 50 * time.Millisecond, false},
		{"bad", 0, true},
		{"0s", 0, true},
		{"-1s", 0, true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("REQUEST_TIMEOUT", tc.value)
			got, err := requestTimeout()
			if got != tc.want || (err != nil) != tc.invalid {
				t.Fatalf("requestTimeout() = %v, %v", got, err)
			}
		})
	}
}
