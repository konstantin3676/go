package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	authv1 "gateway/auth/v1"
	ledgerv1 "gateway/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Handler struct {
	client   ledgerv1.LedgerServiceClient
	auth     authv1.AuthServiceClient
	verifier *TokenVerifier
}

func NewHandler(client ledgerv1.LedgerServiceClient, auth authv1.AuthServiceClient, verifier *TokenVerifier) *Handler {
	return &Handler{client: client, auth: auth, verifier: verifier}
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", handlePing)
	mux.HandleFunc("POST /api/auth/register", h.handleRegister)
	mux.HandleFunc("POST /api/auth/login", h.handleLogin)
	mux.HandleFunc("POST /api/transactions", h.requireBearer(h.HandleCreateTransaction))
	mux.HandleFunc("POST /api/transactions/bulk", h.requireBearer(h.HandleImportTransactions))
	mux.HandleFunc("POST /api/transactions/import.csv", h.requireBearer(h.HandleImportTransactionsCSV))
	mux.HandleFunc("GET "+csvExportPath, h.requireBearer(h.HandleExportTransactionsCSV))
	mux.HandleFunc("GET /api/transactions", h.requireBearer(h.HandleListTransactions))
	mux.HandleFunc("POST /api/budgets", h.requireBearer(h.HandleCreateBudget))
	mux.HandleFunc("GET /api/budgets", h.requireBearer(h.HandleListBudgets))
	mux.HandleFunc("GET /api/reports/summary", h.requireBearer(h.HandleReportSummary))
	return mux
}

func handlePing(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("pong"))
}

func (h *Handler) HandleCreateTransaction(w http.ResponseWriter, r *http.Request) {
	var req CreateTransactionRequest
	if !decodeJSON(r.Body, &req) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	rpcReq, err := req.toProto()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	created, err := h.client.AddTransaction(r.Context(), rpcReq)
	if err != nil {
		writeRPCError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, NewTransactionResponse(created))
}

func (h *Handler) HandleListTransactions(w http.ResponseWriter, r *http.Request) {
	listed, err := h.client.ListTransactions(r.Context(), &emptypb.Empty{})
	if err != nil {
		writeRPCError(w, err)
		return
	}

	transactions := listed.GetTransactions()
	response := make([]TransactionResponse, 0, len(transactions))
	for _, tx := range transactions {
		response = append(response, NewTransactionResponse(tx))
	}

	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) HandleCreateBudget(w http.ResponseWriter, r *http.Request) {
	var req CreateBudgetRequest
	if !decodeJSON(r.Body, &req) {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	minor, err := req.Limit.minor()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	budget, err := h.client.SetBudget(r.Context(), &ledgerv1.CreateBudgetRequest{Category: req.Category, LimitMinor: minor})
	if err != nil {
		writeRPCError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, NewBudgetResponse(budget))
}

func (h *Handler) HandleListBudgets(w http.ResponseWriter, r *http.Request) {
	listed, err := h.client.ListBudgets(r.Context(), &emptypb.Empty{})
	if err != nil {
		writeRPCError(w, err)
		return
	}

	budgets := listed.GetBudgets()
	response := make([]BudgetResponse, 0, len(budgets))
	for _, b := range budgets {
		response = append(response, NewBudgetResponse(b))
	}

	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) HandleReportSummary(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	from, to := query.Get("from"), query.Get("to")
	if from == "" || to == "" {
		writeError(w, http.StatusBadRequest, "from and to query parameters are required")
		return
	}
	fromDate, fromErr := time.Parse(time.DateOnly, from)
	toDate, toErr := time.Parse(time.DateOnly, to)
	if fromErr != nil || toErr != nil || fromDate.Year() < 1 || toDate.Year() < 1 ||
		fromDate.Format(time.DateOnly) != from || toDate.Format(time.DateOnly) != to || fromDate.After(toDate) {
		writeError(w, http.StatusBadRequest, "from and to must be valid dates with from <= to")
		return
	}
	format := query.Get("format")
	if query.Has("format") && format != "full" {
		writeError(w, http.StatusBadRequest, "unknown report format")
		return
	}
	report, err := h.client.GetReportSummary(r.Context(), &ledgerv1.ReportSummaryRequest{From: from, To: to})
	if err != nil {
		if status.Code(err) == codes.InvalidArgument {
			writeError(w, http.StatusBadRequest, "from and to must be valid dates with from <= to")
			return
		}
		writeRPCError(w, err)
		return
	}

	if format == "full" {
		writeJSON(w, http.StatusOK, newReportSummaryResponse(report))
		return
	}
	summary := make(map[string]json.Number, len(report.GetCategories()))
	for _, row := range report.GetCategories() {
		if spent := row.GetSpentDecimal(); strings.TrimLeft(spent, "0.") != "" {
			summary[row.GetCategory()] = json.Number(spent)
		}
	}
	writeJSON(w, http.StatusOK, summary)
}

func writeRPCError(w http.ResponseWriter, err error) {
	rpcStatus := status.Convert(err)
	switch rpcStatus.Code() {
	case codes.DeadlineExceeded, codes.Canceled:
		writeError(w, http.StatusGatewayTimeout, timeoutMessage)
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, rpcStatus.Message())
	case codes.Unauthenticated:
		writeBearerError(w)
	case codes.FailedPrecondition:
		writeError(w, http.StatusConflict, "budget exceeded")
	default:
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}
