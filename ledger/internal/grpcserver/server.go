package grpcserver

import (
	"bytes"
	"context"
	"errors"
	"log"

	"ledger/internal/domain"
	"ledger/internal/service"
	ledgerv1 "ledger/ledger/v1"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/emptypb"
)

type Server struct {
	ledgerv1.UnimplementedLedgerServiceServer
	service  service.Service
	verifier *TokenVerifier
}

func New(svc service.Service, verifier *TokenVerifier) *Server {
	return &Server{service: svc, verifier: verifier}
}

func (s *Server) owner(ctx context.Context) (string, error) {
	if s.verifier != nil {
		if owner, ok := s.verifier.verifyBearer(metadata.ValueFromIncomingContext(ctx, "authorization")); ok {
			return owner, nil
		}
	}
	return "", status.Error(codes.Unauthenticated, "invalid or missing access token")
}

func (s *Server) AddTransaction(ctx context.Context, req *ledgerv1.CreateTransactionRequest) (*ledgerv1.Transaction, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	tx, err := s.service.AddTransaction(ctx, owner, transactionFromRequest(req))
	if err != nil {
		return nil, rpcError(err)
	}
	return transactionMessage(tx), nil
}

func (s *Server) ListTransactions(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListTransactionsResponse, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	transactions, err := s.service.ListTransactions(ctx, owner)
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
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	budget, err := s.service.SetBudget(ctx, owner, domain.Budget{Category: req.GetCategory(), Limit: domain.Money(req.GetLimitMinor())})
	if err != nil {
		return nil, rpcError(err)
	}
	return budgetMessage(budget), nil
}

func (s *Server) ListBudgets(ctx context.Context, _ *emptypb.Empty) (*ledgerv1.ListBudgetsResponse, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	budgets, err := s.service.ListBudgets(ctx, owner)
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
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	report, err := s.service.GetReportSummary(ctx, owner, req.GetFrom(), req.GetTo())
	if err != nil {
		return nil, rpcError(err)
	}
	response := &ledgerv1.ReportSummaryResponse{
		From:          report.From,
		To:            report.To,
		TotalDecimal:  report.TotalDecimal,
		TotalsDecimal: make(map[string]string, len(report.Categories)),
		Categories:    make([]*ledgerv1.ReportCategory, 0, len(report.Categories)),
	}
	for _, row := range report.Categories {
		if row.SpentDecimal != "0.00" {
			response.TotalsDecimal[row.Category] = row.SpentDecimal
		}
		response.Categories = append(response.Categories, &ledgerv1.ReportCategory{
			Category:                  row.Category,
			SpentDecimal:              row.SpentDecimal,
			BudgetLimitDecimal:        row.BudgetLimitDecimal,
			BudgetUsagePercentDecimal: row.BudgetUsagePercentDecimal,
		})
	}
	return response, nil
}

func (s *Server) ImportTransactions(ctx context.Context, req *ledgerv1.ImportTransactionsRequest) (*ledgerv1.ImportTransactionsResponse, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	transactions := make([]domain.Transaction, len(req.GetTransactions()))
	for i, tx := range req.GetTransactions() {
		transactions[i] = transactionFromRequest(tx)
	}
	summary, err := s.service.ImportTransactions(ctx, owner, transactions, int(req.GetWorkers()))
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

func (s *Server) ImportTransactionsCSV(ctx context.Context, req *ledgerv1.ImportTransactionsCSVRequest) (*ledgerv1.ImportTransactionsCSVResponse, error) {
	owner, err := s.owner(ctx)
	if err != nil {
		return nil, err
	}
	summary, err := s.service.ImportTransactionsCSV(ctx, owner, req.GetContent())
	if err != nil {
		return nil, rpcError(err)
	}
	response := &ledgerv1.ImportTransactionsCSVResponse{
		Accepted: int64(summary.Accepted),
		Rejected: int64(summary.Rejected),
		Errors:   make([]*ledgerv1.ImportTransactionCSVError, 0, len(summary.Errors)),
	}
	for _, item := range summary.Errors {
		response.Errors = append(response.Errors, &ledgerv1.ImportTransactionCSVError{Line: int64(item.Index), Error: item.Error})
	}
	return response, nil
}

func (s *Server) ExportTransactionsCSV(_ *emptypb.Empty, stream ledgerv1.LedgerService_ExportTransactionsCSVServer) error {
	ctx := stream.Context()
	owner, err := s.owner(ctx)
	if err != nil {
		return err
	}
	return rpcError(s.service.ExportTransactionsCSV(ctx, owner, csvStreamWriter{stream: stream}))
}

type csvStreamWriter struct {
	stream ledgerv1.LedgerService_ExportTransactionsCSVServer
}

func (w csvStreamWriter) Write(data []byte) (int, error) {
	if err := w.stream.Context().Err(); err != nil {
		return 0, err
	}
	if err := w.stream.Send(&ledgerv1.ExportTransactionsCSVResponse{Content: bytes.Clone(data)}); err != nil {
		if ctxErr := w.stream.Context().Err(); ctxErr != nil {
			return 0, ctxErr
		}
		return 0, err
	}
	return len(data), nil
}

func transactionFromRequest(req *ledgerv1.CreateTransactionRequest) domain.Transaction {
	return domain.Transaction{
		Amount:      domain.Money(req.GetAmountMinor()),
		Category:    req.GetCategory(),
		Description: req.GetDescription(),
		Date:        req.GetDate(),
	}
}

func transactionMessage(tx domain.Transaction) *ledgerv1.Transaction {
	return &ledgerv1.Transaction{
		Id:          tx.ID,
		AmountMinor: int64(tx.Amount),
		Category:    tx.Category,
		Description: tx.Description,
		Date:        tx.Date,
	}
}

func budgetMessage(budget domain.Budget) *ledgerv1.Budget {
	return &ledgerv1.Budget{Category: budget.Category, LimitMinor: int64(budget.Limit)}
}

func rpcError(err error) error {
	var validationErr *service.ValidationError
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return status.FromContextError(err).Err()
	case errors.Is(err, service.ErrCSVLimitExceeded):
		return status.Error(codes.ResourceExhausted, err.Error())
	case errors.As(err, &validationErr):
		return status.Error(codes.InvalidArgument, err.Error())
	case errors.Is(err, domain.ErrBudgetExceeded):
		return status.Error(codes.FailedPrecondition, "budget exceeded")
	default:
		log.Printf("Ledger RPC: %v", err)
		return status.Error(codes.Internal, "internal server error")
	}
}
