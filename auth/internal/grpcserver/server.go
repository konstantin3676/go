package grpcserver

import (
	"context"
	"errors"
	"time"

	authv1 "auth/auth/v1"
	"auth/internal/domain"
	"auth/internal/security"
	"auth/internal/service"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const requestTimeout = 5 * time.Second

type Server struct {
	authv1.UnimplementedAuthServiceServer
	auth *service.Auth
}

func New(auth *service.Auth) *Server {
	return &Server{auth: auth}
}

func (s *Server) Register(ctx context.Context, req *authv1.RegisterRequest) (*authv1.RegisterResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	account, err := s.auth.Register(ctx, req.GetUsername(), req.GetPassword())
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	return &authv1.RegisterResponse{Id: account.ID, Username: account.Username}, nil
}

func (s *Server) Login(ctx context.Context, req *authv1.LoginRequest) (*authv1.LoginResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	token, err := s.auth.Login(ctx, req.GetUsername(), req.GetPassword())
	if err != nil {
		return nil, rpcError(ctx, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, status.FromContextError(err).Err()
	}
	return &authv1.LoginResponse{
		AccessToken: token,
		TokenType:   "Bearer",
		ExpiresIn:   int32(security.AccessTokenLifetime / time.Second),
	}, nil
}

func rpcError(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return status.FromContextError(ctxErr).Err()
	}
	switch {
	case errors.Is(err, service.ErrInvalidRegistration):
		return status.Error(codes.InvalidArgument, service.ErrInvalidRegistration.Error())
	case errors.Is(err, domain.ErrUsernameTaken):
		return status.Error(codes.AlreadyExists, domain.ErrUsernameTaken.Error())
	case errors.Is(err, service.ErrInvalidCredentials):
		return status.Error(codes.Unauthenticated, service.ErrInvalidCredentials.Error())
	case errors.Is(err, service.ErrOverloaded):
		return status.Error(codes.ResourceExhausted, service.ErrOverloaded.Error())
	default:
		return status.Error(codes.Internal, "authentication service error")
	}
}
