package main

import (
	"encoding/json"
	"errors"
	"fmt"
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
	t.Cleanup(func() { http.DefaultTransport = prev })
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

func decodePlan(t *testing.T, out string) planPreview {
	t.Helper()
	var p planPreview
	if err := json.Unmarshal([]byte(out), &p); err != nil {
		t.Fatalf("plan output is not JSON: %v\n%s", err, out)
	}
	return p
}

// fakeStore is a logged-in store with a cart, name search and verification.
// It records every call so a test can prove which ones the plan made.
type fakeStore struct {
	verify map[string]func() (*store.Product, error)
	calls  []string
}

func (f *fakeStore) rec(s string) { f.calls = append(f.calls, s) }

func (f *fakeStore) Key() string { return "eroski" }
func (f *fakeStore) Search(term string, _ int, _ bool) ([]store.Hit, error) {
	f.rec("Search " + term)
	return []store.Hit{{ID: "alt", Name: "alternative", Price: 1, Available: true}}, nil
}
func (f *fakeStore) CategoryProducts(string, int, bool) ([]store.Hit, error) {
	f.rec("CategoryProducts")
	return nil, nil
}
func (f *fakeStore) Product(id string) (*store.Product, error) {
	f.rec("Product " + id)
	return &store.Product{Hit: store.Hit{ID: id, Name: "unverified", Price: 1, Available: true}}, nil
}
func (f *fakeStore) Categories(int) ([]store.Category, error) { return nil, nil }
func (f *fakeStore) LoggedIn() bool                           { return true }
func (f *fakeStore) CartGet() (*store.Cart, error)            { f.rec("CartGet"); return &store.Cart{}, nil }
func (f *fakeStore) CartAdd(id string, q float64) (*store.Cart, error) {
	f.rec("CartAdd " + id)
	return &store.Cart{}, nil
}
func (f *fakeStore) CartSet(id string, q float64) (*store.Cart, error) {
	f.rec("CartSet " + id)
	return &store.Cart{}, nil
}
func (f *fakeStore) CartClear() (*store.Cart, error) { f.rec("CartClear"); return &store.Cart{}, nil }
func (f *fakeStore) Verify(id string) (*store.Product, error) {
	f.rec("Verify " + id)
	if fn, ok := f.verify[id]; ok {
		return fn()
	}
	return nil, fmt.Errorf("unexpected verify %s", id)
}

func verified(id, name string, price float64) func() (*store.Product, error) {
	return func() (*store.Product, error) {
		return &store.Product{Hit: store.Hit{ID: id, Name: name, Price: price, Currency: "EUR", Available: true}}, nil
	}
}

func useStore(t *testing.T, st store.Store) {
	t.Helper()
	prev := newStore
	newStore = func(*common) (store.Store, error) { return st, nil }
	t.Cleanup(func() { newStore = prev })
}

// The real Eroski adapter cannot verify a product by ID yet: every line stays
// pending, no total is given, and no request leaves the process.
func TestPlanEroskiStaysPendingOffline(t *testing.T) {
	rn := noNetwork(t)
	f := planFile(t, "# lista\n12345 2\n67890\n")
	for _, format := range []string{"--json", "--toon", ""} {
		args := []string{"--store", "eroski", "plan", "-f", f}
		if format != "" {
			args = append(args, format)
		}
		code, out := runCLI(t, args...)
		if code != 1 {
			t.Fatalf("%s: exit %d, want 1 for an incomplete plan\n%s", format, code, out)
		}
		if format == "" && !strings.Contains(out, "total: INCOMPLETE") {
			t.Fatalf("text output must mark the total incomplete:\n%s", out)
		}
		if format != "--json" {
			continue
		}
		p := decodePlan(t, out)
		if p.Store != "eroski" || !p.DryRun || p.Complete || p.Total != nil || p.KnownSubtotal != "0.00" {
			t.Fatalf("got %+v", p)
		}
		if len(p.Lines) != 2 || p.Lines[0].Qty != 2 {
			t.Fatalf("lines %+v", p.Lines)
		}
		for _, l := range p.Lines {
			if l.Status != planPending || l.Price != "" || l.Name != "" || l.Reason == "" {
				t.Fatalf("line %+v must be pending, without price or name", l)
			}
		}
	}
	if len(rn.reqs) != 0 {
		t.Fatalf("plan made network requests: %v", rn.reqs)
	}
}

// Whatever the store answers, the plan only calls Verify: no cart access, no
// name search, no Product fallback. Unknown data and failures stay pending and
// the first failure stops further requests.
func TestPlanNeverWritesAndKeepsUnknownsPending(t *testing.T) {
	noNetwork(t)
	cases := []struct {
		name     string
		body     string
		verify   map[string]func() (*store.Product, error)
		wantCode int
		want     map[string]planStatus
		calls    []string
		total    string
	}{
		{
			name: "all verified",
			body: "1 2\n2 0.5\n",
			verify: map[string]func() (*store.Product, error){
				"1": verified("1", "leche", 1.10), "2": verified("2", "pan", 2.00),
			},
			want:  map[string]planStatus{"1": planVerified, "2": planVerified},
			calls: []string{"Verify 1", "Verify 2"},
			total: "3.20",
		},
		{
			name: "confirmed absence and no stock are not substituted",
			body: "1\n2\n3\n",
			verify: map[string]func() (*store.Product, error){
				"1": verified("1", "leche", 1),
				"2": func() (*store.Product, error) { return nil, fmt.Errorf("eroski: %w", store.ErrNotFound) },
				"3": func() (*store.Product, error) { return nil, fmt.Errorf("eroski: %w", store.ErrOutOfStock) },
			},
			wantCode: 1,
			want:     map[string]planStatus{"1": planVerified, "2": planNotFound, "3": planOutOfStock},
			calls:    []string{"Verify 1", "Verify 2", "Verify 3"},
		},
		{
			name: "unknown price, unknown availability or another ID stay pending",
			body: "1\n2\n3\n",
			verify: map[string]func() (*store.Product, error){
				"1": verified("1", "sin precio", 0),
				"2": func() (*store.Product, error) {
					return &store.Product{Hit: store.Hit{ID: "2", Name: "sin stock conocido", Price: 1}}, nil
				},
				"3": verified("99", "otro", 1),
			},
			wantCode: 1,
			want:     map[string]planStatus{"1": planPending, "2": planPending, "3": planPending},
			calls:    []string{"Verify 1", "Verify 2", "Verify 3"},
		},
		{
			name: "a block stops further requests",
			body: "1\n2\n3\n",
			verify: map[string]func() (*store.Product, error){
				"1": verified("1", "leche", 1),
				"2": func() (*store.Product, error) { return nil, fmt.Errorf("eroski: %w", store.ErrBlocked) },
			},
			wantCode: 1,
			want:     map[string]planStatus{"1": planVerified, "2": planPending, "3": planPending},
			calls:    []string{"Verify 1", "Verify 2"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, format := range []string{"--json", ""} {
				fs := &fakeStore{verify: tc.verify}
				useStore(t, fs)
				args := []string{"--store", "eroski", "plan", "-f", planFile(t, tc.body)}
				if format != "" {
					args = append(args, format)
				}
				code, out := runCLI(t, args...)
				if code != tc.wantCode {
					t.Fatalf("%q: exit %d, want %d\n%s", format, code, tc.wantCode, out)
				}
				if strings.Join(fs.calls, ",") != strings.Join(tc.calls, ",") {
					t.Fatalf("%q: store calls %v, want only %v", format, fs.calls, tc.calls)
				}
				if format != "--json" {
					continue
				}
				p := decodePlan(t, out)
				for _, l := range p.Lines {
					if l.Status != tc.want[l.ID] {
						t.Fatalf("line %s: %s (%s), want %s", l.ID, l.Status, l.Reason, tc.want[l.ID])
					}
					if l.Status != planVerified && (l.Price != "" || l.Subtotal != "") {
						t.Fatalf("unverified line %s carries a price: %+v", l.ID, l)
					}
				}
				if tc.total == "" {
					if p.Complete || p.Total != nil {
						t.Fatalf("plan must be incomplete without total: %+v", p)
					}
				} else if !p.Complete || p.Total == nil || *p.Total != tc.total {
					t.Fatalf("want complete total %s, got %+v", tc.total, p)
				}
			}
		})
	}
}

func TestPlanInputIsStrict(t *testing.T) {
	noNetwork(t)
	fs := &fakeStore{}
	useStore(t, fs)
	for name, args := range map[string][]string{
		"no store":       {"plan", "1"},
		"zero quantity":  {"--store", "eroski", "plan", "-f", planFile(t, "1 0\n")},
		"bad quantity":   {"--store", "eroski", "plan", "-f", planFile(t, "1 2x\n")},
		"extra fields":   {"--store", "eroski", "plan", "-f", planFile(t, "1 2 leche\n")},
		"duplicate id":   {"--store", "eroski", "plan", "-f", planFile(t, "1\n1 2\n")},
		"empty list":     {"--store", "eroski", "plan", "-f", planFile(t, "# nada\n")},
		"qty positional": {"--store", "eroski", "plan", "1 2"},
	} {
		t.Setenv("GROCERY_STORE", "")
		if code, out := runCLI(t, args...); code != 1 || out != "" {
			t.Errorf("%s: exit %d, stdout %q; want 1 and nothing printed", name, code, out)
		}
	}
	if len(fs.calls) != 0 {
		t.Fatalf("invalid input reached the store: %v", fs.calls)
	}
}
