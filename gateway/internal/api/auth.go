package api

import (
	"net/http"

	authv1 "gateway/auth/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (h *Handler) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req *credentials
	if !decodeJSON(r.Body, &req) || req == nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	account, err := h.auth.Register(r.Context(), &authv1.RegisterRequest{Username: req.Username, Password: req.Password})
	if err != nil {
		writeAuthError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, account)
}

func (h *Handler) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req *credentials
	if !decodeJSON(r.Body, &req) || req == nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	token, err := h.auth.Login(r.Context(), &authv1.LoginRequest{Username: req.Username, Password: req.Password})
	if err != nil {
		writeAuthError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, token)
}

func writeAuthError(w http.ResponseWriter, err error) {
	rpcStatus := status.Convert(err)
	switch rpcStatus.Code() {
	case codes.InvalidArgument:
		writeError(w, http.StatusBadRequest, rpcStatus.Message())
	case codes.Unauthenticated:
		writeError(w, http.StatusUnauthorized, "invalid credentials")
	case codes.AlreadyExists:
		writeError(w, http.StatusConflict, "username already registered")
	case codes.ResourceExhausted:
		writeError(w, http.StatusTooManyRequests, "too many authentication requests")
	case codes.Unavailable:
		writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
	case codes.DeadlineExceeded, codes.Canceled:
		writeError(w, http.StatusGatewayTimeout, timeoutMessage)
	default:
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}
