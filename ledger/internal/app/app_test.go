package app

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
)

const owner = "11111111-1111-4111-8111-111111111111"
const schemaQuery = `SELECT owner_id, revision FROM ledger_accounts LIMIT 0`

func mockDatabase(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New(sqlmock.MonitorPingsOption(true))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Error(err)
		}
		_ = db.Close()
	})
	return db, mock
}

func databaseOpener(t *testing.T, db *sql.DB, wantDSN string) func(string, string) (*sql.DB, error) {
	t.Helper()
	return func(driver, dsn string) (*sql.DB, error) {
		if driver != "pgx" || dsn != wantDSN {
			t.Fatalf("Open arguments: driver = %q, DSN matches = %v", driver, dsn == wantDSN)
		}
		return db, nil
	}
}

func TestFactoryBuildsWorkingService(t *testing.T) {
	server := miniredis.RunT(t)
	server.RequireAuth("secret")
	db, mock := mockDatabase(t)
	mock.ExpectPing()
	mock.ExpectExec(schemaQuery).WillReturnResult(sqlmock.NewResult(0, 0))
	cfg := config{databaseDSN: "test-dsn", redisAddr: server.Addr(), redisPassword: "secret", redisDB: 2}
	svc, closeFn, err := newWithConfig(t.Context(), cfg, databaseOpener(t, db, cfg.databaseDSN))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeFn() })

	for i := range 2 {
		mock.ExpectQuery(`SELECT COALESCE.*ledger_accounts WHERE owner_id =`).WithArgs(owner).
			WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(1))
		if i == 0 {
			mock.ExpectQuery(`LEFT JOIN budgets`).WithArgs(owner).
				WillReturnRows(sqlmock.NewRows([]string{"revision", "category", "limit_minor"}).AddRow(1, "еда", 500))
		}
		budgets, err := svc.ListBudgets(t.Context(), owner)
		if err != nil || len(budgets) != 1 || budgets[0].Limit != 500 {
			t.Fatalf("ListBudgets() = %+v, %v", budgets, err)
		}
	}
	keys := server.DB(2).Keys()
	if len(keys) != 1 || keys[0] != "ledger:v1:budgets:"+owner+":1" || len(server.DB(0).Keys()) != 0 {
		t.Fatalf("unexpected keys in configured Redis DB: %v", keys)
	}
	mock.ExpectClose()
	for range 2 {
		if err := closeFn(); err != nil {
			t.Fatalf("closeFn() = %v", err)
		}
	}
	if _, err := svc.ListBudgets(t.Context(), owner); err == nil {
		t.Fatal("closed service returned cached budgets")
	}
}

func TestFactoryOpenError(t *testing.T) {
	want := errors.New("open failed")
	svc, closeFn, err := newWithConfig(t.Context(), config{}, func(string, string) (*sql.DB, error) { return nil, want })
	if svc != nil || closeFn != nil || !errors.Is(err, want) {
		t.Fatalf("factory failure: service = %v, closeFn present = %v, error = %v", svc, closeFn != nil, err)
	}
}

func TestFactoryClosesDatabaseOnInitializationFailure(t *testing.T) {
	for _, stage := range []string{"ping", "schema", "canceled"} {
		t.Run(stage, func(t *testing.T) {
			db, mock := mockDatabase(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			want := errors.New("database unavailable")
			switch stage {
			case "ping":
				mock.ExpectPing().WillReturnError(want)
			case "schema":
				mock.ExpectPing()
				mock.ExpectExec(schemaQuery).WillReturnError(want)
			case "canceled":
				want = context.Canceled
				cancel()
			}
			mock.ExpectClose()
			svc, closeFn, err := newWithConfig(ctx, config{}, databaseOpener(t, db, ""))
			if svc != nil || closeFn != nil || !errors.Is(err, want) {
				t.Fatalf("factory failure: service = %v, closeFn present = %v, error = %v", svc, closeFn != nil, err)
			}
		})
	}
}

func TestSlowRedisLeavesTimeForPostgres(t *testing.T) {
	// Connections succeed, but no server reads commands or responds.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	db, mock := mockDatabase(t)
	mock.ExpectPing()
	mock.ExpectExec(schemaQuery).WillReturnResult(sqlmock.NewResult(0, 0))
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	svc, closeFn, err := newWithConfig(ctx, config{redisAddr: listener.Addr().String()}, databaseOpener(t, db, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeFn() })
	mock.ExpectQuery(`SELECT COALESCE.*ledger_accounts WHERE owner_id =`).WithArgs(owner).
		WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(1))
	mock.ExpectQuery(`LEFT JOIN budgets`).WithArgs(owner).
		WillReturnRows(sqlmock.NewRows([]string{"revision", "category", "limit_minor"}).AddRow(1, "еда", 500))
	mock.ExpectClose()
	if budgets, err := svc.ListBudgets(ctx, owner); err != nil || len(budgets) != 1 || budgets[0].Limit != 500 || ctx.Err() != nil {
		t.Fatalf("ListBudgets() = %+v, %v; context error = %v", budgets, err, ctx.Err())
	}
}

func TestFactoryCloseError(t *testing.T) {
	server := miniredis.RunT(t)
	db, mock := mockDatabase(t)
	mock.ExpectPing()
	mock.ExpectExec(schemaQuery).WillReturnResult(sqlmock.NewResult(0, 0))
	want := errors.New("close failed")
	mock.ExpectClose().WillReturnError(want)
	_, closeFn, err := newWithConfig(t.Context(), config{redisAddr: server.Addr()}, databaseOpener(t, db, ""))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := closeFn(); !errors.Is(err, want) {
			t.Fatalf("closeFn error = %v, want wrapped close error", err)
		}
	}
}
