package grpcserver

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"ledger/internal/domain"
	"ledger/internal/service"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestRPCError(t *testing.T) {
	for _, tt := range []struct {
		err  error
		code codes.Code
		msg  string
	}{
		{&service.ValidationError{Err: errors.New("invalid amount")}, codes.InvalidArgument, "invalid amount"},
		{fmt.Errorf("%w for category food", domain.ErrBudgetExceeded), codes.FailedPrecondition, "budget exceeded"},
		{errors.New("query failed"), codes.Internal, "internal server error"},
		{fmt.Errorf("report: %w", context.DeadlineExceeded), codes.DeadlineExceeded, "report: context deadline exceeded"},
		{context.Canceled, codes.Canceled, "context canceled"},
	} {
		t.Run(tt.code.String(), func(t *testing.T) {
			got := status.Convert(rpcError(tt.err))
			if got.Code() != tt.code || got.Message() != tt.msg {
				t.Fatalf("status = (%v, %q), want (%v, %q)", got.Code(), got.Message(), tt.code, tt.msg)
			}
		})
	}
}
