package api

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	authv1 "gateway/auth/v1"
	ledgerv1 "gateway/ledger/v1"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

var testKey = sync.OnceValues(func() (*rsa.PrivateKey, error) { return rsa.GenerateKey(rand.Reader, 2048) })

func testHandler(t *testing.T, client ledgerv1.LedgerServiceClient) *Handler {
	t.Helper()
	key, err := testKey()
	if err != nil {
		t.Fatal(err)
	}
	public := pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&key.PublicKey)})
	verifier, err := NewTokenVerifier(base64.StdEncoding.EncodeToString(public))
	if err != nil {
		t.Fatal(err)
	}
	return NewHandler(client, nil, verifier)
}

func testBearer(t *testing.T, issued time.Time) string {
	t.Helper()
	key, err := testKey()
	if err != nil {
		t.Fatal(err)
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": "cashcraft-auth", "aud": "cashcraft-api", "sub": "11111111-1111-4111-8111-111111111111",
		"iat": issued.Unix(), "exp": issued.Add(15 * time.Minute).Unix(),
	})
	token.Header["typ"] = "at+jwt"
	encoded, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return "Bearer " + encoded
}

type requestContextKey struct{}

func forwarded(ctx context.Context, t *testing.T) bool {
	md, _ := metadata.FromOutgoingContext(ctx)
	values := md.Get("authorization")
	return ctx.Value(requestContextKey{}) == t && len(values) == 1 && strings.HasPrefix(values[0], "Bearer ")
}

type clientStub struct {
	setBudget          func(context.Context, *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error)
	listBudgets        func(context.Context) (*ledgerv1.ListBudgetsResponse, error)
	addTransaction     func(context.Context, *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error)
	importTransactions func(context.Context, *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error)
	exportCSV          func(context.Context) (ledgerv1.LedgerService_ExportTransactionsCSVClient, error)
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

func (s *clientStub) ImportTransactionsCSV(context.Context, *ledgerv1.ImportTransactionsCSVRequest, ...grpc.CallOption) (*ledgerv1.ImportTransactionsCSVResponse, error) {
	panic("unexpected CSV import")
}

func (s *clientStub) ExportTransactionsCSV(ctx context.Context, _ *emptypb.Empty, _ ...grpc.CallOption) (ledgerv1.LedgerService_ExportTransactionsCSVClient, error) {
	return s.exportCSV(ctx)
}

func (s *clientStub) ListTransactions(ctx context.Context, _ *emptypb.Empty, _ ...grpc.CallOption) (*ledgerv1.ListTransactionsResponse, error) {
	return s.listTransactions(ctx)
}

func (s *clientStub) GetReportSummary(ctx context.Context, req *ledgerv1.ReportSummaryRequest, _ ...grpc.CallOption) (*ledgerv1.ReportSummaryResponse, error) {
	return s.report(ctx, req)
}

type authStub struct {
	authv1.AuthServiceClient
}

func (authStub) Register(_ context.Context, req *authv1.RegisterRequest, _ ...grpc.CallOption) (*authv1.RegisterResponse, error) {
	return &authv1.RegisterResponse{Id: "11111111-1111-4111-8111-111111111111", Username: req.GetUsername()}, nil
}

func (authStub) Login(_ context.Context, req *authv1.LoginRequest, _ ...grpc.CallOption) (*authv1.LoginResponse, error) {
	if req.GetPassword() != "test-password" {
		return nil, status.Error(codes.Unauthenticated, "internal Auth detail")
	}
	return &authv1.LoginResponse{AccessToken: "signed-token", TokenType: "Bearer", ExpiresIn: 900}, nil
}

func TestAuthRoutesArePublic(t *testing.T) {
	handler := NewHandler(nil, authStub{}, nil).Routes()
	const credentials = `{"username":"demo-user","password":"test-password"}`
	register := performJSONRequest(t, handler, http.MethodPost, "/api/auth/register", credentials)
	if register.Code != http.StatusCreated || register.Body.String() != "{\"id\":\"11111111-1111-4111-8111-111111111111\",\"username\":\"demo-user\"}\n" {
		t.Fatalf("register = %d %s", register.Code, register.Body.String())
	}
	login := performJSONRequest(t, handler, http.MethodPost, "/api/auth/login", credentials)
	if login.Code != http.StatusOK || login.Header().Get("Cache-Control") != "no-store" || login.Body.String() != "{\"access_token\":\"signed-token\",\"token_type\":\"Bearer\",\"expires_in\":900}\n" {
		t.Fatalf("login = %d %s", login.Code, login.Body.String())
	}
	badLogin := performJSONRequest(t, handler, http.MethodPost, "/api/auth/login", `{"username":"demo-user","password":"wrong"}`)
	requireErrorResponse(t, badLogin, http.StatusUnauthorized, "invalid credentials")
	if badLogin.Header().Get("WWW-Authenticate") != "" {
		t.Fatal("login failure unexpectedly challenges for a Bearer token")
	}
}

func TestFinancialRouteRejectsMissingExpiredAndDuplicateBearer(t *testing.T) {
	handler := testHandler(t, nil).Routes()
	valid := testBearer(t, time.Now())
	for name, headers := range map[string][]string{
		"missing":   nil,
		"expired":   {testBearer(t, time.Now().Add(-20*time.Minute))},
		"duplicate": {valid, valid},
	} {
		t.Run(name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/budgets", nil)
			for _, header := range headers {
				req.Header.Add("Authorization", header)
			}
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			requireErrorResponse(t, response, http.StatusUnauthorized, "invalid or missing access token")
			if response.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Fatal("financial route did not challenge for a Bearer token")
			}
		})
	}
}

func performJSONRequest(t *testing.T, handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	ctx := context.WithValue(t.Context(), requestContextKey{}, t)
	req := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", "application/json")
	if strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/api/auth/") {
		req.Header.Set("Authorization", testBearer(t, time.Now()))
	}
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
	router := NewHandler(nil, nil, nil).Routes()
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
			if !forwarded(ctx, t) || !proto.Equal(budget, &ledgerv1.CreateBudgetRequest{Category: "еда", LimitMinor: 500000}) {
				t.Fatalf("SetBudget arguments = %+v; context forwarded = %v", budget, forwarded(ctx, t))
			}
			saved = &ledgerv1.Budget{Category: budget.GetCategory(), LimitMinor: budget.GetLimitMinor()}
			return saved, nil
		},
		listBudgets: func(ctx context.Context) (*ledgerv1.ListBudgetsResponse, error) {
			listCalls++
			if !forwarded(ctx, t) {
				t.Fatal("request context was not forwarded")
			}
			return &ledgerv1.ListBudgetsResponse{Budgets: []*ledgerv1.Budget{saved}}, nil
		},
	}
	router := testHandler(t, svc).Routes()
	created := performJSONRequest(t, router, http.MethodPost, "/api/budgets", `{"category":"еда","limit":5000}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d; body = %s", created.Code, created.Body.String())
	}
	requireJSONContentType(t, created)
	var budget BudgetResponse
	if err := json.NewDecoder(created.Body).Decode(&budget); err != nil || budget != (BudgetResponse{Category: "еда", Limit: "5000.00"}) {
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
	want := &ledgerv1.CreateTransactionRequest{AmountMinor: 99999999999999, Category: "еда", Description: "ланч", Date: "2025-09-10"}
	saved := &ledgerv1.Transaction{Id: 42, AmountMinor: want.AmountMinor, Category: "еда", Description: "ланч", Date: "2025-09-10"}
	addCalls, listCalls := 0, 0
	svc := &clientStub{
		addTransaction: func(ctx context.Context, tx *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
			addCalls++
			if !forwarded(ctx, t) || !proto.Equal(tx, want) {
				t.Fatalf("AddTransaction arguments = %+v; context forwarded = %v", tx, forwarded(ctx, t))
			}
			return saved, nil
		},
		listTransactions: func(ctx context.Context) (*ledgerv1.ListTransactionsResponse, error) {
			listCalls++
			if !forwarded(ctx, t) {
				t.Fatal("request context was not forwarded")
			}
			return &ledgerv1.ListTransactionsResponse{Transactions: []*ledgerv1.Transaction{saved}}, nil
		},
	}
	router := testHandler(t, svc).Routes()
	created := performJSONRequest(t, router, http.MethodPost, "/api/transactions", `{"amount":999999999999.9900,"category":"еда","description":"ланч","date":"2025-09-10"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create status = %d; body = %s", created.Code, created.Body.String())
	}
	requireJSONContentType(t, created)
	var tx TransactionResponse
	if err := json.NewDecoder(created.Body).Decode(&tx); err != nil || tx != (TransactionResponse{ID: 42, Amount: "999999999999.99", Category: "еда", Description: "ланч", Date: "2025-09-10"}) {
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
			response := performJSONRequest(t, testHandler(t, &clientStub{}).Routes(), http.MethodPost, path, `{"category":`)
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
		{"invalid budget", "POST", "/api/budgets", `{"category":" ","limit":1}`, status.Error(codes.InvalidArgument, "invalid budget category"), 400, "invalid budget category"},
		{"invalid transaction", "POST", "/api/transactions", `{"amount":100}`, status.Error(codes.InvalidArgument, "invalid transaction category"), 400, "invalid transaction category"},
		{"budget exceeded", "POST", "/api/transactions", `{"amount":600,"category":"еда"}`, status.Error(codes.FailedPrecondition, "budget exceeded"), 409, "budget exceeded"},
		{"transaction aborted", "POST", "/api/transactions", `{"amount":600,"category":"еда"}`, status.Error(codes.Aborted, "transaction aborted"), 500, "internal server error"},
		{"budget write failed", "POST", "/api/budgets", `{"category":"еда","limit":500}`, status.Error(codes.Internal, "upsert budget: unavailable"), 500, "internal server error"},
		{"transaction write failed", "POST", "/api/transactions", `{"amount":100,"category":"еда"}`, status.Error(codes.Internal, "insert transaction: unavailable"), 500, "internal server error"},
		{"budget list failed", "GET", "/api/budgets", "", status.Error(codes.Internal, "list budgets: unavailable"), 500, "internal server error"},
		{"transaction list failed", "GET", "/api/transactions", "", status.Error(codes.Internal, "list transactions: unavailable"), 500, "internal server error"},
		{"Ledger unavailable", "GET", "/api/transactions", "", status.Error(codes.Unavailable, "connection refused"), 500, "internal server error"},
		{"report validation error", "GET", "/api/reports/summary?from=2025-09-01&to=2025-09-30", "", status.Error(codes.InvalidArgument, "invalid period"), 400, "from and to must be valid dates with from <= to"},
		{"report failed", "GET", "/api/reports/summary?from=2025-09-01&to=2025-09-30", "", status.Error(codes.Internal, "query report summary: unavailable"), 500, "internal server error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			called := func(ctx context.Context) {
				calls++
				if !forwarded(ctx, t) {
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
			response := performJSONRequest(t, testHandler(t, svc).Routes(), tc.method, tc.path, tc.body)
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
		response := performJSONRequest(t, testHandler(t, svc).Routes(), http.MethodGet, path, "")
		if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != "[]" {
			t.Fatalf("GET %s: status = %d; body = %s", path, response.Code, response.Body.String())
		}
		requireJSONContentType(t, response)
	}
}

func TestReportSummary(t *testing.T) {
	svc := &clientStub{report: func(ctx context.Context, req *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
		from, to := req.GetFrom(), req.GetTo()
		if !forwarded(ctx, t) || from != "2025-09-01" || to != "2025-09-30" {
			t.Fatalf("report arguments = %q, %q; context forwarded = %v", from, to, forwarded(ctx, t))
		}
		limit, zero := "500.00", "0.00"
		return &ledgerv1.ReportSummaryResponse{
			From: from, To: to, TotalDecimal: "12345678901234567990.12",
			Categories: []*ledgerv1.ReportCategory{
				{Category: "транспорт", SpentDecimal: "100"},
				{Category: "книги", SpentDecimal: "0.00", BudgetLimitDecimal: &limit, BudgetUsagePercentDecimal: &zero},
				{Category: "еда", SpentDecimal: "12345678901234567890.12"},
			},
		}, nil
	}}
	handler := testHandler(t, svc).Routes()
	const path = "/api/reports/summary?from=2025-09-01&to=2025-09-30"
	for format, want := range map[string]string{
		"": `{"еда":12345678901234567890.12,"транспорт":100}`,
		"&format=full": `{"from":"2025-09-01","to":"2025-09-30","total":12345678901234567990.12,"categories":[` +
			`{"category":"еда","spent":12345678901234567890.12,"budget_limit":null,"budget_usage_percent":null},` +
			`{"category":"книги","spent":0.00,"budget_limit":500.00,"budget_usage_percent":0.00},` +
			`{"category":"транспорт","spent":100,"budget_limit":null,"budget_usage_percent":null}]}`,
	} {
		response := performJSONRequest(t, handler, http.MethodGet, path+format, "")
		if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != want {
			t.Fatalf("format %q: status = %d; body = %s", format, response.Code, response.Body.String())
		}
		requireJSONContentType(t, response)
	}
}

func TestReportInvalidQueryParametersDoNotCallService(t *testing.T) {
	for _, query := range []string{
		"?from=bad&to=2025-09-30",
		"?from=2025-09-01&to=bad",
		"?from=2025-02-29&to=2025-09-30",
		"?from=2025-09-30&to=2025-09-01",
		"?from=2025-9-01&to=2025-09-30",
		"?from=0000-01-01&to=2025-09-30",
		"?from=2025-09-1&to=2025-09-30",
	} {
		t.Run(query, func(t *testing.T) {
			response := performJSONRequest(t, testHandler(t, &clientStub{}).Routes(), "GET", "/api/reports/summary"+query, "")
			requireErrorResponse(t, response, http.StatusBadRequest, "from and to must be valid dates with from <= to")
		})
	}
}

func TestReportRejectsUnknownFormat(t *testing.T) {
	for _, format := range []string{"csv", ""} {
		response := performJSONRequest(t, testHandler(t, &clientStub{}).Routes(), http.MethodGet,
			"/api/reports/summary?from=2025-09-10&to=2025-09-10&format="+format, "")
		requireErrorResponse(t, response, http.StatusBadRequest, "unknown report format")
	}
}

func TestReportEmptyAndSingleDay(t *testing.T) {
	svc := &clientStub{report: func(_ context.Context, req *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
		if req.GetFrom() != req.GetTo() {
			t.Fatal("single day range not forwarded")
		}
		return &ledgerv1.ReportSummaryResponse{From: req.GetFrom(), To: req.GetTo(), TotalDecimal: "0.00"}, nil
	}}
	handler := testHandler(t, svc).Routes()
	const path = "/api/reports/summary?from=2025-09-10&to=2025-09-10"
	for format, want := range map[string]string{
		"":             `{}`,
		"&format=full": `{"from":"2025-09-10","to":"2025-09-10","total":0.00,"categories":[]}`,
	} {
		response := performJSONRequest(t, handler, http.MethodGet, path+format, "")
		if response.Code != http.StatusOK || strings.TrimSpace(response.Body.String()) != want {
			t.Fatalf("format %q: empty report = %d %s", format, response.Code, response.Body.String())
		}
		requireJSONContentType(t, response)
	}
}

func TestReportDeadline(t *testing.T) {
	finished := false
	svc := &clientStub{report: func(ctx context.Context, _ *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
		<-ctx.Done()
		finished = true
		return nil, status.FromContextError(ctx.Err()).Err()
	}}
	handler := TimeoutMiddleware(10*time.Millisecond, testHandler(t, svc).Routes())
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
	response := performJSONRequest(t, testHandler(t, svc).Routes(), "GET", "/api/reports/summary?from=2025-09-01&to=2025-09-30", "")
	requireErrorResponse(t, response, http.StatusGatewayTimeout, timeoutMessage)
}

func TestReportMissingQueryParameters(t *testing.T) {
	for _, query := range []string{"", "?from=2025-09-01", "?to=2025-09-30"} {
		response := performJSONRequest(t, testHandler(t, &clientStub{}).Routes(), http.MethodGet, "/api/reports/summary"+query, "")
		requireErrorResponse(t, response, http.StatusBadRequest, "from and to query parameters are required")
	}
}
