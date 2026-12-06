package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"ledger/internal/domain"
)

func (s *service) SetBudget(ctx context.Context, owner string, budget domain.Budget) (domain.Budget, error) {
	if err := budget.Validate(); err != nil {
		return domain.Budget{}, &ValidationError{Err: err}
	}
	budget.Category = domain.CategoryKey(budget.Category)
	if err := s.repo.SetBudget(ctx, owner, budget); err != nil {
		return domain.Budget{}, err
	}
	return budget, nil
}

func (s *service) ListBudgets(ctx context.Context, owner string) ([]domain.Budget, error) {
	snapshot, err := s.repo.ListBudgets(ctx, owner)
	return snapshot.Items, err
}

func (s *service) LoadBudgets(ctx context.Context, owner string, r io.Reader) error {
	var budgets []struct {
		Category string      `json:"category"`
		Limit    json.Number `json:"limit"`
	}
	if err := json.NewDecoder(r).Decode(&budgets); err != nil {
		return &ValidationError{Err: fmt.Errorf("could not parse budgets JSON: %w", err)}
	}
	for _, budget := range budgets {
		limit, err := domain.ParseMoney(budget.Limit.String())
		if err != nil {
			return &ValidationError{Err: err}
		}
		if _, err := s.SetBudget(ctx, owner, domain.Budget{Category: budget.Category, Limit: limit}); err != nil {
			return fmt.Errorf("could not set budget: %w", err)
		}
	}
	return nil
}
