package grpcserver

import (
	"context"
	"errors"

	"ledger/internal/domain"
	"ledger/internal/service"
	ledgerv1 "ledger/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Server struct {
	ledgerv1.UnimplementedLedgerServiceServer
	service service.Service
}

func New(svc service.Service) *Server {
	return &Server{service: svc}
}

func (s *Server) AddTransaction(ctx context.Context, req *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
	tx, err := s.service.AddTransaction(ctx, transactionFromRequest(req))
	if err != nil {
		return nil, rpcError(err)
	}
	return transactionMessage(tx), nil
}

func (s *Server) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error) {
	transactions, err := s.service.ListTransactions(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &ledgerv1.ListTransactionsResponse{Transactions: make([]*ledgerv1.Transaction, 0, len(transactions))}
	for _, tx := range transactions {
		response.Transactions = append(response.Transactions, transactionMessage(tx))
	}
	return response, nil
}

func (s *Server) SetBudget(ctx context.Context, req *ledgerv1.CreateBudgetRequest) (*ledgerv1.Budget, error) {
	budget := domain.Budget{Category: req.GetCategory(), Limit: req.GetLimit()}
	if err := s.service.SetBudget(ctx, budget); err != nil {
		return nil, rpcError(err)
	}
	return budgetMessage(budget), nil
}

func (s *Server) ListBudgets(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListBudgetsResponse, error) {
	budgets, err := s.service.ListBudgets(ctx)
	if err != nil {
		return nil, rpcError(err)
	}
	response := &ledgerv1.ListBudgetsResponse{Budgets: make([]*ledgerv1.Budget, 0, len(budgets))}
	for _, budget := range budgets {
		response.Budgets = append(response.Budgets, budgetMessage(budget))
	}
	return response, nil
}

func (s *Server) GetReportSummary(ctx context.Context, req *ledgerv1.ReportSummaryRequest) (*ledgerv1.ReportSummaryResponse, error) {
	report, err := s.service.GetReportSummary(ctx, req.GetFrom(), req.GetTo())
	if err != nil {
		return nil, rpcError(err)
	}
	totals := make(map[string]float64, len(report))
	for _, item := range report {
		totals[item.Category] = item.Amount
	}
	return &ledgerv1.ReportSummaryResponse{Totals: totals}, nil
}

func (s *Server) ImportTransactions(ctx context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	workers := req.GetWorkers()
	if workers < 1 || workers > 32 {
		return nil, status.Error(codes.InvalidArgument, "workers must be a single integer from 1 to 32")
	}
	transactions := make([]domain.Transaction, len(req.GetTransactions()))
	for i, tx := range req.GetTransactions() {
		transactions[i] = transactionFromRequest(tx)
	}
	summary, err := s.service.ImportTransactions(ctx, transactions, int(workers))
	if err != nil {
		return nil, rpcError(err)
	}
	response := &ledgerv1.ImportTransactionsResponse{
		Accepted: int64(summary.Accepted),
		Rejected: int64(summary.Rejected),
		Errors:   make([]*ledgerv1.ImportTransactionError, 0, len(summary.Errors)),
	}
	for _, item := range summary.Errors {
		response.Errors = append(response.Errors, &ledgerv1.ImportTransactionError{Index: int64(item.Index), Error: item.Error})
	}
	return response, nil
}

func transactionFromRequest(req *ledgerv1.CreateTransactionRequest) domain.Transaction {
	return domain.Transaction{
		Amount:      req.GetAmount(),
		Category:    req.GetCategory(),
		Description: req.GetDescription(),
		Date:        req.GetDate(),
	}
}

func transactionMessage(tx domain.Transaction) *ledgerv1.Transaction {
	return &ledgerv1.Transaction{
		Id:          int64(tx.ID),
		Amount:      tx.Amount,
		Category:    tx.Category,
		Description: tx.Description,
		Date:        tx.Date,
	}
}

func budgetMessage(budget domain.Budget) *ledgerv1.Budget {
	return &ledgerv1.Budget{Category: budget.Category, Limit: budget.Limit}
}

func rpcError(err error) error {
	var validationErr *service.ValidationError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return status.FromContextError(err).Err()
	case errors.As(err, &validationErr):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, "budget exceeded")
	default:
		return status.Error(codes.Internal, err.Error())
	}
}
