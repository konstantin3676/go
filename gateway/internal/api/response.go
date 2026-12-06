package api

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
)

func decodeJSON(r io.Reader, value any) bool {
	decoder := json.NewDecoder(r)
	return decoder.Decode(value) == nil && decoder.Decode(new(json.RawMessage)) == io.EOF
}

func writeBearerError(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeError(w, http.StatusUnauthorized, "invalid or missing access token")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeCSVFileError(w http.ResponseWriter, err error) {
	log.Printf("prepare CSV download: %v", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}
