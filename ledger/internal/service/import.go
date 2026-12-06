package service

import (
	"context"
	"errors"
	"sort"
	"sync"

	"ledger/internal/domain"
)

type ImportSummary struct {
	Accepted int           `json:"accepted"`
	Rejected int           `json:"rejected"`
	Errors   []ImportError `json:"errors"`
}

type ImportError struct {
	Index int    `json:"index"`
	Error string `json:"error"`
}

type importJob struct {
	index int
	tx    domain.Transaction
}

type importResult struct {
	index int
	err   error
}

// ImportTransactions returns a partial summary and the context error if interrupted.
func (s *service) ImportTransactions(ctx context.Context, owner string, transactions []domain.Transaction, workers int) (ImportSummary, error) {
	summary := ImportSummary{Errors: []ImportError{}}
	if workers < 1 || workers > 32 {
		return summary, &ValidationError{Err: errors.New("workers must be a single integer from 1 to 32")}
	}
	if err := ctx.Err(); err != nil || len(transactions) == 0 {
		return summary, err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	jobs := make(chan importJob)
	results := make(chan importResult)
	collected := make(chan struct{})
	go func() {
		defer close(collected)
		for result := range results {
			if result.err == nil {
				summary.Accepted++
			} else {
				summary.Rejected++
				summary.Errors = append(summary.Errors, ImportError{Index: result.index, Error: result.err.Error()})
			}
		}
		sort.Slice(summary.Errors, func(i, j int) bool { return summary.Errors[i].Index < summary.Errors[j].Index })
	}()

	var pool sync.WaitGroup
	for range min(workers, len(transactions)) {
		pool.Add(1)
		go func() {
			defer pool.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case job, ok := <-jobs:
					if !ok || ctx.Err() != nil {
						return
					}
					_, err := s.AddTransaction(ctx, owner, job.tx)
					var invalid *ValidationError
					if err != nil && !errors.As(err, &invalid) && !errors.Is(err, domain.ErrBudgetExceeded) {
						cancel(err)
						return
					}
					// The collector drains until closure, even on cancellation. Do not drop a completed result.
					results <- importResult{index: job.index, err: err}
				}
			}
		}()
	}

sendJobs:
	for index, tx := range transactions {
		select {
		case <-ctx.Done():
			break sendJobs
		case jobs <- importJob{index: index, tx: tx}:
		}
	}
	close(jobs)
	pool.Wait()
	close(results)
	<-collected
	return summary, context.Cause(ctx)
}
