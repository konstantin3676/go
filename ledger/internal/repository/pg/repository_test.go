package pg

import (
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"ledger/internal/domain"

	"github.com/DATA-DOG/go-sqlmock"
)

const owner = "11111111-1111-4111-8111-111111111111"

func mockDB(t *testing.T) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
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

func expectOwnerLock(mock sqlmock.Sqlmock) {
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO ledger_accounts`).WithArgs(owner).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery(`SELECT revision FROM ledger_accounts WHERE owner_id = .* FOR UPDATE`).WithArgs(owner).
		WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(7))
}

func expectCommit(mock sqlmock.Sqlmock) {
	mock.ExpectExec(`UPDATE ledger_accounts SET revision = revision \+ 1 WHERE owner_id =`).WithArgs(owner).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
}

func TestSetBudget(t *testing.T) {
	db, mock := mockDB(t)
	expectOwnerLock(mock)
	mock.ExpectExec(`INSERT INTO budgets .* ON CONFLICT \(owner_id, category_key\) DO UPDATE`).
		WithArgs(owner, "еда", "0.30").WillReturnResult(sqlmock.NewResult(0, 1))
	expectCommit(mock)
	if err := New(db).SetBudget(t.Context(), owner, domain.Budget{Category: "еда", Limit: 30}); err != nil {
		t.Fatal(err)
	}
}

func TestAddTransactionCommitAndRollback(t *testing.T) {
	dbErr := errors.New("insert failed")
	for _, tc := range []struct {
		name    string
		exceeds bool
		wantErr error
	}{
		{name: "accepted"},
		{name: "over budget", exceeds: true, wantErr: domain.ErrBudgetExceeded},
		{name: "insert failure", wantErr: dbErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := mockDB(t)
			expectOwnerLock(mock)
			tx := domain.Transaction{Amount: 20, Category: " Еда ", CategoryKey: "еда", Date: "2025-09-10"}
			mock.ExpectQuery(`WHERE b.owner_id = .* AND b.category_key = .*SUM\(e.amount\).* e.owner_id = b.owner_id`).
				WithArgs(owner, tx.CategoryKey, "0.20").WillReturnRows(sqlmock.NewRows([]string{"exceeds"}).AddRow(tc.exceeds))
			if !tc.exceeds {
				insert := mock.ExpectQuery(`INSERT INTO expenses .* RETURNING id`).
					WithArgs(owner, "0.20", tx.Category, tx.CategoryKey, "", tx.Date)
				if tc.wantErr == nil {
					insert.WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(42))
				} else {
					insert.WillReturnError(tc.wantErr)
				}
			}
			if tc.wantErr == nil {
				expectCommit(mock)
				tx.ID = 42
			} else {
				mock.ExpectRollback()
			}
			got, err := New(db).AddTransaction(t.Context(), owner, tx)
			if !errors.Is(err, tc.wantErr) || (err == nil && got != tx) || (err != nil && got != (domain.Transaction{})) {
				t.Fatalf("AddTransaction() = %+v, %v; want %+v on success and error %v", got, err, tx, tc.wantErr)
			}
		})
	}
}

func TestReadOwnerSnapshots(t *testing.T) {
	db, mock := mockDB(t)
	ctx := t.Context()
	store := New(db)
	mock.ExpectQuery(`SELECT COALESCE.*ledger_accounts WHERE owner_id =`).WithArgs(owner).
		WillReturnRows(sqlmock.NewRows([]string{"revision"}).AddRow(0))
	if got, err := store.Revision(ctx, owner); err != nil || got != 0 {
		t.Fatalf("Revision() = %d, %v; want 0", got, err)
	}
	mock.ExpectQuery(`SELECT COALESCE.*ledger_accounts WHERE owner_id = .* LEFT JOIN budgets b ON b.owner_id =`).WithArgs(owner).
		WillReturnRows(sqlmock.NewRows([]string{"revision", "category", "limit_minor"}).AddRow(7, nil, nil))
	if got, err := store.ListBudgets(ctx, owner); err != nil || got.Revision != 7 || !reflect.DeepEqual(got.Items, []domain.Budget{}) {
		t.Fatalf("ListBudgets() = %+v, %v; want empty revision 7", got, err)
	}
	mock.ExpectQuery(`SELECT COALESCE.*ledger_accounts WHERE owner_id = .* SUM\(amount\).* WHERE owner_id = .* date BETWEEN .* FULL JOIN .* FROM budgets WHERE owner_id =`).
		WithArgs(owner, "2025-09-10", "2025-09-11").
		WillReturnRows(sqlmock.NewRows([]string{"revision", "category", "spent", "limit"}).
			AddRow(7, "еда", "1999999999999.98", nil).AddRow(7, "книги", "0.00", "500.00"))
	limit := "500.00"
	want := domain.Snapshot[domain.ReportCategoryTotals]{Revision: 7, Items: []domain.ReportCategoryTotals{
		{Category: "еда", SpentDecimal: "1999999999999.98"},
		{Category: "книги", SpentDecimal: "0.00", BudgetLimitDecimal: &limit},
	}}
	if got, err := store.Summary(ctx, owner, "2025-09-10", "2025-09-11"); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("Summary() = %+v, %v; want %+v", got, err, want)
	}
	mock.ExpectQuery(`FROM expenses WHERE owner_id = .* ORDER BY date DESC, id DESC`).WithArgs(owner).
		WillReturnRows(sqlmock.NewRows([]string{"id", "amount_minor", "category", "category_key", "description", "date"}).
			AddRow(42, 20, " Еда ", "еда", "", "2025-09-10"))
	wantTx := []domain.Transaction{{ID: 42, Amount: 20, Category: " Еда ", CategoryKey: "еда", Date: "2025-09-10"}}
	if got, err := store.ListTransactions(ctx, owner); err != nil || !reflect.DeepEqual(got, wantTx) {
		t.Fatalf("ListTransactions() = %+v, %v; want %+v", got, err, wantTx)
	}
}

func TestSnapshotPropagatesRowErrors(t *testing.T) {
	db, mock := mockDB(t)
	want := errors.New("connection lost")
	mock.ExpectQuery(`LEFT JOIN budgets`).WithArgs(owner).
		WillReturnRows(sqlmock.NewRows([]string{"revision", "category", "limit_minor"}).AddRow(7, "еда", 20).RowError(0, want))
	if _, err := New(db).ListBudgets(t.Context(), owner); !errors.Is(err, want) {
		t.Fatalf("ListBudgets() error = %v; want %v", err, want)
	}
}
