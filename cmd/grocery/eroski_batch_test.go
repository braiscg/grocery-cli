package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

// storeFixtures answers every search with a synthetic page from testdata, chosen
// by host and query, so the CLI runs its normal path without the network.
type storeFixtures struct {
	t    *testing.T
	page string // when set, every Eroski search answers with this page
}

func (f storeFixtures) RoundTrip(req *http.Request) (*http.Response, error) {
	var file string
	switch req.URL.Host {
	case "supermercado.eroski.es":
		file = "eroski_synthetic_huevos.html"
		for _, w := range []string{"leche", "kiwi", "tomate"} {
			if strings.Contains(req.URL.Query().Get("q"), w) {
				file = "eroski_synthetic_" + w + ".html"
			}
		}
		if f.page != "" {
			file = f.page
		}
	case "www.compraonline.alcampo.es":
		file = "alcampo_synthetic_arroz.json"
	default:
		f.t.Fatalf("unexpected request to %s", req.URL.Host)
	}
	body, err := os.ReadFile("testdata/" + file)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/html; charset=utf-8"}},
		Body:       io.NopCloser(bytes.NewReader(body)),
		Request:    req,
	}, nil
}

// runJSON runs the CLI against the fixtures and decodes its JSON output.
func runJSON(t *testing.T, v any, args ...string) {
	t.Helper()
	runPage(t, "", v, args...)
}

// runPage is runJSON with every Eroski search answered by one testdata page.
func runPage(t *testing.T, page string, v any, args ...string) {
	if args[0] != "--store" {
		args = append([]string{"--store", "eroski"}, args...)
	}
	t.Helper()
	saved := http.DefaultTransport
	http.DefaultTransport = storeFixtures{t, page}
	defer func() { http.DefaultTransport = saved }()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	done := make(chan []byte)
	go func() { b, _ := io.ReadAll(r); done <- b }()
	run(args)
	os.Stdout = stdout
	w.Close()
	out := <-done
	if err := json.Unmarshal(out, v); err != nil {
		t.Fatalf("grocery %v: %v\n%s", args, err, out)
	}
}

type batchRow struct {
	Term    string `json:"term"`
	Product *struct {
		ID string `json:"id"`
	} `json:"product"`
	Candidates []struct {
		ID           string `json:"id"`
		Passed       bool   `json:"passed"`
		RejectReason string `json:"rejectReason"`
	} `json:"candidates"`
}

// `grocery batch` picks the product with the requested quantity, or none when no
// hit identifies it, and lists the alternatives with --candidates.
func TestEroskiBatchQuantities(t *testing.T) {
	cases := []struct{ term, want string }{
		// The case from the brief: «huevos 12 unidades» returned null.
		{"huevos 12 unidades", "900002"},
		{"huevos 12\u00a0uds", "900002"},
		{"huevos 12", "900002"},
		{"una docena de huevos", "900002"},
		{"docena de huevos", "900002"},
		{"media docena de huevos", "900001"},
		{"½ docena de huevos", "900001"},
		{"1/2 docena de huevos", "900001"},
		{"huevos 24 unidades", "900003"},
		{"huevos 30 unidades", ""},
		// 1½ docenas is 18 eggs, not 6.
		{"huevos 1½ docenas", "900008"},
		{"huevos 18 unidades", "900008"},
		// A fifth of a dozen is no whole number of eggs: nothing is bought.
		{"huevos 1/5 docena", ""},
		{"huevos 6-12 unidades", ""},
		// A tray of "4-6" kiwis is no count of six.
		{"kiwi 6 unidades", "900202"},
		{"leche 1 litro", "900101"},
		// The 6x1L pack is exact per brik and cheaper per litre: the contract
		// that lets "water 1.5L" buy a 6x1.5L pack.
		{"leche entera 1 litro", "900103"},
		{"leche entera 1,5 litros", "900104"},
		{"leche entera 1500 ml", "900104"},
		{"leche entera 6x1 litro", "900103"},
		{"leche entera 6 litros", ""},
		{"leche desnatada 500 ml", "900105"},
	}
	for _, tc := range cases {
		t.Run(tc.term, func(t *testing.T) {
			var rows []batchRow
			runJSON(t, &rows, "batch", tc.term, "--json", "--candidates", "10")
			if len(rows) != 1 {
				t.Fatalf("got %d rows", len(rows))
			}
			r := rows[0]
			got := ""
			if r.Product != nil {
				got = r.Product.ID
			}
			if got != tc.want {
				t.Errorf("batch %q = %q, want %q; candidates %+v", tc.term, got, tc.want, r.Candidates)
			}
			if len(r.Candidates) == 0 {
				t.Errorf("batch %q lists no candidates", tc.term)
			}
		})
	}
}

// A box without a stated count is a candidate to review, never the pick for a
// counted request.
func TestEroskiBatchUnknownCountIsCandidate(t *testing.T) {
	var rows []batchRow
	runJSON(t, &rows, "batch", "huevos 12 unidades", "--json", "--candidates", "10")
	for _, c := range rows[0].Candidates {
		if c.ID == "900005" {
			if c.Passed || c.RejectReason != "count unknown" {
				t.Fatalf("900005 has no count: passed=%v reason=%q", c.Passed, c.RejectReason)
			}
			return
		}
	}
	t.Fatal("900005 missing from candidates")
}

// `grocery search` returns the 12-egg box with the price the page showed.
func TestEroskiSearchKeepsStorePrice(t *testing.T) {
	var hits []struct {
		ID    string  `json:"id"`
		Name  string  `json:"name"`
		Price float64 `json:"price"`
	}
	runJSON(t, &hits, "search", "huevos 12 unidades", "--json")
	for _, h := range hits {
		if h.ID == "900002" {
			if h.Price != 2.95 || !strings.Contains(h.Name, "12 uds") {
				t.Fatalf("900002 = %+v", h)
			}
			return
		}
	}
	t.Fatalf("search lost the 12-egg box: %+v", hits)
}

// A box sold as a range ("6-12 uds") or without a count is listed for review,
// never picked, even when cheaper per egg.
func TestEroskiBatchKeepsUnclearForReview(t *testing.T) {
	var rows []batchRow
	runJSON(t, &rows, "batch", "huevos 12 unidades", "--json", "--candidates", "10")
	reasons := map[string]string{}
	for _, c := range rows[0].Candidates {
		if c.Passed {
			reasons[c.ID] = "passed"
		} else {
			reasons[c.ID] = c.RejectReason
		}
	}
	for id, want := range map[string]string{
		"900005": "count unknown",
		"900007": "pack size unclear",
	} {
		if reasons[id] != want {
			t.Errorf("%s: %q, want %q", id, reasons[id], want)
		}
	}
}

// Alcampo reports €/kg for every hit. That reference unit is no sale size, so it
// must not make an unsized "Arroz" look like the exact 1kg pack: the 900 g pack
// at €2/kg wins, as it did before #5.
func TestAlcampoReferenceUnitIsNotASaleSize(t *testing.T) {
	var rows []batchRow
	runJSON(t, &rows, "--store", "alcampo", "batch", "arroz 1kg", "--json", "--candidates", "10")
	if rows[0].Product == nil || rows[0].Product.ID != "near" {
		t.Fatalf("batch arroz 1kg = %+v, want near", rows[0].Product)
	}
}

// A qualifier in the name is no homonym by itself: "Leche de vaca" is milk and
// "Vinagre de vino blanco" is vinegar. With the exact litre on offer, batch buys
// it rather than a cheaper half litre or a dearer litre of another brand.
func TestEroskiBatchKeepsQualifiedExactSize(t *testing.T) {
	cases := []struct{ page, term, want string }{
		{"eroski_synthetic_leche_vaca.html", "leche 1 L", "900301"},
		{"eroski_synthetic_leche_vaca.html", "leche 1 litro", "900301"},
		// The archived guest search from T3 (#14), not a synthetic page.
		{"eroski_archived_vinagre.html", "vinagre 1 L", "318410"},
		{"eroski_archived_vinagre.html", "vinagre 1 litro", "318410"},
	}
	for _, tc := range cases {
		var rows []batchRow
		runPage(t, tc.page, &rows, "batch", tc.term, "--json", "--candidates", "10")
		got := ""
		if rows[0].Product != nil {
			got = rows[0].Product.ID
		}
		if got != tc.want {
			t.Errorf("batch %q on %s = %q, want %q; candidates %+v", tc.term, tc.page, got, tc.want, rows[0].Candidates)
		}
	}
}

// A range says neither the exact size nor what the price buys. "tomate 1kg"
// keeps main's pick, the 900 g tray at €2/kg, over an 800-1000 g tray read as
// exactly 1 kg; and a tray of "entre 4 y 6" kiwis is no count of six.
func TestEroskiBatchRangesAreNotExact(t *testing.T) {
	for term, want := range map[string]string{
		"tomate 1kg":      "900402",
		"kiwi 6 unidades": "900202",
	} {
		var rows []batchRow
		runJSON(t, &rows, "batch", term, "--json", "--candidates", "10")
		got := ""
		if rows[0].Product != nil {
			got = rows[0].Product.ID
		}
		if got != want {
			t.Errorf("batch %q = %q, want %q; candidates %+v", term, got, want, rows[0].Candidates)
		}
	}
}
