package api

import (
	"net/http"
	"net/url"
	"sort"
	"strconv"

	ledgerv1 "gateway/ledger/v1"
)

const (
	defaultImportWorkers = 4
	maxImportWorkers     = 32
)

func (h *Handler) HandleImportTransactions(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid query parameters")
		return
	}
	workers := defaultImportWorkers
	if values, ok := query["workers"]; ok {
		workers, err = strconv.Atoi(values[0])
		if len(values) != 1 || err != nil || workers < 1 || workers > maxImportWorkers {
			writeError(w, http.StatusBadRequest, "workers must be a single integer from 1 to "+strconv.Itoa(maxImportWorkers))
			return
		}
	}

	var batch []*CreateTransactionRequest
	if !decodeJSON(r.Body, &batch) || batch == nil {
		writeError(w, http.StatusBadRequest, "expected a JSON array of transactions")
		return
	}
	transactions := make([]*ledgerv1.CreateTransactionRequest, 0, len(batch))
	indexes := make([]int64, 0, len(batch))
	response := ImportSummary{Errors: []ImportError{}}
	for i, req := range batch {
		if req == nil {
			writeError(w, http.StatusBadRequest, "expected a JSON array of transactions")
			return
		}
		transaction, err := req.toProto()
		if err != nil {
			response.Rejected++
			response.Errors = append(response.Errors, ImportError{Index: int64(i), Error: err.Error()})
			continue
		}
		transactions = append(transactions, transaction)
		indexes = append(indexes, int64(i))
	}

	summary, err := h.client.ImportTransactions(r.Context(), &ledgerv1.ImportTransactionsRequest{
		Transactions: transactions,
		Workers:      int32(workers),
	})
	if err != nil {
		writeRPCError(w, err)
		return
	}
	response.Accepted = summary.GetAccepted()
	response.Rejected += summary.GetRejected()
	for _, item := range summary.GetErrors() {
		index := item.GetIndex()
		if index < 0 || index >= int64(len(indexes)) {
			writeError(w, http.StatusInternalServerError, "invalid import response")
			return
		}
		response.Errors = append(response.Errors, ImportError{Index: indexes[index], Error: item.GetError()})
	}
	sort.Slice(response.Errors, func(i, j int) bool { return response.Errors[i].Index < response.Errors[j].Index })
	writeJSON(w, http.StatusOK, response)
}
