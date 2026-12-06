package cached

import (
	"context"
	"time"

	"ledger/internal/domain"
)

func (s *Store) ListBudgets(ctx context.Context, owner string) (domain.Snapshot[domain.Budget], error) {
	return loadSnapshot(ctx, s, owner, "budgets", "", 20*time.Second, func(ctx context.Context) (domain.Snapshot[domain.Budget], error) {
		return s.Repository.ListBudgets(ctx, owner)
	})
}
