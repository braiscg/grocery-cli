package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// eroskiConfig points the CLI at a temporary config directory and, when
// withSession is set, leaves a session file there.
func eroskiConfig(t *testing.T, withSession bool) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("GROCERY_CONFIG_DIR", dir)
	path := filepath.Join(dir, "eroski-session.json")
	if withSession {
		body := `{"version":1,"cookies":[{"name":"JSESSIONID","value":"ficticio","host":"supermercado.eroski.es","path":"/"}]}`
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// Login stops before reading stdin: no email or password prompt.
func TestEroskiLoginReadsNoCredential(t *testing.T) {
	noNetwork(t)
	eroskiConfig(t, false)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString("someone@example.com\nnot-a-password\n"); err != nil {
		t.Fatal(err)
	}
	w.Close()
	prev := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = prev }()

	if code, _ := runCLI(t, "--store", "eroski", "login"); code != 1 {
		t.Fatalf("login exit = %d, want 1", code)
	}
	left, _ := io.ReadAll(r)
	if !strings.HasPrefix(string(left), "someone@example.com") {
		t.Fatalf("login consumed stdin; left %q", left)
	}
}

func TestEroskiCartWithoutSession(t *testing.T) {
	noNetwork(t)
	eroskiConfig(t, false)
	if code, out := runCLI(t, "--store", "eroski", "cart", "get", "--json"); code != 1 || out != "" {
		t.Fatalf("cart get = %d %q, want a failure with no output", code, out)
	}
}

// Every write fails without a request, even with a session file.
func TestEroskiCartWritesRefusedOffline(t *testing.T) {
	noNetwork(t)
	path := eroskiConfig(t, true)
	before, _ := os.ReadFile(path)
	for _, args := range [][]string{
		{"cart", "add", "9000001", "1"},
		{"cart", "add", "9000001", "1", "--max", "10"},
		{"cart", "set", "9000001", "0"},
		{"cart", "clear"},
		{"usuals", "order"},
	} {
		if code, out := runCLI(t, append([]string{"--store", "eroski"}, args...)...); code != 1 || out != "" {
			t.Fatalf("%v = %d %q, want a failure with no output", args, code, out)
		}
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("a refused write changed the session file")
	}
}

func TestEroskiLogout(t *testing.T) {
	noNetwork(t)
	path := eroskiConfig(t, true)
	code, out := runCLI(t, "--store", "eroski", "logout")
	if code != 0 || !strings.Contains(out, "removed") {
		t.Fatalf("logout = %d %q", code, out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("session file still there: %v", err)
	}
	code, out = runCLI(t, "--store", "eroski", "logout")
	if code != 0 || !strings.Contains(out, "No local eroski session") {
		t.Fatalf("second logout = %d %q", code, out)
	}
}

// Stores without a local session keep their old answer.
func TestLogoutOtherStoreUnsupported(t *testing.T) {
	noNetwork(t)
	eroskiConfig(t, false)
	if code, _ := runCLI(t, "--store", "dia", "logout"); code != 1 {
		t.Fatalf("logout on a read-only store = %d, want 1", code)
	}
}

// fixtureTransport answers the Eroski cart page with a synthetic fixture and
// refuses anything else.
type fixtureTransport struct {
	t    *testing.T
	body string
	reqs []*http.Request
}

func (f *fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.reqs = append(f.reqs, r)
	if r.Method != http.MethodGet || r.URL.String() != "https://supermercado.eroski.es/es/mycart/?basketType=ALI" {
		f.t.Errorf("unexpected request %s %s", r.Method, r.URL)
		return nil, errors.New("refused")
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(f.body)), Request: r}, nil
}

func TestEroskiCartGetPrintsCart(t *testing.T) {
	eroskiConfig(t, true)
	b, err := os.ReadFile("../../internal/eroski/testdata/cart_two_lines.html")
	if err != nil {
		t.Fatal(err)
	}
	ft := &fixtureTransport{t: t, body: string(b)}
	prev := http.DefaultTransport
	http.DefaultTransport = ft
	t.Cleanup(func() { http.DefaultTransport = prev })

	code, out := runCLI(t, "--store", "eroski", "cart", "get")
	if code != 0 || !strings.Contains(out, "[9000001] Garbanzo cocido ficticio 400 g — 1 × 1.35€") ||
		!strings.Contains(out, "[900002] Pan de molde ficticio 450 g — 3, line shows 2.75€") ||
		!strings.Contains(out, "total: 4.10€") {
		t.Fatalf("cart get = %d\n%s", code, out)
	}
	code, out = runCLI(t, "--store", "eroski", "cart", "get", "--json")
	var cart struct {
		Count int `json:"count"`
		Lines []struct {
			ID        string  `json:"id"`
			Qty       float64 `json:"qty"`
			LineTotal float64 `json:"lineTotal"`
		} `json:"lines"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &cart) != nil || cart.Count != 2 || cart.Lines[1].LineTotal != 2.75 {
		t.Fatalf("cart get --json = %d %q", code, out)
	}
	if len(ft.reqs) != 2 || ft.reqs[0].Header.Get("Cookie") != "JSESSIONID=ficticio" {
		t.Fatalf("%d requests; first Cookie %q", len(ft.reqs), ft.reqs[0].Header.Get("Cookie"))
	}
}
