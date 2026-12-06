package domain

import "errors"

type Transaction struct {
	ID          int64
	Amount      Money
	Category    string
	CategoryKey string
	Description string
	Date        string
}

func (t Transaction) Validate() error {
	if !t.Amount.Valid() {
		return errors.New("transaction amount must be between 0.01 and 999999999999.99")
	}
	if !ValidText(t.Category) || CategoryKey(t.Category) == "" {
		return errors.New("invalid transaction category")
	}
	if !ValidText(t.Description) {
		return errors.New("invalid description")
	}
	if !ValidDate(t.Date) {
		return errors.New("date must be a valid calendar date in YYYY-MM-DD format")
	}
	return nil
}
