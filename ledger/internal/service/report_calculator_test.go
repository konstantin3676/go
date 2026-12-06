package service_test

import (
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
	want := []domain.ReportSummary{{Category: "food", AmountDecimal: "1999999999999.98"}}
	if got, err := svc.GetReportSummary(ctx, owner, from, to); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("report = %+v, %v; want %+v", got, err, want)
	}
	if got, err := svc.GetReportSummary(ctx, otherOwner, from, to); err != nil || len(got) != 0 {
		t.Fatalf("other owner report = %+v, %v", got, err)
	}
	for _, dates := range [][2]string{{to, from}, {"", to}, {from, "2025-09-31"}} {
		_, err := service.New(nil).GetReportSummary(ctx, owner, dates[0], dates[1])
		requireValidation(t, err)
	}
}
