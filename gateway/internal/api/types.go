package api

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	ledgerv1 "gateway/ledger/v1"
)

// moneyNumber distinguishes a structurally invalid JSON field from a valid
// number whose value cannot be represented as positive whole kopecks.
type moneyNumber string

func (n *moneyNumber) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*n = ""
		return nil
	}
	if data[0] != '-' && (data[0] < '0' || data[0] > '9') {
		return errors.New("expected a JSON number")
	}
	*n = moneyNumber(data)
	return nil
}

func (n moneyNumber) minor() (int64, error) {
	errAmount := errors.New("amount or limit must be between 0.01 and 999999999999.99 in whole kopecks")
	mantissa, exponent, hasExponent := strings.Cut(strings.ToLower(string(n)), "e")
	if mantissa == "" || mantissa[0] == '-' {
		return 0, errAmount
	}
	var exp int64
	if hasExponent {
		var err error
		exp, err = strconv.ParseInt(exponent, 10, 32)
		if err != nil {
			return 0, errAmount
		}
	}
	whole, fraction, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return 0, errAmount
	}
	significant := strings.TrimRight(digits, "0")
	shift := exp + 2 - int64(len(fraction)) + int64(len(digits)-len(significant))
	if shift < 0 || int64(len(significant))+shift > 14 {
		return 0, errAmount
	}
	return strconv.ParseInt(significant+strings.Repeat("0", int(shift)), 10, 64)
}

func decimalNumber(minor int64) json.Number {
	return json.Number(fmt.Sprintf("%d.%02d", minor/100, minor%100))
}

type CreateTransactionRequest struct {
	Amount      moneyNumber `json:"amount"`
	Category    string      `json:"category"`
	Description string      `json:"description"`
	Date        string      `json:"date"`
}

type TransactionResponse struct {
	ID          int64       `json:"id"`
	Amount      json.Number `json:"amount"`
	Category    string      `json:"category"`
	Description string      `json:"description"`
	Date        string      `json:"date"`
}

type CreateBudgetRequest struct {
	Category string      `json:"category"`
	Limit    moneyNumber `json:"limit"`
}

type BudgetResponse struct {
	Category string      `json:"category"`
	Limit    json.Number `json:"limit"`
}

type reportSummaryResponse struct {
	From       string           `json:"from"`
	To         string           `json:"to"`
	Total      json.Number      `json:"total"`
	Categories []reportCategory `json:"categories"`
}

type reportCategory struct {
	Category           string       `json:"category"`
	Spent              json.Number  `json:"spent"`
	BudgetLimit        *json.Number `json:"budget_limit"`
	BudgetUsagePercent *json.Number `json:"budget_usage_percent"`
}

func newReportSummaryResponse(report *ledgerv1.ReportSummaryResponse) reportSummaryResponse {
	response := reportSummaryResponse{
		From:       report.GetFrom(),
		To:         report.GetTo(),
		Total:      json.Number(report.GetTotalDecimal()),
		Categories: make([]reportCategory, 0, len(report.GetCategories())),
	}
	for _, row := range report.GetCategories() {
		response.Categories = append(response.Categories, reportCategory{
			Category:           row.GetCategory(),
			Spent:              json.Number(row.GetSpentDecimal()),
			BudgetLimit:        (*json.Number)(row.BudgetLimitDecimal),
			BudgetUsagePercent: (*json.Number)(row.BudgetUsagePercentDecimal),
		})
	}
	slices.SortFunc(response.Categories, func(a, b reportCategory) int { return cmp.Compare(a.Category, b.Category) })
	return response
}

type ImportSummary struct {
	Accepted int64         `json:"accepted"`
	Rejected int64         `json:"rejected"`
	Errors   []ImportError `json:"errors"`
}

type ImportError struct {
	Index int64  `json:"index"`
	Error string `json:"error"`
}

func (r CreateTransactionRequest) toProto() (*ledgerv1.CreateTransactionRequest, error) {
	minor, err := r.Amount.minor()
	if err != nil {
		return nil, err
	}
	return &ledgerv1.CreateTransactionRequest{
		AmountMinor: minor,
		Category:    r.Category,
		Description: r.Description,
		Date:        r.Date,
	}, nil
}

func NewTransactionResponse(tx *ledgerv1.Transaction) TransactionResponse {
	return TransactionResponse{
		ID:          tx.GetId(),
		Amount:      decimalNumber(tx.GetAmountMinor()),
		Category:    tx.GetCategory(),
		Description: tx.GetDescription(),
		Date:        tx.GetDate(),
	}
}

func NewBudgetResponse(b *ledgerv1.Budget) BudgetResponse {
	return BudgetResponse{Category: b.GetCategory(), Limit: decimalNumber(b.GetLimitMinor())}
}
