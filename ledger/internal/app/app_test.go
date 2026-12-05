package app

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"ledger/internal/domain"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/alicebob/miniredis/v2"
)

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
	cfg := config{databaseDSN: "test-dsn", redisAddr: server.Addr(), redisPassword: "secret", redisDB: 2}
	svc, closeFn, err := newWithConfig(t.Context(), cfg, databaseOpener(t, db, cfg.databaseDSN))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeFn() })
	if svc == nil || closeFn == nil {
		t.Fatal("factory must return service and cleanup function")
	}

	mock.ExpectExec("INSERT INTO budgets").WithArgs("еда", 500.0).WillReturnResult(sqlmock.NewResult(0, 1))
	if err := svc.SetBudget(t.Context(), domain.Budget{Category: "еда", Limit: 500}); err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT limit_amount").WithArgs("еда").WillReturnRows(sqlmock.NewRows([]string{"limit_amount"}).AddRow(500))
	mock.ExpectQuery("SELECT COALESCE").WithArgs("еда").WillReturnRows(sqlmock.NewRows([]string{"sum"}).AddRow(400))
	mock.ExpectQuery("INSERT INTO expenses").WithArgs(100.0, "еда", "", "2025-09-10").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))
	tx, err := svc.AddTransaction(t.Context(), domain.Transaction{Amount: 100, Category: "еда", Date: "2025-09-10"})
	if err != nil || tx.ID != 42 {
		t.Fatalf("AddTransaction() = %+v, %v", tx, err)
	}
	mock.ExpectQuery("SELECT id, amount").WillReturnRows(sqlmock.NewRows([]string{"id", "amount", "category", "description", "date"}).AddRow(42, 100, "еда", "", "2025-09-10"))
	if transactions, err := svc.ListTransactions(t.Context()); err != nil || len(transactions) != 1 || transactions[0] != tx {
		t.Fatalf("ListTransactions() = %+v, %v", transactions, err)
	}
	mock.ExpectQuery("SELECT category, limit_amount").WillReturnRows(sqlmock.NewRows([]string{"category", "limit_amount"}).AddRow("еда", 500))
	for range 2 {
		budgets, err := svc.ListBudgets(t.Context())
		if err != nil || len(budgets) != 1 || budgets[0].Limit != 500 {
			t.Fatalf("ListBudgets() = %+v, %v", budgets, err)
		}
	}
	keys := server.DB(2).Keys()
	if len(keys) != 1 || !strings.HasPrefix(keys[0], "budgets:all:") || len(server.DB(0).Keys()) != 0 {
		t.Fatal("budget cache must use the configured Redis database")
	}
	mock.ExpectQuery("SELECT DISTINCT category").WithArgs("2025-09-01", "2025-09-30").WillReturnRows(sqlmock.NewRows([]string{"category"}).AddRow("еда"))
	mock.ExpectQuery("SELECT COALESCE").WithArgs("еда", "2025-09-01", "2025-09-30").WillReturnRows(sqlmock.NewRows([]string{"amount"}).AddRow(500))
	for range 2 {
		report, err := svc.GetReportSummary(t.Context(), "2025-09-01", "2025-09-30")
		if err != nil || len(report) != 1 || report[0].Amount != 500 {
			t.Fatalf("GetReportSummary() = %+v, %v", report, err)
		}
	}
	mock.ExpectClose()
	for range 2 {
		if err := closeFn(); err != nil {
			t.Fatalf("closeFn() = %v", err)
		}
	}
	if _, err := svc.ListBudgets(t.Context()); err == nil {
		t.Fatal("service must not serve cached budgets after close")
	}
	if err := db.PingContext(t.Context()); err == nil {
		t.Fatal("PostgreSQL must be closed")
	}
}

func TestFactoryOpenError(t *testing.T) {
	want := errors.New("open failed")
	svc, closeFn, err := newWithConfig(t.Context(), config{}, func(string, string) (*sql.DB, error) { return nil, want })
	if svc != nil || closeFn != nil || !errors.Is(err, want) {
		t.Fatalf("factory failure: service = %v, closeFn present = %v, error = %v", svc, closeFn != nil, err)
	}
}

func TestFactoryPostgresPingErrorClosesDatabase(t *testing.T) {
	db, mock := mockDatabase(t)
	want := errors.New("database unavailable")
	mock.ExpectPing().WillReturnError(want)
	mock.ExpectClose()
	svc, closeFn, err := newWithConfig(t.Context(), config{}, databaseOpener(t, db, ""))
	if svc != nil || closeFn != nil || !errors.Is(err, want) {
		t.Fatalf("factory failure: service = %v, closeFn present = %v, error = %v", svc, closeFn != nil, err)
	}
}

func TestFactoryPropagatesCanceledContext(t *testing.T) {
	db, mock := mockDatabase(t)
	mock.ExpectClose()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	svc, closeFn, err := newWithConfig(ctx, config{}, databaseOpener(t, db, ""))
	if svc != nil || closeFn != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("factory must fail with canceled context: %v", err)
	}
}

func TestFactoryWorksWithoutRedis(t *testing.T) {
	server := miniredis.RunT(t)
	addr := server.Addr()
	server.Close()
	db, mock := mockDatabase(t)
	mock.ExpectPing()
	svc, closeFn, err := newWithConfig(t.Context(), config{redisAddr: addr}, databaseOpener(t, db, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeFn() })
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	mock.ExpectQuery("SELECT category, limit_amount").WillReturnRows(sqlmock.NewRows([]string{"category", "limit_amount"}).AddRow("еда", 500))
	if budgets, err := svc.ListBudgets(ctx); err != nil || len(budgets) != 1 || budgets[0].Limit != 500 {
		t.Fatalf("ListBudgets() = %+v, %v", budgets, err)
	}
	mock.ExpectQuery("SELECT DISTINCT category").WithArgs("2025-09-01", "2025-09-30").WillReturnRows(sqlmock.NewRows([]string{"category"}).AddRow("еда"))
	mock.ExpectQuery("SELECT COALESCE").WithArgs("еда", "2025-09-01", "2025-09-30").WillReturnRows(sqlmock.NewRows([]string{"amount"}).AddRow(100))
	if report, err := svc.GetReportSummary(ctx, "2025-09-01", "2025-09-30"); err != nil || len(report) != 1 || report[0].Amount != 100 {
		t.Fatalf("GetReportSummary() = %+v, %v", report, err)
	}
	mock.ExpectClose()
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
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	svc, closeFn, err := newWithConfig(ctx, config{redisAddr: listener.Addr().String()}, databaseOpener(t, db, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeFn() })
	mock.ExpectQuery("SELECT category, limit_amount").WillReturnRows(sqlmock.NewRows([]string{"category", "limit_amount"}).AddRow("еда", 500))
	if budgets, err := svc.ListBudgets(ctx); err != nil || len(budgets) != 1 || budgets[0].Limit != 500 || ctx.Err() != nil {
		t.Fatalf("ListBudgets() = %+v, %v; context error = %v", budgets, err, ctx.Err())
	}
	mock.ExpectClose()
}

func TestTransactionsInvalidateReportRanges(t *testing.T) {
	server := miniredis.RunT(t)
	db, mock := mockDatabase(t)
	ctx := t.Context()
	mock.ExpectPing()
	svc, closeFn, err := newWithConfig(ctx, config{redisAddr: server.Addr()}, databaseOpener(t, db, ""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeFn() })

	checkReports := func(amount float64, cached bool) {
		t.Helper()
		for _, from := range []string{"2025-09-01", "2025-09-10"} {
			const to = "2025-09-30"
			if !cached {
				mock.ExpectQuery("SELECT DISTINCT category").WithArgs(from, to).WillReturnRows(sqlmock.NewRows([]string{"category"}).AddRow("еда"))
				mock.ExpectQuery("SELECT COALESCE").WithArgs("еда", from, to).WillReturnRows(sqlmock.NewRows([]string{"amount"}).AddRow(amount))
			}
			report, err := svc.GetReportSummary(ctx, from, to)
			if err != nil || len(report) != 1 || report[0].Amount != amount {
				t.Fatalf("GetReportSummary(%q, %q) = %+v, %v; want amount %v", from, to, report, err, amount)
			}
		}
	}
	tx := domain.Transaction{Amount: 100, Category: "еда", Date: "2025-09-10"}
	expectInsert := func() *sqlmock.ExpectedQuery {
		mock.ExpectQuery("SELECT limit_amount").WithArgs(tx.Category).WillReturnRows(sqlmock.NewRows([]string{"limit_amount"}))
		return mock.ExpectQuery("INSERT INTO expenses").WithArgs(tx.Amount, tx.Category, "", tx.Date)
	}

	checkReports(50, false)
	insertErr := errors.New("insert failed")
	expectInsert().WillReturnError(insertErr)
	if _, err := svc.AddTransaction(ctx, tx); !errors.Is(err, insertErr) {
		t.Fatalf("AddTransaction() error = %v, want %v", err, insertErr)
	}
	checkReports(50, true)

	server.SetError("ERR cache unavailable")
	expectInsert().WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))
	if _, err := svc.AddTransaction(ctx, tx); err != nil {
		t.Fatal(err)
	}
	server.SetError("")
	checkReports(150, false)

	expectInsert().WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(43))
	if summary, err := svc.ImportTransactions(ctx, []domain.Transaction{tx}, 1); err != nil || summary.Accepted != 1 {
		t.Fatalf("ImportTransactions() = %+v, %v", summary, err)
	}
	checkReports(250, false)
	checkReports(250, true)
	mock.ExpectClose()
}

func TestFactoryCloseError(t *testing.T) {
	server := miniredis.RunT(t)
	db, mock := mockDatabase(t)
	mock.ExpectPing()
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
