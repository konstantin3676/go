package service

import (
	"context"

	"ledger/internal/domain"
)

func (s *service) AddTransaction(ctx context.Context, owner string, tx domain.Transaction) (domain.Transaction, error) {
	if err := tx.Validate(); err != nil {
		return domain.Transaction{}, &ValidationError{Err: err}
	}
	tx.CategoryKey = domain.CategoryKey(tx.Category)
	return s.repo.AddTransaction(ctx, owner, tx)
}

func (s *service) ListTransactions(ctx context.Context, owner string) ([]domain.Transaction, error) {
	return s.repo.ListTransactions(ctx, owner)
}
