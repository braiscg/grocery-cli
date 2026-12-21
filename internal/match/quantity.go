package match

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// Size is a normalised package amount parsed from free text or hit metadata.
// Grams, ML and Count are pack TOTALS: a 6x1.5L pack is ML 9000, Packs 6. Per-item
// size is the total divided by Packs. Pricing wants the total; matching a shopper's
// "1.5L" against that pack wants the per-item figure (see SizeCompatible).
type Size struct {
	Grams  float64 // total weight in grams; 0 if not a weight
	ML     float64 // total volume in millilitres; 0 if not a volume
	Count  float64 // counted items ("12 uds", "docena", "eggs 12"); 0 if not counted
	Packs  float64 // items in the pack; 1 for a single
	HasQty bool
	// Unclear is set when the text states an amount that does not pin down what
	// the price buys: "pack 1 litro", "4-6 unidades", "1/5 docena". No size or
	// per-unit price is derived. A sized request rejects such a product, and an
	// unclear request selects nothing.
	Unclear bool
	// Range is set for a weight or volume range, "800-1000 g": Grams/ML hold the
	// upper bound so a sized request still compares as it did before, but the
	// size is never exact and gives no per-unit price.
	Range bool
}

const num = `\d+(?:[.,]\d+)?`

var (
	// Stores spell units their own way: "1ltr" (SPAR), "250gr", "46grms", "1 Ltr",
	// and Spanish stores spell them out: "1 litro" (Eroski), "1 kilo".
	unitAlt = `kgs?|kg|kilos?|grms|grms?|gramos?|gr|g|mililitros?|mls?|ml|ltrs?|ltr|litres?|liters?|litros?|l|cl`
	sizeRE  = regexp.MustCompile(`(?i)(` + num + `)\s*(` + unitAlt + `)\b`)
	// "6x1.5L", "4 x 500 ml", "3×80g", and the spelled-out "6 unidades de 1 litro"
	// or "6 briks de 1 litro".
	multiRE = regexp.MustCompile(`(?i)\b(\d+)\s*(?:[x×]|` + itemWords + `\.?\s+de)\s*(` + num + `)\s*(` + unitAlt + `)\b`)
	// "2 x 6 uds": two boxes of six.
	countMultiRE = regexp.MustCompile(`(?i)\b(\d+)\s*[x×]\s*(\d+)\s*` + countWords + `\b\.?`)
	// "12 uds" (Eroski), "12 unidades", "1 unidad", "1.000 uds".
	countRE = regexp.MustCompile(`(?i)\b(\d+(?:\.\d{3})*)\s*` + countWords + `\b\.?`)
	// A count given as a range, "4-6 unidades", "6 a 12 uds", "entre 4 y 6
	// unidades", is no count.
	countRangeRE = regexp.MustCompile(`(?i)(?:\b(?:entre|de)\s+)?\b\d+` + rangeSep + `\d+\s*` + countWords + `\b\.?`)
	// A weight or volume range: "800-1000 g", "entre 800 g y 1 kg", "de 0,8 a 1 kg".
	rangeSizeRE = regexp.MustCompile(`(?i)(?:\b(?:entre|de)\s+)?\b` + num + `\s*(?:(?:` + unitAlt + `)\b)?` + rangeSep + `(` + num + `)\s*(` + unitAlt + `)\b`)
	// "docena", "una docena", "media docena", "1/2 docena", "1 1/2 docenas",
	// "2,5 docenas", with an optional trailing "de" so "docena de huevos" leaves
	// "huevos".
	dozenRE    = regexp.MustCompile(`(?i)(?:\b(\d+\s+\d+\s*/\s*\d+|\d+\s*/\s*\d+|` + num + `)\s*|\b(media|una|un)\s+)?\bdocenas?\b(?:\s+de\b)?`)
	fractionRE = regexp.MustCompile(`^(?:(\d+)\s+)?(\d+)\s*/\s*(\d+)$`)
	// A pack word with a single size and no composition ("pack 1 litro") hides how
	// many items the price buys, so no size is derived from it.
	packWordRE = regexp.MustCompile(`(?i)\b(?:pack|lote|multipack)\b`)

	// Non-breaking and other fixed-width spaces that \s does not match.
	spaceFold = strings.NewReplacer("\u00a0", " ", "\u202f", " ", "\u2007", " ")
	// "1½" keeps its whole part; a lone "½" is a half.
	mixedHalfRE = regexp.MustCompile(`(\d+)\s*½`)
	halfFold    = strings.NewReplacer("½", " 1/2 ")
)

func foldText(s string) string {
	return halfFold.Replace(mixedHalfRE.ReplaceAllString(spaceFold.Replace(s), "${1},5"))
}

const (
	rangeSep   = `(?:\s*[-–—]\s*|\s+(?:a|y)\s+)`
	countWords = `(?:unidades|unidad|uds|ud)`
	itemWords  = `(?:unidades|unidad|uds|ud|botellas?|briks?|bricks?|latas?|envases?|tarros?)`
)

// ParseSize extracts the pack quantity from text, preferring an explicit multipack
// (NxM) over a bare size. Hit.Unit (kg|L|u) and PricePerUnit are used only when the
// name carries no parseable size. A count wins over an unlinked weight ("6 uds
// (360 g)" is six items), and a quantity it cannot pin down yields no size rather
// than a guessed one, so no per-unit price is derived from it.
func ParseSize(text string, unit string, pricePerUnit float64) Size {
	text = strings.TrimSpace(foldText(text))
	if countRangeRE.MatchString(text) {
		return Size{Unclear: true}
	}
	if m := multiRE.FindStringSubmatch(text); m != nil {
		packs, _ := strconv.ParseFloat(m[1], 64)
		if packs > 0 {
			s := sizeFromMatch(m[2], m[3])
			if s.HasQty {
				s.Grams *= packs
				s.ML *= packs
				s.Packs = packs
				return s
			}
		}
	}
	if m := countMultiRE.FindStringSubmatch(text); m != nil {
		packs, _ := strconv.ParseFloat(m[1], 64)
		each, _ := strconv.ParseFloat(m[2], 64)
		if packs > 0 && each > 0 {
			return Size{Count: packs * each, Packs: packs, HasQty: true}
		}
	}
	if n, found := parseCount(text); n > 0 {
		return Size{Count: n, Packs: 1, HasQty: true}
	} else if found {
		return Size{Unclear: true}
	}
	if m := rangeSizeRE.FindStringSubmatch(text); m != nil {
		s := sizeFromMatch(m[1], m[2])
		s.Range = s.HasQty
		return s
	}
	if m := sizeRE.FindStringSubmatch(text); m != nil {
		if packWordRE.MatchString(text) {
			return Size{Unclear: true}
		}
		return sizeFromMatch(m[1], m[2])
	}
	// Bare count: trailing integer with no unit (e.g. "eggs 12").
	if f := strings.Fields(text); len(f) > 0 {
		if n, err := strconv.ParseFloat(strings.ReplaceAll(f[len(f)-1], ",", "."), 64); err == nil && n > 0 {
			if !sizeRE.MatchString(f[len(f)-1]) {
				return Size{Count: n, Packs: 1, HasQty: true}
			}
		}
	}
	if unit != "" && pricePerUnit > 0 {
		switch unit {
		case "kg":
			return Size{Grams: 1000, Packs: 1, HasQty: true}
		case "L":
			return Size{ML: 1000, Packs: 1, HasQty: true}
		case "u":
			return Size{Count: 1, Packs: 1, HasQty: true}
		}
	}
	return Size{}
}

// parseCount reads "12 uds" or a dozen expression. found reports that the text
// states a count; n is 0 when that count is no whole number of items, as in
// "1/5 docena".
func parseCount(text string) (n float64, found bool) {
	if m := countRE.FindStringSubmatch(text); m != nil {
		n, _ := strconv.ParseFloat(strings.ReplaceAll(m[1], ".", ""), 64)
		return n, true
	}
	m := dozenRE.FindStringSubmatch(text)
	if m == nil {
		return 0, false
	}
	k := 1.0
	switch {
	case strings.EqualFold(m[2], "media"):
		k = 0.5
	case m[1] != "":
		if f := fractionRE.FindStringSubmatch(m[1]); f != nil {
			whole, _ := strconv.ParseFloat("0"+f[1], 64)
			x, _ := strconv.ParseFloat(f[2], 64)
			y, _ := strconv.ParseFloat(f[3], 64)
			if y == 0 {
				return 0, true
			}
			k = whole + x/y
		} else {
			k, _ = strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		}
	}
	if n = 12 * k; n <= 0 || n != math.Trunc(n) {
		return 0, true
	}
	return n, true
}

func sizeFromMatch(num, unit string) Size {
	n, _ := strconv.ParseFloat(strings.ReplaceAll(num, ",", "."), 64)
	u := strings.ToLower(strings.TrimSpace(unit))
	switch u {
	case "kg", "kgs", "kilo", "kilos":
		return Size{Grams: n * 1000, Packs: 1, HasQty: true}
	case "g", "gr", "grms", "gramo", "gramos":
		return Size{Grams: n, Packs: 1, HasQty: true}
	case "l", "ltr", "ltrs", "litre", "litres", "liter", "liters", "litro", "litros":
		return Size{ML: n * 1000, Packs: 1, HasQty: true}
	case "ml", "mls", "mililitro", "mililitros":
		return Size{ML: n, Packs: 1, HasQty: true}
	case "cl":
		return Size{ML: n * 10, Packs: 1, HasQty: true}
	default:
		return Size{}
	}
}

// PerItem is the size of one item in the pack: 6x1.5L -> 1.5L.
func (s Size) PerItem() Size {
	if s.Packs <= 1 {
		return s
	}
	s.Grams /= s.Packs
	s.ML /= s.Packs
	s.Count /= s.Packs
	s.Packs = 1
	return s
}

// PerUnit converts a pack price into a comparable €/kg, €/L or €/item figure. This
// is what makes a 750ml bottle at €5.00 rank behind a 1L at €5.60. Returns false
// when the pack size could not be parsed and no honest figure exists.
func PerUnit(price float64, s Size) (value float64, unit string, ok bool) {
	if price <= 0 || !s.HasQty || s.Range {
		return 0, "", false
	}
	switch {
	case s.Grams > 0:
		return price / (s.Grams / 1000), "kg", true
	case s.ML > 0:
		return price / (s.ML / 1000), "L", true
	case s.Count > 0:
		return price / s.Count, "each", true
	}
	return 0, "", false
}

// StripQuantity removes parsed quantity tokens so core product words remain.
func StripQuantity(text string) string {
	out := foldText(text)
	for _, re := range []*regexp.Regexp{countRangeRE, rangeSizeRE, multiRE, countMultiRE, countRE, dozenRE, sizeRE} {
		out = re.ReplaceAllString(out, " ")
	}
	f := strings.Fields(out)
	if len(f) > 0 {
		last := f[len(f)-1]
		if n, err := strconv.ParseFloat(strings.ReplaceAll(last, ",", "."), 64); err == nil && n > 0 {
			f = f[:len(f)-1]
		}
	}
	return strings.Join(f, " ")
}

// SizeCompatible reports whether a product's size satisfies the requested size.
//
//   - A count ("huevos 12 unidades") needs a product whose count is known and equal,
//     either in total or per item of a multipack. Weight or volume never stands in.
//   - An explicit pack ("water 4x500ml") needs the same number of items, the same
//     dimension and the same per-item amount.
//   - A single weight or volume is within 2× of the request. A multipack is compared
//     by its per-item size, so "water 1.5L" still matches a 6x1.5L pack rather than
//     being rejected as 9L. Weight and volume compare at 1ml ≈ 1g: the alternative,
//     skipping the check whenever the dimensions differ, is what let a 150g kefir
//     satisfy a "milk 1L" request. A product with no parsed size passes here, as it
//     always has; Select prefers products whose size is known to be exact. A pack
//     whose contents the name leaves unclear never passes a sized request.
func SizeCompatible(want, got Size) (ok bool, reason string) {
	switch {
	case want.Unclear:
		return false, "requested quantity unclear"
	case !want.HasQty:
		return true, ""
	case got.Unclear:
		return false, "pack size unclear"
	case want.Count > 0:
		return countCompatible(want, got)
	case want.Packs > 1:
		return packCompatible(want, got)
	case !got.HasQty:
		return true, "" // no product size to compare
	}
	got = got.PerItem()

	wantAmt := want.Grams + want.ML
	gotAmt := got.Grams + got.ML
	if gotAmt <= 0 {
		return true, "" // product is counted, not measured; nothing to compare
	}
	if r := gotAmt / wantAmt; r < 0.5 || r > 2 {
		return false, "size mismatch"
	}
	return true, ""
}

func countCompatible(want, got Size) (bool, string) {
	total := got.Count
	if total == 0 && got.Grams+got.ML > 0 && got.Packs > 1 {
		total = got.Packs // "6x1 L" is six items
	}
	if !got.HasQty || total == 0 {
		return false, "count unknown"
	}
	if want.Packs > 1 {
		if got.Packs != want.Packs || total != want.Count {
			return false, "pack mismatch"
		}
		return true, ""
	}
	if total == want.Count || (got.Packs > 1 && total/got.Packs == want.Count) {
		return true, ""
	}
	return false, "count mismatch"
}

func packCompatible(want, got Size) (bool, string) {
	if !got.HasQty {
		return false, "pack unknown"
	}
	if got.Packs != want.Packs || got.Count != want.Count ||
		(want.Grams > 0) != (got.Grams > 0) || (want.ML > 0) != (got.ML > 0) ||
		!same(want.Grams, got.Grams) || !same(want.ML, got.ML) {
		return false, "pack mismatch"
	}
	return true, ""
}

// exactSize reports whether got is exactly the requested size in the requested
// dimension, per item for a single request against a multipack.
func exactSize(want, got Size) bool {
	if !want.HasQty || !got.HasQty || got.Range {
		return false
	}
	if want.Count > 0 || want.Packs > 1 {
		ok, _ := SizeCompatible(want, got)
		return ok
	}
	got = got.PerItem()
	return (want.Grams > 0) == (got.Grams > 0) && (want.ML > 0) == (got.ML > 0) &&
		same(want.Grams, got.Grams) && same(want.ML, got.ML)
}

func same(a, b float64) bool { return math.Abs(a-b) < 0.5 }
