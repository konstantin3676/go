package domain

type ReportSummary struct {
	From         string           `json:"from"`
	To           string           `json:"to"`
	TotalDecimal string           `json:"total_decimal"`
	Categories   []ReportCategory `json:"categories"`
}

// ReportCategoryTotals contains the amounts read from a single repository snapshot.
type ReportCategoryTotals struct {
	Category           string  `json:"category"`
	SpentDecimal       string  `json:"spent_decimal"`
	BudgetLimitDecimal *string `json:"budget_limit_decimal"`
}

type ReportCategory struct {
	ReportCategoryTotals
	BudgetUsagePercentDecimal *string `json:"budget_usage_percent_decimal"`
}
