package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/cases"
)

var foldCategory = cases.Fold()

func CategoryKey(category string) string {
	return foldCategory.String(strings.TrimSpace(category))
}

func ValidText(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func ValidDate(value string) bool {
	date, err := time.Parse(time.DateOnly, value)
	return err == nil && date.Year() > 0 && date.Format(time.DateOnly) == value
}
