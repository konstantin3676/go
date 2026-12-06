package pg

import (
	"context"
	"database/sql"
	"fmt"

	"ledger/internal/domain"
)

func (s *Store) AddTransaction(ctx context.Context, owner string, expense domain.Transaction) (domain.Transaction, error) {
	amount := expense.Amount.Decimal()
	err := s.write(ctx, owner, func(tx *sql.Tx) error {
		var exceeds bool
		err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM budgets b
				WHERE b.owner_id = $1::text::uuid AND b.category_key = $2
				AND b.limit_amount < $3::text::numeric + (
					SELECT COALESCE(SUM(e.amount), 0) FROM expenses e
					WHERE e.owner_id = b.owner_id AND e.category_key = b.category_key
				))`, owner, expense.CategoryKey, amount).Scan(&exceeds)
		if err != nil {
			return fmt.Errorf("check budget: %w", err)
		}
		if exceeds {
			return fmt.Errorf("%w for category %q", domain.ErrBudgetExceeded, expense.CategoryKey)
		}
		err = tx.QueryRowContext(ctx, `
			INSERT INTO expenses (owner_id, amount, category, category_key, description, date)
			VALUES ($1::text::uuid, $2::text::numeric, $3, $4, NULLIF($5, ''), $6::text::date)
			RETURNING id`, owner, amount, expense.Category, expense.CategoryKey, expense.Description, expense.Date,
		).Scan(&expense.ID)
		if err != nil {
			return fmt.Errorf("insert expense: %w", err)
		}
		return nil
	})
	if err != nil {
		return domain.Transaction{}, err
	}
	return expense, nil
}

func (s *Store) ListTransactions(ctx context.Context, owner string) ([]domain.Transaction, error) {
	result := []domain.Transaction{}
	err := s.walkTransactions(ctx, owner, "date DESC, id DESC", func(tx domain.Transaction) error {
		result = append(result, tx)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Store) WalkTransactions(ctx context.Context, owner string, visit func(domain.Transaction) error) error {
	return s.walkTransactions(ctx, owner, "id", visit)
}

func (s *Store) walkTransactions(ctx context.Context, owner, order string, visit func(domain.Transaction) error) error {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, (amount * 100)::bigint, category, category_key, COALESCE(description, ''), to_char(date, 'YYYY-MM-DD')
		FROM expenses WHERE owner_id = $1::text::uuid ORDER BY `+order, owner)
	if err != nil {
		return fmt.Errorf("list transactions: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var tx domain.Transaction
		if err := rows.Scan(&tx.ID, &tx.Amount, &tx.Category, &tx.CategoryKey, &tx.Description, &tx.Date); err != nil {
			return fmt.Errorf("scan transaction: %w", err)
		}
		if err := visit(tx); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate transactions: %w", err)
	}
	return ctx.Err()
}
