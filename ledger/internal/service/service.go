package service

import (
	"context"
	"io"

	"ledger/internal/domain"
)

type Service interface {
	SetBudget(context.Context, string, domain.Budget) (domain.Budget, error)
	ListBudgets(context.Context, string) ([]domain.Budget, error)
	AddTransaction(context.Context, string, domain.Transaction) (domain.Transaction, error)
	ImportTransactions(context.Context, string, []domain.Transaction, int) (ImportSummary, error)
	ImportTransactionsCSV(context.Context, string, []byte) (ImportSummary, error)
	ExportTransactionsCSV(context.Context, string, io.Writer) error
	ListTransactions(context.Context, string) ([]domain.Transaction, error)
	GetReportSummary(context.Context, string, string, string) (domain.ReportSummary, error)
	LoadBudgets(context.Context, string, io.Reader) error
}

type service struct {
	repo        domain.Repository
	reportCache ReportCache
}

var _ Service = (*service)(nil)

func New(repo domain.Repository) Service {
	return NewWithReportCache(repo, nil)
}

func NewWithReportCache(repo domain.Repository, cache ReportCache) Service {
	return &service{repo: repo, reportCache: cache}
}
