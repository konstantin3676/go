package grpcserver

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"testing"
	"time"

	"ledger/internal/domain"
	"ledger/internal/repository/memory"
	"ledger/internal/service"
	ledgerv1 "ledger/ledger/v1"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func TestGetReportSummary(t *testing.T) {
	const owner = "11111111-1111-4111-8111-111111111111"
	const day = "2025-09-10"
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)})
	verifier, err := NewTokenVerifier(base64.StdEncoding.EncodeToString(publicPEM))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.RegisteredClaims{
		Issuer: "cashcraft-auth", Subject: owner, Audience: jwt.ClaimStrings{"cashcraft-api"},
		IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(time.Minute)),
	})
	token.Header["typ"] = "at+jwt"
	signed, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	ctx := metadata.NewIncomingContext(t.Context(), metadata.Pairs("authorization", "Bearer "+signed))
	svc := service.New(memory.NewStore())
	srv := New(svc, verifier)
	if _, err := svc.SetBudget(ctx, owner, domain.Budget{Category: "Books", Limit: 3200}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddTransaction(ctx, owner, domain.Transaction{Category: "Taxi", Amount: 4, Date: day}); err != nil {
		t.Fatal(err)
	}
	req := &ledgerv1.ReportSummaryRequest{From: day, To: day}
	limit, zero := "32.00", "0.00"
	want := &ledgerv1.ReportSummaryResponse{
		From: day, To: day, TotalDecimal: "0.04", TotalsDecimal: map[string]string{"taxi": "0.04"},
		Categories: []*ledgerv1.ReportCategory{
			{Category: "books", SpentDecimal: zero, BudgetLimitDecimal: &limit, BudgetUsagePercentDecimal: &zero},
			{Category: "taxi", SpentDecimal: "0.04"},
		},
	}
	if got, err := srv.GetReportSummary(ctx, req); err != nil || !proto.Equal(got, want) {
		t.Fatalf("GetReportSummary() = %v, %v; want %v", got, err, want)
	}
	if _, err := srv.GetReportSummary(ctx, &ledgerv1.ReportSummaryRequest{From: day}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("missing date = %v; want InvalidArgument", err)
	}
	if _, err := srv.GetReportSummary(t.Context(), req); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("missing token = %v; want Unauthenticated", err)
	}
}

func TestRPCError(t *testing.T) {
	for _, tt := range []struct {
		err  error
		code codes.Code
		msg  string
	}{
		{&service.ValidationError{Err: errors.New("invalid amount")}, codes.InvalidArgument, "invalid amount"},
		{service.ErrCSVLimitExceeded, codes.ResourceExhausted, service.ErrCSVLimitExceeded.Error()},
		{fmt.Errorf("%w for category food", domain.ErrBudgetExceeded), codes.FailedPrecondition, "budget exceeded"},
		{errors.New("query failed"), codes.Internal, "internal server error"},
		{fmt.Errorf("report: %w", context.DeadlineExceeded), codes.DeadlineExceeded, "report: context deadline exceeded"},
		{context.Canceled, codes.Canceled, "context canceled"},
	} {
		t.Run(tt.code.String(), func(t *testing.T) {
			got := status.Convert(rpcError(tt.err))
			if got.Code() != tt.code || got.Message() != tt.msg {
				t.Fatalf("status = (%v, %q), want (%v, %q)", got.Code(), got.Message(), tt.code, tt.msg)
			}
		})
	}
}
