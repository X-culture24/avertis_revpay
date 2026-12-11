package api

import (
	"encoding/json"
	"strings"

	"github.com/shopspring/decimal"
)

// money is a decimal sent as a JSON number with two decimal places.
type money decimal.Decimal

func (m money) MarshalJSON() ([]byte, error) { return []byte(decimal.Decimal(m).StringFixed(2)), nil }

// flexDecimal accepts a JSON number or numeric string.
type flexDecimal struct {
	decimal.Decimal
	Set bool
}

func (f *flexDecimal) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "" || s == "null" {
		return nil
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return &json.UnmarshalTypeError{Value: s, Type: nil}
	}
	f.Decimal, f.Set = d, true
	return nil
}
