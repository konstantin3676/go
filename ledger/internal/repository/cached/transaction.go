package cached

import (
	"context"

	"ledger/internal/domain"
)

type TransactionRepository struct {
	domain.TransactionRepository
	reports *ReportRepository
}

var _ domain.TransactionRepository = (*TransactionRepository)(nil)

func NewTransactionRepository(source domain.TransactionRepository, reports *ReportRepository) *TransactionRepository {
	return &TransactionRepository{TransactionRepository: source, reports: reports}
}

func (r *TransactionRepository) Add(ctx context.Context, tx domain.Transaction) (domain.Transaction, error) {
	saved, err := r.TransactionRepository.Add(ctx, tx)
	if err == nil {
		r.reports.version.invalidate()
	}
	return saved, err
}
