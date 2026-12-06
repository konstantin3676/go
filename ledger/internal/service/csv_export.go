package service

import (
	"context"
	"encoding/csv"
	"io"

	"ledger/internal/domain"
)

func (s *service) ExportTransactionsCSV(ctx context.Context, owner string, dst io.Writer) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	writer := csv.NewWriter(dst)
	if err := writer.Write(csvHeader); err != nil {
		return err
	}
	if err := s.repo.WalkTransactions(ctx, owner, func(tx domain.Transaction) error {
		return writer.Write([]string{tx.Amount.Decimal(), tx.Category, tx.Description, tx.Date})
	}); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return err
	}
	return ctx.Err()
}
