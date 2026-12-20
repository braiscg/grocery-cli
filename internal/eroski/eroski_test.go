package eroski

import (
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// route is one canned answer, keyed by the request path Eroski would see.
type route struct {
	status int
	body   string
}

// fakeEroski serves canned pages for supermercado.eroski.es. The loadpage
// answers are consumed in order, mimicking Tapestry's per-session paging.
type fakeEroski struct {
	t         *testing.T
	search    route
	loadpages []route
	requests  []*http.Request
	slept     time.Duration
}

func (f *fakeEroski) client(shop string) *Client {
	f.t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	f.t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	jar, _ := cookiejar.New(nil)
	hc := &http.Client{Jar: jar, Transport: rewrite{target}}
	clock := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	sleep := func(d time.Duration) { f.slept += d; clock = clock.Add(d) }
	return newClient("eroski", shop, nil, hc, now, sleep)
}

func (f *fakeEroski) serve(w http.ResponseWriter, r *http.Request) {
	f.requests = append(f.requests, r)
	var rt route
	switch {
	case r.URL.Path == "/es/search/results/":
		rt = f.search
		http.SetCookie(w, &http.Cookie{Name: "JSESSIONID", Value: "test", Path: "/"})
	case strings.HasSuffix(r.URL.Path, ":loadpage"):
		if _, err := r.Cookie("JSESSIONID"); err != nil {
			f.t.Errorf("loadpage without the session cookie from the search page")
		}
		if len(f.loadpages) == 0 {
			f.t.Fatalf("unexpected extra loadpage request")
		}
		rt, f.loadpages = f.loadpages[0], f.loadpages[1:]
	default:
		f.t.Fatalf("unexpected request %s", r.URL)
	}
	if rt.status == 0 {
		rt.status = http.StatusOK
	}
	w.WriteHeader(rt.status)
	_, _ = w.Write([]byte(rt.body))
}

// rewrite sends every request to the test server, keeping path and query.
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

func ids(t *testing.T, c *Client, limit int) []string {
	t.Helper()
	hits, err := c.Search("vinagre", limit, false)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	var out []string
	for _, h := range hits {
		out = append(out, h.ID)
	}
	return out
}

func TestSearchFirstPage(t *testing.T) {
	f := &fakeEroski{t: t, search: route{body: fixture(t, "search_page0.html")}}
	hits, err := f.client("157").Search("vinagre", 3, false)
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

func TestSearchPaginates(t *testing.T) {
	f := &fakeEroski{t: t,
		search:    route{body: fixture(t, "search_page0.html")},
		loadpages: []route{{body: fixture(t, "search_page1.json")}},
	}
	got := strings.Join(ids(t, f.client("157"), 5), ",")
	if want := "318410,302497,26202846,26204800,17972332"; got != want {
		t.Fatalf("ids = %s, want %s", got, want)
	}
	if lp := f.requests[1]; lp.URL.Path != "/es/search/results:loadpage" || lp.URL.Query().Get("q") != "vinagre" ||
		lp.Header.Get("X-Requested-With") != "XMLHttpRequest" {
		t.Fatalf("loadpage request = %s %v", lp.URL, lp.Header)
	}
}

func TestSearchKeepsOneRequestPerSecond(t *testing.T) {
	f := &fakeEroski{t: t, search: route{body: fixture(t, "search_page0.html")},
		loadpages: []route{{body: fixture(t, "search_page1.json")}}}
	ids(t, f.client("157"), 5)
	if f.slept != time.Second {
		t.Fatalf("slept %v between two requests, want 1s", f.slept)
	}
}

func TestSearchStopsAtMaxPages(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	page1 := fixture(t, "search_page1.json")
	var pages []route
	for n := 1; n < maxPages; n++ {
		body := strings.Replace(page1, "page='1'", "page='"+string(rune('0'+n))+"'", 1)
		// Fresh ids per page so every page adds products.
		body = strings.NewReplacer("26204800", "9"+string(rune('0'+n))+"1", "17972332", "9"+string(rune('0'+n))+"2", "8381881", "9"+string(rune('0'+n))+"3").Replace(body)
		pages = append(pages, route{body: body})
	}
	f := &fakeEroski{t: t, search: route{body: page0}, loadpages: pages}
	if got := len(ids(t, f.client("157"), 1000)); got != 3*maxPages {
		t.Fatalf("got %d hits, want %d", got, 3*maxPages)
	}
	if len(f.requests) != maxPages {
		t.Fatalf("made %d requests, want %d", len(f.requests), maxPages)
	}
}

func TestSearchErrors(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	page1 := fixture(t, "search_page1.json")
	captcha := fixture(t, "captcha.html")
	cases := []struct {
		name      string
		search    route
		loadpages []route
		shop      string
		want      error
		status    int
	}{
		{name: "http 500", search: route{status: 500, body: "oops"}, status: 500},
		{name: "http 404", search: route{status: 404}, status: 404},
		{name: "http 403 blocks", search: route{status: 403}, want: ErrBlocked, status: 403},
		{name: "http 429 blocks", search: route{status: 429}, want: ErrBlocked, status: 429},
		{name: "captcha with 200", search: route{body: captcha}, want: ErrBlocked},
		{name: "captcha on next page", search: route{body: page0}, loadpages: []route{{body: captcha}}, want: ErrBlocked},
		{name: "http 500 on next page", search: route{body: page0}, loadpages: []route{{status: 500}}, status: 500},

		{name: "title link renamed", search: route{body: strings.ReplaceAll(page0, `class="product-title-link"`, `class="product-name-link"`)}, want: ErrMarkupChanged},
		{name: "count header gone", search: route{body: strings.Replace(page0, "product-lineal-title", "lineal-title", 1)}, want: ErrMarkupChanged},
		{name: "count header without number", search: route{body: strings.Replace(page0, " (68)</h1>", "</h1>", 1)}, want: ErrMarkupChanged},
		{name: "metrics attribute gone", search: route{body: strings.ReplaceAll(page0, "data-metrics=", "data-analytics=")}, want: ErrMarkupChanged},
		{name: "metrics not JSON", search: route{body: strings.Replace(page0, "{&quot;event&quot;", "{event", 1)}, want: ErrMarkupChanged},
		{name: "visible price gone", search: route{body: strings.Replace(page0, `class="price-offer-now"`, `class="price-now-v2"`, 1)}, want: ErrMarkupChanged},
		{name: "visible price disagrees", search: route{body: strings.Replace(page0, "> 0,65<", "> 0,75<", 1)}, want: ErrMarkupChanged},
		{name: "page marker gone", search: route{body: strings.Replace(page0, `class="pageNumber"`, `class="pager"`, 1)}, want: ErrMarkupChanged},
		{name: "next page not JSON", search: route{body: page0}, loadpages: []route{{body: "<html>full page</html>"}}, want: ErrMarkupChanged},
		{name: "next page out of order", search: route{body: page0}, loadpages: []route{{body: strings.Replace(page1, "page='1'", "page='0'", 1)}}, want: ErrMarkupChanged},
		{name: "next page repeats products", search: route{body: page0}, loadpages: []route{{body: strings.NewReplacer("26204800", "318410", "17972332", "302497", "8381881", "26202846").Replace(page1)}}, want: ErrMarkupChanged},
		{name: "next page link gone", search: route{body: strings.Replace(page0, ":loadpage?", ":load?", 1)}, want: ErrMarkupChanged},
		{name: "next page link off host", search: route{body: strings.Replace(page0, "https://supermercado.eroski.es:443/es/search/results:loadpage", "https://supermercado.eroski.es.evil.example/es/search/results:loadpage", 1)}, want: ErrMarkupChanged},

		{name: "other shop", search: route{body: page0}, shop: "999", want: ErrWrongZone},
		{name: "shop unknown", search: route{body: strings.ReplaceAll(page0, `"shopRef"`, `"storeRef"`)}, shop: "157", want: ErrWrongZone},
		{name: "next page from other shop", search: route{body: page0}, loadpages: []route{{body: strings.ReplaceAll(page1, `"shopRef": "157"`, `"shopRef": "42"`)}}, shop: "157", want: ErrWrongZone},
		{name: "page mixes shops", search: route{body: strings.Replace(page0, `"shopRef":"157"`, `"shopRef":"42"`, 1)}, want: ErrMarkupChanged},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shop := tc.shop
			if shop == "" {
				shop = "157"
			}
			f := &fakeEroski{t: t, search: tc.search, loadpages: tc.loadpages}
			hits, err := f.client(shop).Search("vinagre", 5, false)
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

func TestSearchUnknownStockIsNotAvailable(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	// Drop the "Añadir" form from the first tile only.
	noAdd := strings.Replace(page0, `class="update toAddProduct"`, `class="update"`, 1)
	f := &fakeEroski{t: t, search: route{body: noAdd}}
	hits, err := f.client("157").Search("vinagre", 3, false)
	if err != nil {
		t.Fatal(err)
	}
	if hits[0].Available {
		t.Fatalf("tile without add form reported available: %+v", hits[0])
	}
	if !hits[1].Available || !hits[2].Available {
		t.Fatalf("tiles with add form reported unavailable: %+v", hits[1:])
	}
}

func TestSearchZeroResults(t *testing.T) {
	f := &fakeEroski{t: t, search: route{body: fixture(t, "search_empty.html")}}
	hits, err := f.client("157").Search("xyzzy", 5, false)
	if err != nil || hits == nil || len(hits) != 0 {
		t.Fatalf("hits=%v err=%v, want empty and no error", hits, err)
	}
}

func TestSearchWithoutConfiguredShopAcceptsGuestZone(t *testing.T) {
	f := &fakeEroski{t: t, search: route{body: fixture(t, "search_page0.html")}}
	c := f.client("")
	var logged []string
	c.logf = func(format string, args ...any) { logged = append(logged, format) }
	if got := len(ids(t, c, 3)); got != 3 {
		t.Fatalf("got %d hits", got)
	}
	if len(logged) == 0 {
		t.Fatalf("no warning that prices are for the guest shop")
	}
}
