package cached

import (
	"context"
	"reflect"
	"testing"
	"time"

	"ledger/internal/domain"
	"ledger/internal/repository/memory"
	"ledger/internal/service"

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

type reportReader struct {
	domain.Repository
	reads int
}

func (r *reportReader) Summary(ctx context.Context, owner, from, to string) (domain.Snapshot[domain.ReportCategoryTotals], error) {
	r.reads++
	return r.Repository.Summary(ctx, owner, from, to)
}

func TestSummaryCacheUsesOwnerRevisionAndDates(t *testing.T) {
	server, client := cacheClient(t)
	ctx := t.Context()
	reader := &reportReader{Repository: memory.NewStore()}
	repo := New(reader, client)
	svc := service.NewWithReportCache(repo, repo)
	const date = "2025-09-10"
	tx := domain.Transaction{Category: "еда", CategoryKey: "еда", Date: date, Amount: 10}
	for _, id := range []string{owner, otherOwner} {
		if _, err := repo.AddTransaction(ctx, id, tx); err != nil {
			t.Fatal(err)
		}
		tx.Amount = 20
	}
	check := func(id, from, to, total string, categories int) domain.ReportSummary {
		t.Helper()
		got, err := svc.GetReportSummary(ctx, id, from, to)
		if err != nil || got.From != from || got.To != to || got.TotalDecimal != total || len(got.Categories) != categories {
			t.Fatalf("GetReportSummary(%s, %s, %s) = %+v, %v; want %s and %d categories", id, from, to, got, err, total, categories)
		}
		return got
	}
	server.Set("ledger:v1:summary:"+owner+":1:"+date+":"+date, `[{"category":"stale","amount_decimal":"99.99"}]`)
	check(owner, date, date, "0.10", 1)
	check(otherOwner, date, date, "0.20", 1)
	check(owner, "2025-09-09", "2025-09-09", "0.00", 0)
	if _, err := repo.AddTransaction(ctx, owner, tx); err != nil {
		t.Fatal(err)
	}
	check(owner, date, date, "0.30", 1)
	check(otherOwner, date, date, "0.20", 1)
	if _, err := svc.SetBudget(ctx, owner, domain.Budget{Category: "еда", Limit: 20}); err != nil {
		t.Fatal(err)
	}
	want := check(owner, date, date, "0.30", 1)
	if got := want.Categories[0].BudgetUsagePercentDecimal; got == nil || *got != "150.00" {
		t.Fatalf("budget usage = %v; want 150.00%%", got)
	}
	if got := check(owner, date, date, "0.30", 1); !reflect.DeepEqual(got, want) || reader.reads != 5 {
		t.Fatalf("cache hit = %+v; reads = %d", got, reader.reads)
	}
	server.Del("ledger:v1:summary:" + owner + ":1:" + date + ":" + date)
	if keys := server.Keys(); len(keys) != 5 {
		t.Fatalf("summary keys = %v; want five snapshots", keys)
	}
	for _, key := range server.Keys() {
		if got := server.TTL(key); got != 30*time.Second {
			t.Errorf("TTL(%s) = %s; want 30s", key, got)
		}
	}
	server.SetError("ERR unavailable")
	if got := check(owner, date, date, "0.30", 1); !reflect.DeepEqual(got, want) || reader.reads != 6 {
		t.Fatalf("fallback = %+v; reads = %d", got, reader.reads)
	}
}
