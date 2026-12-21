package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jgalea/grocery-cli/internal/store"
)

// refuseNetwork replaces the default transport, which the Eroski adapter uses,
// with one that records and refuses every request.
type refuseNetwork struct {
	mu   sync.Mutex
	reqs []string
}

func (r *refuseNetwork) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, req.Method+" "+req.URL.String())
	return nil, errors.New("network refused in tests")
}

func noNetwork(t *testing.T) *refuseNetwork {
	t.Helper()
	rn := &refuseNetwork{}
	prev := http.DefaultTransport
	http.DefaultTransport = rn
	t.Cleanup(func() {
		http.DefaultTransport = prev
		if len(rn.reqs) != 0 {
			t.Errorf("plan made network requests: %v", rn.reqs)
		}
	})
	return rn
}

// runCLI runs the real entry point and returns its exit code and stdout.
func runCLI(t *testing.T, args ...string) (int, string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	prev := os.Stdout
	os.Stdout = w
	code := run(args)
	os.Stdout = prev
	w.Close()
	out, _ := io.ReadAll(r)
	return code, string(out)
}

func planFile(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "plan.txt")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// planJSON runs the plan with --json and decodes it with numbers kept exact.
func planJSON(t *testing.T, args ...string) map[string]any {
	t.Helper()
	code, out := runCLI(t, append(args, "--json")...)
	if code != 1 {
		t.Fatalf("exit %d, want 1 for an incomplete plan\n%s", code, out)
	}
	dec := json.NewDecoder(strings.NewReader(out))
	dec.UseNumber()
	var p map[string]any
	if err := dec.Decode(&p); err != nil {
		t.Fatalf("plan output is not JSON: %v\n%s", err, out)
	}
	return p
}

type wantLine struct{ id, qty string }

func checkLines(t *testing.T, p map[string]any, want []wantLine) {
	t.Helper()
	if p["store"] != "eroski" || p["dryRun"] != true || p["complete"] != false || p["total"] != nil {
		t.Fatalf("plan header %v", p)
	}
	lines, _ := p["lines"].([]any)
	if len(lines) != len(want) {
		t.Fatalf("got %d lines %v, want %v", len(lines), lines, want)
	}
	for i, raw := range lines {
		l := raw.(map[string]any)
		if l["id"] != want[i].id || l["qty"] != json.Number(want[i].qty) || l["status"] != "pending" || l["reason"] == "" {
			t.Fatalf("line %d = %v, want %s × %s pending", i, l, want[i].id, want[i].qty)
		}
		for _, k := range []string{"price", "subtotal", "name"} {
			if _, ok := l[k]; ok {
				t.Fatalf("line %d carries %s: %v", i, k, l)
			}
		}
	}
}

// The real Eroski adapter: every line stays pending in every format, there is
// no total, and no request leaves the process.
func TestPlanEroskiStaysPendingOffline(t *testing.T) {
	noNetwork(t)
	f := planFile(t, "# lista\n00123 2.50\n\nA-7 0.125 # peso\n9 9999.999\n007 00001\n008 0002.50\n009 00009999.999\n010 0.5\n")
	want := []wantLine{{"00123", "2.5"}, {"A-7", "0.125"}, {"9", "9999.999"}, {"007", "1"}, {"008", "2.5"}, {"009", "9999.999"}, {"010", "0.5"}}
	checkLines(t, planJSON(t, "--store", "eroski", "plan", "-f", f), want)

	code, out := runCLI(t, "--store", "eroski", "plan", "-f", f)
	for _, s := range []string{"[00123] × 2.5  PENDING", "[A-7] × 0.125  PENDING", "[9] × 9999.999  PENDING", "[007] × 1  PENDING", "[008] × 2.5  PENDING", "[009] × 9999.999  PENDING", "total: INCOMPLETE"} {
		if code != 1 || !strings.Contains(out, s) {
			t.Fatalf("exit %d, text output lacks %q:\n%s", code, s, out)
		}
	}
	code, out = runCLI(t, "--store", "eroski", "plan", "-f", f, "--toon")
	for _, s := range []string{`"00123",2.5,`, "A-7,0.125,", `"9",9999.999,`, `"007",1,`, `"008",2.5,`, `"009",9999.999,`, "total: null"} {
		if code != 1 || !strings.Contains(out, s) {
			t.Fatalf("exit %d, TOON output lacks %q:\n%s", code, s, out)
		}
	}

	// Positional IDs keep order and leading zeros, with quantity 1.
	checkLines(t, planJSON(t, "--store", "eroski", "plan", "00123", "A-7"), []wantLine{{"00123", "1"}, {"A-7", "1"}})
}

// spyStore is a logged-in store with a cart; it records every call.
type spyStore struct{ calls []string }

func (s *spyStore) Key() string { return "eroski" }
func (s *spyStore) Search(term string, _ int, _ bool) ([]store.Hit, error) {
	s.calls = append(s.calls, "Search")
	return nil, nil
}
func (s *spyStore) CategoryProducts(string, int, bool) ([]store.Hit, error) {
	s.calls = append(s.calls, "CategoryProducts")
	return nil, nil
}
func (s *spyStore) Product(string) (*store.Product, error) {
	s.calls = append(s.calls, "Product")
	return &store.Product{}, nil
}
func (s *spyStore) Categories(int) ([]store.Category, error) {
	s.calls = append(s.calls, "Categories")
	return nil, nil
}
func (s *spyStore) LoggedIn() bool { s.calls = append(s.calls, "LoggedIn"); return true }
func (s *spyStore) CartGet() (*store.Cart, error) {
	s.calls = append(s.calls, "CartGet")
	return &store.Cart{}, nil
}
func (s *spyStore) CartAdd(string, float64) (*store.Cart, error) {
	s.calls = append(s.calls, "CartAdd")
	return &store.Cart{}, nil
}
func (s *spyStore) CartSet(string, float64) (*store.Cart, error) {
	s.calls = append(s.calls, "CartSet")
	return &store.Cart{}, nil
}
func (s *spyStore) CartClear() (*store.Cart, error) {
	s.calls = append(s.calls, "CartClear")
	return &store.Cart{}, nil
}

func useStore(t *testing.T, st store.Store) {
	t.Helper()
	prev := newStore
	newStore = func(*common) (store.Store, error) { return st, nil }
	t.Cleanup(func() { newStore = prev })
}

// Even against a logged-in store with a cart, the plan calls nothing but Key:
// no cart read or write, no search, no product lookup.
func TestPlanNeverTouchesTheStore(t *testing.T) {
	noNetwork(t)
	spy := &spyStore{}
	useStore(t, spy)
	f := planFile(t, "1 2\n2\n")
	for _, args := range [][]string{
		{"--store", "eroski", "plan", "-f", f},
		{"--store", "eroski", "plan", "-f", f, "--json"},
		{"--store", "eroski", "plan", "-f", f, "--toon"},
		{"--store", "eroski", "plan", "1", "2"},
	} {
		if code, out := runCLI(t, args...); code != 1 || out == "" {
			t.Fatalf("%v: exit %d, output %q", args, code, out)
		}
	}
	if len(spy.calls) != 0 {
		t.Fatalf("plan called the store: %v", spy.calls)
	}
}

// Ambiguous or unrepresentable input fails before any plan is printed.
func TestPlanRejectsAmbiguousInput(t *testing.T) {
	noNetwork(t)
	spy := &spyStore{}
	useStore(t, spy)
	file := func(body string) []string { return []string{"--store", "eroski", "plan", "-f", planFile(t, body)} }
	cases := map[string][]string{
		"no store":                          {"plan", "1"},
		"file and positionals":              append(file("123 2\n"), "456"),
		"stdin and positional":              {"--store", "eroski", "plan", "-f", "-", "456"},
		"-f= alone":                         {"--store", "eroski", "plan", "-f="},
		"-f= and positional":                {"--store", "eroski", "plan", "-f=", "456"},
		"positional and -f=":                {"--store", "eroski", "plan", "456", "-f="},
		"-f empty alone":                    {"--store", "eroski", "plan", "-f", ""},
		"-f empty positional":               {"--store", "eroski", "plan", "-f", "", "456"},
		"--f= and positional":               {"--store", "eroski", "plan", "--f=", "456"},
		"qty over range zeros":              file("1 010000\n"),
		"qty too many decimals after zeros": file("1 0001.0001\n"),
		"qty 1e20":                          file("001 1e20\n"),
		"qty 2^53+1":                        file("001 9007199254740993\n"),
		"qty over range":                    file("1 10000\n"),
		"qty four decimals":                 file("1 0.0001\n"),
		"qty zero":                          file("1 0\n"),
		"qty zero decimals":                 file("1 0.000\n"),
		"qty negative":                      file("1 -1\n"),
		"qty sign":                          file("1 +1\n"),
		"qty no integer part":               file("1 .5\n"),
		"qty trailing point":                file("1 1.\n"),
		"qty comma":                         file("1 1,5\n"),
		"qty word":                          file("1 2x\n"),
		"extra fields":                      file("1 2 leche\n"),
		"duplicate id":                      file("1\n1 2\n"),
		"duplicate positional":              {"--store", "eroski", "plan", "1", "1"},
		"empty list":                        file("# nada\n"),
		"qty positional":                    {"--store", "eroski", "plan", "1 2"},
	}
	for name, args := range cases {
		t.Setenv("GROCERY_STORE", "")
		for _, format := range []string{"", "--json", "--toon"} {
			a := append([]string(nil), args...)
			if format != "" {
				a = append(a, format)
			}
			if code, out := runCLI(t, a...); code != 1 || out != "" {
				t.Errorf("%s %s: exit %d, stdout %q; want 1 and nothing printed", name, format, code, out)
			}
		}
	}
	if len(spy.calls) != 0 {
		t.Fatalf("invalid input reached the store: %v", spy.calls)
	}
}

// `grocery help` and `grocery plan --help` show the same plan grammar.
func TestPlanHelpIsShared(t *testing.T) {
	fs, _, _, _ := newPlanFlags()
	var b strings.Builder
	fs.SetOutput(&b)
	fs.Usage()
	if !strings.Contains(b.String(), planHelp) {
		t.Fatalf("plan --help lacks the plan grammar:\n%s", b.String())
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	prev := os.Stderr
	os.Stderr = w
	usage()
	os.Stderr = prev
	w.Close()
	global, _ := io.ReadAll(r)
	if strings.Count(string(global), planHelp) != 1 {
		t.Fatalf("global help must contain the plan grammar once:\n%s", global)
	}
}
