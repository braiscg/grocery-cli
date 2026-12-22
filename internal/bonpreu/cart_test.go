package bonpreu

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/jgalea/grocery-cli/internal/cartguard"
)

const (
	milkShort = "100200"
	milkUUID  = "5d1f0c2e-7a3b-4c9d-8e6f-0a1b2c3d4e5f"
	csrf      = "0f1e2d3c-4b5a-6978-8796-a5b4c3d2e1f0"
)

// fakeSite serves the Bonpreu pages and cart API from testdata. It keys the
// cart on the UUID, as the real API does, and records every write.
type fakeSite struct {
	mu        sync.Mutex
	qty       float64
	posts     int
	line      map[string]any // testdata/cart_line.json, mutated per test
	noAliasID bool           // cart lines omit product.retailerProductId
}

func newFakeSite(t *testing.T) (*fakeSite, *Client) {
	t.Helper()
	f := &fakeSite{}
	if err := json.Unmarshal(fixture(t, "cart_line.json"), &f.line); err != nil {
		t.Fatal(err)
	}
	home, product := fixture(t, "home.html"), fixture(t, "product_"+milkShort+".html")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == "GET" && r.URL.Path == "/":
			w.Write(home)
		case r.Method == "GET" && r.URL.Path == "/products/"+milkShort:
			w.Write(product)
		case r.Method == "GET" && r.URL.Path == cartActive:
			json.NewEncoder(w).Encode(f.cart())
		case r.Method == "POST" && r.URL.Path == strings.Split(applyQuantity, "?")[0]:
			f.posts++
			var items []cartItem
			if r.Header.Get("x-csrf-token") != csrf || json.NewDecoder(r.Body).Decode(&items) != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			for _, it := range items {
				if it.ProductID != milkUUID {
					http.Error(w, "unknown product", http.StatusBadRequest)
					return
				}
				f.qty += it.Quantity
			}
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return f, &Client{key: "bonpreu", lang: "ca", baseURL: srv.URL, ua: "test", http: srv.Client(), cookie: "global_sid=test"}
}

func (f *fakeSite) cart() map[string]any {
	items := []any{}
	if f.qty > 0 {
		line := map[string]any{}
		for k, v := range f.line {
			line[k] = v
		}
		line["quantity"] = f.qty
		if f.noAliasID {
			line["product"] = map[string]any{"name": "Llet sencera 1 l"}
		}
		items = append(items, line)
	}
	return map[string]any{"items": items, "totals": map[string]any{"itemPriceAfterPromos": map[string]any{"amount": "0", "currency": "EUR"}}}
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The catalog and the CLI use the short id; the cart reads back the UUID. The
// write must still be confirmed, and the public cart id stays the UUID.
func TestCartWriteByShortIDIsConfirmed(t *testing.T) {
	f, c := newFakeSite(t)
	cart, err := cartguard.Write(c, c, cartguard.Request{Op: cartguard.Add, ID: milkShort, Qty: 2, Max: 2.50})
	if err != nil {
		t.Fatal(err)
	}
	if len(cart.Lines) != 1 || cart.Lines[0].ID != milkUUID || cart.Lines[0].Qty != 2 {
		t.Fatalf("cart = %+v", cart.Lines)
	}
	if b, _ := json.Marshal(cart); strings.Contains(string(b), milkShort) {
		t.Fatalf("aliases leaked into the public cart: %s", b)
	}
	if _, err := cartguard.Write(c, c, cartguard.Request{Op: cartguard.Add, ID: milkShort, Qty: 1, Max: 1.25}); err != nil {
		t.Fatalf("second add: %v", err)
	}
	if _, err := cartguard.Write(c, c, cartguard.Request{Op: cartguard.Set, ID: milkShort, Qty: 0}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := cartguard.Write(c, c, cartguard.Request{Op: cartguard.Add, ID: milkUUID, Qty: 1}); err != nil {
		t.Fatalf("add by UUID: %v", err)
	}
	if f.qty != 1 || f.posts != 4 {
		t.Fatalf("qty = %v, posts = %d", f.qty, f.posts)
	}
}

func TestCartWriteWithoutIdentityOrPriceIsNotConfirmed(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(*fakeSite)
		outcome cartguard.Outcome
	}{
		{"cart line without the short id", func(f *fakeSite) { f.noAliasID = true }, cartguard.Uncertain},
		{"cart charges another price", func(f *fakeSite) { f.line["finalPrice"] = map[string]any{"amount": "1.10", "currency": "EUR"} }, cartguard.Applied},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, c := newFakeSite(t)
			tc.setup(f)
			_, err := cartguard.Write(c, c, cartguard.Request{Op: cartguard.Add, ID: milkShort, Qty: 2, Max: 5})
			var we *cartguard.WriteError
			if !errors.As(err, &we) || we.Outcome != tc.outcome || !errors.Is(err, cartguard.ErrDiscrepancy) {
				t.Fatalf("err = %v, want outcome %q", err, tc.outcome)
			}
			if f.posts != 1 {
				t.Fatalf("posts = %d, want exactly one (no retry)", f.posts)
			}
		})
	}
}
