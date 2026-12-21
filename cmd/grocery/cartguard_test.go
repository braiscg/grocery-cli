package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jgalea/grocery-cli/internal/cartguard"
	"github.com/jgalea/grocery-cli/internal/history"
	"github.com/jgalea/grocery-cli/internal/store"
	"github.com/jgalea/grocery-cli/internal/store/storetest"
)

// useStore makes every MCP tool resolve to st, and keeps history in a temp dir.
func useStore(t *testing.T, st store.Store) {
	t.Helper()
	t.Setenv("GROCERY_CONFIG_DIR", t.TempDir())
	prev := mcpStore
	mcpStore = func(string, string) (store.Store, error) { return st, nil }
	t.Cleanup(func() { mcpStore = prev })
}

func newFake() *storetest.Store {
	return storetest.New(store.Product{Hit: store.Hit{ID: "milk", Name: "Leche", Price: 1.25, Currency: "EUR"}})
}

func callCart(t *testing.T, tool string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	t1, t2 := mcp.NewInMemoryTransports()
	if _, err := newMCPServer().Connect(ctx, t1, nil); err != nil {
		t.Fatal(err)
	}
	session, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func resultText(res *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

func TestMCPCartWriteRefused(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*storetest.Store)
		args  map[string]any
		want  string
	}{
		{"price unverifiable with max", nil, map[string]any{"store": "fake", "id": "eggs", "max": 5}, "price could not be verified"},
		{"over max", nil, map[string]any{"store": "fake", "id": "milk", "qty": 2, "max": 2}, "exceeds"},
		{"qty out of range", nil, map[string]any{"store": "fake", "id": "milk", "qty": 5000}, "invalid quantity"},
		{"expired session", func(s *storetest.Store) { s.CartErr = errors.New("401") }, map[string]any{"store": "fake", "id": "milk"}, "could not read the cart"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			if c.setup != nil {
				c.setup(f)
			}
			useStore(t, f)
			res := callCart(t, "cart_add", c.args)
			if msg := resultText(res); !res.IsError || !strings.Contains(msg, c.want) {
				t.Fatalf("got error=%v %q, want %q", res.IsError, msg, c.want)
			}
			if len(f.Writes) != 0 {
				t.Fatalf("cart was written: %v", f.Writes)
			}
		})
	}
}

func TestMCPPartialFailureIsReported(t *testing.T) {
	f := newFake()
	f.WriteErr = errors.New("502")
	useStore(t, f)
	res := callCart(t, "cart_add", map[string]any{"store": "fake", "id": "milk", "max": 5})
	msg := resultText(res)
	if !res.IsError || !strings.Contains(msg, string(cartguard.NotApplied)) || !strings.Contains(msg, "Nothing was retried") {
		t.Fatalf("got %q", msg)
	}
	if len(f.Writes) != 1 {
		t.Fatalf("writes = %v, want exactly one", f.Writes)
	}
	if recs, err := history.Load(); err != nil || len(recs) != 0 {
		t.Fatalf("history = %v, %v; a failed add must not be recorded", recs, err)
	}
}

func TestMCPCartAddConfirmed(t *testing.T) {
	f := newFake()
	useStore(t, f)
	res := callCart(t, "cart_add", map[string]any{"store": "fake", "id": "milk", "qty": 2, "max": 2.5})
	if res.IsError {
		t.Fatal(resultText(res))
	}
	var cart store.Cart
	if err := json.Unmarshal([]byte(resultText(res)), &cart); err != nil || len(cart.Lines) != 1 || cart.Lines[0].Qty != 2 {
		t.Fatalf("cart = %+v, %v", cart, err)
	}
	if recs, err := history.Load(); err != nil || len(recs) != 1 {
		t.Fatalf("history = %v, %v", recs, err)
	}
}

func TestUsualsDryRunNeedsNoSession(t *testing.T) {
	t.Setenv("GROCERY_CONFIG_DIR", t.TempDir())
	for i := 0; i < 2; i++ {
		history.Append(history.Record{Store: "mercadona", ProductID: "4240", ProductName: "Leche", Qty: 2, UnitPrice: 1, Timestamp: time.Now().UTC()}, t.Logf)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	err = cmdUsualsOrder([]string{"--store", "mercadona", "--dry-run", "--json"})
	os.Stdout = stdout
	w.Close()
	if err != nil {
		t.Fatal(err)
	}
	out, _ := io.ReadAll(r)
	var got []map[string]any
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	want := []map[string]any{{"id": "4240", "name": "Leche", "qty": 2.0}}
	if b1, b2 := mustJSON(t, got), mustJSON(t, want); b1 != b2 {
		t.Fatalf("dry run = %s, want %s", b1, b2)
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMCPCartSetIsNotPurchaseHistory(t *testing.T) {
	f := newFake()
	useStore(t, f)
	res := callCart(t, "cart_set", map[string]any{"store": "fake", "id": "milk", "qty": 2, "max": 2.5})
	if res.IsError {
		t.Fatal(resultText(res))
	}
	if recs, err := history.Load(); err != nil || len(recs) != 0 {
		t.Fatalf("history = %v, %v", recs, err)
	}
}

// qty omitted and qty 0 mean different things: add defaults to 1, set needs a
// quantity and only an explicit 0 removes the line.
func TestMCPQuantityContract(t *testing.T) {
	cases := []struct {
		name    string
		tool    string
		args    map[string]any
		wantErr string
		wantQty float64 // milk quantity left in the cart
		writes  int
	}{
		{"add, qty omitted", "cart_add", map[string]any{"store": "fake", "id": "milk"}, "", 2, 1},
		{"add, qty 0", "cart_add", map[string]any{"store": "fake", "id": "milk", "qty": 0}, "invalid quantity", 1, 0},
		{"set, qty omitted", "cart_set", map[string]any{"store": "fake", "id": "milk"}, "qty is required", 1, 0},
		{"set, qty 0", "cart_set", map[string]any{"store": "fake", "id": "milk", "qty": 0}, "", 0, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFake()
			f.Lines = []store.CartLine{{ID: "milk", Name: "Leche", Qty: 1, Price: 1.25}}
			useStore(t, f)
			res := callCart(t, c.tool, c.args)
			if msg := resultText(res); res.IsError != (c.wantErr != "") || !strings.Contains(msg, c.wantErr) {
				t.Fatalf("got error=%v %q, want %q", res.IsError, msg, c.wantErr)
			}
			var qty float64
			for _, l := range f.Lines {
				if l.ID == "milk" {
					qty = l.Qty
				}
			}
			if qty != c.wantQty || len(f.Writes) != c.writes {
				t.Fatalf("qty = %v, writes = %v", qty, f.Writes)
			}
		})
	}
}

// A store whose cart keys lines on another id than the catalog (Bonpreu) is
// confirmed through the line's alias, and the history takes the price from that
// cart line rather than from the product page.
func TestMCPCartAddByCatalogIDConfirmed(t *testing.T) {
	f := newFake()
	f.CartIDs = map[string]string{"milk": "5d1f-uuid"}
	f.CartPrice = 1.40
	useStore(t, f)
	res := callCart(t, "cart_add", map[string]any{"store": "fake", "id": "milk", "qty": 2})
	if res.IsError {
		t.Fatal(resultText(res))
	}
	if !strings.Contains(resultText(res), `"id":"5d1f-uuid"`) {
		t.Fatalf("cart = %s", resultText(res))
	}
	recs, err := history.Load()
	if err != nil || len(recs) != 1 || recs[0].UnitPrice != 1.40 || recs[0].ProductID != "milk" {
		t.Fatalf("history = %+v, %v", recs, err)
	}
}
