package eroski

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jgalea/grocery-cli/internal/store"
)

// route is one canned answer. A non-empty location sets the Location header;
// each setCookie value becomes a Set-Cookie header.
type route struct {
	status    int
	body      string
	location  string
	setCookie []string
}

// fakeEroski serves canned answers for supermercado.eroski.es, in order.
type fakeEroski struct {
	t        *testing.T
	routes   []route
	requests []*http.Request
	gate     *gate
	slept    time.Duration
}

func newFake(t *testing.T, routes ...route) *fakeEroski {
	f := &fakeEroski{t: t, routes: routes}
	clock := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	f.gate = &gate{
		now:   func() time.Time { return clock },
		sleep: func(d time.Duration) { f.slept += d; clock = clock.Add(d) },
	}
	return f
}

func (f *fakeEroski) client() *Client {
	f.t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	f.t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	return newClient("eroski", &http.Client{Transport: rewrite{target}}, f.gate)
}

func (f *fakeEroski) serve(w http.ResponseWriter, r *http.Request) {
	f.requests = append(f.requests, r)
	if len(f.routes) == 0 {
		f.t.Errorf("unexpected request %s", r.URL)
		w.WriteHeader(http.StatusTeapot)
		return
	}
	rt := f.routes[0]
	f.routes = f.routes[1:]
	if rt.location != "" {
		w.Header().Set("Location", rt.location)
	}
	for _, c := range rt.setCookie {
		w.Header().Add("Set-Cookie", c)
	}
	if rt.status == 0 {
		rt.status = http.StatusOK
	}
	w.WriteHeader(rt.status)
	_, _ = w.Write([]byte(rt.body))
}

// rewrite sends Eroski requests to the test server and refuses any other host,
// so no test can reach the network.
type rewrite struct{ target *url.URL }

func (rw rewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Hostname() != host {
		return nil, errors.New("request left Eroski's host: " + r.URL.String())
	}
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = rw.target.Scheme, rw.target.Host
	return http.DefaultTransport.RoundTrip(r)
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSearchFirstPage(t *testing.T) {
	f := newFake(t, route{body: fixture(t, "search_page0.html")})
	hits, err := f.client().Search("vinagre", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 3 || len(f.requests) != 1 {
		t.Fatalf("got %d hits in %d requests, want 3 in 1", len(hits), len(f.requests))
	}
	h := hits[0]
	if h.ID != "318410" || h.Name != "Vinagre de vino blanco EROSKI basic, botella 1 litro" ||
		h.Price != 0.65 || h.Currency != "EUR" || h.Brand != "E.BASIC" || !h.Available ||
		h.URL != "https://supermercado.eroski.es:443/es/productdetail/318410-vinagre-de-vino-blanco-eroski-basic-botella-1-litro/" {
		t.Fatalf("first hit = %+v", h)
	}
	if got := f.requests[0].URL.Query().Get("q"); got != "vinagre" {
		t.Fatalf("query q=%q", got)
	}
}

func TestSearchLimit(t *testing.T) {
	f := newFake(t, route{body: fixture(t, "search_page0.html")})
	hits, err := f.client().Search("vinagre", 2, false)
	if err != nil || len(hits) != 2 {
		t.Fatalf("hits=%d err=%v, want 2", len(hits), err)
	}
}

func TestSearchZeroResults(t *testing.T) {
	f := newFake(t, route{body: fixture(t, "search_empty.html")})
	hits, err := f.client().Search("xyzzy", 5, false)
	if err != nil || hits == nil || len(hits) != 0 {
		t.Fatalf("hits=%v err=%v, want empty and no error", hits, err)
	}
}

// firstTileStart opens the first product tile's container in the fixture.
const firstTileStart = `<div class="col border-0 product-item-lineal item-type-1`

// tiles returns the fixture's tile containers, each up to the next tile.
func tiles(t *testing.T, page string) []string {
	t.Helper()
	var spans []string
	for i := strings.Index(page, firstTileStart); i >= 0; {
		j := strings.Index(page[i+1:], `<div class="col border-0 product-item-lineal item-type-`)
		if j < 0 {
			return spans
		}
		spans = append(spans, page[i:i+1+j])
		i += 1 + j
	}
	t.Fatal("fixture changed: tiles not found")
	return nil
}

// wrap puts open and close around the first copy of part in page. Comments do
// not nest, so part loses its own comments first.
func wrap(page, part, open, close string) string {
	bare := regexp.MustCompile(`(?s)<!--.*?-->`).ReplaceAllString(part, "")
	return strings.Replace(page, part, open+bare+close, 1)
}

// TestSearchSkipsTilesABrowserNeverShows keeps a tile that is commented out
// or inside an inert <template> out of the results, without inventing an
// article or its stock.
func TestSearchSkipsTilesABrowserNeverShows(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	first := tiles(t, page0)[0]
	cases := []struct {
		name string
		body string
	}{
		{"first tile commented out", wrap(page0, first, "<!--", "-->")},
		{"first tile in an inert template", wrap(page0, first, "<template>", "</template>")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t, route{body: tc.body})
			hits, err := f.client().Search("vinagre", 0, false)
			if err != nil {
				t.Fatal(err)
			}
			if len(hits) != 2 || hits[0].ID != "302497" || hits[1].ID == "318410" {
				t.Fatalf("hits = %+v, want the second and third tiles only", hits)
			}
			for i, h := range hits {
				if !h.Available {
					t.Fatalf("tile %d lost its stock: %+v", i, h)
				}
			}
		})
	}
}

func TestSearchErrors(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	empty := fixture(t, "search_empty.html")
	// secondTile is the second product's title link, to break one tile only.
	const secondTile = `<a class="product-title-link" data-metrics="{&quot;event&quot;:&quot;select_item&quot;,&quot;ecommerce&quot;:{&quot;currency&quot;:&quot;EUR&quot;,&quot;items&quot;:[{&quot;price&quot;:1.28`
	if !strings.Contains(page0, secondTile) {
		t.Fatal("fixture changed: second tile's title link not found")
	}
	if !strings.Contains(page0, firstTileStart) {
		t.Fatal("fixture changed: first tile not found")
	}
	i := strings.Index(page0, secondTile)
	secondLink := page0[i : i+strings.Index(page0[i:], "</a>")+len("</a>")]
	cases := []struct {
		name   string
		routes []route
		want   error
		status int
	}{
		{name: "http 500", routes: []route{{status: 500, body: "oops"}}, status: 500},
		{name: "http 404", routes: []route{{status: 404}}, status: 404},
		{name: "http 403", routes: []route{{status: 403}}, want: store.ErrBlocked, status: 403},
		{name: "http 429", routes: []route{{status: 429}}, want: store.ErrBlocked, status: 429},
		{name: "captcha with 200", routes: []route{{body: fixture(t, "captcha.html")}}, want: store.ErrBlocked},

		{name: "every title link renamed", routes: []route{{body: strings.ReplaceAll(page0, `class="product-title-link"`, `class="product-name-link"`)}}, want: ErrMarkupChanged},
		{name: "one title link renamed", routes: []route{{body: strings.Replace(page0, secondTile, strings.Replace(secondTile, "product-title-link", "product-name-link", 1), 1)}}, want: ErrMarkupChanged},
		{name: "one tile container renamed", routes: []route{{body: strings.Replace(page0, "product-item-lineal item-type-1", "product-card item-type-1", 1)}}, want: ErrMarkupChanged},
		{name: "count header gone", routes: []route{{body: strings.Replace(page0, "product-lineal-title", "lineal-title", 1)}}, want: ErrMarkupChanged},
		{name: "count header without number", routes: []route{{body: strings.Replace(page0, " (68)</h1>", "</h1>", 1)}}, want: ErrMarkupChanged},
		{name: "count below tiles", routes: []route{{body: strings.Replace(page0, " (68)</h1>", " (2)</h1>", 1)}}, want: ErrMarkupChanged},
		{name: "count zero with tiles", routes: []route{{body: strings.Replace(page0, " (68)</h1>", " (0)</h1>", 1)}}, want: ErrMarkupChanged},
		{name: "count without tiles", routes: []route{{body: strings.Replace(empty, " (0)</h1>", " (12)</h1>", 1)}}, want: ErrMarkupChanged},
		{name: "count header commented out", routes: []route{{body: strings.Replace(strings.Replace(page0, `<h1 class="product-lineal-title">`, `<!--<h1 class="product-lineal-title">`, 1), " (68)</h1>", " (68)</h1>-->", 1)}}, want: ErrMarkupChanged},
		{name: "count header in an inert template", routes: []route{{body: strings.Replace(strings.Replace(page0, `<h1 class="product-lineal-title">`, `<template><h1 class="product-lineal-title">`, 1), " (68)</h1>", " (68)</h1></template>", 1)}}, want: ErrMarkupChanged},
		{name: "two count headers", routes: []route{{body: strings.Replace(page0, `<h1 class="product-lineal-title">`, `<h1 class="product-lineal-title">(3)</h1><h1 class="product-lineal-title">`, 1)}}, want: ErrMarkupChanged},
		{name: "every tile commented out", routes: []route{{body: wrap(page0, page0[strings.Index(page0, firstTileStart):strings.Index(page0, "</body>")], "<!--", "-->")}}, want: ErrMarkupChanged},
		{name: "title link commented out", routes: []route{{body: wrap(page0, secondLink, "<!--", "-->")}}, want: ErrMarkupChanged},
		{name: "title link in an inert template", routes: []route{{body: wrap(page0, secondLink, "<template>", "</template>")}}, want: ErrMarkupChanged},
		{name: "metrics attribute gone", routes: []route{{body: strings.ReplaceAll(page0, "data-metrics=", "data-analytics=")}}, want: ErrMarkupChanged},
		{name: "metrics not JSON", routes: []route{{body: strings.Replace(page0, "{&quot;event&quot;", "{event", 1)}}, want: ErrMarkupChanged},
		{name: "visible price gone", routes: []route{{body: strings.Replace(page0, `class="price-offer-now"`, `class="price-now-v2"`, 1)}}, want: ErrMarkupChanged},
		{name: "previous price gone", routes: []route{{body: strings.Replace(page0, `class="price-before"`, `class="price-old"`, 1)}}, want: ErrMarkupChanged},
		{name: "two visible prices", routes: []route{{body: strings.Replace(page0, `<span class="price-offer-now"> 0,65</span>`, `<span class="price-offer-now"> 0,65</span><span class="price-offer-now"> 0,99</span>`, 1)}}, want: ErrMarkupChanged},
		{name: "visible price disagrees", routes: []route{{body: strings.Replace(page0, "> 0,65<", "> 0,75<", 1)}}, want: ErrMarkupChanged},
		{name: "duplicate product", routes: []route{{body: strings.ReplaceAll(page0, "302497", "318410")}}, want: ErrMarkupChanged},

		{name: "redirect not followed", routes: []route{{status: 302, location: "/es/search/results/?q=vinagre&x=1"}}, status: 302},
		{name: "redirect carrying a captcha", routes: []route{{status: 302, location: "/es/search/results/?q=vinagre&x=1", body: fixture(t, "captcha.html")}}, want: store.ErrBlocked},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t, tc.routes...)
			hits, err := f.client().Search("vinagre", 5, false)
			if err == nil {
				t.Fatalf("got %d hits and no error", len(hits))
			}
			if hits != nil {
				t.Fatalf("got hits %v alongside error %v", hits, err)
			}
			if tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if tc.status != 0 {
				var he *HTTPError
				if !errors.As(err, &he) || he.Status != tc.status {
					t.Fatalf("err = %v, want HTTP %d", err, tc.status)
				}
			}
		})
	}
}

func TestSearchOfferKeepsVisiblePriceWithoutCrossCheck(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	// First tile on offer: a previous price, and a visible price the analytics
	// payload does not repeat. No archived page shows this case.
	offer := strings.Replace(page0, `<span class="price-before"></span>`, `<span class="price-before">0,80</span>`, 1)
	offer = strings.Replace(offer, "> 0,65<", "> 0,59<", 1)
	f := newFake(t, route{body: offer})
	hits, err := f.client().Search("vinagre", 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if hits[0].Price != 0.59 {
		t.Fatalf("offer price = %v, want the visible 0.59", hits[0].Price)
	}
}

func TestSearchStockOnlyFromTheTilesOwnForm(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	cases := []struct {
		name string
		body string
	}{
		{"add control gone", strings.Replace(page0, `class="update toAddProduct"`, `class="update"`, 1)},
		{"add block bound to another product", strings.Replace(page0, `id="item-list-318410"`, `id="item-list-999"`, 1)},
		{"add block gone", strings.Replace(page0, `id="item-list-318410"`, `id="item-list"`, 1)},
		{"lookalike class", strings.Replace(page0, `class="update toAddProduct"`, `class="update toAddProductDisabled"`, 1)},
		{"control outside the form", strings.Replace(page0, `<a style="display: inline-block;" rel="nofollow" class="update toAddProduct">Añadir</a></form>`, `</form><a class="update toAddProduct">Añadir</a>`, 1)},
		{"two add blocks", strings.Replace(page0, `<div class="add-product-btn added-to-cart touchpin-product-cart" id="item-list-318410">`, `<div class="add-product-btn added-to-cart touchpin-product-cart" id="item-list-318410"><form><a class="toAddProduct">Añadir</a></form></div><div class="add-product-btn added-to-cart touchpin-product-cart" id="item-list-318410">`, 1)},
		{"two controls", strings.Replace(page0, `class="update toAddProduct">Añadir</a>`, `class="update toAddProduct">Añadir</a><a class="toAddProduct">Añadir</a>`, 1)},
		{"control on a span", strings.Replace(page0, `<a style="display: inline-block;" rel="nofollow" class="update toAddProduct">Añadir</a>`, `<span class="update toAddProduct">Añadir</span>`, 1)},
		{"block without its own form", strings.Replace(page0, `id="item-list-318410"><form`, `id="item-list-318410"></div><div><form`, 1)},
		{"control with disabled attribute", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" disabled>Añadir`, 1)},
		{"control with disabled=disabled", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" disabled="disabled">Añadir`, 1)},
		{"control with aria-disabled", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" aria-disabled="true">Añadir`, 1)},
		{"control with disabled class", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct disabled">Añadir`, 1)},
		{"aria-disabled with spaces around =", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" aria-disabled = "true">Añadir`, 1)},
		{"aria-disabled unquoted", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" aria-disabled=true>Añadir`, 1)},
		{"ARIA-DISABLED upper case", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" ARIA-DISABLED="true">Añadir`, 1)},
		{"aria-disabled single quotes", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" aria-disabled='true'>Añadir`, 1)},
		{"aria-disabled TRUE padded", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" aria-disabled=" TRUE ">Añadir`, 1)},
		{"aria-disabled as character reference", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" aria-disabled="&#116;rue">Añadir`, 1)},
		{"aria-disabled duplicated true then false", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" aria-disabled="true" aria-disabled="false">Añadir`, 1)},
		{"aria-disabled duplicated false then true", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" aria-disabled="false" aria-disabled="true">Añadir`, 1)},
		{"aria-disabled across line breaks", strings.Replace(page0, `class="update toAddProduct">Añadir`, "class=\"update toAddProduct\" aria-disabled\n=\ntrue>Añadir", 1)},
		{"DISABLED upper case", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" DISABLED>Añadir`, 1)},
		{"disabled with spaces and empty value", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" disabled = "">Añadir`, 1)},
		{"duplicated class with disabled", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" class="disabled">Añadir`, 1)},
		{"only link inside a JSON script", strings.Replace(page0, `<a style="display: inline-block;" rel="nofollow" class="update toAddProduct">Añadir</a>`, `<script type="application/json">{"html":"<a class='update toAddProduct'>Añadir</a>"}</script>`, 1)},
		{"whole add block commented out", strings.Replace(strings.Replace(page0, `<div class="add-product-btn added-to-cart touchpin-product-cart" id="item-list-318410">`, `<!--<div class="add-product-btn added-to-cart touchpin-product-cart" id="item-list-318410">`, 1), `class="update toAddProduct">Añadir</a></form></div>`, `class="update toAddProduct">Añadir</a></form></div>-->`, 1)},
		{"toAddProduct only in a duplicated class", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update" class="update toAddProduct">Añadir`, 1)},
		{"class names joined by a no-break space reference", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update&nbsp;toAddProduct">Añadir`, 1)},
		{"only control inside an inert template", strings.Replace(page0, `<a style="display: inline-block;" rel="nofollow" class="update toAddProduct">Añadir</a>`, `<template><a class="update toAddProduct">Añadir</a></template>`, 1)},
		{"control is an SVG link", strings.Replace(page0, `<a style="display: inline-block;" rel="nofollow" class="update toAddProduct">Añadir</a>`, `<svg><a class="update toAddProduct">Añadir</a></svg>`, 1)},
		{"form inside an inert template", strings.Replace(strings.Replace(page0, `id="item-list-318410"><form`, `id="item-list-318410"><template><form`, 1), `class="update toAddProduct">Añadir</a></form>`, `class="update toAddProduct">Añadir</a></form></template>`, 1)},
		{"inert control", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" inert>Añadir`, 1)},
		{"inert control with empty value", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" inert="">Añadir`, 1)},
		{"INERT control upper case", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" INERT>Añadir`, 1)},
		{"inert form", strings.Replace(page0, `id="item-list-318410"><form`, `id="item-list-318410"><form inert`, 1)},
		{"inert add block", strings.Replace(page0, `class="add-product-btn added-to-cart touchpin-product-cart" id="item-list-318410"`, `class="add-product-btn added-to-cart touchpin-product-cart" id="item-list-318410" inert="inert"`, 1)},
		{"inert tile", strings.Replace(page0, firstTileStart, `<div inert class="col border-0 product-item-lineal item-type-1`, 1)},
		{"id on another element", strings.Replace(page0, `class="add-product-btn added-to-cart touchpin-product-cart" id="item-list-318410"`, `class="added-to-cart" id="item-list-318410"`, 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.body == page0 {
				t.Fatal("the variant did not change the fixture")
			}
			f := newFake(t, route{body: tc.body})
			hits, err := f.client().Search("vinagre", 0, false)
			if err != nil {
				t.Fatal(err)
			}
			if len(hits) != 3 || hits[0].ID != "318410" || hits[0].Price != 0.65 {
				t.Fatalf("hits = %+v, want the first tile kept with its price", hits)
			}
			if hits[0].Available {
				t.Fatalf("first tile reported available: %+v", hits[0])
			}
			if !hits[1].Available || !hits[2].Available {
				t.Fatalf("other tiles lost their stock: %+v", hits[1:])
			}
		})
	}
}

// TestSearchInertListKeepsArticlesWithoutStock covers inert on an ancestor of
// every tile: the articles and prices stay, but no stock is confirmed.
func TestSearchInertListKeepsArticlesWithoutStock(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	for _, inert := range []string{` inert`, ` inert=""`, ` Inert="false"`} {
		t.Run(inert, func(t *testing.T) {
			body := strings.Replace(page0, `<div id="productListZone"`, `<div id="productListZone"`+inert, 1)
			if body == page0 {
				t.Fatal("the variant did not change the fixture")
			}
			f := newFake(t, route{body: body})
			hits, err := f.client().Search("vinagre", 0, false)
			if err != nil {
				t.Fatal(err)
			}
			if len(hits) != 3 || hits[0].Price != 0.65 {
				t.Fatalf("hits = %+v, want the three tiles with their prices", hits)
			}
			for i, h := range hits {
				if h.Available {
					t.Fatalf("tile %d reported available under an inert list: %+v", i, h)
				}
			}
		})
	}
}

// TestSearchStockEnabledControlVariants keeps equivalent markup of an enabled
// control available, so the disabled cases above are told apart from it.
func TestSearchStockEnabledControlVariants(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	cases := []struct {
		name string
		body string
	}{
		{"archived markup", page0},
		{"aria-disabled false", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" aria-disabled="false">Añadir`, 1)},
		{"aria-disabled false with spaces", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class="update toAddProduct" aria-disabled = false>Añadir`, 1)},
		{"quoted value holding >", strings.Replace(page0, `class="update toAddProduct">Añadir`, `title="a>b" class="update toAddProduct">Añadir`, 1)},
		{"single-quoted class", strings.Replace(page0, `class="update toAddProduct">Añadir`, `class='update toAddProduct'>Añadir`, 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake(t, route{body: tc.body})
			hits, err := f.client().Search("vinagre", 0, false)
			if err != nil {
				t.Fatal(err)
			}
			for i, h := range hits {
				if !h.Available {
					t.Fatalf("tile %d reported unavailable: %+v", i, h)
				}
			}
		})
	}
}

func TestBlockStopsLaterRequests(t *testing.T) {
	f := newFake(t, route{status: 403})
	c := f.client()
	if _, err := c.Search("vinagre", 0, false); !errors.Is(err, store.ErrBlocked) {
		t.Fatalf("first err = %v", err)
	}
	// A new client shares the gate, as each CLI or MCP call builds its own.
	other := newClient("eroski", &http.Client{Transport: c.http.Transport}, f.gate)
	for _, cl := range []*Client{c, other} {
		if _, err := cl.Search("leche", 0, false); !errors.Is(err, store.ErrBlocked) {
			t.Fatalf("later err = %v, want ErrBlocked", err)
		}
	}
	if len(f.requests) != 1 {
		t.Fatalf("made %d requests after a block, want only the first", len(f.requests))
	}
}

func TestRedirectIsNeverFollowed(t *testing.T) {
	f := newFake(t,
		route{status: 301, location: "/es/search/results/?q=vinagre&x=1"},
		route{body: fixture(t, "search_page0.html")},
	)
	_, err := f.client().Search("vinagre", 0, false)
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 301 {
		t.Fatalf("err = %v, want HTTP 301", err)
	}
	if len(f.requests) != 1 {
		t.Fatalf("made %d requests, want only the first", len(f.requests))
	}
}

func TestOneRequestPerSecond(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	f := newFake(t, route{body: page0}, route{body: page0}, route{body: page0})
	c := f.client()
	for range 3 {
		if _, err := c.Search("vinagre", 0, false); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.requests) != 3 || f.slept != 2*time.Second {
		t.Fatalf("%d requests after sleeping %v, want 3 after 2s", len(f.requests), f.slept)
	}
}
