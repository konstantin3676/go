package pg

import (
	"context"
	"errors"

	"auth/internal/domain"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Accounts struct {
	pool *pgxpool.Pool
}

func NewAccounts(pool *pgxpool.Pool) *Accounts {
	return &Accounts{pool: pool}
}

func (r *Accounts) Create(ctx context.Context, username, passwordHash string) (domain.Account, error) {
	var account domain.Account
	err := r.pool.QueryRow(ctx, `
		INSERT INTO auth.accounts (username, password_hash)
		VALUES ($1, $2)
		RETURNING id::text, username, created_at`, username, passwordHash,
	).Scan(&account.ID, &account.Username, &account.CreatedAt)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.SchemaName == "auth" &&
		pgErr.TableName == "accounts" && pgErr.ConstraintName == "accounts_username_key" {
		return domain.Account{}, domain.ErrUsernameTaken
	}
	return account, err
}

func (r *Accounts) FindByUsername(ctx context.Context, username string) (domain.Account, error) {
	var account domain.Account
	err := r.pool.QueryRow(ctx, `
		SELECT id::text, username, password_hash, created_at
		FROM auth.accounts WHERE username = $1`, username,
	).Scan(&account.ID, &account.Username, &account.PasswordHash, &account.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Account{}, domain.ErrAccountNotFound
	}
	return account, err
}
