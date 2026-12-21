package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// compareNote says what a comparison is and is not. It travels in every
// output format so no reader takes a match for more than it checks.
const compareNote = "offline comparison of two local readings typed by hand; " +
	"not an approval, not proof of session, account, freshness, stock or zone price, " +
	"and it does not restore or permit any cart change"

// Bounds on the comparison file, so a mistaken input fails instead of being
// read in full.
const (
	compareMaxBytes = 64 * 1024
	compareMaxLines = 200
)

// eurAmountRe is the amount the Eroski cart shows: euros with '.' thousands
// groups, ',' and exactly two cents digits ("1,35", "1.234,50"). The cap of
// nine integer digits keeps cents far inside int64.
var eurAmountRe = regexp.MustCompile(`^(0|[1-9][0-9]{0,2}(?:\.[0-9]{3}){0,2}),([0-9]{2})$`)

// compareFile is the input: two readings of the same cart and the one-unit
// change expected between them. Fields are pointers so that absent and null
// are told apart from a value and never read as zero.
type compareFile struct {
	Antes     *cartReading `json:"antes"`
	Despues   *cartReading `json:"despues"`
	Propuesta *proposalIn  `json:"propuesta"`
}

type cartReading struct {
	Divisa *string       `json:"divisa"`
	Estado *string       `json:"estado"`
	Total  *string       `json:"total"`
	Lineas []readingLine `json:"lineas"`
}

type readingLine struct {
	ID       *string `json:"id"`
	Cantidad *string `json:"cantidad"`
	Importe  *string `json:"importe"`
}

type proposalIn struct {
	ID          *string `json:"id"`
	Cantidad    *string `json:"cantidad"`
	PrecioFicha *string `json:"precioFicha"`
	Techo       *string `json:"techo"`
}

// reading is a validated cart reading: every line has an ID, a canonical
// quantity and a shown amount, and the total is known.
type reading struct {
	total int64
	ids   []string // file order
	lines map[string]readLine
}

type readLine struct {
	qty   string // canonical plan quantity
	shown int64  // amount shown on the line, unit or line total unknown
}

type proposal struct {
	id      string
	card    int64
	ceiling int64
}

// Comparison results.
const (
	resultMatch        = "match"
	resultDifferences  = "differences"
	resultInsufficient = "insufficient"
)

type cartComparison struct {
	Store       string        `json:"store"`
	DryRun      bool          `json:"dryRun"`
	Result      string        `json:"result"`
	Currency    string        `json:"currency"`
	Proposal    *proposalOut  `json:"proposal"`
	TotalBefore *string       `json:"totalBefore"`
	TotalAfter  *string       `json:"totalAfter"`
	TotalChange *string       `json:"totalChange"`
	NewLine     *newLineOut   `json:"newLine"`
	Unchanged   int           `json:"unchangedLines"`
	OtherLines  []otherChange `json:"otherLineChanges"`
	OtherNet    *string       `json:"otherLinesNetChange"`
	Differences []string      `json:"differences"`
	Problems    []string      `json:"problems"`
	Note        string        `json:"note"`
}

type proposalOut struct {
	ID        string `json:"id"`
	Qty       string `json:"qty"`
	CardPrice string `json:"cardPrice"`
	Ceiling   string `json:"ceiling"`
}

type newLineOut struct {
	Present bool    `json:"present"`
	Qty     *string `json:"qty"`
	Shown   *string `json:"shown"`
}

// otherChange is a line other than the proposed one that differs between the
// readings. Kind is "removed", "added", "qty" or "amount"; a line whose
// quantity and amount both changed appears once per kind.
type otherChange struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	QtyBefore   *string `json:"qtyBefore"`
	QtyAfter    *string `json:"qtyAfter"`
	ShownBefore *string `json:"shownBefore"`
	ShownAfter  *string `json:"shownAfter"`
}

// cmdPlanCompare compares two local cart readings with a one-unit proposal.
// It reads one local file and nothing else: no store adapter is built.
func cmdPlanCompare(cf *common, path string) error {
	key := firstNonEmpty(cf.store, os.Getenv("GROCERY_STORE"))
	if key == "" {
		return fmt.Errorf("plan needs an explicit store: --store <key> or GROCERY_STORE")
	}
	if key != "eroski" {
		return fmt.Errorf("--compare-carts reads Eroski cart amounts; it only supports --store eroski")
	}
	if path == "" {
		return fmt.Errorf("--compare-carts needs a file path ('-' for stdin)")
	}
	raw, err := readLocalJSON("--compare-carts", path)
	if err != nil {
		return err
	}
	c := compareReadings(raw)
	c.Store = key
	done, err := emitStructured(cf, c)
	if err != nil {
		return err
	}
	if !done {
		printComparison(c)
	}
	switch c.Result {
	case resultMatch:
		return nil
	case resultDifferences:
		return fmt.Errorf("cart comparison: %s", plural(len(c.Differences), "difference", "differences"))
	default:
		return fmt.Errorf("cart comparison: insufficient input, %s", plural(len(c.Problems), "problem", "problems"))
	}
}

// readLocalJSON reads the file of a JSON option, or stdin for '-', up to
// compareMaxBytes.
func readLocalJSON(option, path string) ([]byte, error) {
	r, closer, err := openSource(path)
	if err != nil {
		return nil, err
	}
	defer closer()
	raw, err := io.ReadAll(io.LimitReader(r, compareMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > compareMaxBytes {
		return nil, fmt.Errorf("%s file is over %d KiB", option, compareMaxBytes/1024)
	}
	return raw, nil
}

// compareReadings validates the file and compares it. Problems never quote
// the file: they name a field or a line position, not its value.
func compareReadings(raw []byte) cartComparison {
	c := cartComparison{
		DryRun:      true,
		Currency:    "EUR",
		OtherLines:  []otherChange{},
		Differences: []string{},
		Problems:    []string{},
		Note:        compareNote,
	}
	var in compareFile
	if msg := decodeStrict(raw, &in); msg != "" {
		c.Problems = append(c.Problems, msg)
		c.Result = resultInsufficient
		return c
	}
	p, probs := validateProposal(in.Propuesta)
	c.Problems = append(c.Problems, probs...)
	before, probs := validateReading("antes", in.Antes)
	c.Problems = append(c.Problems, probs...)
	after, probs := validateReading("despues", in.Despues)
	c.Problems = append(c.Problems, probs...)
	if p != nil {
		c.Proposal = &proposalOut{ID: p.id, Qty: "1", CardPrice: centsStr(p.card), Ceiling: centsStr(p.ceiling)}
		if before != nil {
			if _, ok := before.lines[p.id]; ok {
				c.Problems = append(c.Problems, "antes: the proposed ID is already in the cart; the one-unit check needs an item that is not")
			}
		}
	}
	if len(c.Problems) > 0 {
		c.Result = resultInsufficient
		return c
	}
	diffReadings(&c, *p, before, after)
	return c
}

// compareKeys are the only keys the file may use, with this exact case.
var compareKeys = map[string]bool{
	"antes": true, "despues": true, "propuesta": true,
	"divisa": true, "estado": true, "total": true, "lineas": true,
	"id": true, "cantidad": true, "importe": true, "precioFicha": true, "techo": true,
}

// checkKeys walks the JSON tokens before decoding. encoding/json would keep
// the last of two equal keys and match keys regardless of case, so a file
// with "total" twice, or "total" and "Total", would be read as one value.
func checkKeys(raw []byte) string {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	type frame struct {
		object  bool
		wantKey bool
		seen    map[string]bool
	}
	var stack []*frame
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return ""
		}
		if err != nil {
			return "" // decodeStrict reports syntax errors
		}
		var top *frame
		if len(stack) > 0 {
			top = stack[len(stack)-1]
		}
		if key, isKey := tok.(string); isKey && top != nil && top.object && top.wantKey {
			if !compareKeys[key] {
				return fmt.Sprintf("unknown key at byte %d; keys are case-sensitive", dec.InputOffset())
			}
			if top.seen[key] {
				return fmt.Sprintf("a key appears twice in the same object (byte %d)", dec.InputOffset())
			}
			top.seen[key] = true
			top.wantKey = false
			continue
		}
		switch tok {
		case json.Delim('{'):
			stack = append(stack, &frame{object: true, wantKey: true, seen: map[string]bool{}})
			continue
		case json.Delim('['):
			stack = append(stack, &frame{})
			continue
		case json.Delim('}'), json.Delim(']'):
			stack = stack[:len(stack)-1]
		}
		if len(stack) > 0 && stack[len(stack)-1].object {
			stack[len(stack)-1].wantKey = true
		}
	}
}

func decodeStrict(raw []byte, v any) string {
	if msg := checkKeys(raw); msg != "" {
		return msg
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var syn *json.SyntaxError
		var typ *json.UnmarshalTypeError
		switch {
		case errors.As(err, &syn):
			return fmt.Sprintf("file is not valid JSON (byte %d)", syn.Offset)
		case errors.As(err, &typ) && typ.Field == "":
			return fmt.Sprintf("file: want an object, got a JSON %s", typ.Value)
		case errors.As(err, &typ):
			return fmt.Sprintf("field %s: want %s, got a JSON %s", typ.Field, jsonKind(typ.Type.String()), typ.Value)
		case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
			return "file is empty or cut short"
		default:
			return "file is not a comparison object"
		}
	}
	// More() misses a lone ']' or '}' after the object; a second Decode
	// must find nothing at all.
	var extra json.RawMessage
	if err := dec.Decode(&extra); err != io.EOF {
		return "file has data after the comparison object"
	}
	return ""
}

func jsonKind(goType string) string {
	switch {
	case strings.Contains(goType, "string"):
		return "a string"
	case strings.HasPrefix(goType, "[]"):
		return "a list"
	default:
		return "an object"
	}
}

// parseEUR reads an amount in the format the cart shows into exact cents.
func parseEUR(s string) (int64, bool) {
	m := eurAmountRe.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	whole, err := strconv.ParseInt(strings.ReplaceAll(m[1], ".", ""), 10, 64)
	if err != nil {
		return 0, false
	}
	frac, _ := strconv.ParseInt(m[2], 10, 64)
	return whole*100 + frac, true
}

// eroskiIDRe is the product ID grammar of the browser extension: 1 to 12
// ASCII digits, leading zeros kept. It leaves no room for Unicode spaces,
// control characters or invalid UTF-8.
var eroskiIDRe = regexp.MustCompile(`^[0-9]{1,12}$`)

func validID(s string) bool { return eroskiIDRe.MatchString(s) }

func validateProposal(in *proposalIn) (*proposal, []string) {
	if in == nil {
		return nil, []string{"propuesta: missing"}
	}
	var probs []string
	p := &proposal{}
	switch {
	case in.ID == nil:
		probs = append(probs, "propuesta.id: missing")
	case !validID(*in.ID):
		probs = append(probs, "propuesta.id: want an Eroski ID: 1 to 12 digits")
	default:
		p.id = *in.ID
	}
	if in.Cantidad == nil {
		probs = append(probs, "propuesta.cantidad: missing; write \"1\"")
	} else if q, err := parsePlanQty(*in.Cantidad); err != nil || q != "1" {
		probs = append(probs, "propuesta.cantidad: only a single unit (\"1\") is supported")
	}
	card, ok := amountField("propuesta.precioFicha", in.PrecioFicha, &probs)
	ceiling, ok2 := amountField("propuesta.techo", in.Techo, &probs)
	if ok && card == 0 {
		probs = append(probs, "propuesta.precioFicha: must be greater than 0,00")
	}
	if ok && ok2 && card > ceiling {
		probs = append(probs, "propuesta: precioFicha is above techo; the proposal is outside its own ceiling")
	}
	if len(probs) > 0 {
		return nil, probs
	}
	p.card, p.ceiling = card, ceiling
	return p, nil
}

func amountField(name string, v *string, probs *[]string) (int64, bool) {
	if v == nil {
		*probs = append(*probs, name+": missing")
		return 0, false
	}
	c, ok := parseEUR(*v)
	if !ok {
		*probs = append(*probs, name+": want an amount like \"1,35\" (',' and two decimals)")
	}
	return c, ok
}

// validateReading accepts only a complete reading: the states "cesta" (lines
// and a total) or "vacia" (no lines, total 0,00), in EUR. A partial view, a
// missing total or an unreadable amount is reported, never read as zero.
func validateReading(name string, in *cartReading) (*reading, []string) {
	if in == nil {
		return nil, []string{name + ": missing"}
	}
	var probs []string
	switch {
	case in.Divisa == nil:
		probs = append(probs, name+".divisa: missing; write \"EUR\"")
	case *in.Divisa != "EUR":
		probs = append(probs, name+".divisa: only EUR is supported")
	}
	estado := ""
	switch {
	case in.Estado == nil:
		probs = append(probs, name+".estado: missing; want \"cesta\" or \"vacia\"")
	case *in.Estado == "cesta", *in.Estado == "vacia":
		estado = *in.Estado
	case *in.Estado == "parcial":
		probs = append(probs, name+".estado: a partial view does not show the whole cart; read it again in full")
	default:
		probs = append(probs, name+".estado: not a complete reading; want \"cesta\" or \"vacia\"")
	}
	r := &reading{lines: map[string]readLine{}}
	if in.Total == nil {
		probs = append(probs, name+".total: missing; a reading without its total cannot be compared")
	} else if t, ok := parseEUR(*in.Total); !ok {
		probs = append(probs, name+".total: want an amount like \"12,40\" (',' and two decimals)")
	} else {
		r.total = t
		if estado == "vacia" && t != 0 {
			probs = append(probs, name+": estado \"vacia\" with a total other than 0,00")
		}
		if estado == "cesta" && t == 0 {
			probs = append(probs, name+": estado \"cesta\" with a total of 0,00")
		}
	}
	if in.Lineas == nil {
		probs = append(probs, name+".lineas: missing; write [] for an empty cart")
	}
	if estado == "vacia" && len(in.Lineas) > 0 {
		probs = append(probs, name+": estado \"vacia\" with lines")
	}
	if estado == "cesta" && in.Lineas != nil && len(in.Lineas) == 0 {
		probs = append(probs, name+": estado \"cesta\" without lines")
	}
	if len(in.Lineas) > compareMaxLines {
		return nil, append(probs, fmt.Sprintf("%s.lineas: more than %d lines", name, compareMaxLines))
	}
	for i, l := range in.Lineas {
		at := fmt.Sprintf("%s.lineas[%d]", name, i+1)
		ok := true
		if l.ID == nil || !validID(*l.ID) {
			probs = append(probs, at+".id: missing or not an Eroski ID (1 to 12 digits)")
			ok = false
		}
		var qty string
		if l.Cantidad == nil {
			probs = append(probs, at+".cantidad: missing")
			ok = false
		} else if q, err := parsePlanQty(*l.Cantidad); err != nil {
			probs = append(probs, at+".cantidad: want the plan quantity grammar, like 2 or 0.125")
			ok = false
		} else {
			qty = string(q)
		}
		var shown int64
		if l.Importe == nil {
			probs = append(probs, at+".importe: missing or ambiguous; a line without one amount cannot be compared")
			ok = false
		} else if v, good := parseEUR(*l.Importe); !good || v == 0 {
			probs = append(probs, at+".importe: want one positive amount like \"1,35\"")
			ok = false
		} else {
			shown = v
		}
		if !ok {
			continue
		}
		if _, dup := r.lines[*l.ID]; dup {
			probs = append(probs, at+".id: appears twice in the same reading")
			continue
		}
		r.ids = append(r.ids, *l.ID)
		r.lines[*l.ID] = readLine{qty: qty, shown: shown}
	}
	if len(probs) > 0 {
		return nil, probs
	}
	return r, nil
}

func strp(s string) *string { return &s }

// diffReadings fills the comparison of two valid readings. The total change is
// its own field and is matched against the card price exactly, to the cent.
func diffReadings(c *cartComparison, p proposal, before, after *reading) {
	c.TotalBefore = strp(centsStr(before.total))
	c.TotalAfter = strp(centsStr(after.total))
	change := after.total - before.total
	c.TotalChange = strp(signedCents(change))

	nl, ok := after.lines[p.id]
	c.NewLine = &newLineOut{Present: ok}
	switch {
	case !ok:
		c.Differences = append(c.Differences, "proposed_line_missing")
	default:
		c.NewLine.Qty = strp(nl.qty)
		c.NewLine.Shown = strp(centsStr(nl.shown))
		if nl.qty != "1" {
			c.Differences = append(c.Differences, "proposed_line_qty_not_1")
		} else if nl.shown != p.card {
			c.Differences = append(c.Differences, "proposed_line_amount_differs_from_card_price")
		}
	}
	if change != p.card {
		c.Differences = append(c.Differences, "total_change_differs_from_card_price")
	}
	if change > p.ceiling {
		c.Differences = append(c.Differences, "total_change_over_ceiling")
	}

	var net int64
	kinds := map[string]bool{}
	for _, id := range before.ids {
		b := before.lines[id]
		a, ok := after.lines[id]
		if !ok {
			c.OtherLines = append(c.OtherLines, otherChange{ID: id, Kind: "removed", QtyBefore: strp(b.qty), ShownBefore: strp(centsStr(b.shown))})
			kinds["other_line_removed"] = true
			continue
		}
		same := true
		if a.qty != b.qty {
			c.OtherLines = append(c.OtherLines, otherChange{ID: id, Kind: "qty", QtyBefore: strp(b.qty), QtyAfter: strp(a.qty)})
			kinds["other_line_qty_changed"] = true
			same = false
		}
		if a.shown != b.shown {
			c.OtherLines = append(c.OtherLines, otherChange{ID: id, Kind: "amount", ShownBefore: strp(centsStr(b.shown)), ShownAfter: strp(centsStr(a.shown))})
			kinds["other_line_amount_changed"] = true
			net += a.shown - b.shown
			same = false
		}
		if same {
			c.Unchanged++
		}
	}
	for _, id := range after.ids {
		if _, ok := before.lines[id]; ok || id == p.id {
			continue
		}
		a := after.lines[id]
		c.OtherLines = append(c.OtherLines, otherChange{ID: id, Kind: "added", QtyAfter: strp(a.qty), ShownAfter: strp(centsStr(a.shown))})
		kinds["other_line_added"] = true
	}
	for _, k := range []string{"other_line_removed", "other_line_added", "other_line_qty_changed", "other_line_amount_changed"} {
		if kinds[k] {
			c.Differences = append(c.Differences, k)
		}
	}
	if kinds["other_line_amount_changed"] {
		c.OtherNet = strp(signedCents(net))
	}
	c.Result = resultMatch
	if len(c.Differences) > 0 {
		c.Result = resultDifferences
	}
}

func signedCents(c int64) string {
	if c > 0 {
		return "+" + centsStr(c)
	}
	return centsStr(c)
}

// differenceText explains each difference code for the text output.
var differenceText = map[string]string{
	"proposed_line_missing":                        "the proposed ID is not in the second reading",
	"proposed_line_qty_not_1":                      "the proposed line does not have quantity 1",
	"proposed_line_amount_differs_from_card_price": "the proposed line shows an amount other than the card price",
	"total_change_differs_from_card_price":         "the total changed by an amount other than the card price",
	"total_change_over_ceiling":                    "the total changed by more than the ceiling",
	"other_line_removed":                           "a line from the first reading is gone",
	"other_line_added":                             "a line other than the proposed one appeared",
	"other_line_qty_changed":                       "another line changed quantity",
	"other_line_amount_changed":                    "another line changed its shown amount (listed even when the changes net to zero)",
}

func printComparison(c cartComparison) {
	fmt.Printf("Cart comparison for %s (offline: two local readings; nothing is read from or written to the store)\n", c.Store)
	if p := c.Proposal; p != nil {
		fmt.Printf("  proposal: +1 × [%s]  card price %s EUR  ceiling %s EUR\n", p.ID, p.CardPrice, p.Ceiling)
	}
	if c.TotalChange != nil {
		fmt.Printf("  total: %s → %s EUR  change %s EUR (card price is a separate figure)\n", *c.TotalBefore, *c.TotalAfter, *c.TotalChange)
	}
	if nl := c.NewLine; nl != nil {
		if nl.Present {
			fmt.Printf("  proposed line: qty %s, shown %s EUR\n", *nl.Qty, *nl.Shown)
		} else {
			fmt.Println("  proposed line: not in the second reading")
		}
		fmt.Printf("  other lines unchanged: %d\n", c.Unchanged)
	}
	for _, o := range c.OtherLines {
		switch o.Kind {
		case "removed":
			fmt.Printf("  other line [%s]: removed (was qty %s, shown %s EUR)\n", o.ID, *o.QtyBefore, *o.ShownBefore)
		case "added":
			fmt.Printf("  other line [%s]: added (qty %s, shown %s EUR)\n", o.ID, *o.QtyAfter, *o.ShownAfter)
		case "qty":
			fmt.Printf("  other line [%s]: qty %s → %s\n", o.ID, *o.QtyBefore, *o.QtyAfter)
		case "amount":
			fmt.Printf("  other line [%s]: shown %s → %s EUR\n", o.ID, *o.ShownBefore, *o.ShownAfter)
		}
	}
	if c.OtherNet != nil {
		fmt.Printf("  other lines net change in shown amounts: %s EUR\n", *c.OtherNet)
	}
	fmt.Printf("  result: %s\n", strings.ToUpper(c.Result))
	for _, d := range c.Differences {
		fmt.Printf("    - %s\n", differenceText[d])
	}
	for _, p := range c.Problems {
		fmt.Printf("    - %s\n", p)
	}
	fmt.Printf("  note: %s\n", c.Note)
}
