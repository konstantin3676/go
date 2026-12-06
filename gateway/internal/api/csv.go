package api

import (
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"

	ledgerv1 "gateway/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

const (
	maxCSVBytes   = 1 << 20
	csvExportPath = "/api/transactions/export.csv"
)

type csvImportSummary struct {
	Accepted int64            `json:"accepted"`
	Rejected int64            `json:"rejected"`
	Errors   []csvImportError `json:"errors"`
}

type csvImportError struct {
	Line  int64  `json:"line"`
	Error string `json:"error"`
}

func (h *Handler) HandleImportTransactionsCSV(w http.ResponseWriter, r *http.Request) {
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "text/csv" || (params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
		writeError(w, http.StatusUnsupportedMediaType, "expected text/csv with UTF-8 encoding")
		return
	}
	if r.ContentLength > maxCSVBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "CSV import exceeds 1 MiB")
		return
	}
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxCSVBytes))
	if err != nil {
		var limitErr *http.MaxBytesError
		if errors.As(err, &limitErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "CSV import exceeds 1 MiB")
		} else {
			writeError(w, http.StatusBadRequest, "could not read CSV body")
		}
		return
	}
	summary, err := h.client.ImportTransactionsCSV(r.Context(), &ledgerv1.ImportTransactionsCSVRequest{Content: content})
	if status.Code(err) == codes.ResourceExhausted {
		writeError(w, http.StatusRequestEntityTooLarge, status.Convert(err).Message())
		return
	}
	if err != nil {
		writeRPCError(w, err)
		return
	}
	response := csvImportSummary{
		Accepted: summary.GetAccepted(), Rejected: summary.GetRejected(),
		Errors: make([]csvImportError, 0, len(summary.GetErrors())),
	}
	for _, item := range summary.GetErrors() {
		response.Errors = append(response.Errors, csvImportError{Line: item.GetLine(), Error: item.GetError()})
	}
	writeJSON(w, http.StatusOK, response)
}

func (h *Handler) HandleExportTransactionsCSV(w http.ResponseWriter, r *http.Request) {
	file, err := os.CreateTemp("", "cashcraft-csv-*")
	if err != nil {
		writeCSVFileError(w, err)
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()

	ctx := r.Context()
	stream, err := h.client.ExportTransactionsCSV(ctx, &emptypb.Empty{})
	if err != nil {
		writeRPCError(w, err)
		return
	}
	var size int64
	for {
		chunk, err := stream.Recv()
		if err == io.EOF {
			break
		}
		if err != nil {
			writeRPCError(w, err)
			return
		}
		n, err := file.Write(chunk.GetContent())
		if err != nil {
			writeCSVFileError(w, err)
			return
		}
		size += int64(n)
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		writeCSVFileError(w, err)
		return
	}
	if ctx.Err() != nil {
		writeError(w, http.StatusGatewayTimeout, timeoutMessage)
		return
	}
	if deadline, ok := ctx.Deadline(); ok {
		err := http.NewResponseController(w).SetWriteDeadline(deadline)
		if err != nil && !errors.Is(err, http.ErrNotSupported) {
			writeCSVFileError(w, err)
			return
		}
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="transactions.csv"`)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		if _, err := io.Copy(w, file); err != nil {
			log.Printf("write CSV download: %v", err)
		}
	}
}
