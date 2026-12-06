package pg

import (
	"context"
	"database/sql"
	"fmt"

	"ledger/internal/domain"
)

func (s *Store) Summary(ctx context.Context, owner, from, to string) (domain.Snapshot[domain.ReportCategoryTotals], error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+readRevision+`, category.category_key, category.spent, category.limit_amount
		FROM (SELECT 1) AS snapshot
		LEFT JOIN (
			SELECT category_key, COALESCE(spent.amount, 0.00)::text AS spent, budget.limit_amount::text AS limit_amount
			FROM (
				SELECT category_key, SUM(amount) AS amount FROM expenses
				WHERE owner_id = $1::text::uuid AND date BETWEEN $2::text::date AND $3::text::date
				GROUP BY category_key
			) AS spent
			FULL JOIN (
				SELECT category_key, limit_amount FROM budgets WHERE owner_id = $1::text::uuid
			) AS budget USING (category_key)
		) AS category ON true
		ORDER BY category.category_key`, owner, from, to)
	if err != nil {
		return domain.Snapshot[domain.ReportCategoryTotals]{}, fmt.Errorf("query report: %w", err)
	}
	defer rows.Close()
	result := domain.Snapshot[domain.ReportCategoryTotals]{Items: []domain.ReportCategoryTotals{}}
	for rows.Next() {
		var category, spent sql.NullString
		var limit *string
		if err := rows.Scan(&result.Revision, &category, &spent, &limit); err != nil {
			return domain.Snapshot[domain.ReportCategoryTotals]{}, fmt.Errorf("scan report row: %w", err)
		}
		if category.Valid {
			result.Items = append(result.Items, domain.ReportCategoryTotals{
				Category: category.String, SpentDecimal: spent.String, BudgetLimitDecimal: limit,
			})
		}
	}
	if err := rows.Err(); err != nil {
		return domain.Snapshot[domain.ReportCategoryTotals]{}, fmt.Errorf("iterate report: %w", err)
	}
	return result, nil
}
