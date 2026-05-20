// Package money defines Brexit's first-class Money type.
//
// All monetary amounts in the system are represented as minor units of a
// known currency. Currencies include real ISO-4217 codes plus Brexit's own
// rewards currency ("BXP"). Arithmetic between mismatched currencies is a
// programmer error and returns an error rather than panicking.
package money

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

// Currency is an ISO-4217-compatible code or a Brexit-defined virtual
// currency (e.g. "BXP" for points).
type Currency string

const (
	USD Currency = "USD"
	EUR Currency = "EUR"
	GBP Currency = "GBP"
	CAD Currency = "CAD"
	BXP Currency = "BXP" // Brexit Points
)

// minorUnitExponent returns the number of decimal digits below the major
// unit. USD/EUR/GBP/CAD have 2 (cents); BXP has 0 (integer points).
func minorUnitExponent(c Currency) int {
	switch c {
	case BXP:
		return 0
	default:
		return 2
	}
}

// Money is a (currency, minor units) pair. The zero value is invalid; use
// New, FromMinor, or USD()/etc. helpers to construct.
type Money struct {
	currency Currency
	minor    int64
}

// New constructs Money from a minor-unit amount and currency.
func New(minor int64, c Currency) Money {
	if c == "" {
		panic("money: empty currency")
	}
	return Money{currency: c, minor: minor}
}

// Zero returns a zero amount in the given currency.
func Zero(c Currency) Money { return Money{currency: c, minor: 0} }

// USD/EUR/GBP/CAD helpers for ergonomic literals.
func InUSD(minor int64) Money  { return New(minor, USD) }
func InEUR(minor int64) Money  { return New(minor, EUR) }
func InGBP(minor int64) Money  { return New(minor, GBP) }
func InCAD(minor int64) Money  { return New(minor, CAD) }
func InBXP(points int64) Money { return New(points, BXP) }

// Currency returns the Money's currency.
func (m Money) Currency() Currency { return m.currency }

// Minor returns the raw minor-unit count (e.g. cents).
func (m Money) Minor() int64 { return m.minor }

// IsZero reports whether the amount is exactly zero.
func (m Money) IsZero() bool { return m.minor == 0 }

// IsNegative reports whether the amount is below zero.
func (m Money) IsNegative() bool { return m.minor < 0 }

// IsPositive reports whether the amount is strictly above zero.
func (m Money) IsPositive() bool { return m.minor > 0 }

// Abs returns the absolute value.
func (m Money) Abs() Money {
	if m.minor < 0 {
		return Money{currency: m.currency, minor: -m.minor}
	}
	return m
}

// Neg returns the negation.
func (m Money) Neg() Money { return Money{currency: m.currency, minor: -m.minor} }

// Add returns m + other. Errors if currencies differ.
func (m Money) Add(other Money) (Money, error) {
	if err := m.assertSameCurrency(other); err != nil {
		return Money{}, err
	}
	return Money{currency: m.currency, minor: m.minor + other.minor}, nil
}

// Sub returns m - other. Errors if currencies differ.
func (m Money) Sub(other Money) (Money, error) {
	if err := m.assertSameCurrency(other); err != nil {
		return Money{}, err
	}
	return Money{currency: m.currency, minor: m.minor - other.minor}, nil
}

// Cmp returns -1/0/1 comparing m to other. Panics if currencies differ; use
// Equal for safe equality checks across currencies.
func (m Money) Cmp(other Money) int {
	if m.currency != other.currency {
		panic(fmt.Sprintf("money: currency mismatch %s vs %s", m.currency, other.currency))
	}
	switch {
	case m.minor < other.minor:
		return -1
	case m.minor > other.minor:
		return 1
	default:
		return 0
	}
}

// Equal reports value equality including currency.
func (m Money) Equal(other Money) bool {
	return m.currency == other.currency && m.minor == other.minor
}

func (m Money) assertSameCurrency(other Money) error {
	if m.currency != other.currency {
		return fmt.Errorf("money: currency mismatch %s vs %s", m.currency, other.currency)
	}
	return nil
}

// String renders as e.g. "USD 12.34" or "BXP 500".
func (m Money) String() string {
	exp := minorUnitExponent(m.currency)
	if exp == 0 {
		return fmt.Sprintf("%s %d", m.currency, m.minor)
	}
	neg := ""
	v := m.minor
	if v < 0 {
		neg = "-"
		v = -v
	}
	divisor := pow10(exp)
	whole := v / divisor
	frac := v % divisor
	return fmt.Sprintf("%s %s%d.%0*d", m.currency, neg, whole, exp, frac)
}

func pow10(n int) int64 {
	out := int64(1)
	for i := 0; i < n; i++ {
		out *= 10
	}
	return out
}

// ---- JSON ----

type moneyJSON struct {
	Currency Currency `json:"currency"`
	Minor    int64    `json:"minor"`
}

func (m Money) MarshalJSON() ([]byte, error) {
	return json.Marshal(moneyJSON{Currency: m.currency, Minor: m.minor})
}

func (m *Money) UnmarshalJSON(b []byte) error {
	var v moneyJSON
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if v.Currency == "" {
		return errors.New("money: missing currency")
	}
	*m = Money{currency: Currency(strings.ToUpper(string(v.Currency))), minor: v.Minor}
	return nil
}

// ---- SQL (composite as two columns; helper for value-only persistence) ----

// Value implements driver.Valuer; persists as minor units only. Callers must
// also persist the currency in a sibling column.
func (m Money) Value() (driver.Value, error) {
	return m.minor, nil
}

// Big returns the minor-unit count as a big.Int for libraries that want it.
func (m Money) Big() *big.Int { return big.NewInt(m.minor) }
