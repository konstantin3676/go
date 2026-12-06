package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"ledger/internal/domain"
)

const (
	maxCSVBytes   = 1 << 20
	maxCSVRecords = 1000
)

var csvHeader = []string{"amount", "category", "description", "date"}

var ErrCSVLimitExceeded = errors.New("CSV import exceeds 1 MiB or 1000 data records")

// ImportTransactionsCSV returns rejection indexes as physical CSV line numbers.
func (s *service) ImportTransactionsCSV(ctx context.Context, owner string, content []byte) (ImportSummary, error) {
	if len(content) > maxCSVBytes {
		return ImportSummary{}, ErrCSVLimitExceeded
	}
	if !utf8.Valid(content) {
		return ImportSummary{}, &ValidationError{Err: errors.New("CSV must be UTF-8")}
	}
	reader := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(content, []byte("\uFEFF"))))
	reader.FieldsPerRecord = len(csvHeader)
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, csvHeader) {
		return ImportSummary{}, &ValidationError{Err: errors.New("CSV header must be amount,category,description,date")}
	}
	if line, _ := reader.FieldPos(0); line != 1 {
		return ImportSummary{}, &ValidationError{Err: errors.New("CSV header must be on the first line")}
	}

	var transactions []domain.Transaction
	var lines []int
	for {
		if err := ctx.Err(); err != nil {
			return ImportSummary{}, err
		}
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ImportSummary{}, &ValidationError{Err: fmt.Errorf("invalid CSV: %w", err)}
		}
		if len(transactions) == maxCSVRecords {
			return ImportSummary{}, ErrCSVLimitExceeded
		}
		var amount domain.Money
		if !strings.ContainsAny(record[0], "eE") {
			// Invalid decimal text leaves amount zero for the usual expense validation.
			amount, _ = domain.ParseMoney(record[0])
		}
		line, _ := reader.FieldPos(0)
		lines = append(lines, line)
		transactions = append(transactions, domain.Transaction{
			Amount: amount, Category: record[1], Description: record[2], Date: record[3],
		})
	}
	summary, err := s.ImportTransactions(ctx, owner, transactions, 1)
	for i := range summary.Errors {
		summary.Errors[i].Index = lines[summary.Errors[i].Index]
	}
	return summary, err
}
