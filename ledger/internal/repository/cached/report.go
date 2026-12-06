package cached

import (
	"context"
	"time"

	"ledger/internal/domain"
)

func (s *Store) Summary(ctx context.Context, owner, from, to string) (domain.Snapshot[domain.ReportSummary], error) {
	return loadSnapshot(ctx, s, owner, "summary", ":"+from+":"+to, 30*time.Second, func(ctx context.Context) (domain.Snapshot[domain.ReportSummary], error) {
		return s.Repository.Summary(ctx, owner, from, to)
	})
}
