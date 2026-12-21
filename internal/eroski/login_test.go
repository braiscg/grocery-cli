package eroski

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jgalea/grocery-cli/internal/store"
)

const (
	testEmail    = "persona@example.com"
	testPassword = "contraseña-ficticia"
)

// hopAnswer is one canned answer for multiHost.
type hopAnswer struct {
	status    int
	body      string
	location  string
	setCookie []string
}

// seenRequest is what multiHost recorded about one request.
type seenRequest struct {
	method, url, contentType, cookie string
	form                             url.Values
}

// multiHost answers requests to any host in order and never touches the
// network, so tests can see what would go to the shop, the SSO or elsewhere.
type multiHost struct {
	mu      sync.Mutex
	answers []hopAnswer
	seen    []seenRequest
}

func (m *multiHost) RoundTrip(r *http.Request) (*http.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sr := seenRequest{method: r.Method, url: r.URL.String(), contentType: r.Header.Get("Content-Type"), cookie: r.Header.Get("Cookie")}
	if r.Body != nil {
		b, _ := io.ReadAll(r.Body)
		sr.form, _ = url.ParseQuery(string(b))
	}
	m.seen = append(m.seen, sr)
	if len(m.answers) == 0 {
		return nil, errors.New("unexpected request")
	}
	a := m.answers[0]
	m.answers = m.answers[1:]
	h := http.Header{}
	if a.location != "" {
		h.Set("Location", a.location)
	}
	for _, c := range a.setCookie {
		h.Add("Set-Cookie", c)
	}
	if a.status == 0 {
		a.status = 200
	}
	return &http.Response{StatusCode: a.status, Header: h, Body: io.NopCloser(strings.NewReader(a.body)), Request: r}, nil
}

// stepClock advances only when the gate sleeps.
type stepClock struct {
	t     time.Time
	slept time.Duration
}

func multiClient(answers ...hopAnswer) (*Client, *multiHost, *stepClock) {
	m := &multiHost{answers: answers}
	clock := &stepClock{t: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)}
	g := &gate{now: func() time.Time { return clock.t }, sleep: func(d time.Duration) { clock.slept += d; clock.t = clock.t.Add(d) }}
	return newClient("eroski", &http.Client{Transport: m}, g), m, clock
}

// noCredentials fails if a diagnostic or a formatted value shows a credential
// or a hidden value from the fixtures.
func noCredentials(t *testing.T, s string) {
	t.Helper()
	for _, v := range []string{testEmail, testPassword, url.QueryEscape(testPassword), "clave-ficticia", "eid-ficticio", "t-ficticio", "app-ficticia", "https://", "?"} {
		if strings.Contains(s, v) {
			t.Fatalf("%q shows %q", s, v)
		}
	}
}

func loginPageURLParsed() *url.URL { u, _ := url.Parse(loginPageURL); return u }

func TestParseLoginForm(t *testing.T) {
	f, err := parseLoginForm([]byte(fixture(t, "login_page.html")), loginPageURLParsed())
	if err != nil {
		t.Fatal(err)
	}
	if f.action.String() != authFormURL {
		t.Fatalf("action = %s", f.action)
	}
	if f.hidden.Get("fromApp") != "app-ficticia" || len(f.hidden) != 5 {
		t.Fatalf("hidden fields = %d", len(f.hidden))
	}
	noCredentials(t, fmt.Sprintf("%v %+v %#v", f, f, f))
}

func TestParseLoginFormRejects(t *testing.T) {
	page := fixture(t, "login_page.html")
	action := `action="https://areacliente.eroski.es/areacliente/es/nlrAuth/form"`
	form := page[strings.Index(page, "<form method=\"post\" action=\"https://areacliente"):strings.Index(page, "</main>")]
	cases := map[string]string{
		"action on another host":  strings.Replace(page, action, `action="https://areacliente.example.com/areacliente/es/nlrAuth/form"`, 1),
		"action over plain http":  strings.Replace(page, action, `action="http://areacliente.eroski.es/areacliente/es/nlrAuth/form"`, 1),
		"action with a query":     strings.Replace(page, action, `action="https://areacliente.eroski.es/areacliente/es/nlrAuth/form?x=1"`, 1),
		"other path":              strings.Replace(page, action, `action="https://areacliente.eroski.es/areacliente/es/nlrLogin"`, 1),
		"GET form":                strings.Replace(page, `method="post" action="https://areacliente`, `method="get" action="https://areacliente`, 1),
		"two login forms":         strings.Replace(page, "</main>", form+"</main>", 1),
		"form only in a template": strings.Replace(strings.Replace(page, "<main>", "<main><template>", 1), "</main>", "</template></main>", 1),
		"multipart":               strings.Replace(page, `id="loginForm"`, `id="loginForm" enctype="multipart/form-data"`, 1),
		"extra token":             strings.Replace(page, `<input type="hidden" name="idGL" value="">`, `<input type="hidden" name="idGL" value=""><input type="hidden" name="csrf" value="x">`, 1),
		"missing hidden field":    strings.Replace(page, `<input type="hidden" name="idFB" value="">`, "", 1),
		"hidden field twice":      strings.Replace(page, `<input type="hidden" name="idFB" value="">`, `<input type="hidden" name="idFB" value=""><input type="hidden" name="idFB" value="">`, 1),
		"password not a password": strings.Replace(page, `type="password" name="password"`, `type="text" name="password"`, 1),
		"no email":                strings.Replace(page, `<input type="email" name="email">`, "", 1),
		"captcha field":           strings.Replace(page, `<button type="submit">`, `<input type="hidden" name="g-recaptcha-response" value=""><button type="submit">`, 1),
		"readonly email":          strings.Replace(page, `<input type="email" name="email">`, `<input type="email" name="email" readonly>`, 1),
		"disabled password":       strings.Replace(page, `<input type="password" name="password">`, `<input type="password" name="password" disabled>`, 1),
		"password in hidden box":  strings.Replace(page, `<label>Contraseña`, `<label hidden>Contraseña`, 1),
		"disabled hidden field":   strings.Replace(page, `name="idFB" value=""`, `name="idFB" value="" disabled`, 1),
		"disabled fieldset":       strings.Replace(strings.Replace(page, `<label>Email`, `<fieldset disabled><label>Email`, 1), `<button type="submit">`, `</fieldset><button type="submit">`, 1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if body == page {
				t.Fatal("variant did not change the page")
			}
			f, err := parseLoginForm([]byte(body), loginPageURLParsed())
			if !errors.Is(err, ErrMarkupChanged) || f != nil {
				t.Fatalf("form = %v, err = %v; want ErrMarkupChanged", f, err)
			}
			noCredentials(t, err.Error())
		})
	}
}

// Buttons are not entries, named or not.
func TestParseLoginFormIgnoresButtons(t *testing.T) {
	page := strings.Replace(fixture(t, "login_page.html"), `<button type="submit">Entrar</button>`,
		`<button type="submit" name="entrar" value="1">Entrar</button><input type="submit" name="enviar" value="x"><input type="image" name="img" src="x.png">`, 1)
	f, err := parseLoginForm([]byte(page), loginPageURLParsed())
	if err != nil {
		t.Fatal(err)
	}
	if len(f.hidden) != 5 {
		t.Fatalf("hidden = %d", len(f.hidden))
	}
}

func TestLoginRequest(t *testing.T) {
	f, err := parseLoginForm([]byte(fixture(t, "login_page.html")), loginPageURLParsed())
	if err != nil {
		t.Fatal(err)
	}
	req, err := f.request(testEmail, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != http.MethodPost || req.URL.String() != authFormURL || req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
		t.Fatalf("request = %s %s %s", req.Method, req.URL, req.Header.Get("Content-Type"))
	}
	b, _ := io.ReadAll(req.Body)
	got, _ := url.ParseQuery(string(b))
	want := []string{"email", "password", "fromApp", "fromUrl", "idFB", "idGL", "flagRecuerdame"}
	if len(got) != len(want) || got.Get("email") != testEmail || got.Get("password") != testPassword || got.Get("fromUrl") != "https://supermercado.eroski.es/es/ficticio/" {
		t.Fatalf("form has %d fields", len(got))
	}
	for _, k := range want {
		if _, ok := got[k]; !ok {
			t.Fatalf("field %s missing", k)
		}
	}
	for _, c := range [][2]string{{"", testPassword}, {"  ", testPassword}, {testEmail, ""}} {
		if _, err := f.request(c[0], c[1]); !errors.Is(err, errLoginCredentials) {
			t.Fatalf("empty credential accepted: %v", err)
		}
	}
}

func TestParseSMSChallenge(t *testing.T) {
	ch, err := parseSMSChallenge([]byte(fixture(t, "login_sms.html")))
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.state["fromApp"]) != 2 || ch.state.Get("tipoDobleVerificacion") != "SMS" || len(ch.state) != 10 {
		t.Fatalf("state has %d names", len(ch.state))
	}
	if _, ok := ch.state["smsCode"]; ok {
		t.Fatal("the code field is not state")
	}
	noCredentials(t, fmt.Sprintf("%v %+v %#v", ch, ch, ch))
	c, m, _ := multiClient()
	if err := c.confirmSMS(newMemSession(), ch, "123456"); !errors.Is(err, errLoginBlockedByEvidence) || len(m.seen) != 0 {
		t.Fatalf("confirmSMS = %v after %d requests", err, len(m.seen))
	}
}

// The page's script fields may be present; they are not state.
func TestParseSMSChallengeOptionalFields(t *testing.T) {
	page := strings.Replace(fixture(t, "login_sms.html"), `<button type="button">`,
		`<input type="hidden" name="ip" value=""><input type="hidden" name="honeypot" value=""><input type="hidden" name="idDispositivo" value=""><button type="button" name="b">`, 1)
	ch, err := parseSMSChallenge([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := ch.state["ip"]; ok || len(ch.state) != 10 {
		t.Fatalf("state has %d names", len(ch.state))
	}
}

func TestParseSMSChallengeRejects(t *testing.T) {
	page := fixture(t, "login_sms.html")
	code := `<input type="text" name="smsCode" inputmode="numeric">`
	cases := map[string]string{
		"no code field":       strings.Replace(page, code, "", 1),
		"hidden code field":   strings.Replace(page, code, `<input type="hidden" name="smsCode">`, 1),
		"code in hidden box":  strings.Replace(page, code, `<span hidden>`+code+`</span>`, 1),
		"code inert":          strings.Replace(page, code, `<span inert>`+code+`</span>`, 1),
		"two code forms":      strings.Replace(page, "</main>", "<form>"+code+"</form></main>", 1),
		"fromApp once":        strings.Replace(page, `<input type="hidden" name="fromApp" value="app-ficticia">`, "", 1),
		"missing wtT":         strings.Replace(page, `<input type="hidden" name="wtT" value="t-ficticio">`, "", 1),
		"unexpected field":    strings.Replace(page, code, code+`<input type="hidden" name="otro" value="x">`, 1),
		"state field visible": strings.Replace(page, `type="hidden" name="clave1"`, `type="text" name="clave1"`, 1),
		"login form instead":  fixture(t, "login_page.html"),
		"readonly code":       strings.Replace(page, code, `<input type="text" name="smsCode" readonly>`, 1),
		"disabled code":       strings.Replace(page, code, `<input type="text" name="smsCode" disabled>`, 1),
		"code as checkbox":    strings.Replace(page, code, `<input type="checkbox" name="smsCode">`, 1),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if body == page {
				t.Fatal("variant did not change the page")
			}
			ch, err := parseSMSChallenge([]byte(body))
			if !errors.Is(err, ErrMarkupChanged) || ch != nil {
				t.Fatalf("challenge = %v, err = %v; want ErrMarkupChanged", ch, err)
			}
			noCredentials(t, err.Error())
		})
	}
}

// The observed steps 1 and 2: GET the shop login page, POST the form to the
// SSO, recognise the SMS screen. Nothing more is sent.
func TestStartLoginStopsAtSMS(t *testing.T) {
	c, m, clock := multiClient(
		hopAnswer{body: fixture(t, "login_page.html"), setCookie: []string{"JSESSIONID=shop-ficticio; Path=/; Secure; HttpOnly"}},
		hopAnswer{body: fixture(t, "login_sms.html"), setCookie: []string{"SSOSTATE=sso-ficticio; Path=/areacliente; Secure"}},
	)
	s := newMemSession()
	ch, err := c.startLogin(s, testEmail, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.state) != 10 || len(m.seen) != 2 {
		t.Fatalf("%d requests, state %d", len(m.seen), len(ch.state))
	}
	get, post := m.seen[0], m.seen[1]
	if get.method != "GET" || get.url != loginPageURL || get.cookie != "" {
		t.Fatalf("first request = %s %s cookie %q", get.method, get.url, get.cookie)
	}
	if post.method != "POST" || post.url != authFormURL || post.contentType != "application/x-www-form-urlencoded" {
		t.Fatalf("second request = %s %s %s", post.method, post.url, post.contentType)
	}
	// The shop cookie never goes to the SSO host.
	if post.cookie != "" || post.form.Get("password") != testPassword || post.form.Get("fromApp") != "app-ficticia" {
		t.Fatalf("POST cookie %q, %d fields", post.cookie, len(post.form))
	}
	if !s.hasFor(mustURL(loginPageURL)) || !s.hasFor(mustURL(authFormURL)) {
		t.Fatal("cookies not kept in memory per host")
	}
	if clock.slept != time.Second {
		t.Fatalf("slept %v between the two hops, want 1s", clock.slept)
	}
}

func TestStartLoginFailures(t *testing.T) {
	page, sms := fixture(t, "login_page.html"), fixture(t, "login_sms.html")
	cases := map[string]struct {
		answers  []hopAnswer
		want     error
		requests int
	}{
		"login page 403":         {[]hopAnswer{{status: 403}}, store.ErrBlocked, 1},
		"login page 429":         {[]hopAnswer{{status: 429}}, store.ErrBlocked, 1},
		"login page captcha":     {[]hopAnswer{{body: fixture(t, "captcha.html")}}, store.ErrBlocked, 1},
		"login page redirect":    {[]hopAnswer{{status: 302, location: "https://areacliente.eroski.es/areacliente/es/nlrLogin?ticket=ST-secret"}}, errLoginPage, 1},
		"login page elsewhere":   {[]hopAnswer{{status: 302, location: "https://evil.example.com/es/login/?ST-secret"}}, errRedirectNotAllowed, 1},
		"login page over http":   {[]hopAnswer{{status: 302, location: "http://areacliente.eroski.es/x"}}, errRedirectNotAllowed, 1},
		"login page bad target":  {[]hopAnswer{{status: 302, location: "http://[::1%zz/ST-secret"}}, errHopTransport, 1},
		"login page 500":         {[]hopAnswer{{status: 500, body: "ST-secret"}}, errLoginPage, 1},
		"login page changed":     {[]hopAnswer{{body: "<html><body>otra cosa</body></html>"}}, ErrMarkupChanged, 1},
		"credentials 403":        {[]hopAnswer{{body: page}, {status: 403}}, store.ErrBlocked, 2},
		"credentials captcha":    {[]hopAnswer{{body: page}, {body: fixture(t, "captcha.html")}}, store.ErrBlocked, 2},
		"credentials redirect":   {[]hopAnswer{{body: page}, {status: 302, location: "https://supermercado.eroski.es/es/sso/logincallback/?ticket=ST-secret"}}, errLoginAnswer, 2},
		"redirect elsewhere":     {[]hopAnswer{{body: page}, {status: 302, location: "https://evil.example.com/?ticket=ST-secret"}}, errRedirectNotAllowed, 2},
		"login form again":       {[]hopAnswer{{body: page}, {body: page}}, errLoginAnswer, 2},
		"credentials 500":        {[]hopAnswer{{body: page}, {status: 500, body: testPassword}}, errLoginAnswer, 2},
		"SMS screen changed":     {[]hopAnswer{{body: page}, {body: strings.Replace(sms, `name="wtT"`, `name="otro"`, 1)}}, errLoginAnswer, 2},
		"form posts to elsewere": {[]hopAnswer{{body: strings.Replace(page, "https://areacliente.eroski.es/areacliente/es/nlrAuth/form", "https://evil.example.com/areacliente/es/nlrAuth/form", 1)}}, ErrMarkupChanged, 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c, m, _ := multiClient(tc.answers...)
			ch, err := c.startLogin(newMemSession(), testEmail, testPassword)
			if !errors.Is(err, tc.want) || ch != nil {
				t.Fatalf("challenge = %v, err = %v; want %v", ch, err, tc.want)
			}
			noCredentials(t, err.Error())
			if strings.Contains(err.Error(), "ST-secret") || strings.Contains(err.Error(), "evil") {
				t.Fatalf("diagnostic %q shows the answer", err)
			}
			if len(m.seen) != tc.requests {
				t.Fatalf("%d requests, want %d", len(m.seen), tc.requests)
			}
			for _, r := range m.seen {
				u, _ := url.Parse(r.url)
				if !authHosts[u.Hostname()] {
					t.Fatalf("request left the allowed hosts: %s", u.Hostname())
				}
			}
		})
	}
}

// After a block, no further request goes to Eroski in the process, login or
// cart.
func TestStartLoginBlockStopsEverything(t *testing.T) {
	c, m, _ := multiClient(hopAnswer{status: 403})
	if _, err := c.startLogin(newMemSession(), testEmail, testPassword); !errors.Is(err, store.ErrBlocked) {
		t.Fatal(err)
	}
	if _, err := c.startLogin(newMemSession(), testEmail, testPassword); !errors.Is(err, store.ErrBlocked) {
		t.Fatal(err)
	}
	if _, err := c.readCart(testSession()); !errors.Is(err, store.ErrBlocked) {
		t.Fatal(err)
	}
	if len(m.seen) != 1 {
		t.Fatalf("%d requests after a block, want 1", len(m.seen))
	}
}

func TestStartLoginNeedsCredentialsBeforeAnyRequest(t *testing.T) {
	c, m, _ := multiClient()
	for _, cr := range [][2]string{{"", testPassword}, {testEmail, ""}} {
		if _, err := c.startLogin(newMemSession(), cr[0], cr[1]); !errors.Is(err, errLoginCredentials) {
			t.Fatal(err)
		}
	}
	if len(m.seen) != 0 {
		t.Fatalf("%d requests without credentials", len(m.seen))
	}
}

func TestHopRefusesOtherHosts(t *testing.T) {
	c, m, _ := multiClient()
	for _, u := range []string{
		"https://evil.example.com/",
		"http://supermercado.eroski.es/es/login/",
		"https://supermercado.eroski.es:444/es/login/",
		"https://user@supermercado.eroski.es/es/login/",
		"https://www.eroski.es/",
	} {
		req, _ := http.NewRequest(http.MethodGet, u, nil)
		if _, err := c.hop(newMemSession(), req); !errors.Is(err, errHostNotAllowed) {
			t.Fatalf("%s: err = %v", u, err)
		}
	}
	if len(m.seen) != 0 {
		t.Fatalf("%d requests to refused hosts", len(m.seen))
	}
}

// The standard jar handles expiry, Path and same-name cookies; on top of it a
// cookie only goes back to the exact host that set it.
func TestMemSessionCookies(t *testing.T) {
	s := newMemSession()
	shop := mustURL("https://supermercado.eroski.es/es/login/")
	s.take(shop, []*http.Cookie{
		{Name: "A", Value: "root", Path: "/"},
		{Name: "A", Value: "es", Path: "/es"},
		{Name: "B", Value: "2", Path: "/"},
		{Name: "W", Value: "wide", Path: "/", Domain: "eroski.es"},
		{Name: "OLD", Value: "x", Path: "/", Expires: time.Now().Add(-time.Hour)},
	})
	s.take(shop, []*http.Cookie{{Name: "B", Path: "/", MaxAge: -1}})
	s.take(mustURL("https://evil.example.com/"), []*http.Cookie{{Name: "C", Value: "4", Path: "/"}})
	s.take(mustURL("http://supermercado.eroski.es/"), []*http.Cookie{{Name: "D", Value: "5", Path: "/"}})

	cookieFor := func(u string) string {
		req, _ := http.NewRequest(http.MethodGet, u, nil)
		s.attach(req)
		return req.Header.Get("Cookie")
	}
	if got := cookieFor("https://supermercado.eroski.es/es/mycart/"); got != "A=es; A=root; W=wide" {
		t.Fatalf("shop /es Cookie = %q", got)
	}
	if got := cookieFor("https://supermercado.eroski.es/"); got != "A=root; W=wide" {
		t.Fatalf("shop / Cookie = %q", got)
	}
	// W carried Domain=eroski.es, but it stays with the shop.
	if got := cookieFor("https://areacliente.eroski.es/areacliente/es/nlrLogin"); got != "" {
		t.Fatalf("SSO Cookie = %q", got)
	}
	if got := cookieFor("http://supermercado.eroski.es/"); got != "" {
		t.Fatalf("plain HTTP Cookie = %q", got)
	}
}
