package pg

import (
	"context"
	"database/sql"
	"fmt"

	"ledger/internal/domain"
)

type Store struct{ db *sql.DB }

var _ domain.Repository = (*Store)(nil)

func New(db *sql.DB) *Store { return &Store{db: db} }

func (s *Store) write(ctx context.Context, owner string, change func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin Ledger write: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO ledger_accounts (owner_id) VALUES ($1::text::uuid) ON CONFLICT (owner_id) DO NOTHING`, owner); err != nil {
		return fmt.Errorf("initialize owner: %w", err)
	}
	var revision int64
	if err := tx.QueryRowContext(ctx, `SELECT revision FROM ledger_accounts WHERE owner_id = $1::text::uuid FOR UPDATE`, owner).Scan(&revision); err != nil {
		return fmt.Errorf("lock owner: %w", err)
	}
	if err := change(tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE ledger_accounts SET revision = revision + 1 WHERE owner_id = $1::text::uuid`, owner); err != nil {
		return fmt.Errorf("advance owner revision: %w", err)
	}
	return tx.Commit()
}

const readRevision = `COALESCE((SELECT revision FROM ledger_accounts WHERE owner_id = $1::text::uuid), 0)`

func (s *Store) Revision(ctx context.Context, owner string) (int64, error) {
	var revision int64
	if err := s.db.QueryRowContext(ctx, `SELECT `+readRevision, owner).Scan(&revision); err != nil {
		return 0, fmt.Errorf("read owner revision: %w", err)
	}
	return revision, nil
}
