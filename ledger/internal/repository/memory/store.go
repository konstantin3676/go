// Package memory provides isolated in-memory storage for tests.
package memory

import (
	"context"
	"fmt"
	"math/big"
	"sort"
	"sync"

	"ledger/internal/domain"
)

type Store struct {
	mu     sync.RWMutex
	owners map[string]*account
	lastID int64
}

type account struct {
	revision     int64
	budgets      map[string]domain.Budget
	transactions []domain.Transaction
}

var _ domain.Repository = (*Store)(nil)

func NewStore() *Store { return &Store{owners: make(map[string]*account)} }

func (s *Store) account(owner string) *account {
	a := s.owners[owner]
	if a == nil {
		a = &account{budgets: make(map[string]domain.Budget)}
		s.owners[owner] = a
	}
	return a
}

func (s *Store) SetBudget(ctx context.Context, owner string, budget domain.Budget) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	a := s.account(owner)
	a.budgets[budget.Category] = budget
	a.revision++
	return nil
}

func (s *Store) AddTransaction(ctx context.Context, owner string, tx domain.Transaction) (domain.Transaction, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return domain.Transaction{}, err
	}
	a := s.account(owner)
	if budget, ok := a.budgets[tx.CategoryKey]; ok {
		remaining := budget.Limit - tx.Amount
		for _, expense := range a.transactions {
			if remaining < 0 {
				break
			}
			if expense.CategoryKey == tx.CategoryKey {
				remaining -= expense.Amount
			}
		}
		if remaining < 0 {
			return domain.Transaction{}, fmt.Errorf("%w for category %q", domain.ErrBudgetExceeded, tx.CategoryKey)
		}
	}
	s.lastID++
	tx.ID = s.lastID
	a.transactions = append(a.transactions, tx)
	a.revision++
	return tx, nil
}

func (s *Store) Revision(ctx context.Context, owner string) (int64, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if a := s.owners[owner]; a != nil {
		return a.revision, ctx.Err()
	}
	return 0, ctx.Err()
}

func (s *Store) ListTransactions(ctx context.Context, owner string) ([]domain.Transaction, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := []domain.Transaction{}
	if a := s.owners[owner]; a != nil {
		result = append(result, a.transactions...)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Date == result[j].Date {
			return result[i].ID > result[j].ID
		}
		return result[i].Date > result[j].Date
	})
	return result, ctx.Err()
}

func (s *Store) WalkTransactions(ctx context.Context, owner string, visit func(domain.Transaction) error) error {
	s.mu.RLock()
	var transactions []domain.Transaction
	if a := s.owners[owner]; a != nil {
		// Existing elements never change; concurrent appends are outside this snapshot.
		transactions = a.transactions
	}
	s.mu.RUnlock()
	for _, tx := range transactions {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := visit(tx); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (s *Store) ListBudgets(ctx context.Context, owner string) (domain.Snapshot[domain.Budget], error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := domain.Snapshot[domain.Budget]{Items: []domain.Budget{}}
	if a := s.owners[owner]; a != nil {
		result.Revision = a.revision
		for _, budget := range a.budgets {
			result.Items = append(result.Items, budget)
		}
	}
	sort.Slice(result.Items, func(i, j int) bool { return result.Items[i].Category < result.Items[j].Category })
	return result, ctx.Err()
}

func (s *Store) Summary(ctx context.Context, owner, from, to string) (domain.Snapshot[domain.ReportCategoryTotals], error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	result := domain.Snapshot[domain.ReportCategoryTotals]{Items: []domain.ReportCategoryTotals{}}
	a := s.owners[owner]
	if a == nil {
		return result, ctx.Err()
	}
	result.Revision = a.revision
	totals := make(map[string]*big.Int)
	for category := range a.budgets {
		totals[category] = new(big.Int)
	}
	for _, tx := range a.transactions {
		if tx.Date < from || tx.Date > to {
			continue
		}
		total := totals[tx.CategoryKey]
		if total == nil {
			total = new(big.Int)
			totals[tx.CategoryKey] = total
		}
		total.Add(total, big.NewInt(int64(tx.Amount)))
	}
	for category, total := range totals {
		whole, cents := total.QuoRem(total, big.NewInt(100), new(big.Int))
		row := domain.ReportCategoryTotals{Category: category, SpentDecimal: fmt.Sprintf("%s.%02d", whole, cents.Int64())}
		if budget, ok := a.budgets[category]; ok {
			limit := budget.Limit.Decimal()
			row.BudgetLimitDecimal = &limit
		}
		result.Items = append(result.Items, row)
	}
	sort.Slice(result.Items, func(i, j int) bool { return result.Items[i].Category < result.Items[j].Category })
	return result, ctx.Err()
}
