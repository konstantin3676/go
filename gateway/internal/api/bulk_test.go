package api

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	ledgerv1 "gateway/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

const bulkPath = "/api/transactions/bulk"

func TestImportTransactionsHandlerMixed(t *testing.T) {
	want := ImportSummary{Accepted: 1, Rejected: 2, Errors: []ImportError{
		{Index: 0, Error: "invalid transaction category"},
		{Index: 1, Error: "amount or limit must be between 0.01 and 999999999999.99 in whole kopecks"},
	}}
	svc := &clientStub{importTransactions: func(ctx context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
		wantReq := &ledgerv1.ImportTransactionsRequest{
			Transactions: []*ledgerv1.CreateTransactionRequest{
				{AmountMinor: 100},
				{AmountMinor: 1800, Category: "food", Description: "lunch", Date: "2025-09-10"},
			},
			Workers: 3,
		}
		if !forwarded(ctx, t) || !proto.Equal(req, wantReq) {
			t.Fatalf("import args = %+v, context forwarded = %v", req, forwarded(ctx, t))
		}
		return &ledgerv1.ImportTransactionsResponse{Accepted: 1, Rejected: 1, Errors: []*ledgerv1.ImportTransactionError{
			{Index: 0, Error: "invalid transaction category"},
		}}, nil
	}}
	response := performJSONRequest(t, testHandler(t, svc).Routes(), http.MethodPost, bulkPath+"?workers=3", `[
		{"amount":1},
		{"amount":-1,"category":"books"},
		{"amount":18,"category":"food","description":"lunch","date":"2025-09-10"}
	]`)
	requireImportSummary(t, response.Code, response.Body.Bytes(), want)
	requireJSONContentType(t, response)
}

func TestImportTransactionsHandlerEmptyAndDefaultWorkers(t *testing.T) {
	want := ImportSummary{Errors: []ImportError{}}
	svc := &clientStub{importTransactions: func(_ context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
		if len(req.GetTransactions()) != 0 || req.GetWorkers() != 4 {
			t.Fatalf("import args = %+v; want empty batch, 4 workers", req)
		}
		return &ledgerv1.ImportTransactionsResponse{}, nil
	}}
	response := performJSONRequest(t, testHandler(t, svc).Routes(), http.MethodPost, bulkPath, `[]`)
	requireImportSummary(t, response.Code, response.Body.Bytes(), want)
	if got := response.Body.String(); got != "{\"accepted\":0,\"rejected\":0,\"errors\":[]}\n" {
		t.Fatalf("unexpected JSON shape: %s", got)
	}
}

func TestImportTransactionsHandlerInvalidInput(t *testing.T) {
	router := testHandler(t, &clientStub{}).Routes()
	for _, body := range []string{``, `{}`, `null`, `[null]`, `[1]`, `[{"amount":"18"}]`, `[`, `[] {}`} {
		t.Run("body="+body, func(t *testing.T) {
			response := performJSONRequest(t, router, http.MethodPost, bulkPath, body)
			requireErrorResponse(t, response, http.StatusBadRequest, "expected a JSON array of transactions")
		})
	}
	for _, query := range []string{"workers=", "workers=-1", "workers=0", "workers=33", "workers=x", "workers=4&workers=5"} {
		t.Run(query, func(t *testing.T) {
			response := performJSONRequest(t, router, http.MethodPost, bulkPath+"?"+query, `[]`)
			requireErrorResponse(t, response, http.StatusBadRequest, "workers must be a single integer from 1 to 32")
		})
	}
}

func TestImportTransactionsHandlerCancellation(t *testing.T) {
	svc := &clientStub{importTransactions: func(context.Context, *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
		return nil, status.Error(codes.Canceled, "canceled by Ledger")
	}}
	response := performJSONRequest(t, testHandler(t, svc).Routes(), http.MethodPost, bulkPath, `[{"amount":1,"category":"food"}]`)
	requireErrorResponse(t, response, http.StatusGatewayTimeout, timeoutMessage)
}

func TestImportTransactionsHandlerDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		svc := &clientStub{importTransactions: func(ctx context.Context, _ *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
			<-ctx.Done()
			return nil, status.FromContextError(ctx.Err()).Err()
		}}
		router := TimeoutMiddleware(time.Second, testHandler(t, svc).Routes())
		response := performJSONRequest(t, router, http.MethodPost, bulkPath, `[{"amount":1,"category":"food"}]`)
		requireErrorResponse(t, response, http.StatusGatewayTimeout, timeoutMessage)
	})
}

func requireImportSummary(t *testing.T, status int, body []byte, want ImportSummary) {
	t.Helper()
	var got ImportSummary
	if err := json.Unmarshal(body, &got); err != nil || status != http.StatusOK || !reflect.DeepEqual(got, want) {
		t.Fatalf("import response = %s, status = %d, decode error = %v; want %+v and 200", body, status, err, want)
	}
}
