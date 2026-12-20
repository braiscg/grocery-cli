package money

import (
	"math"
	"testing"
)

func TestCents(t *testing.T) {
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -0.01, 1e300, float64(MaxCents)/100 + 0.01} {
		if _, ok := Cents(f); ok {
			t.Errorf("Cents(%v) accepted", f)
		}
	}
	for f, want := range map[float64]int64{0: 0, 1.25: 125, 0.005: 1, 2.675: 268, float64(MaxCents) / 100: MaxCents} {
		if got, ok := Cents(f); !ok || got != want {
			t.Errorf("Cents(%v) = %d, %v; want %d", f, got, ok, want)
		}
	}
}

func TestFormat(t *testing.T) {
	for c, want := range map[int64]string{0: "0.00", 5: "0.05", 125: "1.25", -125: "-1.25", math.MinInt64: "-92233720368547758.08"} {
		if got := Format(c); got != want {
			t.Errorf("Format(%d) = %q, want %q", c, got, want)
		}
	}
}
