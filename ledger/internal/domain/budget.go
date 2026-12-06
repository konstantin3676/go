package domain

import "errors"

type Budget struct {
	Category string `json:"category"`
	Limit    Money  `json:"limit"`
}

func (b Budget) Validate() error {
	if !b.Limit.Valid() {
		return errors.New("budget limit must be between 0.01 and 999999999999.99")
	}
	if !ValidText(b.Category) || CategoryKey(b.Category) == "" {
		return errors.New("invalid budget category")
	}
	return nil
}
