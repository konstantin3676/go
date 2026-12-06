package domain

import "context"

type Snapshot[T any] struct {
	Revision int64
	Items    []T
}

type Repository interface {
	SetBudget(ctx context.Context, owner string, budget Budget) error
	AddTransaction(ctx context.Context, owner string, transaction Transaction) (Transaction, error)
	ListTransactions(ctx context.Context, owner string) ([]Transaction, error)
	// WalkTransactions visits the owner's expenses in ascending ID order.
	WalkTransactions(ctx context.Context, owner string, visit func(Transaction) error) error

	Revision(ctx context.Context, owner string) (int64, error)
	ListBudgets(ctx context.Context, owner string) (Snapshot[Budget], error)
	Summary(ctx context.Context, owner, from, to string) (Snapshot[ReportCategoryTotals], error)
}
