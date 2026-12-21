package eroski

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jgalea/grocery-cli/internal/store"
)

func TestParseDVAnswer(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		step   dvStep
		want   error
	}{
		{"check ok", 200, `{"codigo":0,"hayError":false,"redireccion":null}`, dvCheck, nil},
		{"check ok, string code", 200, `{"codigo":"0","hayError":false,"redireccion":null,"otro":1}`, dvCheck, nil},
		{"login ok", 200, `{"codigo":null,"hayError":false,"redireccion":null}`, dvLogin, nil},
		{"check error", 200, `{"codigo":3,"hayError":true,"redireccion":null}`, dvCheck, errSMSRejected},
		{"login error", 200, `{"codigo":null,"hayError":true,"redireccion":"https://evil.example.com/?t=ST-secret"}`, dvLogin, errSMSRejected},
		{"check other code", 200, `{"codigo":1,"hayError":false,"redireccion":null}`, dvCheck, errLoginAnswer},
		{"check null code", 200, `{"codigo":null,"hayError":false,"redireccion":null}`, dvCheck, errLoginAnswer},
		{"login with code", 200, `{"codigo":0,"hayError":false,"redireccion":null}`, dvLogin, errLoginAnswer},
		{"redirect asked", 200, `{"codigo":0,"hayError":false,"redireccion":"https://supermercado.eroski.es/?ST-secret"}`, dvCheck, errLoginAnswer},
		{"no hayError", 200, `{"codigo":0,"redireccion":null}`, dvCheck, errLoginAnswer},
		{"no redireccion", 200, `{"codigo":0,"hayError":false}`, dvCheck, errLoginAnswer},
		{"hayError as string", 200, `{"codigo":0,"hayError":"false","redireccion":null}`, dvCheck, errLoginAnswer},
		{"two documents", 200, `{"codigo":0,"hayError":false,"redireccion":null}{}`, dvCheck, errLoginAnswer},
		{"html", 200, `<html>ST-secret</html>`, dvCheck, errLoginAnswer},
		{"http 500", 500, `{"codigo":0,"hayError":false,"redireccion":null}`, dvCheck, errLoginAnswer},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := parseDVAnswer(tc.status, []byte(tc.body), tc.step)
			if !errors.Is(err, tc.want) || (tc.want == nil && err != nil) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if err != nil && (strings.Contains(err.Error(), "ST-secret") || strings.Contains(err.Error(), "evil")) {
				t.Fatalf("diagnostic %q shows the answer", err)
			}
		})
	}
}

const callbackLocation = "https://supermercado.eroski.es/es/sso/logincallback/?ticket=ST-opaque&sessid=s-opaque"

func backAnswer(t *testing.T, loc string) *hopResult {
	t.Helper()
	return &hopResult{Status: http.StatusFound, Location: mustURL(loc)}
}

func TestFollowShopReturn(t *testing.T) {
	c, m, clock := multiClient(
		hopAnswer{status: 301, location: "/es/login/delivery/", setCookie: []string{"JSESSIONID=fresh; Path=/; Secure; HttpOnly"}},
		hopAnswer{status: 302, location: "https://supermercado.eroski.es/"},
		hopAnswer{body: fixture(t, "cart_empty.html")},
		hopAnswer{body: fixture(t, "cart_two_lines.html")},
	)
	s := newMemSession()
	if err := c.followShopReturn(s, backAnswer(t, callbackLocation)); err != nil {
		t.Fatal(err)
	}
	cart, err := c.readCart(s)
	if err != nil || cart.Count != 2 {
		t.Fatalf("cart after login = %+v, %v", cart, err)
	}
	want := []string{
		"GET " + callbackLocation, // the SSO parameters go back untouched
		"GET " + deliveryURL,
		"GET " + shopHomeURL,
		"GET " + cartURL,
	}
	if len(m.seen) != len(want) {
		t.Fatalf("%d requests, want %d", len(m.seen), len(want))
	}
	for i, w := range want {
		if got := m.seen[i].method + " " + m.seen[i].url; got != w {
			t.Fatalf("request %d = %s, want %s", i, got, w)
		}
	}
	if m.seen[1].cookie != "JSESSIONID=fresh" || m.seen[3].cookie != "JSESSIONID=fresh" {
		t.Fatalf("session cookie not carried: %q, %q", m.seen[1].cookie, m.seen[3].cookie)
	}
	if clock.slept != 3*time.Second {
		t.Fatalf("slept %v over four hops, want 3s", clock.slept)
	}
}

func TestFollowShopReturnDeviations(t *testing.T) {
	home := fixture(t, "cart_empty.html")
	cases := map[string]struct {
		back     string
		answers  []hopAnswer
		want     error
		requests int
	}{
		"back to another path":     {"https://supermercado.eroski.es/es/otra/?ticket=ST-opaque", nil, errLoginReturn, 0},
		"back to the SSO":          {"https://areacliente.eroski.es/es/sso/logincallback/", nil, errLoginReturn, 0},
		"callback with fragment":   {callbackLocation + "#x", nil, errLoginReturn, 0},
		"callback not 301":         {callbackLocation, []hopAnswer{{status: 302, location: "/es/login/delivery/"}}, errLoginReturn, 1},
		"callback elsewhere":       {callbackLocation, []hopAnswer{{status: 301, location: "https://evil.example.com/es/login/delivery/"}}, errRedirectNotAllowed, 1},
		"delivery with query":      {callbackLocation, []hopAnswer{{status: 301, location: "/es/login/delivery/?x=ST-opaque"}}, errLoginReturn, 1},
		"delivery to other page":   {callbackLocation, []hopAnswer{{status: 301, location: "/es/login/delivery/"}, {status: 302, location: "/es/mycart/"}}, errLoginReturn, 2},
		"home not signed in":       {callbackLocation, []hopAnswer{{status: 301, location: "/es/login/delivery/"}, {status: 302, location: "/"}, {body: strings.ReplaceAll(home, "areacliente/es/logout", "areacliente/es/nlrLogin")}}, errSessionUnconfirmed, 3},
		"home is a redirect":       {callbackLocation, []hopAnswer{{status: 301, location: "/es/login/delivery/"}, {status: 302, location: "/"}, {status: 302, location: "/es/login/"}}, errLoginReturn, 3},
		"callback blocked":         {callbackLocation, []hopAnswer{{status: 403}}, store.ErrBlocked, 1},
		"home captcha":             {callbackLocation, []hopAnswer{{status: 301, location: "/es/login/delivery/"}, {status: 302, location: "/"}, {body: fixture(t, "captcha.html")}}, store.ErrBlocked, 3},
		"callback over plain http": {"http://supermercado.eroski.es/es/sso/logincallback/?ticket=ST-opaque", nil, errLoginReturn, 0},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c, m, _ := multiClient(tc.answers...)
			err := c.followShopReturn(newMemSession(), backAnswer(t, tc.back))
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if strings.Contains(err.Error(), "opaque") || strings.Contains(err.Error(), "evil") || strings.Contains(err.Error(), "/es/") {
				t.Fatalf("diagnostic %q shows a target", err)
			}
			if len(m.seen) != tc.requests {
				t.Fatalf("%d requests, want %d", len(m.seen), tc.requests)
			}
		})
	}
	// A non-302 answer from volverAwebExterna is never followed.
	c, m, _ := multiClient()
	if err := c.followShopReturn(newMemSession(), &hopResult{Status: 200}); !errors.Is(err, errLoginReturn) || len(m.seen) != 0 {
		t.Fatalf("err = %v after %d requests", err, len(m.seen))
	}
}

// Steps 3 and 4 cannot be built: the flow refuses before sending anything and
// says why with fixed field names only.
func TestConfirmSMSBlockedByEvidence(t *testing.T) {
	c, m, _ := multiClient()
	err := c.confirmSMS(testSession(), &smsChallenge{}, "123456")
	if !errors.Is(err, errLoginBlockedByEvidence) || len(m.seen) != 0 {
		t.Fatalf("err = %v after %d requests", err, len(m.seen))
	}
	for _, f := range []string{"password", "ip", "fromPagina"} {
		if !strings.Contains(err.Error(), f) {
			t.Fatalf("diagnostic does not name %s: %v", f, err)
		}
	}
	if strings.Contains(err.Error(), "123456") {
		t.Fatal("diagnostic shows the code")
	}
}

// A block a search recorded names the search URL; authenticated hops report
// it with the fixed text.
func TestHopHidesAnEarlierSearchBlock(t *testing.T) {
	c, m, _ := multiClient(hopAnswer{status: 403})
	if _, err := c.Search("termino-buscado", 0, false); !errors.Is(err, store.ErrBlocked) {
		t.Fatal(err)
	}
	_, err := c.readCart(testSession())
	if !errors.Is(err, store.ErrBlocked) || strings.Contains(err.Error(), "termino-buscado") || strings.Contains(err.Error(), "https://") {
		t.Fatalf("err = %v", err)
	}
	if len(m.seen) != 1 {
		t.Fatalf("%d requests", len(m.seen))
	}
}
