package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"ledger/internal/domain"
	"ledger/internal/repository/cached"
	"ledger/internal/repository/pg"
	"ledger/internal/service"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/redis/go-redis/v9"
)

func New(ctx context.Context) (service.Service, func() error, error) {
	return newWithConfig(ctx, configFromEnv(), sql.Open)
}

func newWithConfig(ctx context.Context, cfg config, openDB func(string, string) (*sql.DB, error)) (service.Service, func() error, error) {
	db, err := openDB("pgx", cfg.databaseDSN)
	if err != nil {
		return nil, nil, fmt.Errorf("open PostgreSQL connection: %w", err)
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, nil, fmt.Errorf("ping PostgreSQL: %w", err)
	}
	if _, err := db.ExecContext(ctx, `SELECT owner_id, revision FROM ledger_accounts LIMIT 0`); err != nil {
		_ = db.Close()
		return nil, nil, fmt.Errorf("check owner-scoped Ledger schema: %w", err)
	}

	var repo domain.Repository = pg.New(db)
	if cfg.redisAddr == "" {
		return service.New(repo), sync.OnceValue(db.Close), nil
	}
	client := redis.NewClient(&redis.Options{
		ContextTimeoutEnabled: true,
		Addr:                  cfg.redisAddr,
		Password:              cfg.redisPassword,
		DB:                    cfg.redisDB,
		MaxRetries:            -1,
		DialerRetries:         1,
	})

	cachedRepo := cached.New(repo, client)
	return service.NewWithReportCache(cachedRepo, cachedRepo), sync.OnceValue(func() error {
		return errors.Join(client.Close(), db.Close())
	}), nil
}
