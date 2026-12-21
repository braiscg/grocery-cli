package eroski

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jgalea/grocery-cli/internal/store"
)

// shopSecret is a fake cookie value. No diagnostic may ever contain it.
const shopSecret = "shop-cookie-value-ficticio"

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}

func testSession() *memSession {
	s := newMemSession()
	s.take(mustURL("https://"+host+"/"), []*http.Cookie{{Name: "JSESSIONID", Value: shopSecret, Path: "/"}})
	s.take(mustURL("https://"+ssoHost+"/"), []*http.Cookie{{Name: "SSO", Value: "sso-value-ficticio", Path: "/"}})
	return s
}

func readWith(t *testing.T, routes ...route) (*cartSnapshot, *fakeEroski, error) {
	t.Helper()
	f := newFake(t, routes...)
	cart, err := f.client().readCart(testSession())
	return cart, f, err
}

// fixedDiagnostic fails if err quotes anything an answer could control.
func fixedDiagnostic(t *testing.T, err error, forbidden ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	for _, s := range append(forbidden, shopSecret, "http://", "https://", "?", "Location") {
		if strings.Contains(err.Error(), s) {
			t.Fatalf("diagnostic %q contains %q", err, s)
		}
	}
}

func TestReadCartLines(t *testing.T) {
	cart, f, err := readWith(t, route{body: fixture(t, "cart_two_lines.html")})
	if err != nil {
		t.Fatal(err)
	}
	r := f.requests[0]
	if r.Method != "GET" || r.URL.Path != "/es/mycart/" || r.URL.RawQuery != "basketType=ALI" {
		t.Fatalf("request = %s %s", r.Method, r.URL)
	}
	if got := r.Header.Get("Cookie"); got != "JSESSIONID="+shopSecret {
		t.Fatalf("Cookie header = %q", got)
	}
	want := []cartLine{
		{ID: "9000001", Name: "Garbanzo cocido ficticio 400 g", Qty: 1, ShownAmount: 1.35, UnitPrice: 1.35},
		// Quantity 3: the amount may be per unit or per line, so it is
		// neither a unit price nor a line total.
		{ID: "900002", Name: "Pan de molde ficticio 450 g", Qty: 3, ShownAmount: 2.75},
	}
	if cart.Count != 2 || cart.Total != 4.10 || len(cart.Lines) != 2 {
		t.Fatalf("cart = %+v", cart)
	}
	for i, w := range want {
		if cart.Lines[i] != w {
			t.Errorf("line %d = %+v, want %+v", i, cart.Lines[i], w)
		}
	}
}

func TestReadCartEmpty(t *testing.T) {
	cart, _, err := readWith(t, route{body: fixture(t, "cart_empty.html")})
	if err != nil {
		t.Fatal(err)
	}
	if cart.Count != 0 || cart.Total != 0 || cart.Lines == nil || len(cart.Lines) != 0 {
		t.Fatalf("cart = %+v, want an empty, non-nil cart", cart)
	}
}

const fixtureLogout = "https://areacliente.eroski.es/areacliente/es/logout?service=ficticio"

// Without the signal as observed, the page is neither a cart nor empty.
func TestReadCartNeedsTheVisibleHeaderLogout(t *testing.T) {
	page := fixture(t, "cart_empty.html")
	link := `<a class="checkinout-button online-orders" href="` + fixtureLogout + `">Cerrar sesión</a>`
	cases := map[string]string{
		"no logout link":         strings.ReplaceAll(page, fixtureLogout, "https://areacliente.eroski.es/areacliente/es/nlrLogin"),
		"logout on another host": strings.ReplaceAll(page, fixtureLogout, "https://areacliente.example.com/areacliente/es/logout"),
		"logout over plain http": strings.ReplaceAll(page, fixtureLogout, "http://areacliente.eroski.es/areacliente/es/logout"),
		"no login-check block":   strings.ReplaceAll(page, `class="login-check"`, `class="user-bar"`),
		"logout only in comment": strings.ReplaceAll(page, link, `<!-- `+link+` -->`),
		"block outside header":   strings.Replace(strings.Replace(page, "<header>", "<div>", 1), "</header>", "</div>", 1),
		"header not under body":  strings.Replace(strings.Replace(page, "<header>", "<main><header>", 1), "</header>", "</header></main>", 1),
		"hidden link":            strings.ReplaceAll(page, `<a class="checkinout-button`, `<a hidden class="checkinout-button`),
		"inert ancestor":         strings.ReplaceAll(page, `<div class="checkout">`, `<div class="checkout" inert>`),
		"aria-hidden ancestor":   strings.ReplaceAll(page, `<div class="checkout">`, `<div class="checkout" aria-hidden="true">`),
		"display none":           strings.ReplaceAll(page, `<div class="checkout">`, `<div class="checkout" style="DISPLAY: none">`),
		"visibility-none class":  strings.ReplaceAll(page, `<div class="checkout">`, `<div class="checkout visibility-none">`),
		"inside a template":      strings.ReplaceAll(page, link, `<template>`+link+`</template>`),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if body == page {
				t.Fatal("variant did not change the page")
			}
			cart, _, err := readWith(t, route{body: body})
			if !errors.Is(err, errSessionUnconfirmed) || cart != nil {
				t.Fatalf("cart = %+v, err = %v; want errSessionUnconfirmed", cart, err)
			}
		})
	}
}

// Two blocks or two links are ambiguous: an error, not a guess.
func TestReadCartAmbiguousSignal(t *testing.T) {
	page := fixture(t, "cart_empty.html")
	link := `<li><a class="checkinout-button online-orders" href="` + fixtureLogout + `">Cerrar sesión</a></li>`
	cases := map[string]string{
		"two logout links": strings.Replace(page, link, link+link, 1),
		"two blocks":       strings.Replace(page, "</header>", `<div class="login-check"></div></header>`, 1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if body == page {
				t.Fatal("variant did not change the page")
			}
			cart, _, err := readWith(t, route{body: body})
			if !errors.Is(err, ErrMarkupChanged) || cart != nil {
				t.Fatalf("cart = %+v, err = %v; want ErrMarkupChanged", cart, err)
			}
		})
	}
}

func TestReadCartSessionExpired(t *testing.T) {
	for _, loc := range []string{
		"https://areacliente.eroski.es/areacliente/es/nlrLogin?fromApp=x&fromUrl=y",
		"/es/login/delivery/",
	} {
		_, f, err := readWith(t, route{status: 302, location: loc})
		if !errors.Is(err, errSessionExpired) {
			t.Fatalf("redirect to %s: err = %v", loc, err)
		}
		fixedDiagnostic(t, err, "nlrLogin", "fromApp", "delivery")
		if len(f.requests) != 1 {
			t.Fatalf("redirect followed: %d requests", len(f.requests))
		}
	}
}

// Other redirects, server errors and a Location the client cannot parse all
// end in fixed diagnostics: no target, path, ticket or body.
func TestReadCartFixedDiagnostics(t *testing.T) {
	cases := map[string]struct {
		rt        route
		forbidden []string
	}{
		"redirect elsewhere": {route{status: 302, location: "https://supermercado.eroski.es/es/sso/logincallback/;jsessionid=abc?ticket=ST-secret"}, []string{"logincallback", "jsessionid", "ST-secret"}},
		"unparseable target": {route{status: 302, location: "http://[::1%zz/ST-secret"}, []string{"ST-secret", "::1"}},
		"server error":       {route{status: 500, body: "<html>" + shopSecret + " ST-secret</html>"}, []string{"ST-secret"}},
		"not found":          {route{status: 404, body: "/es/private/ST-secret"}, []string{"ST-secret"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			cart, f, err := readWith(t, tc.rt)
			if cart != nil || errors.Is(err, errSessionExpired) {
				t.Fatalf("cart = %+v, err = %v", cart, err)
			}
			fixedDiagnostic(t, err, tc.forbidden...)
			if len(f.requests) != 1 {
				t.Fatalf("%d requests, want 1", len(f.requests))
			}
		})
	}
}

func TestReadCartStopsOnBlock(t *testing.T) {
	for name, rt := range map[string]route{
		"403":     {status: 403},
		"429":     {status: 429},
		"captcha": {body: fixture(t, "captcha.html")},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, rt)
			c := f.client()
			for range 2 {
				_, err := c.readCart(testSession())
				if !errors.Is(err, store.ErrBlocked) {
					t.Fatalf("err = %v, want ErrBlocked", err)
				}
				fixedDiagnostic(t, err)
			}
			// Search shares the gate: no other Eroski request goes out either.
			if _, err := c.Search("leche", 0, false); !errors.Is(err, store.ErrBlocked) {
				t.Fatalf("search after block: %v", err)
			}
			if len(f.requests) != 1 {
				t.Fatalf("%d requests, want 1 and no retry", len(f.requests))
			}
		})
	}
}

func TestReadCartMarkupChanged(t *testing.T) {
	page := fixture(t, "cart_two_lines.html")
	cases := map[string]string{
		"more lines than shown":  strings.Replace(page, `<span class="shopping-carts-lines">2</span>`, `<span class="shopping-carts-lines">30</span>`, 1),
		"counter not a number":   strings.Replace(page, `<span class="shopping-carts-lines">2</span>`, `<span class="shopping-carts-lines">dos</span>`, 1),
		"no line container":      strings.Replace(page, `class="shopping-cart-content"`, `class="other"`, 1),
		"no total zone":          strings.Replace(page, `id="basketTotalPriceZone"`, `id="otherZone"`, 1),
		"ids disagree":           strings.Replace(page, `data-productid="900002"`, `data-productid="900003"`, 1),
		"quantities disagree":    strings.Replace(page, `data-current-quantity="3"`, `data-current-quantity="2"`, 1),
		"duplicate product":      strings.ReplaceAll(page, "900002", "9000001"),
		"no name":                strings.Replace(page, `<p>Garbanzo cocido ficticio 400 g</p>`, `<p> </p>`, 1),
		"price without cents":    strings.Replace(page, `<span>1,35</span>`, `<span>1</span>`, 1),
		"zero quantity":          strings.ReplaceAll(page, `"3"`, `"0"`),
		"NaN quantity":           strings.ReplaceAll(page, `"3"`, `"NaN"`),
		"Inf quantity":           strings.ReplaceAll(page, `"3"`, `"Inf"`),
		"dotted quantity":        strings.ReplaceAll(page, `"3"`, `"1.000"`),
		"negative quantity":      strings.ReplaceAll(page, `"3"`, `"-3"`),
		"loose thousands":        strings.Replace(page, `<span>2,75</span>`, `<span>2.7.5,00</span>`, 1),
		"amount with sign":       strings.Replace(page, `<span>2,75</span>`, `<span>+2,75</span>`, 1),
		"amount leading zeros":   strings.Replace(page, `<span>2,75</span>`, `<span>002,75</span>`, 1),
		"total malformed":        strings.Replace(page, `<span class="shopping-cart-mobile"><span class="price"><span>4,10</span>`, `<span class="shopping-cart-mobile"><span class="price"><span>4,1</span>`, 1),
		"line outside container": strings.Replace(page, "</div>\n</div></div></div>", "</div>\n<div class=\"row shopping-cart-item\"></div></div></div></div>", 1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if body == page {
				t.Fatal("variant did not change the page")
			}
			cart, _, err := readWith(t, route{body: body})
			if !errors.Is(err, ErrMarkupChanged) || cart != nil {
				t.Fatalf("cart = %+v, err = %v; want ErrMarkupChanged", cart, err)
			}
			fixedDiagnostic(t, err, "900002", "9000001", "Garbanzo")
		})
	}
}

func TestStrictNumbers(t *testing.T) {
	good := map[string]float64{"0,00": 0, "1,35": 1.35, "1.234,56": 1234.56, "12.345.678,90": 12345678.90}
	for s, want := range good {
		if v, err := strictNumber(s, cartAmountRe); err != nil || v != want {
			t.Errorf("amount %q = %v, %v", s, v, err)
		}
	}
	for _, s := range []string{"", "1", "1,3", "1,355", "1234,56", "1.23,45", ".,45", "NaN", "Inf", "-1,00", " 1,00", "1,00€"} {
		if _, err := strictNumber(s, cartAmountRe); err == nil {
			t.Errorf("amount %q accepted", s)
		}
	}
	for _, s := range []string{"NaN", "Inf", "+1", "1.5", "1e3", "12345", "1,2345", ""} {
		if _, err := strictNumber(s, cartQtyRe); err == nil {
			t.Errorf("quantity %q accepted", s)
		}
	}
}

func TestReadCartWithoutCookiesMakesNoRequest(t *testing.T) {
	f := newFake(t)
	c := f.client()
	for _, s := range []*memSession{nil, newMemSession()} {
		if _, err := c.readCart(s); !errors.Is(err, errSessionExpired) {
			t.Fatalf("err = %v", err)
		}
	}
	if len(f.requests) != 0 {
		t.Fatalf("%d requests without cookies", len(f.requests))
	}
}

// Each cookie goes only to the host that set it, over HTTPS.
func TestMemSessionScope(t *testing.T) {
	want := map[string]string{
		"https://supermercado.eroski.es/es/mycart/":             "JSESSIONID=" + shopSecret,
		"https://areacliente.eroski.es/areacliente/es/nlrLogin": "SSO=sso-value-ficticio",
		"http://supermercado.eroski.es/es/mycart/":              "",
		"https://supermercado.eroski.es:8443/es/mycart/":        "",
		"https://supermercado.eroski.es.example.com/":           "",
		"https://eroski.es/":                                    "",
	}
	for u, w := range want {
		req, _ := http.NewRequest(http.MethodGet, u, nil)
		testSession().attach(req)
		if got := req.Header.Get("Cookie"); got != w {
			t.Errorf("%s: Cookie = %q, want %q", u, got, w)
		}
	}
	if s := fmt.Sprintf("%v %+v %#v", testSession(), testSession(), testSession()); strings.Contains(s, shopSecret) {
		t.Fatalf("session formatting shows a cookie value: %s", s)
	}
}

// Nothing in this increment can create a session or write to a cart: the
// adapter is not a Carter and has no login.
func TestNoCartOrLoginSurface(t *testing.T) {
	var st store.Store = New("eroski", nil)
	for name, ok := range map[string]bool{
		"Carter":       func() bool { _, ok := st.(store.Carter); return ok }(),
		"PasswordAuth": func() bool { _, ok := st.(store.PasswordAuth); return ok }(),
		"CookieAuth":   func() bool { _, ok := st.(store.CookieAuth); return ok }(),
	} {
		if ok {
			t.Errorf("eroski implements %s", name)
		}
	}
}

func TestReadCartOneRequestPerSecond(t *testing.T) {
	page := fixture(t, "cart_empty.html")
	f := newFake(t, route{body: page}, route{body: page})
	c := f.client()
	for range 2 {
		if _, err := c.readCart(testSession()); err != nil {
			t.Fatal(err)
		}
	}
	if f.slept != time.Second {
		t.Fatalf("slept %v between two cart reads, want 1s", f.slept)
	}
}
