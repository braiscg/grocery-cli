package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// The two readings below are the files the browser extension saves for the
// synthetic carts in browser/test/testdata; browser/test/chromium.mjs checks
// byte for byte that the extension still produces them. Invented values.
var (
	fullReading  = filepath.Join("testdata", "lectura-cesta-dos-lineas.json")
	emptyReading = filepath.Join("testdata", "lectura-cesta-vacia.json")
)

// runCLIStderr is runCLI that also returns what went to stderr.
func runCLIStderr(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	prev := os.Stderr
	os.Stderr = w
	code, out := runCLI(t, args...)
	os.Stderr = prev
	w.Close()
	errOut, _ := io.ReadAll(r)
	return code, out, string(errOut)
}

// runCartPlan runs the real CLI with --json, offline and against a spy store,
// and decodes the plan strictly.
func runCartPlan(t *testing.T, wantCode int, args ...string) cartPlan {
	t.Helper()
	noNetwork(t)
	spy := &spyStore{}
	useStore(t, spy)
	t.Setenv("GROCERY_STORE", "")
	code, out := runCLI(t, append(append([]string{"--store", "eroski", "plan"}, args...), "--json")...)
	if len(spy.calls) != 0 {
		t.Fatalf("plan --cart called the store: %v", spy.calls)
	}
	if code != wantCode {
		t.Fatalf("exit %d, want %d\n%s", code, wantCode, out)
	}
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	var p cartPlan
	if err := dec.Decode(&p); err != nil {
		t.Fatalf("output is not a cart plan: %v\n%s", err, out)
	}
	if p.Store != "eroski" || !p.DryRun || p.Currency != "EUR" || p.Note != cartPlanNote {
		t.Fatalf("header %+v", p)
	}
	return p
}

type wantCartLine struct{ id, current, target, toAdd, status string }

func cartLines(p cartPlan) []wantCartLine {
	var got []wantCartLine
	for _, l := range p.Lines {
		got = append(got, wantCartLine{l.ID, string(l.Current), string(l.Target), string(l.ToAdd), l.Status})
	}
	return got
}

// List quantities are targets: the plan shows current, target and the exact
// difference in thousandths, and proposes 0 (never a removal) when the cart
// already holds more.
func TestPlanCartTargets(t *testing.T) {
	list := planFile(t, "# objetivo\n9000001 3\n900002 2\n0900777 0.5\n900002000 0001.250\n")
	p := runCartPlan(t, 1, "--cart", fullReading, "-f", list)
	want := []wantCartLine{
		{"9000001", "1", "3", "2", cartLineAdd},
		{"900002", "3", "2", "0", cartLineAbove},
		{"0900777", "0", "0.5", "0.5", cartLineAdd},
		{"900002000", "0", "1.25", "1.25", cartLineAdd},
	}
	if got := cartLines(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("lines\n got %v\nwant %v", got, want)
	}
	if p.CartState != "cesta" || p.CartTotal != "4.10" || p.CartLines != 2 || p.ToAddLines != 3 || p.Complete {
		t.Fatalf("summary %+v", p)
	}
	// Cart amounts are never a unit price: with additions there is no
	// forecast total, even though 9000001 shows 1,35 at quantity 1.
	if p.ForecastTotal != nil || p.Budget != nil {
		t.Fatalf("forecast %v budget %v", p.ForecastTotal, p.Budget)
	}
	if p.Lines[0].Reason != priceNotProven {
		t.Fatalf("reason %q", p.Lines[0].Reason)
	}
	if len(p.OtherCartLines) != 0 {
		t.Fatalf("other lines %v", p.OtherCartLines)
	}

	// Decimal differences are exact and the target is met when equal.
	list = planFile(t, "9000001 1.001\n900002 3.000\n")
	p = runCartPlan(t, 1, "--cart", fullReading, "-f", list)
	want = []wantCartLine{{"9000001", "1", "1.001", "0.001", cartLineAdd}, {"900002", "3", "3", "0", cartLineMet}}
	if got := cartLines(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("lines\n got %v\nwant %v", got, want)
	}

	// Nothing to add: the plan is complete and its forecast is the observed
	// total. Lines not in the list are reported and left as is.
	p = runCartPlan(t, 0, "--cart", fullReading, "9000001")
	if !p.Complete || p.ForecastTotal == nil || *p.ForecastTotal != "4.10" || p.ToAddLines != 0 {
		t.Fatalf("complete plan %+v", p)
	}
	if !reflect.DeepEqual(p.OtherCartLines, []cartOtherLine{{ID: "900002", Qty: "3"}}) {
		t.Fatalf("other lines %v", p.OtherCartLines)
	}

	// Leading zeros are kept: 09000001 is not 9000001.
	p = runCartPlan(t, 1, "--cart", fullReading, "09000001")
	if got := cartLines(p); !reflect.DeepEqual(got, []wantCartLine{{"09000001", "0", "1", "1", cartLineAdd}}) {
		t.Fatalf("lines %v", got)
	}
}

func TestPlanCartEmptyReading(t *testing.T) {
	p := runCartPlan(t, 1, "--cart", emptyReading, "900002", "9000001")
	want := []wantCartLine{{"900002", "0", "1", "1", cartLineAdd}, {"9000001", "0", "1", "1", cartLineAdd}}
	if got := cartLines(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("lines %v", got)
	}
	if p.CartState != "vacia" || p.CartTotal != "0.00" || p.CartLines != 0 || p.ForecastTotal != nil {
		t.Fatalf("summary %+v", p)
	}
}

// The budget is a ceiling on the whole cart total after the additions. It is
// never added up as spending.
func TestPlanCartBudget(t *testing.T) {
	p := runCartPlan(t, 1, "--cart", fullReading, "--budget", "20,00", "9000001", "0900777")
	if b := p.Budget; b == nil || b.Ceiling != "20.00" || b.Scope != budgetScope || b.Status != budgetPending || b.Headroom == nil || *b.Headroom != "15.90" {
		t.Fatalf("budget %+v", p.Budget)
	}
	if p.ForecastTotal != nil {
		t.Fatalf("a budget became a forecast: %v", *p.ForecastTotal)
	}

	p = runCartPlan(t, 0, "--cart", fullReading, "--budget", "4,10", "900002")
	if b := p.Budget; b == nil || b.Status != budgetWithin || b.Headroom != nil {
		t.Fatalf("budget %+v", p.Budget)
	}

	// Already over before adding anything: exit 1 even with nothing to add.
	p = runCartPlan(t, 1, "--cart", fullReading, "--budget", "4,09", "900002")
	if b := p.Budget; b == nil || b.Status != budgetOver || b.Headroom != nil {
		t.Fatalf("budget %+v", p.Budget)
	}
	p = runCartPlan(t, 1, "--cart", fullReading, "--budget", "1.000,00", "1")
	if b := p.Budget; b == nil || b.Ceiling != "1000.00" || *b.Headroom != "995.90" {
		t.Fatalf("budget %+v", p.Budget)
	}

	for _, bad := range []string{"", "0,00", "20", "20.00", "20,0", "-5,00", "1234,00", "20,00 EUR", "veinte"} {
		code, out, errOut := runCLIStderr(t, "--store", "eroski", "plan", "--cart", fullReading, "--budget", bad, "1")
		if code != 1 || out != "" || !strings.Contains(errOut, "--budget") {
			t.Errorf("budget %q: exit %d, stdout %q, stderr %q", bad, code, out, errOut)
		}
		if bad != "" && strings.Contains(errOut, bad) {
			t.Errorf("budget %q: stderr quotes the value: %q", bad, errOut)
		}
	}
}

func TestPlanCartTextAndTOON(t *testing.T) {
	noNetwork(t)
	list := planFile(t, "9000001 3\n900002 2\n0900777 0.5\n")
	code, out := runCLI(t, "--store", "eroski", "plan", "--cart", fullReading, "--budget", "20,00", "-f", list)
	for _, s := range []string{
		"dry run, offline",
		"observed total 4.10 EUR",
		"list quantities are targets",
		"[9000001] 1 → 3  add 2  PENDING: no verified unit price",
		"[900002] 3 → 2  add 0  above target: the reading has more than the target; no removal is proposed",
		"[0900777] 0 → 0.5  add 0.5  PENDING",
		"forecast total: PENDING — 2 lines to add without a verified price",
		"budget: ceiling 20.00 EUR for the whole cart total after the proposed additions",
		"PENDING: 15.90 EUR of room left for the additions",
		"not an approval",
	} {
		if code != 1 || !strings.Contains(out, s) {
			t.Fatalf("exit %d, text lacks %q:\n%s", code, s, out)
		}
	}
	code, out = runCLI(t, "--store", "eroski", "plan", "--cart", fullReading, "-f", list, "--toon")
	for _, s := range []string{`1,"9000001","no verified unit price: cart amounts are never used as one",add,3,2`, "forecastTotal: null", "observedCartTotal: \"4.10\""} {
		if code != 1 || !strings.Contains(out, s) {
			t.Fatalf("exit %d, TOON lacks %q:\n%s", code, s, out)
		}
	}

	// The reading can come from stdin, with the list as arguments.
	raw, err := os.ReadFile(emptyReading)
	if err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(raw); err != nil {
		t.Fatal(err)
	}
	w.Close()
	prev := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = prev }()
	if code, out := runCLI(t, "--store", "eroski", "plan", "--cart", "-", "1", "--json"); code != 1 || !strings.Contains(out, `"cartState": "vacia"`) {
		t.Fatalf("stdin: exit %d\n%s", code, out)
	}
}

// A reading that is not complete, or not in the shared format, fails before
// anything is printed, and the diagnostics never quote the file.
func TestPlanCartRejectsIncompleteReadings(t *testing.T) {
	noNetwork(t)
	spy := &spyStore{}
	useStore(t, spy)
	secret := "Calle-Inventada-42"
	line := `{"id":"900001","cantidad":"1","importe":"2,40"}`
	cases := map[string]string{
		"partial":           `{"divisa":"EUR","estado":"parcial","total":"2,40","lineas":[` + line + `]}`,
		"no session":        `{"divisa":"EUR","estado":"sin-sesion","total":"0,00","lineas":[]}`,
		"secret state":      `{"divisa":"EUR","estado":"` + secret + `","total":"2,40","lineas":[` + line + `]}`,
		"no total":          `{"divisa":"EUR","estado":"cesta","lineas":[` + line + `]}`,
		"null total":        `{"divisa":"EUR","estado":"cesta","total":null,"lineas":[` + line + `]}`,
		"secret total":      `{"divisa":"EUR","estado":"cesta","total":"` + secret + `","lineas":[` + line + `]}`,
		"no lines":          `{"divisa":"EUR","estado":"cesta","total":"2,40"}`,
		"empty with total":  `{"divisa":"EUR","estado":"vacia","total":"1,00","lineas":[]}`,
		"other currency":    `{"divisa":"USD","estado":"cesta","total":"2,40","lineas":[` + line + `]}`,
		"product name":      `{"divisa":"EUR","estado":"cesta","total":"2,40","lineas":[{"id":"900001","nombre":"` + secret + `","cantidad":"1","importe":"2,40"}]}`,
		"url key":           `{"divisa":"EUR","estado":"cesta","total":"2,40","url":"` + secret + `","lineas":[` + line + `]}`,
		"repeated key":      `{"divisa":"EUR","estado":"cesta","total":"2,40","total":"0,00","lineas":[` + line + `]}`,
		"comma quantity":    `{"divisa":"EUR","estado":"cesta","total":"2,40","lineas":[{"id":"900001","cantidad":"1,5","importe":"2,40"}]}`,
		"secret id":         `{"divisa":"EUR","estado":"cesta","total":"2,40","lineas":[{"id":"` + secret + `","cantidad":"1","importe":"2,40"}]}`,
		"duplicate line id": `{"divisa":"EUR","estado":"cesta","total":"4,80","lineas":[` + line + `,` + line + `]}`,
		"comparison file":   `{"antes":{"divisa":"EUR","estado":"vacia","total":"0,00","lineas":[]}}`,
		"two objects":       `{"divisa":"EUR","estado":"vacia","total":"0,00","lineas":[]}{}`,
		"not json":          secret,
		"empty":             ``,
	}
	for name, body := range cases {
		f := cmpFile(t, body)
		for _, format := range []string{"", "--json", "--toon"} {
			args := []string{"--store", "eroski", "plan", "--cart", f, "1"}
			if format != "" {
				args = append(args, format)
			}
			code, out, errOut := runCLIStderr(t, args...)
			if code != 1 || out != "" || !strings.Contains(errOut, "--cart") {
				t.Errorf("%s %s: exit %d, stdout %q, stderr %q", name, format, code, out, errOut)
			}
			if strings.Contains(errOut, secret) {
				t.Errorf("%s: stderr quotes the file: %q", name, errOut)
			}
		}
	}
	if len(spy.calls) != 0 {
		t.Fatalf("an invalid reading reached the store: %v", spy.calls)
	}
}

// With --cart the wanted IDs are Eroski IDs, and bad entries are reported
// without their content.
func TestPlanCartRejectsBadEntries(t *testing.T) {
	noNetwork(t)
	spy := &spyStore{}
	useStore(t, spy)
	secret := "Calle-Inventada-42"
	cases := map[string][]string{
		"letters":            {"A-7"},
		"13 digits":          {"1234567890123"},
		"arabic digits":      {"٣٤٥"},
		"secret id":          {secret},
		"secret in file":     {"-f", planFile(t, secret+"\n")},
		"secret qty":         {"-f", planFile(t, "900001 "+secret+"\n")},
		"secret extra field": {"-f", planFile(t, "900001 2 "+secret+"\n")},
		"duplicate id":       {"-f", planFile(t, "900001\n900001 2\n")},
		"qty zero":           {"-f", planFile(t, "900001 0\n")},
		"comma qty":          {"-f", planFile(t, "900001 1,5\n")},
		"spaced argument":    {"900001 " + secret},
		"no entries":         {},
		"empty list":         {"-f", planFile(t, "# nada\n")},
		"file and ids":       {"-f", planFile(t, "900001\n"), "900002"},
		"both stdin":         {"-f", "-"},
	}
	for name, extra := range cases {
		cart := fullReading
		if name == "both stdin" {
			cart = "-"
		}
		args := append([]string{"--store", "eroski", "plan", "--cart", cart}, extra...)
		code, out, errOut := runCLIStderr(t, args...)
		if code != 1 || out != "" || errOut == "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, code, out, errOut)
		}
		if strings.Contains(errOut, secret) || strings.Contains(errOut, "٣") {
			t.Errorf("%s: stderr quotes the entry: %q", name, errOut)
		}
	}
	if len(spy.calls) != 0 {
		t.Fatalf("bad entries reached the store: %v", spy.calls)
	}
}

// Misuse fails before anything is printed and never builds the store. The
// earlier plan forms keep working.
func TestPlanCartMisuseAndEarlierForms(t *testing.T) {
	noNetwork(t)
	spy := &spyStore{}
	useStore(t, spy)
	cmp := cmpFile(t, cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal))
	cases := map[string][]string{
		"no store":             {"plan", "--cart", fullReading, "1"},
		"other store":          {"--store", "mercadona", "plan", "--cart", fullReading, "1"},
		"empty path":           {"--store", "eroski", "plan", "--cart", "", "1"},
		"missing file":         {"--store", "eroski", "plan", "--cart", filepath.Join(t.TempDir(), "no.json"), "1"},
		"budget without cart":  {"--store", "eroski", "plan", "--budget", "20,00", "1"},
		"cart and compare":     {"--store", "eroski", "plan", "--cart", fullReading, "--compare-carts", cmp},
		"budget and compare":   {"--store", "eroski", "plan", "--budget", "20,00", "--compare-carts", cmp},
		"file too large":       {"--store", "eroski", "plan", "--cart", cmpFile(t, strings.Repeat(" ", compareMaxBytes+1)), "1"},
		"cart without entries": {"--store", "eroski", "plan", "--cart", fullReading},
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

	// plan without --cart: unchanged pending preview, IDs not restricted.
	checkLines(t, planJSON(t, "--store", "eroski", "plan", "00123", "A-7"), []wantLine{{"00123", "1"}, {"A-7", "1"}})
	// --compare-carts: unchanged.
	if c := runCompare(t, cmpDoc(cmpBefore, cmpAfterMatch, cmpProposal)); c.Result != resultMatch {
		t.Fatalf("compare: %+v", c)
	}
}

func TestMilli(t *testing.T) {
	for q, m := range map[string]int64{"0": 0, "1": 1000, "0.5": 500, "0.125": 125, "1.25": 1250, "9999.999": 9999999} {
		if got := milli(q); got != m {
			t.Errorf("milli(%q) = %d, want %d", q, got, m)
		}
		if got := milliStr(m); got != q {
			t.Errorf("milliStr(%d) = %q, want %q", m, got, q)
		}
	}
}

// The guide's fictitious example runs as documented, so the doc cannot drift
// from the code.
func TestPlanCartDocExample(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "eroski", "plan-desde-cesta.md"))
	if err != nil {
		t.Fatal(err)
	}
	block := func(after, lang string) string {
		_, rest, ok := strings.Cut(string(doc), after)
		if !ok {
			t.Fatalf("doc lacks %q", after)
		}
		_, rest, ok = strings.Cut(rest, "```"+lang+"\n")
		body, _, ok2 := strings.Cut(rest, "```")
		if !ok || !ok2 {
			t.Fatalf("doc lacks a %s block after %q", lang, after)
		}
		return body
	}
	reading := cmpFile(t, block("<!-- ejemplo: lectura -->", "json"))
	list := planFile(t, block("<!-- ejemplo: lista -->", "text"))
	p := runCartPlan(t, 1, "--cart", reading, "--budget", "40,00", "-f", list)
	want := []wantCartLine{
		{"111222", "1", "2", "1", cartLineAdd},
		{"333444", "3", "3", "0", cartLineMet},
		{"555666", "0", "1.5", "1.5", cartLineAdd},
		{"0777888", "0", "1", "1", cartLineAdd},
	}
	if got := cartLines(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("doc example lines %v", got)
	}
	if p.CartTotal != "18.62" || p.Budget.Headroom == nil || *p.Budget.Headroom != "21.38" {
		t.Fatalf("doc example %+v", p)
	}
	if !strings.Contains(string(doc), "18.62") || !strings.Contains(string(doc), "21.38") {
		t.Fatal("doc does not show the example's figures")
	}
}
