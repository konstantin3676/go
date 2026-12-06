package service_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"ledger/internal/domain"
	"ledger/internal/repository/memory"
	"ledger/internal/service"
)

func TestReportExactAmountsAndInclusiveDates(t *testing.T) {
	svc := service.New(memory.NewStore())
	ctx := t.Context()
	for i, date := range []string{"2025-09-09", "2025-09-10", "2025-09-11", "2025-09-12"} {
		categories := []string{"Food", " FOOD ", "food", "other"}
		tx := expense(categories[i], domain.MaxMoney)
		tx.Date = date
		if _, err := svc.AddTransaction(ctx, owner, tx); err != nil {
			t.Fatal(err)
		}
	}
	const from, to = "2025-09-10", "2025-09-11"
	setBudget(t, svc, "Books", 1)
	setBudget(t, svc, " FOOD ", 1)
	if _, err := svc.AddTransaction(ctx, owner, expense("Taxi", 10)); err != nil {
		t.Fatal(err)
	}
	limit, zero, usage := "0.01", "0.00", "19999999999999800.00"
	want := domain.ReportSummary{From: from, To: to, TotalDecimal: "2000000000000.08", Categories: []domain.ReportCategory{
		{ReportCategoryTotals: domain.ReportCategoryTotals{Category: "books", SpentDecimal: "0.00", BudgetLimitDecimal: &limit}, BudgetUsagePercentDecimal: &zero},
		{ReportCategoryTotals: domain.ReportCategoryTotals{Category: "food", SpentDecimal: "1999999999999.98", BudgetLimitDecimal: &limit}, BudgetUsagePercentDecimal: &usage},
		{ReportCategoryTotals: domain.ReportCategoryTotals{Category: "taxi", SpentDecimal: "0.10"}},
	}}
	if got, err := svc.GetReportSummary(ctx, owner, from, to); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("report = %+v, %v; want %+v", got, err, want)
	}
	if got, err := svc.GetReportSummary(ctx, otherOwner, from, to); err != nil || got.TotalDecimal != "0.00" || got.Categories == nil || len(got.Categories) != 0 {
		t.Fatalf("other owner report = %+v, %v", got, err)
	}
}

func TestReportRoundsHalfUpAndHonorsCancellation(t *testing.T) {
	svc := service.New(memory.NewStore())
	ctx := t.Context()
	setBudget(t, svc, "food", 3200)
	if _, err := svc.AddTransaction(ctx, owner, expense("food", 1)); err != nil {
		t.Fatal(err)
	}
	const date = "2025-09-10"
	got, err := svc.GetReportSummary(ctx, owner, date, date)
	if err != nil || len(got.Categories) != 1 || got.Categories[0].BudgetUsagePercentDecimal == nil || *got.Categories[0].BudgetUsagePercentDecimal != "0.03" {
		t.Fatalf("report = %+v, %v; want 0.03%%", got, err)
	}
	setBudget(t, svc, "food", 800) // 0.125% is exactly halfway.
	got, err = svc.GetReportSummary(ctx, owner, date, date)
	if err != nil || len(got.Categories) != 1 || got.Categories[0].BudgetUsagePercentDecimal == nil || *got.Categories[0].BudgetUsagePercentDecimal != "0.13" {
		t.Fatalf("report = %+v, %v; want 0.13%%", got, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := svc.GetReportSummary(canceled, owner, date, date); !errors.Is(err, context.Canceled) {
		t.Fatalf("report error = %v; want canceled", err)
	}
}
