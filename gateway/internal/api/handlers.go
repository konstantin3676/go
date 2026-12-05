package api

import (
	"encoding/json"
	"net/http"
	"time"

	ledgerv1 "gateway/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Handler struct {
	client ledgerv1.LedgerServiceClient
}

func NewHandler(client ledgerv1.LedgerServiceClient) *Handler {
	return &Handler{client: client}
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /ping", handlePing)
	mux.HandleFunc("POST /api/transactions", h.HandleCreateTransaction)
	mux.HandleFunc("POST /api/transactions/bulk", h.HandleImportTransactions)
	mux.HandleFunc("GET /api/transactions", h.HandleListTransactions)
	mux.HandleFunc("POST /api/budgets", h.HandleCreateBudget)
	mux.HandleFunc("GET /api/budgets", h.HandleListBudgets)
	mux.HandleFunc("GET /api/reports/summary", h.HandleReportSummary)
	return mux
}

func handlePing(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("pong"))
}

func (h *Handler) HandleCreateTransaction(w http.ResponseWriter, r *http.Request) {
	var req CreateTransactionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	created, err := h.client.AddTransaction(r.Context(), req.toProto())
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	budget, err := h.client.SetBudget(r.Context(), req.toProto())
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
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if from == "" || to == "" {
		writeError(w, http.StatusBadRequest, "from and to query parameters are required")
		return
	}
	fromDate, fromErr := time.Parse(time.DateOnly, from)
	toDate, toErr := time.Parse(time.DateOnly, to)
	if fromErr != nil || toErr != nil || fromDate.After(toDate) {
		writeError(w, http.StatusBadRequest, "from and to must be valid dates with from <= to")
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

	summary := report.GetTotals()
	if summary == nil {
		summary = map[string]float64{}
	}
	writeJSON(w, http.StatusOK, summary)
}

func writeRPCError(w http.ResponseWriter, err error) {
	rpcStatus := status.Convert(err)
	switch rpcStatus.Code() {
	case codes.DeadlineExceeded:
		writeError(w, http.StatusGatewayTimeout, timeoutMessage)
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, rpcStatus.Message())
	case codes.FailedPrecondition, codes.Aborted:
		writeError(w, http.StatusConflict, "budget exceeded")
	case codes.Internal:
		writeError(w, http.StatusInternalServerError, rpcStatus.Message())
	default:
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}
