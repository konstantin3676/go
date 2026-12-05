package cached

import (
	"context"
	"time"

	"ledger/internal/domain"

	"github.com/redis/go-redis/v9"
)

const budgetsKey = "budgets:all"

type BudgetRepository struct {
	source  domain.BudgetRepository
	client  *redis.Client
	version *cacheVersion
}

var _ domain.BudgetRepository = (*BudgetRepository)(nil)

func NewBudgetRepository(source domain.BudgetRepository, client *redis.Client) *BudgetRepository {
	return &BudgetRepository{source: source, client: client, version: newCacheVersion()}
}

func (r *BudgetRepository) Upsert(ctx context.Context, budget domain.Budget) error {
	if err := r.source.Upsert(ctx, budget); err != nil {
		return err
	}
	r.version.invalidate()
	return nil
}

func (r *BudgetRepository) GetByCategory(ctx context.Context, category string) (domain.Budget, error) {
	return r.source.GetByCategory(ctx, category)
}

func (r *BudgetRepository) List(ctx context.Context) ([]domain.Budget, error) {
	key := r.version.key(budgetsKey)
	if result, found := readJSON[[]domain.Budget](ctx, r.client, key, "budgets"); found {
		return result, nil
	}
	result, err := r.source.List(ctx)
	if err != nil {
		return nil, err
	}
	writeJSON(ctx, r.client, key, "budgets", result, 20*time.Second)
	return result, nil
}
