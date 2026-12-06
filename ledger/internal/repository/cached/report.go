package cached

import (
	"context"
	"log"
	"time"

	"ledger/internal/domain"
)

func (s *Store) LoadReport(ctx context.Context, owner, from, to string, load func(context.Context) (domain.ReportSummary, int64, error)) (domain.ReportSummary, error) {
	if s.client == nil {
		report, _, err := load(ctx)
		return report, err
	}
	revision, err := s.Repository.Revision(ctx, owner)
	if err != nil {
		return domain.ReportSummary{}, err
	}
	key := func(rev int64) string { return revisionKey("v2", "summary", owner, rev, ":"+from+":"+to) }
	if report, ok := readJSON[domain.ReportSummary](ctx, s.client, key(revision), "report"); ok && report.Categories != nil {
		log.Print("report cache hit")
		return report, nil
	}
	log.Print("report cache miss")
	report, snapshotRevision, err := load(ctx)
	if err == nil {
		writeJSON(ctx, s.client, key(snapshotRevision), "report", report, 30*time.Second)
	}
	return report, err
}
