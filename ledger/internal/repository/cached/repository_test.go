package cached

import (
	"context"
	"reflect"
	"testing"
	"time"

	"ledger/internal/domain"
	"ledger/internal/repository/memory"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

const owner = "11111111-1111-4111-8111-111111111111"
const otherOwner = "22222222-2222-4222-8222-222222222222"

func cacheClient(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1, ContextTimeoutEnabled: true})
	t.Cleanup(func() { _ = client.Close() })
	return server, client
}

type budgetReader struct {
	domain.Repository
	beforeRead func()
	reads      int
}

func (r *budgetReader) ListBudgets(ctx context.Context, owner string) (domain.Snapshot[domain.Budget], error) {
	r.reads++
	if r.beforeRead != nil {
		r.beforeRead()
	}
	return r.Repository.ListBudgets(ctx, owner)
}

func TestBudgetCacheUsesSnapshotRevision(t *testing.T) {
	server, client := cacheClient(t)
	ctx := t.Context()
	store := memory.NewStore()
	budget := domain.Budget{Category: "еда", Limit: 30}
	reader := &budgetReader{Repository: store, beforeRead: func() {
		if err := store.SetBudget(ctx, owner, budget); err != nil {
			t.Fatal(err)
		}
	}}
	repo := New(reader, client)
	want := domain.Snapshot[domain.Budget]{Revision: 1, Items: []domain.Budget{budget}}
	for range 2 {
		got, err := repo.ListBudgets(ctx, owner)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("ListBudgets() = %+v, %v; want %+v", got, err, want)
		}
	}
	key := "ledger:v1:budgets:" + owner + ":1"
	if reader.reads != 1 || !reflect.DeepEqual(server.Keys(), []string{key}) || server.TTL(key) != 20*time.Second {
		t.Fatalf("reads = %d, cache keys = %v, TTL = %s", reader.reads, server.Keys(), server.TTL(key))
	}
	reader.beforeRead = nil
	if got, err := repo.ListBudgets(ctx, otherOwner); err != nil || got.Revision != 0 || len(got.Items) != 0 {
		t.Fatalf("other owner's budgets = %+v, %v", got, err)
	}
	server.SetError("ERR unavailable")
	if got, err := repo.ListBudgets(ctx, owner); err != nil || !reflect.DeepEqual(got, want) || reader.reads != 3 {
		t.Fatalf("fallback = %+v, %v; reads = %d", got, err, reader.reads)
	}
}

func TestSummaryCacheUsesOwnerRevisionAndDates(t *testing.T) {
	server, client := cacheClient(t)
	ctx := t.Context()
	repo := New(memory.NewStore(), client)
	const date = "2025-09-10"
	tx := domain.Transaction{Category: "еда", CategoryKey: "еда", Date: date, Amount: 10}
	for _, id := range []string{owner, otherOwner} {
		if _, err := repo.AddTransaction(ctx, id, tx); err != nil {
			t.Fatal(err)
		}
		tx.Amount = 20
	}
	check := func(id, from, to, amount string) {
		t.Helper()
		got, err := repo.Summary(ctx, id, from, to)
		want := []domain.ReportSummary{}
		if amount != "" {
			want = append(want, domain.ReportSummary{Category: "еда", AmountDecimal: amount})
		}
		if err != nil || !reflect.DeepEqual(got.Items, want) {
			t.Fatalf("Summary(%s, %s, %s) = %+v, %v; want %+v", id, from, to, got, err, want)
		}
	}
	check(owner, date, date, "0.10")
	check(otherOwner, date, date, "0.20")
	check(owner, "2025-09-09", "2025-09-09", "")
	if _, err := repo.AddTransaction(ctx, owner, tx); err != nil {
		t.Fatal(err)
	}
	check(owner, date, date, "0.30")
	check(otherOwner, date, date, "0.20")
	if keys := server.Keys(); len(keys) != 4 {
		t.Fatalf("summary keys = %v; want four snapshots", keys)
	}
	for _, key := range server.Keys() {
		if got := server.TTL(key); got != 30*time.Second {
			t.Errorf("TTL(%s) = %s; want 30s", key, got)
		}
	}
}
