// Package money holds the repo's price representation: int64 cents.
package money

import (
	"fmt"
	"math"
)

// MaxCents bounds any single amount (10 million currency units).
const MaxCents = 1_000_000_000

// Cents converts a non-negative amount to cents, rounding half away from zero.
// It reports false for NaN, infinities, negatives and amounts above MaxCents.
func Cents(f float64) (int64, bool) {
	if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, false
	}
	c := math.Round(f * 100)
	if c > MaxCents {
		return 0, false
	}
	return int64(c), true
}

// Format renders cents as "12.34" (or "-12.34").
func Format(c int64) string {
	neg := c < 0
	u := uint64(c)
	if neg {
		u = -u
	}
	s := fmt.Sprintf("%d.%02d", u/100, u%100)
	if neg {
		return "-" + s
	}
	return s
}
