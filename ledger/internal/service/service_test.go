package service_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"ledger/internal/domain"
	"ledger/internal/repository/memory"
	"ledger/internal/service"
)

const owner = "11111111-1111-4111-8111-111111111111"
const otherOwner = "22222222-2222-4222-8222-222222222222"

func expense(category string, amount domain.Money) domain.Transaction {
	return domain.Transaction{Category: category, Amount: amount, Date: "2025-09-10"}
}

func setBudget(t *testing.T, svc service.Service, category string, limit domain.Money) {
	t.Helper()
	want := domain.Budget{Category: domain.CategoryKey(category), Limit: limit}
	if got, err := svc.SetBudget(t.Context(), owner, domain.Budget{Category: category, Limit: limit}); err != nil || got != want {
		t.Fatalf("SetBudget() = %+v, %v; want %+v", got, err, want)
	}
}

func TestBudgetAndTransactionsAreOwnerScoped(t *testing.T) {
	store := memory.NewStore()
	svc := service.New(store)
	ctx := t.Context()
	setBudget(t, svc, " Straße ", 30)
	for _, tx := range []domain.Transaction{expense(" STRASSE ", 10), expense("Straße", 20)} {
		got, err := svc.AddTransaction(ctx, owner, tx)
		if err != nil || got.ID <= 0 || got.Category != tx.Category || got.CategoryKey != "strasse" {
			t.Fatalf("AddTransaction() = %+v, %v", got, err)
		}
	}
	setBudget(t, svc, "STRASSE", 10)
	if _, err := svc.AddTransaction(ctx, owner, expense("strasse", 1)); !errors.Is(err, domain.ErrBudgetExceeded) {
		t.Fatalf("AddTransaction() = %v; want budget rejection", err)
	}
	if rev, err := store.Revision(ctx, owner); err != nil || rev != 4 {
		t.Fatalf("revision = %d, %v; want 4", rev, err)
	}
	if rev, err := store.Revision(ctx, otherOwner); err != nil || rev != 0 {
		t.Fatalf("new owner revision = %d, %v; want 0", rev, err)
	}
	if _, err := svc.AddTransaction(ctx, otherOwner, expense("strasse", 200)); err != nil {
		t.Fatal(err)
	}
	if budgets, err := svc.ListBudgets(ctx, otherOwner); err != nil || len(budgets) != 0 {
		t.Fatalf("other budgets = %+v, %v", budgets, err)
	}
	if saved, err := svc.ListTransactions(ctx, owner); err != nil || len(saved) != 2 || saved[0].Amount != 20 || saved[1].Amount != 10 {
		t.Fatalf("saved = %+v, %v", saved, err)
	}
}

func TestConcurrentTransactionsRespectBudgetAcrossServices(t *testing.T) {
	store := memory.NewStore()
	first, second := service.New(store), service.New(store)
	setBudget(t, first, "Еда", 100)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			svc, category := first, " еда "
			if i%2 == 0 {
				svc, category = second, "ЕДА"
			}
			_, err := svc.AddTransaction(t.Context(), owner, expense(category, 10))
			if err != nil && !errors.Is(err, domain.ErrBudgetExceeded) {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
	wg.Wait()
	transactions, err := second.ListTransactions(t.Context(), owner)
	if err != nil || len(transactions) != 10 {
		t.Fatalf("got %d transactions, %v; want 10", len(transactions), err)
	}
}

func TestLoadBudgets(t *testing.T) {
	svc := service.New(memory.NewStore())
	input := `[{"category":" Продукты ","limit":5000},{"category":"Транспорт","limit":0.30}]`
	if err := svc.LoadBudgets(t.Context(), owner, strings.NewReader(input)); err != nil {
		t.Fatal(err)
	}
	want := []domain.Budget{{Category: "продукты", Limit: 500000}, {Category: "транспорт", Limit: 30}}
	got, err := svc.ListBudgets(t.Context(), owner)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ListBudgets() = %+v, %v; want %+v", got, err, want)
	}
	got[0].Limit = 1
	got, err = svc.ListBudgets(t.Context(), owner)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("subsequent ListBudgets() = %+v, %v; want %+v", got, err, want)
	}
	for _, invalid := range []string{`[{"category":`, `[{"category":"","limit":1000}]`, `[{"category":"еда","limit":0.001}]`} {
		requireValidation(t, svc.LoadBudgets(t.Context(), owner, strings.NewReader(invalid)))
	}
}

func TestValidationAndCancellationBeforeWrite(t *testing.T) {
	svc := service.New(nil)
	_, err := svc.SetBudget(t.Context(), owner, domain.Budget{Category: "еда"})
	requireValidation(t, err)
	_, err = svc.AddTransaction(t.Context(), owner, expense("\u2003", 1))
	requireValidation(t, err)
	_, err = svc.AddTransaction(t.Context(), owner, domain.Transaction{Amount: 1, Category: "еда", Date: "2025-02-29"})
	requireValidation(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := service.New(memory.NewStore()).AddTransaction(ctx, owner, expense("еда", 100)); !errors.Is(err, context.Canceled) {
		t.Fatalf("AddTransaction() = %v; want canceled", err)
	}
}

func requireValidation(t *testing.T, err error) {
	t.Helper()
	var validationErr *service.ValidationError
	if !errors.As(err, &validationErr) {
		t.Fatalf("error = %v; want *ValidationError", err)
	}
}

func TestReportValidatesDateRangeBeforeReading(t *testing.T) {
	svc := service.New(nil)
	const day = "2025-09-10"
	for _, dates := range [][2]string{{day, "2025-09-09"}, {"", day}, {day, ""}, {day, "2025-09-31"}, {"0000-01-01", day}} {
		_, err := svc.GetReportSummary(t.Context(), owner, dates[0], dates[1])
		requireValidation(t, err)
	}
}
