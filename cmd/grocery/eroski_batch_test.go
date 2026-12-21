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

// eroskiFixtures answers every Eroski search with a synthetic page from testdata,
// chosen by the query, so the CLI runs its normal path without the network.
type eroskiFixtures struct{ t *testing.T }

func (f eroskiFixtures) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "supermercado.eroski.es" {
		f.t.Fatalf("unexpected request to %s", req.URL.Host)
	}
	name := "huevos"
	if strings.Contains(req.URL.Query().Get("q"), "leche") {
		name = "leche"
	}
	body, err := os.ReadFile("testdata/eroski_synthetic_" + name + ".html")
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
	saved := http.DefaultTransport
	http.DefaultTransport = eroskiFixtures{t}
	defer func() { http.DefaultTransport = saved }()

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	done := make(chan []byte)
	go func() { b, _ := io.ReadAll(r); done <- b }()
	run(append([]string{"--store", "eroski"}, args...))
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
