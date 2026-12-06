package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	ledgerv1 "gateway/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type csvStreamStub struct {
	ledgerv1.LedgerService_ExportTransactionsCSVClient
	recv func() (*ledgerv1.ExportTransactionsCSVResponse, error)
}

func (s csvStreamStub) Recv() (*ledgerv1.ExportTransactionsCSVResponse, error) { return s.recv() }

func TestCSVExportWaitsForStreamCompletion(t *testing.T) {
	for _, tt := range []struct {
		name string
		end  error
		code int
	}{
		{"complete", io.EOF, http.StatusOK},
		{"failed", status.Error(codes.Internal, "read failed"), http.StatusInternalServerError},
		{"deadline", status.Error(codes.DeadlineExceeded, "too slow"), http.StatusGatewayTimeout},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const header = "amount,category,description,date\n"
			calls := 0
			client := &clientStub{exportCSV: func(ctx context.Context) (ledgerv1.LedgerService_ExportTransactionsCSVClient, error) {
				if !forwarded(ctx, t) {
					t.Fatal("Bearer metadata missing")
				}
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("deadline missing")
				}
				return csvStreamStub{recv: func() (*ledgerv1.ExportTransactionsCSVResponse, error) {
					calls++
					if calls == 1 {
						return &ledgerv1.ExportTransactionsCSVResponse{Content: []byte(header)}, nil
					}
					return nil, tt.end
				}}, nil
			}}
			handler := TimeoutMiddleware(time.Minute, testHandler(t, client).Routes())
			req := httptest.NewRequest(http.MethodGet, csvExportPath, nil)
			req = req.WithContext(context.WithValue(t.Context(), requestContextKey{}, t))
			req.Header.Set("Authorization", testBearer(t, time.Now()))
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			if calls != 2 || res.Code != tt.code {
				t.Fatalf("calls=%d status=%d body=%s", calls, res.Code, res.Body)
			}
			if tt.code == http.StatusOK {
				if res.Header().Get("Content-Disposition") != `attachment; filename="transactions.csv"` || res.Body.String() != header {
					t.Fatalf("response = %v %q", res.Header(), res.Body)
				}
			} else if res.Header().Get("Content-Disposition") != "" || res.Header().Get("Content-Type") != "application/json; charset=utf-8" || strings.Contains(res.Body.String(), header) {
				t.Fatalf("partial CSV exposed: %v %q", res.Header(), res.Body)
			}
		})
	}
}

func TestCSVRoutesRejectMissingOrExpiredBearer(t *testing.T) {
	handler := testHandler(t, nil).Routes()
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodPost, "/api/transactions/import.csv", nil),
		httptest.NewRequest(http.MethodGet, csvExportPath, nil),
	} {
		for _, bearer := range []string{"", testBearer(t, time.Now().Add(-time.Hour))} {
			req.Header.Set("Authorization", bearer)
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			if res.Code != http.StatusUnauthorized || res.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatalf("%s: response = %d %v %s", req.URL, res.Code, res.Header(), res.Body)
			}
		}
	}
}
