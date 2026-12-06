package pg

import (
	"context"
	"database/sql"
	"fmt"

	"ledger/internal/domain"
)

func (s *Store) SetBudget(ctx context.Context, owner string, budget domain.Budget) error {
	return s.write(ctx, owner, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO budgets (owner_id, category_key, limit_amount)
			VALUES ($1::text::uuid, $2, $3::text::numeric)
			ON CONFLICT (owner_id, category_key)
			DO UPDATE SET limit_amount = EXCLUDED.limit_amount`, owner, budget.Category, budget.Limit.Decimal())
		if err != nil {
			return fmt.Errorf("upsert budget: %w", err)
		}
		return nil
	})
}

func (s *Store) ListBudgets(ctx context.Context, owner string) (domain.Snapshot[domain.Budget], error) {
	// The revision and list are read by one statement, including for an empty list.
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+readRevision+`, b.category_key, (b.limit_amount * 100)::bigint
		FROM (SELECT 1) AS snapshot
		LEFT JOIN budgets b ON b.owner_id = $1::text::uuid
		ORDER BY b.category_key`, owner)
	if err != nil {
		return domain.Snapshot[domain.Budget]{}, fmt.Errorf("list budgets: %w", err)
	}
	defer rows.Close()
	result := domain.Snapshot[domain.Budget]{Items: []domain.Budget{}}
	for rows.Next() {
		var category sql.NullString
		var limit sql.NullInt64
		if err := rows.Scan(&result.Revision, &category, &limit); err != nil {
			return domain.Snapshot[domain.Budget]{}, fmt.Errorf("scan budget: %w", err)
		}
		if category.Valid {
			result.Items = append(result.Items, domain.Budget{Category: category.String, Limit: domain.Money(limit.Int64)})
		}
	}
	if err := rows.Err(); err != nil {
		return domain.Snapshot[domain.Budget]{}, fmt.Errorf("iterate budgets: %w", err)
	}
	return result, nil
}
