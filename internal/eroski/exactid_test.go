package eroski

import (
	"errors"
	"strings"
	"testing"

	"github.com/jgalea/grocery-cli/internal/store"
)

// exactID runs one Search for id against page and picks the exact ID from it.
func exactID(t *testing.T, page, id string) (*store.Hit, int, error) {
	t.Helper()
	f := newFake(t, route{body: page})
	c := f.client()
	hits, err := c.Search(id, 0, false)
	if err != nil {
		return nil, len(f.requests), err
	}
	hit, err := c.ExactID(hits, id)
	return hit, len(f.requests), err
}

// The synthetic page answers a search for 900001 with two tiles, 0900001
// first. Each ID picks its own tile, text for text, from one request.
func TestExactIDPicksOnlyTheSameText(t *testing.T) {
	page := fixture(t, "search_exact_id.html")
	cases := []struct{ id, name string }{
		{"900001", "Producto ficticio A, 1 kg"},
		{"0900001", "Producto ficticio B, 500 g"},
	}
	for _, tc := range cases {
		hit, reqs, err := exactID(t, page, tc.id)
		if err != nil || reqs != 1 {
			t.Fatalf("%s: err=%v in %d requests", tc.id, err, reqs)
		}
		if hit == nil || hit.ID != tc.id || hit.Name != tc.name || !hit.Available {
			t.Fatalf("%s: hit = %+v", tc.id, hit)
		}
	}
	hit, reqs, err := exactID(t, page, "900001")
	if err != nil || reqs != 1 || hit.Price != 1.95 {
		t.Fatalf("hit=%+v err=%v reqs=%d, want the observed 1.95", hit, err, reqs)
	}
}

// An ID that is not on the page is unconfirmed, not an error, and costs no
// further request.
func TestExactIDNotOnThePage(t *testing.T) {
	page := fixture(t, "search_exact_id.html")
	for _, id := range []string{"900002", "00900001", "90000"} {
		hit, reqs, err := exactID(t, page, id)
		if hit != nil || err != nil || reqs != 1 {
			t.Fatalf("%s: hit=%+v err=%v reqs=%d, want nil, nil, 1", id, hit, err, reqs)
		}
	}
	hit, reqs, err := exactID(t, fixture(t, "search_empty.html"), "900001")
	if hit != nil || err != nil || reqs != 1 {
		t.Fatalf("empty page: hit=%+v err=%v reqs=%d", hit, err, reqs)
	}
}

// When the link and the analytics of a tile disagree about the wanted ID, the
// page does not say which product it shows.
func TestExactIDInconsistentTile(t *testing.T) {
	page := fixture(t, "search_exact_id.html")
	cases := map[string]string{
		"link names another product":     strings.Replace(page, "productdetail/900001-", "productdetail/900009-", 1),
		"link is not a product page":     strings.Replace(page, "/es/productdetail/900001-producto-ficticio/", "/es/search/", 1),
		"analytics name another product": strings.Replace(page, "&quot;item_id&quot;:&quot;900001&quot;", "&quot;item_id&quot;:&quot;900009&quot;", 1),
	}
	for name, body := range cases {
		if body == page {
			t.Fatalf("%s: fixture changed", name)
		}
		hit, reqs, err := exactID(t, body, "900001")
		if !errors.Is(err, ErrIdentity) || hit != nil || reqs != 1 {
			t.Fatalf("%s: hit=%+v err=%v reqs=%d, want ErrIdentity", name, hit, err, reqs)
		}
	}
}

func TestExactIDTwice(t *testing.T) {
	h := store.Hit{ID: "900001", URL: "https://supermercado.eroski.es/es/productdetail/900001-a/"}
	if _, err := (&Client{}).ExactID([]store.Hit{h, h}, "900001"); !errors.Is(err, ErrIdentity) {
		t.Fatalf("err = %v, want ErrIdentity", err)
	}
}

// Only an ordinary product page of the shop names a product; the link is read
// as text and never followed.
func TestLinkID(t *testing.T) {
	cases := map[string]string{
		"https://supermercado.eroski.es:443/es/productdetail/0900001-producto-ficticio/": "0900001",
		"https://supermercado.eroski.es/es/productdetail/900001-producto-ficticio/":      "900001",
		"https://supermercado.eroski.es/es/productdetail/900001-producto-ficticio":       "900001",
		"/es/productdetail/900001-producto-ficticio/":                                    "900001",

		"https://evil.example/es/productdetail/900001-producto-ficticio/":                "",
		"https://supermercado.eroski.es.evil.example/es/productdetail/900001-x/":         "",
		"https://evil.example/https://supermercado.eroski.es/es/productdetail/900001-x/": "",
		"//supermercado.eroski.es/es/productdetail/900001-x/":                            "",
		"http://supermercado.eroski.es/es/productdetail/900001-x/":                       "",
		"https://supermercado.eroski.es:8443/es/productdetail/900001-x/":                 "",
		"https://user@supermercado.eroski.es/es/productdetail/900001-x/":                 "",
		"https://supermercado.eroski.es/promo/es/productdetail/900001-x/":                "",
		"https://supermercado.eroski.es/es/productdetail/900001-x/reviews/":              "",
		"https://supermercado.eroski.es/es/productdetail/900001-x/?ratingsZone=true":     "",
		"https://supermercado.eroski.es/es/productdetail/900001-x/#top":                  "",
		"https://supermercado.eroski.es/es/productdetail/900001/":                        "",
		"https://supermercado.eroski.es/es/productdetail/900001-x%2Fy/":                  "",
		"https://supermercado.eroski.es/es/productdetail/900001-producto%20ficticio/":    "",
		"/es/productdetail/900001-producto%20ficticio/":                                  "",
		"/es/productdetail/900001-producto ficticio/":                                    "",
		"/es/productdetail/9000%301-x/":                                                  "",
		"/es/productdetail/900001-%78/":                                                  "",
		"es/productdetail/900001-x/":                                                     "",
		"javascript:alert(1)//supermercado.eroski.es/es/productdetail/900001-x/":         "",
		"": "",
	}
	for href, want := range cases {
		if got := linkID(href); got != want {
			t.Errorf("linkID(%q) = %q, want %q", href, got, want)
		}
	}
}

// T3 already rejects one product in two tiles as changed markup, before any
// exact selection: a failure, never unconfirmed and never a match.
func TestExactIDDuplicateTileFailsInT3(t *testing.T) {
	page := fixture(t, "search_exact_id.html")
	i := strings.Index(page, `<div class="col border-0 product-item-lineal item-type-1"><div class="product-item"><h2 class="product-title"><a class="product-title-link" data-metrics="{&quot;event&quot;:&quot;select_item&quot;,&quot;ecommerce&quot;:{&quot;currency&quot;:&quot;EUR&quot;,&quot;items&quot;:[{&quot;price&quot;:1.95`)
	j := strings.Index(page, `</div></body>`)
	if i < 0 || j < i {
		t.Fatal("fixture changed")
	}
	tile := page[i:j]
	dup := strings.Replace(page[:j]+tile+page[j:], "(2)", "(3)", 1)
	hit, reqs, err := exactID(t, dup, "900001")
	if !errors.Is(err, ErrMarkupChanged) || hit != nil || reqs != 1 {
		t.Fatalf("hit=%+v err=%v reqs=%d, want ErrMarkupChanged in 1 request", hit, err, reqs)
	}
}
