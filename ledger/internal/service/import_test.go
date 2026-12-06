package service_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"

	"ledger/internal/domain"
	"ledger/internal/repository/memory"
	"ledger/internal/service"
)

func TestImportTransactionsMixed(t *testing.T) {
	svc := service.New(memory.NewStore())
	setBudget(t, svc, " FOOD ", 10)
	summary, err := svc.ImportTransactions(t.Context(), owner, []domain.Transaction{
		expense("food", 8), expense("food", -1), expense("books", 2), expense("FOOD", 11),
	}, 4)
	want := service.ImportSummary{Accepted: 2, Rejected: 2, Errors: []service.ImportError{
		{Index: 1, Error: "transaction amount must be between 0.01 and 999999999999.99"},
		{Index: 3, Error: `budget exceeded for category "food"`},
	}}
	if err != nil || !reflect.DeepEqual(summary, want) {
		t.Fatalf("import = %+v, %v; want %+v", summary, err, want)
	}
}

func TestImportTransactionsBudgetUnderContention(t *testing.T) {
	svc := service.New(memory.NewStore())
	setBudget(t, svc, "food", 10)
	batch := make([]domain.Transaction, 100)
	for i := range batch {
		batch[i] = expense(" FOOD ", 1)
	}
	summary, err := svc.ImportTransactions(t.Context(), owner, batch, 16)
	if err != nil || summary.Accepted != 10 || summary.Rejected != 90 || len(summary.Errors) != 90 {
		t.Fatalf("import = %+v, %v", summary, err)
	}
	previous := -1
	for _, item := range summary.Errors {
		if item.Index <= previous || item.Index >= len(batch) || !strings.Contains(item.Error, domain.ErrBudgetExceeded.Error()) {
			t.Fatalf("invalid or unordered rejection: %+v (previous index: %d)", item, previous)
		}
		previous = item.Index
	}
}

type importRepository struct {
	domain.Repository
	add func(context.Context, string, domain.Transaction) (domain.Transaction, error)
}

func (r importRepository) AddTransaction(ctx context.Context, owner string, tx domain.Transaction) (domain.Transaction, error) {
	return r.add(ctx, owner, tx)
}

func TestImportStopsAfterCancellationOrWriteFailure(t *testing.T) {
	for _, wantErr := range []error{context.Canceled, errors.New("database unavailable")} {
		t.Run(wantErr.Error(), func(t *testing.T) {
			store := memory.NewStore()
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			calls := 0
			svc := service.New(importRepository{Repository: store, add: func(ctx context.Context, gotOwner string, tx domain.Transaction) (domain.Transaction, error) {
				calls++
				if gotOwner != owner || tx.CategoryKey != "food" {
					t.Errorf("unexpected write: owner=%s tx=%+v", gotOwner, tx)
				}
				if calls == 2 {
					if wantErr == context.Canceled {
						cancel()
						return domain.Transaction{}, ctx.Err()
					}
					return domain.Transaction{}, wantErr
				}
				return store.AddTransaction(ctx, gotOwner, tx)
			}})
			batch := []domain.Transaction{expense(" FOOD ", 1), expense("food", 2), expense("food", 3)}
			summary, err := svc.ImportTransactions(ctx, owner, batch, 1)
			if !errors.Is(err, wantErr) || summary.Accepted != 1 || summary.Rejected != 0 || calls != 2 {
				t.Fatalf("import = %+v, %v; writes attempted = %d", summary, err, calls)
			}
			if saved, err := svc.ListTransactions(t.Context(), owner); err != nil || len(saved) != 1 || saved[0].Amount != 1 {
				t.Fatalf("saved = %+v, %v", saved, err)
			}
		})
	}
}

func TestCSVImportKeepsConfirmedRowsOnCancellation(t *testing.T) {
	store := memory.NewStore()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	svc := service.New(importRepository{Repository: store, add: func(ctx context.Context, owner string, tx domain.Transaction) (domain.Transaction, error) {
		saved, err := store.AddTransaction(ctx, owner, tx)
		cancel()
		return saved, err
	}})
	content := []byte("amount,category,description,date\n1,food,,2025-09-10\n2,food,,2025-09-10\n")
	summary, err := svc.ImportTransactionsCSV(ctx, owner, content)
	if !errors.Is(err, context.Canceled) || summary.Accepted != 1 || summary.Rejected != 0 {
		t.Fatalf("CSV import = %+v, %v", summary, err)
	}
	if saved, err := svc.ListTransactions(t.Context(), owner); err != nil || len(saved) != 1 || saved[0].Amount != 100 {
		t.Fatalf("saved = %+v, %v", saved, err)
	}
}

func TestImportUsesMultipleWorkers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		entered := make(chan string, 2)
		release := make(chan struct{})
		done := make(chan struct{})
		svc := service.New(importRepository{add: func(_ context.Context, _ string, tx domain.Transaction) (domain.Transaction, error) {
			entered <- tx.CategoryKey
			<-release
			return tx, nil
		}})
		go func() {
			defer close(done)
			summary, err := svc.ImportTransactions(t.Context(), owner, []domain.Transaction{expense("food", 1), expense("books", 1)}, 2)
			if err != nil || summary.Accepted != 2 {
				t.Errorf("import = %+v, %v; want both accepted", summary, err)
			}
		}()
		synctest.Wait()
		if n := len(entered); n != 2 {
			t.Errorf("%d workers reached the repository; want 2", n)
		}
		close(release)
		<-done
	})
}

func TestImportTransactionsEmpty(t *testing.T) {
	svc := service.New(nil)
	summary, err := svc.ImportTransactions(t.Context(), owner, nil, 4)
	if err != nil || !reflect.DeepEqual(summary, service.ImportSummary{Errors: []service.ImportError{}}) {
		t.Fatalf("empty import = %+v, %v", summary, err)
	}
	for _, workers := range []int{0, 33} {
		_, err = svc.ImportTransactions(t.Context(), owner, nil, workers)
		requireValidation(t, err)
	}
}
