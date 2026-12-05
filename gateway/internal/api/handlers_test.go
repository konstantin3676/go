package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	ledgerv1 "gateway/ledger/v1"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

type clientStub struct {
	setBudget          func(context.Context, *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error)
	listBudgets        func(context.Context) (*ledgerv1.ListBudgetsResponse, error)
	addTransaction     func(context.Context, *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error)
	importTransactions func(context.Context, *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error)
	listTransactions   func(context.Context) (*ledgerv1.ListTransactionsResponse, error)
	report             func(context.Context, *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error)
}

func (s *clientStub) SetBudget(ctx context.Context, budget *ledgerv1.CreateBudgetRequest, _ ...grpc.CallOption) (*ledgerv1.Budget, error) {
	return s.setBudget(ctx, budget)
}

func (s *clientStub) ListBudgets(ctx context.Context, _ *emptypb.Empty, _ ...grpc.CallOption) (*ledgerv1.ListBudgetsResponse, error) {
	return s.listBudgets(ctx)
}

func (s *clientStub) AddTransaction(ctx context.Context, tx *ledgerv1.CreateTransactionRequest, _ ...grpc.CallOption) (*ledgerv1.Transaction, error) {
	return s.addTransaction(ctx, tx)
}

func (s *clientStub) ImportTransactions(ctx context.Context, req *ledgerv1.ImportTransactionsRequest, _ ...grpc.CallOption) (*ledgerv1.ImportTransactionsResponse, error) {
	return s.importTransactions(ctx, req)
}

func (s *clientStub) ListTransactions(ctx context.Context, _ *emptypb.Empty, _ ...grpc.CallOption) (*ledgerv1.ListTransactionsResponse, error) {
	return s.listTransactions(ctx)
}

func (s *clientStub) GetReportSummary(ctx context.Context, req *ledgerv1.ReportSummaryRequest, _ ...grpc.CallOption) (*ledgerv1.ReportSummaryResponse, error) {
	return s.report(ctx, req)
}

func performJSONRequest(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(t.Context())
	req.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	return recorder
}

func requireJSONContentType(t *testing.T, response *httptest.ResponseRecorder) {
	t.Helper()
	want := "application/json; charset=utf-8"
	if got := response.Header().Get("Content-Type"); got != want {
		t.Fatalf("Content-Type = %q, want %q", got, want)
	}
}

func requireErrorResponse(t *testing.T, response *httptest.ResponseRecorder, status int, message string) {
	t.Helper()
	if response.Code != status {
		t.Fatalf("status = %d, want %d; body = %s", response.Code, status, response.Body.String())
	}
	requireJSONContentType(t, response)
	var body map[string]string
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if len(body) != 1 || body["error"] != message {
		t.Fatalf("error body = %v, want error %q", body, message)
	}
}

func TestPing(t *testing.T) {
	router := NewHandler(nil).Routes()
	response := performJSONRequest(t, router, http.MethodGet, "/ping", "")
	if response.Code != http.StatusOK || response.Body.String() != "pong" {
		t.Fatalf("GET /ping: status = %d, body = %q; want 200 and pong", response.Code, response.Body.String())
	}
	if got := response.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/plain; charset=utf-8", got)
	}
}

func TestBudgetHandlers(t *testing.T) {
	var saved *ledgerv1.Budget
	setCalls, listCalls := 0, 0
	svc := &clientStub{
		setBudget: func(ctx context.Context, budget *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error) {
			setCalls++
			if ctx != t.Context() || !proto.Equal(budget, &ledgerv1.CreateBudgetRequest{Category: "еда", Limit: 5000}) {
				t.Fatalf("SetBudget arguments = %+v; context forwarded = %v", budget, ctx == t.Context())
			}
			saved = &ledgerv1.Budget{Category: budget.GetCategory(), Limit: budget.GetLimit()}
			return saved, nil
		},
		listBudgets: func(ctx context.Context) (*ledgerv1.ListBudgetsResponse, error) {
			listCalls++
			if ctx != t.Context() {
				t.Fatal("request context was not forwarded")
			}
			return &ledgerv1.ListBudgetsResponse{Budgets: []*ledgerv1.Budget{saved}}, nil
		},
	}
	router := NewHandler(svc).Routes()
	created := performJSONRequest(t, router, http.MethodPost, "/api/budgets", `{"category":"еда","limit":5000}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d; body = %s", created.Code, created.Body.String())
	}
	requireJSONContentType(t, created)
	var budget BudgetResponse
	if err := json.NewDecoder(created.Body).Decode(&budget); err != nil || budget != (BudgetResponse{Category: "еда", Limit: 5000}) {
		t.Fatalf("created budget = %+v, %v", budget, err)
	}
	listed := performJSONRequest(t, router, http.MethodGet, "/api/budgets", "")
	requireJSONContentType(t, listed)
	var budgets []BudgetResponse
	if err := json.NewDecoder(listed.Body).Decode(&budgets); err != nil || listed.Code != http.StatusOK || !reflect.DeepEqual(budgets, []BudgetResponse{budget}) {
		t.Fatalf("budget list = %+v, %v; status = %d", budgets, err, listed.Code)
	}
	if setCalls != 1 || listCalls != 1 {
		t.Fatalf("service calls: set = %d, list = %d", setCalls, listCalls)
	}
}

func TestTransactionHandlers(t *testing.T) {
	want := &ledgerv1.CreateTransactionRequest{Amount: 450, Category: "еда", Description: "ланч", Date: "2025-09-10"}
	saved := &ledgerv1.Transaction{Id: 42, Amount: 450, Category: "еда", Description: "ланч", Date: "2025-09-10"}
	addCalls, listCalls := 0, 0
	svc := &clientStub{
		addTransaction: func(ctx context.Context, tx *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
			addCalls++
			if ctx != t.Context() || !proto.Equal(tx, want) {
				t.Fatalf("AddTransaction arguments = %+v; context forwarded = %v", tx, ctx == t.Context())
			}
			return saved, nil
		},
		listTransactions: func(ctx context.Context) (*ledgerv1.ListTransactionsResponse, error) {
			listCalls++
			if ctx != t.Context() {
				t.Fatal("request context was not forwarded")
			}
			return &ledgerv1.ListTransactionsResponse{Transactions: []*ledgerv1.Transaction{saved}}, nil
		},
	}
	router := NewHandler(svc).Routes()
	created := performJSONRequest(t, router, http.MethodPost, "/api/transactions", `{"amount":450,"category":"еда","description":"ланч","date":"2025-09-10"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d; body = %s", created.Code, created.Body.String())
	}
	requireJSONContentType(t, created)
	var tx TransactionResponse
	if err := json.NewDecoder(created.Body).Decode(&tx); err != nil || tx != (TransactionResponse{ID: 42, Amount: 450, Category: "еда", Description: "ланч", Date: "2025-09-10"}) {
		t.Fatalf("created transaction = %+v, %v", tx, err)
	}
	listed := performJSONRequest(t, router, http.MethodGet, "/api/transactions", "")
	requireJSONContentType(t, listed)
	var transactions []TransactionResponse
	if err := json.NewDecoder(listed.Body).Decode(&transactions); err != nil || listed.Code != http.StatusOK || !reflect.DeepEqual(transactions, []TransactionResponse{tx}) {
		t.Fatalf("transaction list = %+v, %v; status = %d", transactions, err, listed.Code)
	}
	if addCalls != 1 || listCalls != 1 {
		t.Fatalf("service calls: add = %d, list = %d", addCalls, listCalls)
	}
}

func TestMalformedRequestsDoNotCallService(t *testing.T) {
	for _, path := range []string{"/api/budgets", "/api/transactions"} {
		t.Run(path, func(t *testing.T) {
			response := performJSONRequest(t, NewHandler(&clientStub{}).Routes(), http.MethodPost, path, `{"category":`)
			requireErrorResponse(t, response, http.StatusBadRequest, "invalid request body")
		})
	}
}

func TestRPCErrorResponses(t *testing.T) {
	for _, tc := range []struct {
		name, method, path, body string
		rpcErr                   error
		status                   int
		message                  string
	}{
		{"invalid budget", "POST", "/api/budgets", `{"category":"еда","limit":0}`, status.Error(codes.InvalidArgument, "budget limit must be positive"), 400, "budget limit must be positive"},
		{"invalid transaction", "POST", "/api/transactions", `{"amount":-100}`, status.Error(codes.InvalidArgument, "transaction amount must be positive"), 400, "transaction amount must be positive"},
		{"budget exceeded", "POST", "/api/transactions", `{"amount":600,"category":"еда"}`, status.Error(codes.FailedPrecondition, "budget exceeded"), 409, "budget exceeded"},
		{"transaction aborted", "POST", "/api/transactions", `{"amount":600,"category":"еда"}`, status.Error(codes.Aborted, "budget exceeded"), 409, "budget exceeded"},
		{"budget write failed", "POST", "/api/budgets", `{"category":"еда","limit":500}`, status.Error(codes.Internal, "upsert budget: unavailable"), 500, "upsert budget: unavailable"},
		{"transaction write failed", "POST", "/api/transactions", `{"amount":100,"category":"еда"}`, status.Error(codes.Internal, "insert transaction: unavailable"), 500, "insert transaction: unavailable"},
		{"budget list failed", "GET", "/api/budgets", "", status.Error(codes.Internal, "list budgets: unavailable"), 500, "list budgets: unavailable"},
		{"transaction list failed", "GET", "/api/transactions", "", status.Error(codes.Internal, "list transactions: unavailable"), 500, "list transactions: unavailable"},
		{"Ledger unavailable", "GET", "/api/transactions", "", status.Error(codes.Unavailable, "connection refused"), 500, "internal server error"},
		{"report validation error", "GET", "/api/reports/summary?from=2025-09-01&to=2025-09-30", "", status.Error(codes.InvalidArgument, "invalid period"), 400, "from and to must be valid dates with from <= to"},
		{"report failed", "GET", "/api/reports/summary?from=2025-09-01&to=2025-09-30", "", status.Error(codes.Internal, "query report summary: unavailable"), 500, "query report summary: unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			called := func(ctx context.Context) {
				calls++
				if ctx != t.Context() {
					t.Fatal("request context was not forwarded")
				}
			}
			svc := &clientStub{
				setBudget: func(ctx context.Context, _ *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error) {
					called(ctx)
					return nil, tc.rpcErr
				},
				listBudgets: func(ctx context.Context) (*ledgerv1.ListBudgetsResponse, error) {
					called(ctx)
					return nil, tc.rpcErr
				},
				addTransaction: func(ctx context.Context, _ *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
					called(ctx)
					return nil, tc.rpcErr
				},
				listTransactions: func(ctx context.Context) (*ledgerv1.ListTransactionsResponse, error) {
					called(ctx)
					return nil, tc.rpcErr
				},
				report: func(ctx context.Context, _ *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
					called(ctx)
					return nil, tc.rpcErr
				},
			}
			response := performJSONRequest(t, NewHandler(svc).Routes(), tc.method, tc.path, tc.body)
			requireErrorResponse(t, response, tc.status, tc.message)
			if calls != 1 {
				t.Fatalf("service calls = %d, want 1", calls)
			}
		})
	}
}

func TestEmptyLists(t *testing.T) {
	svc := &clientStub{
		listBudgets: func(context.Context) (*ledgerv1.ListBudgetsResponse, error) {
			return &ledgerv1.ListBudgetsResponse{}, nil
		},
		listTransactions: func(context.Context) (*ledgerv1.ListTransactionsResponse, error) {
			return &ledgerv1.ListTransactionsResponse{}, nil
		},
	}
	for _, path := range []string{"/api/budgets", "/api/transactions"} {
		response := performJSONRequest(t, NewHandler(svc).Routes(), http.MethodGet, path, "")
		if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != "[]" {
			t.Fatalf("GET %s: status = %d; body = %s", path, response.Code, response.Body.String())
		}
		requireJSONContentType(t, response)
	}
}

func TestReportSummary(t *testing.T) {
	svc := &clientStub{report: func(ctx context.Context, req *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
		from, to := req.GetFrom(), req.GetTo()
		if ctx != t.Context() || from != "2025-09-01" || to != "2025-09-30" {
			t.Fatalf("report arguments = %q, %q; context forwarded = %v", from, to, ctx == t.Context())
		}
		return &ledgerv1.ReportSummaryResponse{Totals: map[string]float64{"еда": 450.5, "транспорт": 100}}, nil
	}}
	response := performJSONRequest(t, NewHandler(svc).Routes(), http.MethodGet, "/api/reports/summary?from=2025-09-01&to=2025-09-30", "")
	if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != `{"еда":450.5,"транспорт":100}` {
		t.Fatalf("status = %d; body = %s", response.Code, response.Body.String())
	}
	requireJSONContentType(t, response)
}

func TestReportInvalidQueryParametersDoNotCallService(t *testing.T) {
	for _, query := range []string{
		"?from=bad&to=2025-09-30",
		"?from=2025-09-01&to=bad",
		"?from=2025-02-29&to=2025-09-30",
		"?from=2025-09-30&to=2025-09-01",
		"?from=2025-9-01&to=2025-09-30",
	} {
		t.Run(query, func(t *testing.T) {
			response := performJSONRequest(t, NewHandler(&clientStub{}).Routes(), "GET", "/api/reports/summary"+query, "")
			requireErrorResponse(t, response, http.StatusBadRequest, "from and to must be valid dates with from <= to")
		})
	}
}

func TestReportEmptyAndSingleDay(t *testing.T) {
	svc := &clientStub{report: func(_ context.Context, req *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
		if req.GetFrom() != req.GetTo() {
			t.Fatal("single day range not forwarded")
		}
		return &ledgerv1.ReportSummaryResponse{}, nil
	}}
	response := performJSONRequest(t, NewHandler(svc).Routes(), "GET", "/api/reports/summary?from=2025-09-10&to=2025-09-10", "")
	if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != `{}` {
		t.Fatalf("empty report = %d %s", response.Code, response.Body.String())
	}
	requireJSONContentType(t, response)
}

func TestReportDeadline(t *testing.T) {
	finished := false
	svc := &clientStub{report: func(ctx context.Context, _ *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
		<-ctx.Done()
		finished = true
		return nil, status.FromContextError(ctx.Err()).Err()
	}}
	handler := TimeoutMiddleware(10*time.Millisecond, NewHandler(svc).Routes())
	response := performJSONRequest(t, handler, "GET", "/api/reports/summary?from=2025-09-01&to=2025-09-30", "")
	requireErrorResponse(t, response, http.StatusGatewayTimeout, timeoutMessage)
	if !finished {
		t.Fatal("report still running after response")
	}
}

func TestReportRPCDeadline(t *testing.T) {
	svc := &clientStub{report: func(context.Context, *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
		return nil, status.Error(codes.DeadlineExceeded, "report interrupted")
	}}
	response := performJSONRequest(t, NewHandler(svc).Routes(), "GET", "/api/reports/summary?from=2025-09-01&to=2025-09-30", "")
	requireErrorResponse(t, response, http.StatusGatewayTimeout, timeoutMessage)
}

func TestReportMissingQueryParameters(t *testing.T) {
	for _, query := range []string{"", "?from=2025-09-01", "?to=2025-09-30"} {
		response := performJSONRequest(t, NewHandler(&clientStub{}).Routes(), http.MethodGet, "/api/reports/summary"+query, "")
		requireErrorResponse(t, response, http.StatusBadRequest, "from and to query parameters are required")
	}
}
