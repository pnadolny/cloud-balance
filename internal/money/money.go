// Package money stores amounts as integer cents and formats them as USD.
package money

import (
	"fmt"
	"math"
	"strings"
	"unicode"
)

// ParseDollars converts a dollar amount such as "-12.34" to cents.
// At most two decimal digits are accepted.
func ParseDollars(s string) (int64, error) {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, "$", "")
	if s == "" {
		return 0, fmt.Errorf("amount is required")
	}
	neg := false
	if s[0] == '-' {
		neg = true
		s = strings.TrimSpace(s[1:])
	} else if s[0] == '+' {
		s = strings.TrimSpace(s[1:])
	}
	if s == "" {
		return 0, fmt.Errorf("amount is required")
	}
	whole, frac, ok := strings.Cut(s, ".")
	if !ok {
		frac = "00"
	}
	if whole == "" {
		whole = "0"
	}
	if len(frac) == 1 {
		frac += "0"
	}
	if len(frac) != 2 || !digits(whole) || !digits(frac) {
		return 0, fmt.Errorf("amount must be dollars and cents, like 12.34 or -8.00")
	}
	var dollars int64
	for _, r := range whole {
		dollars = dollars*10 + int64(r-'0')
	}
	cents := dollars*100 + int64(frac[0]-'0')*10 + int64(frac[1]-'0')
	if neg {
		cents = -cents
	}
	return cents, nil
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// DollarsToCents rounds a dollar float to the nearest cent, half away from zero.
func DollarsToCents(dollars float64) int64 {
	return int64(math.Round(dollars * 100))
}

// FormatUSD renders cents as $1,234.56. Negatives use a leading minus.
func FormatUSD(cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	dollars := cents / 100
	frac := cents % 100
	return sign + "$" + withCommas(dollars) + fmt.Sprintf(".%02d", frac)
}

func withCommas(n int64) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	pre := len(s) % 3
	if pre == 0 {
		pre = 3
	}
	b.WriteString(s[:pre])
	for i := pre; i < len(s); i += 3 {
		b.WriteByte(',')
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

// InputValue is the dollar string for an <input>, without commas or a currency sign.
func InputValue(cents int64) string {
	sign := ""
	if cents < 0 {
		sign = "-"
		cents = -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}
