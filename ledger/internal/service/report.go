package service

import (
	"context"
	"errors"

	"ledger/internal/domain"
)

// ReportCache loads a completed report on a miss. The loader returns the revision
// that was read with the report data, which may differ from the lookup revision.
type ReportCache interface {
	LoadReport(ctx context.Context, owner, from, to string, load func(context.Context) (domain.ReportSummary, int64, error)) (domain.ReportSummary, error)
}

func (s *service) GetReportSummary(ctx context.Context, owner, from, to string) (domain.ReportSummary, error) {
	if !domain.ValidDate(from) || !domain.ValidDate(to) || from > to {
		return domain.ReportSummary{}, &ValidationError{Err: errors.New("from and to must be valid dates with from <= to")}
	}
	if err := ctx.Err(); err != nil {
		return domain.ReportSummary{}, err
	}
	load := func(ctx context.Context) (domain.ReportSummary, int64, error) {
		snapshot, err := s.repo.Summary(ctx, owner, from, to)
		if err != nil {
			return domain.ReportSummary{}, 0, err
		}
		report, err := calculateReport(ctx, from, to, snapshot.Items)
		return report, snapshot.Revision, err
	}
	if s.reportCache != nil {
		return s.reportCache.LoadReport(ctx, owner, from, to, load)
	}
	report, _, err := load(ctx)
	return report, err
}
