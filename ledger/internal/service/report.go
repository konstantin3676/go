package service

import (
	"context"
	"errors"

	"ledger/internal/domain"
)

func (s *service) GetReportSummary(ctx context.Context, owner, from, to string) ([]domain.ReportSummary, error) {
	if !domain.ValidDate(from) || !domain.ValidDate(to) || from > to {
		return nil, &ValidationError{Err: errors.New("from and to must be valid dates with from <= to")}
	}
	snapshot, err := s.repo.Summary(ctx, owner, from, to)
	return snapshot.Items, err
}
