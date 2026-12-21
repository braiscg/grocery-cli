package eroski

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jgalea/grocery-cli/internal/store"
)

// shopSecret and ssoSecret are fake cookie values. No error, output or other
// host may ever see them.
const (
	shopSecret = "shop-cookie-value-ficticio"
	ssoSecret  = "sso-cookie-value-ficticio"
)

// withSession gives the fake client a session file in a temporary directory.
func withSession(t *testing.T, f *fakeEroski, cookies ...savedCookie) *Client {
	t.Helper()
	c := f.client()
	c.sessionPath = filepath.Join(t.TempDir(), "cfg", sessionFileName)
	if cookies == nil {
		cookies = []savedCookie{
			{Name: "JSESSIONID", Value: shopSecret, Host: host, Path: "/"},
			{Name: "CASTGC", Value: ssoSecret, Host: ssoHost, Path: "/"},
		}
	}
	jar := &cookieJar{now: time.Now, cookies: cookies}
	if err := c.saveSession(jar); err != nil {
		t.Fatal(err)
	}
	return c
}

func readSession(t *testing.T, c *Client) savedSession {
	t.Helper()
	b, err := os.ReadFile(c.sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	var s savedSession
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func noSecrets(t *testing.T, err error) {
	t.Helper()
	if err != nil && (strings.Contains(err.Error(), shopSecret) || strings.Contains(err.Error(), ssoSecret)) {
		t.Fatalf("error leaks a cookie value: %v", err)
	}
}

func TestCartGetReadsLines(t *testing.T) {
	f := newFake(t, route{body: fixture(t, "cart_two_lines.html")})
	c := withSession(t, f)
	cart, err := c.CartGet()
	if err != nil {
		t.Fatal(err)
	}
	r := f.requests[0]
	if r.Method != "GET" || r.URL.Path != "/es/mycart/" || r.URL.RawQuery != "basketType=ALI" {
		t.Fatalf("request = %s %s", r.Method, r.URL)
	}
	if got := r.Header.Get("Cookie"); got != "JSESSIONID="+shopSecret {
		t.Fatalf("Cookie header = %q, want only the shop cookie", got)
	}
	want := []store.CartLine{
		{ID: "9000001", Name: "Garbanzo cocido ficticio 400 g", Qty: 1, Price: 1.35, LineTotal: 1.35},
		// Quantity 3: the amount shown may be per unit or per line, so no
		// unit price is claimed.
		{ID: "900002", Name: "Pan de molde ficticio 450 g", Qty: 3, Price: 0, LineTotal: 2.75},
	}
	if cart.Count != 2 || cart.Total != 4.10 || cart.Currency != "EUR" || len(cart.Lines) != 2 {
		t.Fatalf("cart = %+v", cart)
	}
	for i, w := range want {
		if cart.Lines[i] != w {
			t.Errorf("line %d = %+v, want %+v", i, cart.Lines[i], w)
		}
	}
}

func TestCartGetEmpty(t *testing.T) {
	f := newFake(t, route{body: fixture(t, "cart_empty.html")})
	cart, err := withSession(t, f).CartGet()
	if err != nil {
		t.Fatal(err)
	}
	if cart.Count != 0 || cart.Total != 0 || cart.Lines == nil || len(cart.Lines) != 0 {
		t.Fatalf("cart = %+v, want an empty, non-nil cart", cart)
	}
}

// Without the positive signal the page is neither a cart nor an empty cart.
func TestCartGetNeedsTheLogoutLink(t *testing.T) {
	page := fixture(t, "cart_empty.html")
	logout := "https://areacliente.eroski.es/areacliente/es/logout?service=ficticio"
	cases := map[string]string{
		"no logout link":           strings.ReplaceAll(page, logout, "https://areacliente.eroski.es/areacliente/es/nlrLogin"),
		"logout on another host":   strings.ReplaceAll(page, logout, "https://areacliente.example.com/areacliente/es/logout"),
		"logout over plain http":   strings.ReplaceAll(page, logout, "http://areacliente.eroski.es/areacliente/es/logout"),
		"logout outside the block": strings.ReplaceAll(page, `class="login-check"`, `class="user-bar"`),
		"logout only in a comment": strings.ReplaceAll(page, `<a class="checkinout-button online-orders" href="`+logout+`">Cerrar sesión</a>`, `<!-- <a href="`+logout+`">x</a> -->`),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, route{body: body})
			cart, err := withSession(t, f).CartGet()
			if !errors.Is(err, ErrSessionUnconfirmed) || cart != nil {
				t.Fatalf("cart = %+v, err = %v; want ErrSessionUnconfirmed", cart, err)
			}
		})
	}
}

func TestCartGetSessionExpired(t *testing.T) {
	for _, loc := range []string{
		"https://areacliente.eroski.es/areacliente/es/nlrLogin?fromApp=x&fromUrl=y",
		"/es/login/delivery/",
	} {
		f := newFake(t, route{status: 302, location: loc})
		_, err := withSession(t, f).CartGet()
		if !errors.Is(err, ErrSessionExpired) {
			t.Fatalf("redirect to %s: err = %v, want ErrSessionExpired", loc, err)
		}
		if len(f.requests) != 1 {
			t.Fatalf("redirect followed: %d requests", len(f.requests))
		}
	}
}

// Any other redirect is reported without its query, which may carry a ticket.
func TestCartGetOtherRedirect(t *testing.T) {
	f := newFake(t, route{status: 302, location: "https://supermercado.eroski.es/es/sso/logincallback/?ticket=ST-secret&sessid=abc"})
	_, err := withSession(t, f).CartGet()
	var he *HTTPError
	if !errors.As(err, &he) || errors.Is(err, ErrSessionExpired) {
		t.Fatalf("err = %v, want a plain HTTPError", err)
	}
	if he.Location != host+"/es/sso/logincallback/" || strings.Contains(err.Error(), "ST-secret") || strings.Contains(err.Error(), "sessid") {
		t.Fatalf("err = %v", err)
	}
}

func TestCartGetStopsOnBlock(t *testing.T) {
	for name, rt := range map[string]route{
		"403":     {status: 403},
		"429":     {status: 429},
		"captcha": {body: fixture(t, "captcha.html")},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFake(t, rt)
			c := withSession(t, f)
			for range 2 {
				if _, err := c.CartGet(); !errors.Is(err, store.ErrBlocked) {
					t.Fatalf("err = %v, want ErrBlocked", err)
				}
			}
			if len(f.requests) != 1 {
				t.Fatalf("%d requests, want 1 and no retry", len(f.requests))
			}
		})
	}
}

func TestCartGetServerError(t *testing.T) {
	f := newFake(t, route{status: 500, body: "<html>" + shopSecret + "</html>"})
	_, err := withSession(t, f).CartGet()
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 500 {
		t.Fatalf("err = %v, want HTTP 500", err)
	}
	noSecrets(t, err)
}

func TestCartGetMarkupChanged(t *testing.T) {
	page := fixture(t, "cart_two_lines.html")
	cases := map[string]string{
		"more lines than shown": strings.Replace(page, `<span class="shopping-carts-lines">2</span>`, `<span class="shopping-carts-lines">30</span>`, 1),
		"counter not a number":  strings.Replace(page, `<span class="shopping-carts-lines">2</span>`, `<span class="shopping-carts-lines">dos</span>`, 1),
		"no line container":     strings.Replace(page, `class="shopping-cart-content"`, `class="other"`, 1),
		"no total zone":         strings.Replace(page, `id="basketTotalPriceZone"`, `id="otherZone"`, 1),
		"ids disagree":          strings.Replace(page, `data-productid="900002"`, `data-productid="900003"`, 1),
		"quantities disagree":   strings.Replace(page, `data-current-quantity="3"`, `data-current-quantity="2"`, 1),
		"duplicate product":     strings.ReplaceAll(page, "900002", "9000001"),
		"no name":               strings.Replace(page, `<p>Garbanzo cocido ficticio 400 g</p>`, `<p> </p>`, 1),
		"price without cents":   strings.Replace(page, `<span>1,35</span>`, `<span>1</span>`, 1),
		"zero quantity":         strings.ReplaceAll(page, `"3"`, `"0"`),
		"line outside container": strings.Replace(page, `</div>
</div></div></div>`, `</div>
<div class="row shopping-cart-item"></div></div></div></div>`, 1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if body == page {
				t.Fatal("variant did not change the page")
			}
			f := newFake(t, route{body: body})
			cart, err := withSession(t, f).CartGet()
			if !errors.Is(err, ErrMarkupChanged) || cart != nil {
				t.Fatalf("cart = %+v, err = %v; want ErrMarkupChanged", cart, err)
			}
		})
	}
}

func TestCartGetWithoutSessionMakesNoRequest(t *testing.T) {
	f := newFake(t)
	c := f.client()
	c.sessionPath = filepath.Join(t.TempDir(), sessionFileName)
	if c.LoggedIn() {
		t.Fatal("LoggedIn without a file")
	}
	if _, err := c.CartGet(); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("err = %v, want ErrNotLoggedIn", err)
	}

	expired := withSession(t, f, savedCookie{Name: "JSESSIONID", Value: shopSecret, Host: host, Path: "/", Expires: time.Now().Add(-time.Minute)})
	if _, err := expired.CartGet(); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("err = %v, want ErrSessionExpired", err)
	}
	if len(f.requests) != 0 {
		t.Fatalf("%d requests without a usable session", len(f.requests))
	}
}

// Writes fail before the network and leave the session untouched.
func TestCartWritesAreDisabled(t *testing.T) {
	f := newFake(t)
	c := withSession(t, f)
	before, _ := os.ReadFile(c.sessionPath)
	var _ store.Carter = c
	calls := map[string]func() (*store.Cart, error){
		"add":   func() (*store.Cart, error) { return c.CartAdd("9000001", 1) },
		"set":   func() (*store.Cart, error) { return c.CartSet("9000001", 0) },
		"clear": c.CartClear,
	}
	for name, call := range calls {
		if cart, err := call(); !errors.Is(err, ErrCartWriteDisabled) || cart != nil {
			t.Fatalf("%s: cart = %v, err = %v", name, cart, err)
		}
	}
	after, _ := os.ReadFile(c.sessionPath)
	if len(f.requests) != 0 || string(before) != string(after) {
		t.Fatalf("writes made %d requests or changed the session", len(f.requests))
	}
}

func TestCartGetKeepsRotatedCookies(t *testing.T) {
	f := newFake(t, route{
		body: fixture(t, "cart_empty.html"),
		setCookie: []string{
			"JSESSIONID=rotated-value; Path=/; Secure; HttpOnly",
			"tracker=x; Domain=.example.com; Path=/",
			"gone=; Path=/; Max-Age=0",
		},
	})
	c := withSession(t, f,
		savedCookie{Name: "JSESSIONID", Value: shopSecret, Host: host, Path: "/"},
		savedCookie{Name: "gone", Value: "old", Host: host, Path: "/"},
	)
	if _, err := c.CartGet(); err != nil {
		t.Fatal(err)
	}
	s := readSession(t, c)
	got := map[string]string{}
	for _, ck := range s.Cookies {
		if ck.Host != host {
			t.Fatalf("cookie for %s kept", ck.Host)
		}
		got[ck.Name] = ck.Value
	}
	// tracker's Domain does not widen it; it stays a shop-host cookie.
	if len(got) != 2 || got["JSESSIONID"] != "rotated-value" || got["tracker"] != "x" {
		t.Fatalf("cookies after rotation = %v", got)
	}
	assertPrivate(t, c.sessionPath)
}

func assertPrivate(t *testing.T, path string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("%s mode = %v, want 0600", path, info.Mode().Perm())
	}
	dir, _ := os.Stat(filepath.Dir(path))
	if dir.Mode().Perm() != 0o700 {
		t.Fatalf("session dir mode = %v, want 0700", dir.Mode().Perm())
	}
}

func TestSessionFileIsPrivate(t *testing.T) {
	f := newFake(t)
	c := withSession(t, f)
	assertPrivate(t, c.sessionPath)
	b, _ := os.ReadFile(c.sessionPath)
	if strings.Contains(strings.ToLower(string(b)), "password") {
		t.Fatal("session file mentions a password")
	}
	if runtime.GOOS == "windows" {
		t.Skip("no Unix mode bits")
	}
	if err := os.Chmod(c.sessionPath, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := c.CartGet()
	if err == nil || !strings.Contains(err.Error(), "accessible to other users") {
		t.Fatalf("err = %v, want refusal of a readable file", err)
	}
	noSecrets(t, err)

	link := filepath.Join(t.TempDir(), sessionFileName)
	if err := os.Symlink(c.sessionPath, link); err != nil {
		t.Skip(err)
	}
	c.sessionPath = link
	if _, err := c.CartGet(); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("err = %v, want refusal of a symlink", err)
	}
	if len(f.requests) != 0 {
		t.Fatalf("%d requests with a refused file", len(f.requests))
	}
}

func TestSessionFileCorrupt(t *testing.T) {
	f := newFake(t)
	c := withSession(t, f)
	if err := os.WriteFile(c.sessionPath, []byte(`{"version":1,"cookies":[{"value":"`+shopSecret), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := c.CartGet()
	if err == nil || errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("err = %v", err)
	}
	noSecrets(t, err)
}

func TestLogoutRemovesTheSession(t *testing.T) {
	f := newFake(t)
	c := withSession(t, f)
	if !c.LoggedIn() {
		t.Fatal("not LoggedIn with a session file")
	}
	if removed, err := c.Logout(); err != nil || !removed {
		t.Fatalf("Logout = %v, %v", removed, err)
	}
	if _, err := os.Stat(c.sessionPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("session file still there: %v", err)
	}
	if removed, err := c.Logout(); err != nil || removed {
		t.Fatalf("second Logout = %v, %v", removed, err)
	}
	if _, err := c.CartGet(); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("err after logout = %v", err)
	}
	if len(f.requests) != 0 {
		t.Fatalf("logout made %d requests", len(f.requests))
	}
}

func TestLoginIsNotAvailable(t *testing.T) {
	f := newFake(t)
	c := f.client()
	var _ store.LoginChecker = c
	if _, ok := any(c).(store.PasswordAuth); ok {
		t.Fatal("Eroski must not offer password login before its protocol is known")
	}
	if _, ok := any(c).(store.CookieAuth); ok {
		t.Fatal("Eroski must not import browser cookies")
	}
	if err := c.LoginReady(); !errors.Is(err, ErrLoginUnavailable) {
		t.Fatalf("LoginReady = %v", err)
	}
}

func TestCartGetOneRequestPerSecond(t *testing.T) {
	page := fixture(t, "cart_empty.html")
	f := newFake(t, route{body: page}, route{body: page})
	c := withSession(t, f)
	for range 2 {
		if _, err := c.CartGet(); err != nil {
			t.Fatal(err)
		}
	}
	if f.slept != time.Second {
		t.Fatalf("slept %v between two cart reads, want 1s", f.slept)
	}
}

func TestCookieJarScope(t *testing.T) {
	cases := []struct {
		reqPath, cookiePath string
		match               bool
	}{
		{"/es/mycart/", "/", true},
		{"/es/mycart/", "/es", true},
		{"/es/mycart/", "/es/mycart/", true},
		{"/esx/", "/es", false},
		{"/", "/es", false},
	}
	for _, tc := range cases {
		if got := pathMatch(tc.reqPath, tc.cookiePath); got != tc.match {
			t.Errorf("pathMatch(%q, %q) = %v", tc.reqPath, tc.cookiePath, got)
		}
	}
}
