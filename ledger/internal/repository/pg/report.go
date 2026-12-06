package pg

import (
	"context"
	"database/sql"
	"fmt"

	"ledger/internal/domain"
)

func (s *Store) Summary(ctx context.Context, owner, from, to string) (domain.Snapshot[domain.ReportSummary], error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+readRevision+`, spent.category_key, spent.amount
		FROM (SELECT 1) AS snapshot
		LEFT JOIN (
			SELECT category_key, SUM(amount)::text AS amount
			FROM expenses
			WHERE owner_id = $1::text::uuid AND date BETWEEN $2::text::date AND $3::text::date
			GROUP BY category_key
		) AS spent ON true
		ORDER BY spent.category_key`, owner, from, to)
	if err != nil {
		return domain.Snapshot[domain.ReportSummary]{}, fmt.Errorf("query report: %w", err)
	}
	defer rows.Close()
	result := domain.Snapshot[domain.ReportSummary]{Items: []domain.ReportSummary{}}
	for rows.Next() {
		var category, amount sql.NullString
		if err := rows.Scan(&result.Revision, &category, &amount); err != nil {
			return domain.Snapshot[domain.ReportSummary]{}, fmt.Errorf("scan report row: %w", err)
		}
		if category.Valid {
			result.Items = append(result.Items, domain.ReportSummary{Category: category.String, AmountDecimal: amount.String})
		}
	}
	if err := rows.Err(); err != nil {
		return domain.Snapshot[domain.ReportSummary]{}, fmt.Errorf("iterate report: %w", err)
	}
	return result, nil
}
