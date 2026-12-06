package service

import (
	"context"
	"fmt"
	"log"
	"math/big"
	"runtime"
	"sync"
	"time"

	"ledger/internal/domain"
)

func calculateReport(ctx context.Context, from, to string, rows []domain.ReportCategoryTotals) (domain.ReportSummary, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stopHeartbeat := startReportHeartbeat(ctx, 400*time.Millisecond, log.Default())
	defer stopHeartbeat()

	result := domain.ReportSummary{From: from, To: to, Categories: make([]domain.ReportCategory, len(rows))}
	workers := min(runtime.GOMAXPROCS(0), len(rows))
	subtotals := make([]big.Rat, workers)
	var pool sync.WaitGroup
	for worker := range workers {
		pool.Go(func() {
			for i := worker; i < len(rows) && ctx.Err() == nil; i += workers {
				row := rows[i]
				spent, ok := new(big.Rat).SetString(row.SpentDecimal)
				if !ok || spent.Sign() < 0 {
					cancel(fmt.Errorf("invalid spending for category %q", row.Category))
					return
				}
				category := domain.ReportCategory{ReportCategoryTotals: row}
				if row.BudgetLimitDecimal != nil {
					limit, ok := new(big.Rat).SetString(*row.BudgetLimitDecimal)
					if !ok || limit.Sign() <= 0 {
						cancel(fmt.Errorf("invalid budget limit for category %q", row.Category))
						return
					}
					percent := new(big.Rat).Quo(spent, limit)
					percent.Mul(percent, big.NewRat(100, 1))
					// FloatString rounds exact halves away from zero (up for nonnegative values).
					usage := percent.FloatString(2)
					category.BudgetUsagePercentDecimal = &usage
				}
				result.Categories[i] = category
				subtotals[worker].Add(&subtotals[worker], spent)
			}
		})
	}
	pool.Wait()
	if err := context.Cause(ctx); err != nil {
		return domain.ReportSummary{}, err
	}
	var total big.Rat
	for i := range subtotals {
		total.Add(&total, &subtotals[i])
	}
	result.TotalDecimal = total.FloatString(2)
	return result, nil
}

func startReportHeartbeat(ctx context.Context, interval time.Duration, logger *log.Logger) func() {
	done := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		ticker := time.NewTicker(interval)
		defer close(stopped)
		defer func() {
			ticker.Stop()
			if err := context.Cause(ctx); err != nil {
				logger.Printf("report heartbeat stopped; calculation interrupted (ctx.Done): %v", err)
			} else {
				logger.Print("report heartbeat stopped; calculation finished")
			}
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-ticker.C:
				logger.Print("report calculation in progress")
			}
		}
	}()
	return func() {
		close(done)
		<-stopped
	}
}
