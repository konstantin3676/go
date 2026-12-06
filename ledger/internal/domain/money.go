package domain

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Money represents an individual amount in minor units (kopecks).
type Money int64

const MaxMoney Money = 99_999_999_999_999

func (m Money) Valid() bool { return m > 0 && m <= MaxMoney }

func (m Money) Decimal() string { return fmt.Sprintf("%d.%02d", m/100, m%100) }

// ParseMoney converts decimal text to kopecks without rounding or floating point.
func ParseMoney(value string) (Money, error) {
	errAmount := errors.New("amount must be between 0.01 and 999999999999.99 in whole kopecks")
	mantissa, exponent, hasExponent := strings.Cut(strings.ToLower(value), "e")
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
	if digits == "" || strings.ContainsFunc(digits, func(r rune) bool { return r < '0' || r > '9' }) {
		return 0, errAmount
	}
	significant := strings.TrimRight(digits, "0")
	shift := exp + 2 - int64(len(fraction)) + int64(len(digits)-len(significant))
	if shift < 0 || int64(len(significant))+shift > 14 {
		return 0, errAmount
	}
	minor, err := strconv.ParseInt(significant+strings.Repeat("0", int(shift)), 10, 64)
	if err != nil {
		return 0, errAmount
	}
	return Money(minor), nil
}
