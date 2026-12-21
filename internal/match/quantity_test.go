package match

import (
	"math"
	"testing"

	"github.com/jgalea/grocery-cli/internal/store"
)

func TestParseSize(t *testing.T) {
	tests := []struct {
		text string
		unit string
		ppu  float64
		want Size
	}{
		{"rice 1kg", "", 0, Size{Grams: 1000, Packs: 1, HasQty: true}},
		{"500g", "", 0, Size{Grams: 500, Packs: 1, HasQty: true}},
		{"500 gr", "", 0, Size{Grams: 500, Packs: 1, HasQty: true}},
		{"pasta 500g", "", 0, Size{Grams: 500, Packs: 1, HasQty: true}},
		{"1l milk", "", 0, Size{ML: 1000, Packs: 1, HasQty: true}},
		{"1 l milk", "", 0, Size{ML: 1000, Packs: 1, HasQty: true}},
		{"330ml", "", 0, Size{ML: 330, Packs: 1, HasQty: true}},
		{"33 cl", "", 0, Size{ML: 330, Packs: 1, HasQty: true}},
		{"eggs 12", "", 0, Size{Count: 12, Packs: 1, HasQty: true}},
		{"butter", "kg", 8.5, Size{Grams: 1000, Packs: 1, HasQty: true}},
		{"no size here", "", 0, Size{}},

		// Multipacks: Grams/ML/Count are pack TOTALS, Packs is the pack count.
		{"San Michel Water 6x1.5L", "", 0, Size{ML: 9000, Packs: 6, HasQty: true}},
		{"Cola 6x330ml", "", 0, Size{ML: 1980, Packs: 6, HasQty: true}},
		{"Sparkling Water 4 x 500 ml", "", 0, Size{ML: 2000, Packs: 4, HasQty: true}},
		{"Tuna 3x80g", "", 0, Size{Grams: 240, Packs: 3, HasQty: true}},
		{"Yogurt 12x125g", "", 0, Size{Grams: 1500, Packs: 12, HasQty: true}},
		{"Long-life Milk 6x1L", "", 0, Size{ML: 6000, Packs: 6, HasQty: true}},
	}
	for _, tc := range tests {
		got := ParseSize(tc.text, tc.unit, tc.ppu)
		if got != tc.want {
			t.Errorf("ParseSize(%q, %q, %v) = %+v want %+v", tc.text, tc.unit, tc.ppu, got, tc.want)
		}
	}
}

// A single-bottle request should still match a multipack of that bottle: the
// shopper asking for "water 1.5L" is happy with a 6x1.5L pack. Compatibility
// therefore compares per-item size, while pricing uses the pack total.
func TestSizeCompatibleMultipack(t *testing.T) {
	want := Size{ML: 1500, Packs: 1, HasQty: true}
	sixPack := Size{ML: 9000, Packs: 6, HasQty: true}
	if ok, reason := SizeCompatible(want, sixPack); !ok {
		t.Errorf("6x1.5L should satisfy a 1.5L request, got reject: %s", reason)
	}
	wrongBottle := Size{ML: 3000, Packs: 6, HasQty: true} // 6x500ml
	if ok, _ := SizeCompatible(Size{ML: 2000, Packs: 1, HasQty: true}, wrongBottle); ok {
		t.Error("6x500ml should not satisfy a 2L request")
	}
}

func TestPerUnit(t *testing.T) {
	// €3.60 for 6x1.5L = 9L -> €0.40/L, not €2.40/L off a mis-parsed 1.5L.
	six := Size{ML: 9000, Packs: 6, HasQty: true}
	got, unit, ok := PerUnit(3.60, six)
	if !ok || unit != "L" {
		t.Fatalf("PerUnit unit = %q ok=%v, want L/true", unit, ok)
	}
	if got < 0.399 || got > 0.401 {
		t.Errorf("PerUnit = %v, want 0.40/L", got)
	}
	// 750ml at €5.00 is dearer per litre than 1L at €5.60.
	small, _, _ := PerUnit(5.00, Size{ML: 750, Packs: 1, HasQty: true})
	big, _, _ := PerUnit(5.60, Size{ML: 1000, Packs: 1, HasQty: true})
	if !(small > big) {
		t.Errorf("750ml@5.00 (%v/L) should be dearer than 1L@5.60 (%v/L)", small, big)
	}
	if _, _, ok := PerUnit(2.00, Size{}); ok {
		t.Error("PerUnit should not report a figure with no parsed size")
	}
}

func TestSizeCompatible(t *testing.T) {
	kg := Size{Grams: 1000, HasQty: true}
	half := Size{Grams: 500, HasQty: true}
	tiny := Size{Grams: 45, HasQty: true}
	triple := Size{Grams: 3000, HasQty: true}

	if ok, _ := SizeCompatible(kg, half); !ok {
		t.Error("500g should match 1kg request")
	}
	if ok, _ := SizeCompatible(kg, tiny); ok {
		t.Error("45g should not match 1kg request")
	}
	if ok, _ := SizeCompatible(kg, triple); ok {
		t.Error("3kg should not match 1kg request")
	}
	if ok, _ := SizeCompatible(Size{}, half); !ok {
		t.Error("no requested size should not reject")
	}
}

// Stores spell units their own way; all of these are real product names.
func TestParseSizeUnitSpellings(t *testing.T) {
	tests := []struct {
		text string
		want Size
	}{
		{"SPAR OLIVE OIL 1ltr", Size{ML: 1000, Packs: 1, HasQty: true}},
		{"SPAR MACKEREL OLIVE OIL 250gr", Size{Grams: 250, Packs: 1, HasQty: true}},
		{"Nestle Yorkie Milk 46grms", Size{Grams: 46, Packs: 1, HasQty: true}},
		{"Olive Oil 2 Litres", Size{ML: 2000, Packs: 1, HasQty: true}},
	}
	for _, tc := range tests {
		if got := ParseSize(tc.text, "", 0); got != tc.want {
			t.Errorf("ParseSize(%q) = %+v want %+v", tc.text, got, tc.want)
		}
	}
}

// Groceries are near enough density 1, so a weight and a volume are comparable.
// Skipping the check when the dimensions differ let "milk 1L" match a 150g kefir.
func TestSizeCompatibleCrossDimension(t *testing.T) {
	oneLitre := Size{ML: 1000, Packs: 1, HasQty: true}

	kefir := Size{Grams: 150, Packs: 1, HasQty: true}
	if ok, _ := SizeCompatible(oneLitre, kefir); ok {
		t.Error("150g should not satisfy a 1L request (was the Convenience Shop kefir bug)")
	}

	// 1L of milk sold as 1000g is the same thing; it must still match.
	byWeight := Size{Grams: 1000, Packs: 1, HasQty: true}
	if ok, reason := SizeCompatible(oneLitre, byWeight); !ok {
		t.Errorf("1000g should satisfy a 1L request, got reject: %s", reason)
	}
	// And the reverse direction.
	if ok, _ := SizeCompatible(Size{Grams: 500, Packs: 1, HasQty: true}, Size{ML: 500, Packs: 1, HasQty: true}); !ok {
		t.Error("500ml should satisfy a 500g request")
	}
	if ok, _ := SizeCompatible(Size{Grams: 1000, Packs: 1, HasQty: true}, Size{ML: 100, Packs: 1, HasQty: true}); ok {
		t.Error("100ml should not satisfy a 1kg request")
	}
}

// Spanish stores spell sizes out: Eroski names end in ", brik 1 litro" or
// ", cartón 12 uds", and shoppers write "huevos 12 unidades" or "docena".
func TestParseSizeSpanish(t *testing.T) {
	tests := []struct {
		text string
		want Size
	}{
		{"Leche entera EROSKI, brik 1 litro", Size{ML: 1000, Packs: 1, HasQty: true}},
		{"Leche entera PULEVA, botella 1,5 litros", Size{ML: 1500, Packs: 1, HasQty: true}},
		{"Leche entera EROSKI, pack 6x1 litro", Size{ML: 6000, Packs: 6, HasQty: true}},
		{"Arroz redondo, paquete 1 kilo", Size{Grams: 1000, Packs: 1, HasQty: true}},
		{"Huevo fresco clase L EROSKI, cartón 12 uds", Size{Count: 12, Packs: 1, HasQty: true}},
		{"huevos 12 unidades", Size{Count: 12, Packs: 1, HasQty: true}},
		{"huevos 1 unidad", Size{Count: 1, Packs: 1, HasQty: true}},
		{"Huevo fresco ecológico, docena", Size{Count: 12, Packs: 1, HasQty: true}},
		{"media docena de huevos", Size{Count: 6, Packs: 1, HasQty: true}},
		{"2 docenas de huevos", Size{Count: 24, Packs: 1, HasQty: true}},
	}
	for _, tc := range tests {
		if got := ParseSize(tc.text, "", 0); got != tc.want {
			t.Errorf("ParseSize(%q) = %+v want %+v", tc.text, got, tc.want)
		}
	}
}

func TestStripQuantitySpanish(t *testing.T) {
	tests := map[string]string{
		"huevos 12 unidades":                  "huevos",
		"docena de huevos":                    "huevos",
		"media docena de huevos":              "huevos",
		"leche entera 6 litros":               "leche entera",
		"Leche entera EROSKI, pack 6x1 litro": "Leche entera EROSKI, pack",
	}
	for in, want := range tests {
		if got := StripQuantity(in); got != want {
			t.Errorf("StripQuantity(%q) = %q want %q", in, got, want)
		}
	}
}

// Counted items are bought by the exact count: a 6- or 24-egg box is not a
// dozen, even though both sit within the 2× band used for weight and volume.
func TestSizeCompatibleCountIsExact(t *testing.T) {
	dozen := Size{Count: 12, Packs: 1, HasQty: true}
	for _, n := range []float64{6, 24} {
		if ok, _ := SizeCompatible(dozen, Size{Count: n, Packs: 1, HasQty: true}); ok {
			t.Errorf("%v eggs should not satisfy a request for 12", n)
		}
	}
	if ok, reason := SizeCompatible(dozen, dozen); !ok {
		t.Errorf("12 should satisfy 12: %s", reason)
	}
}

// A single-size request compares per item, never the pack total: a 6x1L pack is
// not "6 litros", just as 4x500ml is not "water 2L".
func TestSizeCompatiblePackTotalIsNotASize(t *testing.T) {
	want := Size{ML: 6000, Packs: 1, HasQty: true}
	if ok, _ := SizeCompatible(want, Size{ML: 6000, Packs: 6, HasQty: true}); ok {
		t.Error("6x1L should not satisfy a 6L request")
	}
}

// Cases from the review of 4d87c59, each a store name priced at €3. Rejected
// hits stay in TopCandidates; a per-unit price appears only when the name says
// what the price buys.
func TestQuantityReview(t *testing.T) {
	tests := []struct {
		term, name string
		pass       bool
		perUnit    float64 // 0: no per-unit figure may be derived
		unit       string
	}{
		{"huevos 12 unidades", "Huevos, 6 uds (360 g)", false, 0.5, "each"},
		{"huevos 12 unidades", "Huevos camperos", false, 0, ""},
		{"huevos 24 unidades", "Huevos, 1/2 docena", false, 0.5, "each"},
		{"huevos 6 unidades", "Huevos ½ docena", true, 0.5, "each"},
		{"huevos 30 unidades", "Huevos, 2,5 docenas", true, 0.1, "each"},
		{"huevos 6 unidades", "Huevos, 2 x 6 uds", true, 0.25, "each"},
		{"huevos 12 unidades", "Huevos, 2x6 uds", true, 0.25, "each"},
		{"huevos 12 unidades", "Huevos, 12 uds de 60 g", true, 3 / 0.72, "kg"},
		{"huevos 12 unidades", "Huevos 12 uds.", true, 0.25, "each"},
		{"huevos 12 unidades", "Huevos, 1.000 uds", false, 0.003, "each"},
		{"huevos 12 uds", "Huevos, cartón 24 uds", false, 0.125, "each"},
		{"huevos 12 uds", "Huevos, cartón 12 uds", true, 0.25, "each"},
		{"una docena de huevos", "Huevos, cartón 12 uds", true, 0.25, "each"},
		{"huevos 2 unidades", "Huevos, 1/5 docena", false, 0, ""},
		{"water 2L", "Water 4x500ml", false, 1.5, "L"},
		{"water 4x500ml", "Water 2L", false, 1.5, "L"},
		{"water 4x500ml", "Water 8x250ml", false, 1.5, "L"},
		{"water 4x500ml", "Water 4 x 500 ml", true, 1.5, "L"},
		{"water 4x500ml", "Water 4x500g", false, 1.5, "kg"},
		{"water 1.5L", "Water 6x1.5L", true, 1.0 / 3, "L"},
		{"leche 6 litros", "Leche en polvo 6 x 1 kilo", false, 0.5, "kg"},
		{"leche 1 litro", "Leche, pack 6 unidades de 1 litro", true, 0.5, "L"},
		{"leche 1 litro", "Leche, pack 1 litro", false, 0, ""},
		// Review of 177e0c3: ranges, mixed dozens and homonyms.
		{"huevos 12 unidades", "Huevos, 6-12 uds", false, 0, ""},
		{"kiwi 6 unidades", "Kiwi, bandeja 4-6 unidades", false, 0, ""},
		{"kiwi 6 unidades", "Kiwi, bandeja 4 a 6 unidades", false, 0, ""},
		{"huevos 18 unidades", "Huevos, 1½ docenas", true, 3.0 / 18, "each"},
		{"huevos 18 unidades", "Huevos, 1 1/2 docenas", true, 3.0 / 18, "each"},
		{"huevos 1½ docenas", "Huevos, cartón 6 uds", false, 0.5, "each"},
		{"huevos 1/5 docena", "Huevos, cartón 6 uds", false, 0.5, "each"},
		{"huevos 6-12 uds", "Huevos, cartón 12 uds", false, 0.25, "each"},
		{"leche 1 litro", "Leche de vaca EROSKI, brik 1 litro", true, 3, "L"},
		{"vinagre 1 litro", "Vinagre de vino blanco EROSKI basic, botella 1 litro", true, 3, "L"},
		{"kiwi 6 unidades", "Kiwi, bandeja entre 4 y 6 unidades", false, 0, ""},
		{"kiwi 6 unidades", "Kiwi, bandeja de 4 a 6 unidades", false, 0, ""},
		{"huevos 12 unidades", "Huevos frescos de gallinas camperas, 12 uds", true, 0.25, "each"},
		// A weight range still passes a sized request on its upper bound, as in
		// main, but gives no €/kg and is never the exact size.
		{"tomate 1kg", "Tomate, bandeja 800-1000 g", true, 0, ""},
		{"tomate 1kg", "Tomate, bandeja entre 800 g y 1 kg", true, 0, ""},
		{"tomate 1kg", "Tomate, bandeja de 0,8 a 1 kg", true, 0, ""},
	}
	for _, tc := range tests {
		h := store.Hit{ID: "x", Name: tc.name, Price: 3}
		r := ScoreAll(tc.term, []store.Hit{h})[0]
		if r.Passed != tc.pass {
			t.Errorf("%q / %q: passed=%v (%s), want %v", tc.term, tc.name, r.Passed, r.RejectReason, tc.pass)
		}
		v, unit, ok := EffectivePerUnit(h)
		switch {
		case tc.perUnit == 0 && ok:
			t.Errorf("%q: derived %.4f/%s from an unclear quantity", tc.name, v, unit)
		case tc.perUnit != 0 && (!ok || unit != tc.unit || math.Abs(v-tc.perUnit) > 0.001):
			t.Errorf("%q: per-unit %.4f/%s ok=%v, want %.4f/%s", tc.name, v, unit, ok, tc.perUnit, tc.unit)
		}
	}
}

// Select buys the requested size when a hit has it, even if another size inside
// the 2× band is cheaper per litre. The multipack contract still holds: a pack of
// bottles of the requested size competes on €/L.
func TestSelectPrefersExactSize(t *testing.T) {
	// A store's reference unit (€/kg) is no sale size: "Arroz" with only a €4/kg
	// reference is not the exact 1kg pack, so the 900 g pack at €2/kg still wins.
	ref := []store.Hit{
		{ID: "quarter", Name: "Arroz", Price: 1, Unit: "kg", PricePerUnit: 4},
		{ID: "near", Name: "Arroz 900 g", Price: 1.8, Unit: "kg", PricePerUnit: 2},
	}
	if got, _ := Select("arroz 1kg", ref); got.ID != "near" {
		t.Errorf("Select(arroz 1kg) = %q, want near", got.ID)
	}
	trays := []store.Hit{
		{ID: "range", Name: "Tomate rama, bandeja 800-1000 g", Price: 3},
		{ID: "near", Name: "Tomate rama, bandeja 900 g", Price: 1.8},
	}
	if got, _ := Select("tomate 1kg", trays); got.ID != "near" {
		t.Errorf("Select(tomate 1kg) = %q, want near: a range is not the exact kilo", got.ID)
	}

	hits := []store.Hit{
		{ID: "bottle", Name: "Leche entera PULEVA, botella 1,5 litros", Price: 1.79},
		{ID: "pack1l", Name: "Leche entera EROSKI, pack 6x1 litro", Price: 5.40},
	}
	for _, term := range []string{"leche entera 1,5 litros", "leche entera 1500 ml"} {
		if got, ok := Select(term, hits); !ok || got.ID != "bottle" {
			t.Errorf("Select(%q) = %q ok=%v, want bottle", term, got.ID, ok)
		}
		if top := TopCandidates(term, hits, 2); top[0].Hit.ID != "bottle" || !top[1].Passed {
			t.Errorf("TopCandidates(%q) should list the bottle first and keep the pack", term)
		}
	}
	packs := append(hits, store.Hit{ID: "pack15", Name: "Leche entera, pack 6x1,5 litros", Price: 7.20})
	if got, _ := Select("leche entera 1,5 litros", packs); got.ID != "pack15" {
		t.Errorf("6x1.5L at €0.80/L should beat the €1.19/L bottle, got %q", got.ID)
	}
}
