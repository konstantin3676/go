package ledger

import (
	"ledger/internal/domain"
	"ledger/internal/service"
)

type (
	Budget          = domain.Budget
	Money           = domain.Money
	Transaction     = domain.Transaction
	ImportSummary   = service.ImportSummary
	ImportError     = service.ImportError
	ReportSummary   = domain.ReportSummary
	Validatable     = domain.Validatable
	Service         = service.Service
	ValidationError = service.ValidationError
)

var (
	ErrBudgetExceeded = domain.ErrBudgetExceeded
)
