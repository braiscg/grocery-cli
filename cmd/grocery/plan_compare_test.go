package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// Synthetic readings only: invented IDs and amounts, no real cart.
const (
	cmpBefore = `{"divisa":"EUR","estado":"cesta","total":"7,30","lineas":[
		{"id":"900001","cantidad":"1","importe":"2,40"},
		{"id":"900002","cantidad":"2","importe":"4,90"}]}`
	cmpAfterMatch = `{"divisa":"EUR","estado":"cesta","total":"10,45","lineas":[
		{"id":"900001","cantidad":"1","importe":"2,40"},
		{"id":"900002","cantidad":"2","importe":"4,90"},
		{"id":"900777","cantidad":"1","importe":"3,15"}]}`
	cmpProposal = `{"id":"900777","cantidad":"1","precioFicha":"3,15","techo":"3,50"}`
)

func cmpDoc(before, after, proposal string) string {
	return fmt.Sprintf(`{"antes":%s,"despues":%s,"propuesta":%s}`, before, after, proposal)
}

func cmpFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "comparar.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// runCompare runs the real CLI with --json, offline and against a spy store,
// and checks the exit code that goes with the result.
func runCompare(t *testing.T, body string) cartComparison {
	t.Helper()
	noNetwork(t)
	spy := &spyStore{}
	useStore(t, spy)
	code, out := runCLI(t, "--store", "eroski", "plan", "--compare-carts", cmpFile(t, body), "--json")
	if len(spy.calls) != 0 {
		t.Fatalf("comparison called the store: %v", spy.calls)
	}
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	var c cartComparison
	if err := dec.Decode(&c); err != nil {
		t.Fatalf("output is not a comparison: %v\n%s", err, out)
	}
	if want := map[bool]int{true: 0, false: 1}[c.Result == resultMatch]; code != want {
		t.Fatalf("result %s exited %d, want %d", c.Result, code, want)
	}
	if !c.DryRun || c.Store != "eroski" || c.Currency != "EUR" || c.Note != compareNote {
		t.Fatalf("header %+v", c)
	}
	return c
}

func deref(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestCompareCartsMatch(t *testing.T) {
	c := runCompare(t, cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal))
	if c.Result != resultMatch || len(c.Differences) != 0 || len(c.Problems) != 0 {
		t.Fatalf("want a match, got %+v", c)
	}
	if deref(c.TotalBefore) != "7.30" || deref(c.TotalAfter) != "10.45" || deref(c.TotalChange) != "+3.15" {
		t.Fatalf("totals %s → %s change %s", deref(c.TotalBefore), deref(c.TotalAfter), deref(c.TotalChange))
	}
	if *c.Proposal != (proposalOut{ID: "900777", Qty: "1", CardPrice: "3.15", Ceiling: "3.50"}) {
		t.Fatalf("proposal %+v", c.Proposal)
	}
	if !c.NewLine.Present || deref(c.NewLine.Qty) != "1" || deref(c.NewLine.Shown) != "3.15" || c.Unchanged != 2 || len(c.OtherLines) != 0 || c.OtherNet != nil {
		t.Fatalf("lines %+v unchanged %d other %+v", c.NewLine, c.Unchanged, c.OtherLines)
	}

	// From an empty cart, with the new line alone.
	empty := `{"divisa":"EUR","estado":"vacia","total":"0,00","lineas":[]}`
	after := `{"divisa":"EUR","estado":"cesta","total":"3,15","lineas":[{"id":"900777","cantidad":"1","importe":"3,15"}]}`
	if c := runCompare(t, cmpDoc(empty, after, cmpProposal)); c.Result != resultMatch {
		t.Fatalf("empty start: %+v", c)
	}
}

// One cent apart is a difference: the total change is its own figure, kept
// apart from the card price and never rounded into it.
func TestCompareCartsOneCentIsADifference(t *testing.T) {
	after := strings.Replace(cmpAfterMatch, `"10,45"`, `"10,46"`, 1)
	c := runCompare(t, cmpDoc(cmpBefore, after, cmpProposal))
	if c.Result != resultDifferences || deref(c.TotalChange) != "+3.16" || c.Proposal.CardPrice != "3.15" {
		t.Fatalf("want a one-cent difference, got %+v", c)
	}
	if !reflect.DeepEqual(c.Differences, []string{"total_change_differs_from_card_price"}) {
		t.Fatalf("differences %v", c.Differences)
	}

	// The same cent with a ceiling exactly at the change: not over it.
	p := strings.Replace(cmpProposal, `"3,50"`, `"3,16"`, 1)
	if c := runCompare(t, cmpDoc(cmpBefore, after, p)); !reflect.DeepEqual(c.Differences, []string{"total_change_differs_from_card_price"}) {
		t.Fatalf("ceiling at the change: %v", c.Differences)
	}
	// One cent over the ceiling is flagged on its own.
	p = strings.Replace(cmpProposal, `"3,50"`, `"3,15"`, 1)
	if c := runCompare(t, cmpDoc(cmpBefore, after, p)); !reflect.DeepEqual(c.Differences, []string{"total_change_differs_from_card_price", "total_change_over_ceiling"}) {
		t.Fatalf("over the ceiling: %v", c.Differences)
	}
	// The new line itself showing another amount than the card.
	after = strings.Replace(cmpAfterMatch, `"importe":"3,15"`, `"importe":"3,16"`, 1)
	if c := runCompare(t, cmpDoc(cmpBefore, after, cmpProposal)); !reflect.DeepEqual(c.Differences, []string{"proposed_line_amount_differs_from_card_price"}) {
		t.Fatalf("new line amount: %v", c.Differences)
	}
}

// Other lines changing their shown amount are listed even when they net to
// zero and the total change equals the card price.
func TestCompareCartsOtherLinesThatNetToZero(t *testing.T) {
	after := `{"divisa":"EUR","estado":"cesta","total":"10,45","lineas":[
		{"id":"900001","cantidad":"1","importe":"2,10"},
		{"id":"900002","cantidad":"2","importe":"5,20"},
		{"id":"900777","cantidad":"1","importe":"3,15"}]}`
	c := runCompare(t, cmpDoc(cmpBefore, after, cmpProposal))
	if c.Result != resultDifferences || deref(c.TotalChange) != "+3.15" || deref(c.OtherNet) != "0.00" || c.Unchanged != 0 {
		t.Fatalf("want amount changes netting to zero, got %+v", c)
	}
	if !reflect.DeepEqual(c.Differences, []string{"other_line_amount_changed"}) || len(c.OtherLines) != 2 {
		t.Fatalf("differences %v lines %+v", c.Differences, c.OtherLines)
	}
	o := c.OtherLines[0]
	if o.ID != "900001" || o.Kind != "amount" || deref(o.ShownBefore) != "2.40" || deref(o.ShownAfter) != "2.10" {
		t.Fatalf("first change %+v", o)
	}

	// Other lines moving and the total moving with them: both reported.
	after = `{"divisa":"EUR","estado":"cesta","total":"10,55","lineas":[
		{"id":"900001","cantidad":"1","importe":"2,50"},
		{"id":"900002","cantidad":"2","importe":"4,90"},
		{"id":"900777","cantidad":"1","importe":"3,15"}]}`
	c = runCompare(t, cmpDoc(cmpBefore, after, cmpProposal))
	if !reflect.DeepEqual(c.Differences, []string{"total_change_differs_from_card_price", "other_line_amount_changed"}) || deref(c.OtherNet) != "+0.10" || c.Unchanged != 1 {
		t.Fatalf("total and other line: %+v", c)
	}
}

func TestCompareCartsChangedQuantitiesAndLines(t *testing.T) {
	cases := map[string]struct {
		after string
		want  []string
	}{
		"other qty": {`{"divisa":"EUR","estado":"cesta","total":"10,45","lineas":[
			{"id":"900001","cantidad":"1","importe":"2,40"},
			{"id":"900002","cantidad":"3","importe":"4,90"},
			{"id":"900777","cantidad":"1","importe":"3,15"}]}`, []string{"other_line_qty_changed"}},
		"other qty with zeros is the same qty": {`{"divisa":"EUR","estado":"cesta","total":"10,45","lineas":[
			{"id":"900001","cantidad":"001.000","importe":"2,40"},
			{"id":"900002","cantidad":"2","importe":"4,90"},
			{"id":"900777","cantidad":"1","importe":"3,15"}]}`, nil},
		"proposed qty 2": {`{"divisa":"EUR","estado":"cesta","total":"13,60","lineas":[
			{"id":"900001","cantidad":"1","importe":"2,40"},
			{"id":"900002","cantidad":"2","importe":"4,90"},
			{"id":"900777","cantidad":"2","importe":"6,30"}]}`, []string{"proposed_line_qty_not_1", "total_change_differs_from_card_price", "total_change_over_ceiling"}},
		"proposed missing": {`{"divisa":"EUR","estado":"cesta","total":"7,30","lineas":[
			{"id":"900001","cantidad":"1","importe":"2,40"},
			{"id":"900002","cantidad":"2","importe":"4,90"}]}`, []string{"proposed_line_missing", "total_change_differs_from_card_price"}},
		"leading zeros are another ID": {`{"divisa":"EUR","estado":"cesta","total":"10,45","lineas":[
			{"id":"900001","cantidad":"1","importe":"2,40"},
			{"id":"900002","cantidad":"2","importe":"4,90"},
			{"id":"0900777","cantidad":"1","importe":"3,15"}]}`, []string{"proposed_line_missing", "other_line_added"}},
		"other removed and added": {`{"divisa":"EUR","estado":"cesta","total":"10,45","lineas":[
			{"id":"900001","cantidad":"1","importe":"2,40"},
			{"id":"900003","cantidad":"2","importe":"4,90"},
			{"id":"900777","cantidad":"1","importe":"3,15"}]}`, []string{"other_line_removed", "other_line_added"}},
	}
	for name, tc := range cases {
		c := runCompare(t, cmpDoc(cmpBefore, tc.after, cmpProposal))
		want := tc.want
		if want == nil {
			want = []string{}
		}
		if !reflect.DeepEqual(c.Differences, want) {
			t.Errorf("%s: differences %v, want %v", name, c.Differences, want)
		}
	}
}

// IDs follow the extension's grammar, 1 to 12 ASCII digits. Anything that
// only looks like one is insufficient, in a line or in the proposal, so it
// can never pair up with the proposal into a false match.
func TestCompareCartsRejectsNonEroskiIDs(t *testing.T) {
	bad := map[string]string{
		"nbsp inside":       "900\u00a0777",
		"nbsp after":        "900777\u00a0",
		"nbsp before":       "\u00a0900777",
		"ideographic space": "900777\u3000",
		"narrow nbsp":       "900777\u202f",
		"zero width space":  "900777\u200b",
		"bom":               "\ufeff900777",
		"tab":               "900777\t",
		"newline":           "900777\n",
		"bell":              "900777\u0007",
		"del":               "900777\u007f",
		"replacement":       "900777\ufffd",
		"fullwidth digits":  "\uff19\uff10\uff10\uff17\uff17\uff17",
		"arabic digits":     "\u0669\u0660\u0660",
		"letters":           "A-7",
		"thirteen digits":   "9007770000001",
		"sign":              "+900777",
		"decimal":           "900777.0",
		"space":             " 900777",
		"empty":             "",
	}
	for name, id := range bad {
		line := strings.Replace(cmpAfterMatch, `"id":"900777"`, `"id":"`+id+`"`, 1)
		prop := strings.Replace(cmpProposal, `"id":"900777"`, `"id":"`+id+`"`, 1)
		for where, body := range map[string]string{
			"line":     cmpDoc(cmpBefore, line, cmpProposal),
			"proposal": cmpDoc(cmpBefore, cmpAfterMatch, prop),
			"both":     cmpDoc(cmpBefore, line, prop),
		} {
			if c := runCompare(t, body); c.Result != resultInsufficient {
				t.Errorf("%s in %s: result %s, want insufficient", name, where, c.Result)
			}
		}
	}
	// Invalid UTF-8 inside the ID, as raw bytes.
	for _, raw := range []string{"900777\xff", "\xc3900777", "900\xed\xa0\x80777"} {
		id, _ := strconvUnquote(raw)
		body := cmpDoc(cmpBefore, strings.Replace(cmpAfterMatch, `"900777"`, `"`+id+`"`, 1), strings.Replace(cmpProposal, `"900777"`, `"`+id+`"`, 1))
		if c := runCompare(t, body); c.Result != resultInsufficient {
			t.Errorf("invalid UTF-8 %q: result %s, want insufficient", raw, c.Result)
		}
	}
	// Twelve digits with leading zeros is a valid ID, kept as written.
	id := "000000900777"
	body := cmpDoc(cmpBefore, strings.Replace(cmpAfterMatch, `"900777"`, `"`+id+`"`, 1), strings.Replace(cmpProposal, `"900777"`, `"`+id+`"`, 1))
	if c := runCompare(t, body); c.Result != resultMatch || c.Proposal.ID != id || deref(c.NewLine.Shown) != "3.15" {
		t.Fatalf("twelve digits with zeros: %+v", c)
	}
}

func strconvUnquote(s string) (string, error) { return strconv.Unquote(`"` + s + `"`) }

// Readings that are not complete or not legible are insufficient: never a
// zero, never a valid cart, never a match.
func TestCompareCartsInsufficientInput(t *testing.T) {
	swap := func(s, old, new string) string {
		if !strings.Contains(s, old) {
			t.Fatalf("fixture lacks %q", old)
		}
		return strings.Replace(s, old, new, 1)
	}
	cases := map[string]string{
		"total absent":         cmpDoc(cmpBefore, swap(cmpAfterMatch, `"total":"10,45",`, ``), cmpProposal),
		"total null":           cmpDoc(swap(cmpBefore, `"7,30"`, `null`), cmpAfterMatch, cmpProposal),
		"total empty":          cmpDoc(swap(cmpBefore, `"7,30"`, `""`), cmpAfterMatch, cmpProposal),
		"total as number":      cmpDoc(swap(cmpBefore, `"7,30"`, `7.30`), cmpAfterMatch, cmpProposal),
		"total with dot":       cmpDoc(swap(cmpBefore, `"7,30"`, `"7.30"`), cmpAfterMatch, cmpProposal),
		"total one decimal":    cmpDoc(swap(cmpBefore, `"7,30"`, `"7,3"`), cmpAfterMatch, cmpProposal),
		"total with euro sign": cmpDoc(swap(cmpBefore, `"7,30"`, `"7,30 €"`), cmpAfterMatch, cmpProposal),
		"partial view":         cmpDoc(cmpBefore, swap(cmpAfterMatch, `"cesta"`, `"parcial"`), cmpProposal),
		"other state":          cmpDoc(cmpBefore, swap(cmpAfterMatch, `"cesta"`, `"marcado"`), cmpProposal),
		"state absent":         cmpDoc(swap(cmpBefore, `"estado":"cesta",`, ``), cmpAfterMatch, cmpProposal),
		"empty with total":     cmpDoc(`{"divisa":"EUR","estado":"vacia","total":"1,00","lineas":[]}`, cmpAfterMatch, cmpProposal),
		"empty with lines":     cmpDoc(swap(cmpBefore, `"cesta"`, `"vacia"`), cmpAfterMatch, cmpProposal),
		"cart without lines":   cmpDoc(`{"divisa":"EUR","estado":"cesta","total":"1,00","lineas":[]}`, cmpAfterMatch, cmpProposal),
		"lines absent":         cmpDoc(`{"divisa":"EUR","estado":"vacia","total":"0,00"}`, cmpAfterMatch, cmpProposal),
		"currency absent":      cmpDoc(swap(cmpBefore, `"divisa":"EUR",`, ``), cmpAfterMatch, cmpProposal),
		"other currency":       cmpDoc(swap(cmpBefore, `"EUR"`, `"USD"`), cmpAfterMatch, cmpProposal),
		"line amount null":     cmpDoc(swap(cmpBefore, `"2,40"`, `null`), cmpAfterMatch, cmpProposal),
		"line amount two":      cmpDoc(swap(cmpBefore, `"2,40"`, `"2,40 2,10"`), cmpAfterMatch, cmpProposal),
		"line amount zero":     cmpDoc(swap(cmpBefore, `"2,40"`, `"0,00"`), cmpAfterMatch, cmpProposal),
		"line amount absent":   cmpDoc(swap(cmpBefore, `,"importe":"2,40"`, ``), cmpAfterMatch, cmpProposal),
		"line qty comma":       cmpDoc(swap(cmpBefore, `"cantidad":"2"`, `"cantidad":"1,5"`), cmpAfterMatch, cmpProposal),
		"line qty zero":        cmpDoc(swap(cmpBefore, `"cantidad":"2"`, `"cantidad":"0"`), cmpAfterMatch, cmpProposal),
		"line qty number":      cmpDoc(swap(cmpBefore, `"cantidad":"2"`, `"cantidad":2`), cmpAfterMatch, cmpProposal),
		"line id spaces":       cmpDoc(swap(cmpBefore, `"900001"`, `"900 001"`), cmpAfterMatch, cmpProposal),
		"line id empty":        cmpDoc(swap(cmpBefore, `"900001"`, `""`), cmpAfterMatch, cmpProposal),
		"duplicate id":         cmpDoc(swap(cmpBefore, `"900002"`, `"900001"`), cmpAfterMatch, cmpProposal),
		"unknown field":        cmpDoc(swap(cmpBefore, `"id":"900001",`, `"id":"900001","nombre":"x",`), cmpAfterMatch, cmpProposal),
		"duplicate key":        cmpDoc(swap(cmpBefore, `"total":"7,30",`, `"total":"7,30","total":"0,00",`), cmpAfterMatch, cmpProposal),
		"key other case":       cmpDoc(swap(cmpBefore, `"total":"7,30",`, `"Total":"7,30",`), cmpAfterMatch, cmpProposal),
		"key twice by case":    cmpDoc(swap(cmpBefore, `"total":"7,30",`, `"total":"7,30","TOTAL":"0,00",`), cmpAfterMatch, cmpProposal),
		"proposal absent":      fmt.Sprintf(`{"antes":%s,"despues":%s}`, cmpBefore, cmpAfterMatch),
		"before absent":        fmt.Sprintf(`{"despues":%s,"propuesta":%s}`, cmpAfterMatch, cmpProposal),
		"proposal two units":   cmpDoc(cmpBefore, cmpAfterMatch, swap(cmpProposal, `"cantidad":"1"`, `"cantidad":"2"`)),
		"proposal qty absent":  cmpDoc(cmpBefore, cmpAfterMatch, swap(cmpProposal, `"cantidad":"1",`, ``)),
		"proposal over techo":  cmpDoc(cmpBefore, cmpAfterMatch, swap(cmpProposal, `"3,50"`, `"3,14"`)),
		"proposal price zero":  cmpDoc(cmpBefore, cmpAfterMatch, swap(cmpProposal, `"3,15"`, `"0,00"`)),
		"proposal no techo":    cmpDoc(cmpBefore, cmpAfterMatch, swap(cmpProposal, `,"techo":"3,50"`, ``)),
		"proposal id absent":   cmpDoc(cmpBefore, cmpAfterMatch, swap(cmpProposal, `"id":"900777",`, ``)),
		"proposal already in":  cmpDoc(cmpAfterMatch, cmpAfterMatch, cmpProposal),
		"too many lines":       cmpDoc(tooManyLines(), cmpAfterMatch, cmpProposal),
		"not json":             `antes: 7,30`,
		"empty file":           ``,
		"array":                `[]`,
		"trailing data":        cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal) + `{}`,
		"trailing ]":           cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal) + `]`,
		"trailing }":           cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal) + "\n}",
		"trailing ]}":          cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal) + ` ]}`,
		"trailing word":        cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal) + ` x`,
		"trailing number":      cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal) + ` 1`,
	}
	for name, body := range cases {
		c := runCompare(t, body)
		if c.Result != resultInsufficient || len(c.Problems) == 0 || len(c.Differences) != 0 || c.TotalChange != nil {
			t.Errorf("%s: want insufficient with problems, got %+v", name, c)
		}
	}
}

func tooManyLines() string {
	var b strings.Builder
	b.WriteString(`{"divisa":"EUR","estado":"cesta","total":"1,00","lineas":[`)
	for i := 0; i <= compareMaxLines; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"id":"%d","cantidad":"1","importe":"1,00"}`, 800000+i)
	}
	b.WriteString("]}")
	return b.String()
}

// Problems name fields and positions, never values from the file.
func TestCompareCartsDiagnosticsDoNotQuoteTheFile(t *testing.T) {
	secret := "Calle-Inventada-42"
	bodies := []string{
		cmpDoc(strings.Replace(cmpBefore, `"2,40"`, `"`+secret+`"`, 1), cmpAfterMatch, cmpProposal),
		cmpDoc(strings.Replace(cmpBefore, `"900001"`, `"`+secret+` x"`, 1), cmpAfterMatch, cmpProposal),
		cmpDoc(strings.Replace(cmpBefore, `"cesta"`, `"`+secret+`"`, 1), cmpAfterMatch, cmpProposal),
		`{"antes": ` + secret + `}`,
	}
	for _, body := range bodies {
		for _, format := range []string{"--json", "--toon", ""} {
			noNetwork(t)
			args := []string{"--store", "eroski", "plan", "--compare-carts", cmpFile(t, body)}
			if format != "" {
				args = append(args, format)
			}
			code, out := runCLI(t, args...)
			if code != 1 || strings.Contains(out, secret) || !strings.Contains(strings.ToLower(out), "insufficient") {
				t.Fatalf("exit %d, output quotes the file or lacks the result:\n%s", code, out)
			}
		}
	}
}

func TestCompareCartsTextAndTOON(t *testing.T) {
	noNetwork(t)
	after := strings.Replace(cmpAfterMatch, `"10,45"`, `"10,46"`, 1)
	f := cmpFile(t, cmpDoc(cmpBefore, after, cmpProposal))
	code, out := runCLI(t, "--store", "eroski", "plan", "--compare-carts", f)
	for _, s := range []string{"offline", "total: 7.30 → 10.46 EUR  change +3.16 EUR", "card price 3.15 EUR", "result: DIFFERENCES", "the total changed by an amount other than the card price", "not an approval"} {
		if code != 1 || !strings.Contains(out, s) {
			t.Fatalf("exit %d, text lacks %q:\n%s", code, s, out)
		}
	}
	code, out = runCLI(t, "--store", "eroski", "plan", "--compare-carts", cmpFile(t, cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal)), "--toon")
	if code != 0 || !strings.Contains(out, "result: match") {
		t.Fatalf("exit %d, TOON:\n%s", code, out)
	}

	// stdin works like -f -.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal)); err != nil {
		t.Fatal(err)
	}
	w.Close()
	prev := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = prev }()
	if code, out := runCLI(t, "--store", "eroski", "plan", "--compare-carts", "-", "--json"); code != 0 || !strings.Contains(out, `"result": "match"`) {
		t.Fatalf("stdin: exit %d\n%s", code, out)
	}
}

// Misuse of the option fails before anything is printed; the store is never
// built, whatever the input.
func TestCompareCartsRejectsMisuse(t *testing.T) {
	noNetwork(t)
	spy := &spyStore{}
	useStore(t, spy)
	f := cmpFile(t, cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal))
	big := cmpFile(t, strings.Repeat(" ", compareMaxBytes+1))
	cases := map[string][]string{
		"no store":       {"plan", "--compare-carts", f},
		"other store":    {"--store", "mercadona", "plan", "--compare-carts", f},
		"empty path":     {"--store", "eroski", "plan", "--compare-carts", ""},
		"with -f":        {"--store", "eroski", "plan", "--compare-carts", f, "-f", f},
		"with ids":       {"--store", "eroski", "plan", "--compare-carts", f, "900777"},
		"missing file":   {"--store", "eroski", "plan", "--compare-carts", filepath.Join(t.TempDir(), "no.json")},
		"file too large": {"--store", "eroski", "plan", "--compare-carts", big},
	}
	for name, args := range cases {
		t.Setenv("GROCERY_STORE", "")
		if code, out := runCLI(t, args...); code != 1 || out != "" {
			t.Errorf("%s: exit %d, stdout %q; want 1 and nothing printed", name, code, out)
		}
	}
	if len(spy.calls) != 0 {
		t.Fatalf("misuse reached the store: %v", spy.calls)
	}
}

func TestParseEUR(t *testing.T) {
	good := map[string]int64{"0,00": 0, "0,01": 1, "1,35": 135, "12,40": 1240, "1.234,50": 123450, "999.999.999,99": 99999999999}
	for s, want := range good {
		if got, ok := parseEUR(s); !ok || got != want {
			t.Errorf("parseEUR(%q) = %d, %v; want %d", s, got, ok, want)
		}
	}
	for _, s := range []string{"", "1", "1,3", "1,355", "1.35", "01,35", "1234,50", "1.23,45", "-1,35", "+1,35", " 1,35", "1,35€", "1.000.000.000,00", "1,35 1,35"} {
		if _, ok := parseEUR(s); ok {
			t.Errorf("parseEUR(%q) accepted", s)
		}
	}
}

// The documented example is a match, so the doc cannot drift from the code.
func TestCompareCartsDocExample(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "eroski", "comparar-cestas.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(doc), "```json\n")
	body, _, ok2 := strings.Cut(rest, "```")
	if !ok || !ok2 {
		t.Fatal("doc lacks a json example")
	}
	if c := runCompare(t, body); c.Result != resultMatch {
		t.Fatalf("doc example: %+v", c)
	}
}
