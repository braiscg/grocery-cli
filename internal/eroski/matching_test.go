package eroski

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jgalea/grocery-cli/internal/match"
	"github.com/jgalea/grocery-cli/internal/store"
)

// fixtureTransport answers every request with a file from testdata, so the
// adapter runs its real parsing without touching the network.
type fixtureTransport struct{ path string }

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := os.ReadFile(f.path)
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

func searchFixture(t *testing.T, fixture, term string) []store.Hit {
	t.Helper()
	c := New("eroski", t.Logf)
	c.http = &http.Client{Transport: fixtureTransport{path: "testdata/" + fixture}}
	hits, err := c.Search(term, 10, false)
	if err != nil {
		t.Fatalf("Search(%q): %v", term, err)
	}
	if len(hits) == 0 {
		t.Fatalf("Search(%q): no hits from %s", term, fixture)
	}
	return hits
}

// batch resolves a term the way `grocery batch` and the MCP batch tool do:
// Search, then match.Select over the hits.
func TestBatchResolvesQuantities(t *testing.T) {
	cases := []struct {
		fixture, term, wantID string
	}{
		// The case from the brief: «huevos 12 unidades» returned null.
		{"synthetic_search_huevos.html", "huevos 12 unidades", "900002"},
		{"synthetic_search_huevos.html", "huevos 12 uds", "900002"},
		{"synthetic_search_huevos.html", "huevos 12", "900002"},
		{"synthetic_search_huevos.html", "docena de huevos", "900002"},
		{"synthetic_search_huevos.html", "huevos 6 unidades", "900001"},
		{"synthetic_search_huevos.html", "huevos 24 unidades", "900003"},
		{"synthetic_search_leche.html", "leche 1 litro", "900101"},
		{"synthetic_search_leche.html", "leche entera 1 litro", "900103"},
		{"synthetic_search_leche.html", "leche entera 6 litros", "900103"},
		{"synthetic_search_leche.html", "leche desnatada 500 ml", "900105"},
	}
	for _, tc := range cases {
		t.Run(tc.term, func(t *testing.T) {
			hits := searchFixture(t, tc.fixture, tc.term)
			got, ok := match.Select(tc.term, hits)
			if !ok {
				for _, r := range match.TopCandidates(tc.term, hits, len(hits)) {
					t.Logf("  %s %q passed=%v %s", r.Hit.ID, r.Hit.Name, r.Passed, r.RejectReason)
				}
				t.Fatalf("batch %q = null, want %s", tc.term, tc.wantID)
			}
			if got.ID != tc.wantID {
				t.Fatalf("batch %q = %s %q, want %s", tc.term, got.ID, got.Name, tc.wantID)
			}
		})
	}
}

// Every egg box must expose its count and a per-egg price derived from the
// price Eroski served; nothing is filled in for boxes without a count.
func TestSearchExposesEggCountAndUnitPrice(t *testing.T) {
	hits := searchFixture(t, "synthetic_search_huevos.html", "huevos")
	want := map[string]float64{"900001": 6, "900002": 12, "900003": 24, "900004": 12}
	for _, h := range hits {
		size := match.ParseSize(h.Name, h.Unit, h.PricePerUnit)
		if size.Count != want[h.ID] {
			t.Errorf("%s %q: count %v, want %v", h.ID, h.Name, size.Count, want[h.ID])
		}
		v, unit, ok := match.EffectivePerUnit(h)
		if !ok || unit != "each" {
			t.Errorf("%s %q: per-unit %v %q ok=%v, want €/each", h.ID, h.Name, v, unit, ok)
			continue
		}
		if diff := v*want[h.ID] - h.Price; diff > 0.001 || diff < -0.001 {
			t.Errorf("%s: per-egg %.4f × %v ≠ pack price %.2f", h.ID, v, want[h.ID], h.Price)
		}
	}
}

func TestSearchExposesMilkVolume(t *testing.T) {
	hits := searchFixture(t, "synthetic_search_leche.html", "leche")
	wantML := map[string]float64{"900101": 1000, "900102": 1000, "900103": 6000, "900104": 1500, "900105": 500}
	for _, h := range hits {
		size := match.ParseSize(h.Name, h.Unit, h.PricePerUnit)
		if size.ML != wantML[h.ID] {
			t.Errorf("%s %q: %v ml, want %v", h.ID, h.Name, size.ML, wantML[h.ID])
		}
		if _, unit, ok := match.EffectivePerUnit(h); !ok || unit != "L" {
			t.Errorf("%s %q: no €/L figure", h.ID, h.Name)
		}
	}
}

// Ambiguous terms keep their alternatives: «leche» passes several milks and
// batch --candidates lists them, each with the store's own price untouched.
func TestAmbiguousTermKeepsCandidates(t *testing.T) {
	hits := searchFixture(t, "synthetic_search_leche.html", "leche")
	byID := map[string]store.Hit{}
	for _, h := range hits {
		byID[h.ID] = h
	}
	passed := 0
	for _, r := range match.TopCandidates("leche", hits, len(hits)) {
		if r.Hit != byID[r.Hit.ID] {
			t.Errorf("candidate %s was altered: %+v vs %+v", r.Hit.ID, r.Hit, byID[r.Hit.ID])
		}
		if r.Passed {
			passed++
		}
	}
	if passed < 2 {
		t.Fatalf("«leche» should keep several passing candidates, got %d", passed)
	}
	if strings.TrimSpace(byID["900101"].Name) == "" {
		t.Fatal("fixture lost its names")
	}
}
