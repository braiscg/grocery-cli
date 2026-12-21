package cartguard_test

import (
	"errors"
	"math"
	"testing"

	"github.com/jgalea/grocery-cli/internal/cartguard"
	"github.com/jgalea/grocery-cli/internal/store"
	"github.com/jgalea/grocery-cli/internal/store/storetest"
)

func fake() *storetest.Store {
	return storetest.New(store.Product{Hit: store.Hit{ID: "milk", Name: "Leche", Price: 1.25, Currency: "EUR"}})
}

func add(qty, max float64) cartguard.Request {
	return cartguard.Request{Op: cartguard.Add, ID: "milk", Qty: qty, Max: max}
}

func TestRefusedBeforeWriting(t *testing.T) {
	cases := []struct {
		name  string
		setup func(*storetest.Store)
		req   cartguard.Request
		want  error
	}{
		{"zero add", nil, add(0, 0), cartguard.ErrInvalidQty},
		{"NaN qty", nil, add(math.NaN(), 0), cartguard.ErrInvalidQty},
		{"infinite qty", nil, add(math.Inf(1), 0), cartguard.ErrInvalidQty},
		{"qty above range", nil, add(cartguard.MaxQty+1, 0), cartguard.ErrInvalidQty},
		{"negative set", nil, cartguard.Request{Op: cartguard.Set, ID: "milk", Qty: -1}, cartguard.ErrInvalidQty},
		{"missing id", nil, cartguard.Request{Op: cartguard.Add, Qty: 1}, cartguard.ErrInvalidQty},
		{"cart unreadable (expired session)", func(s *storetest.Store) { s.CartErr = errors.New("401") }, add(1, 0), cartguard.ErrCartUnreadable},
		{"cart unreadable on clear", func(s *storetest.Store) { s.CartErr = errors.New("401") }, cartguard.Request{Op: cartguard.Clear}, cartguard.ErrCartUnreadable},
		{"cart line with NaN qty", func(s *storetest.Store) { s.Lines = []store.CartLine{{ID: "x", Qty: math.NaN()}} }, add(1, 0), cartguard.ErrCartUnreadable},
		{"cart lists a line twice", func(s *storetest.Store) { s.Lines = []store.CartLine{{ID: "x", Qty: 1}, {ID: "x", Qty: 1}} }, add(1, 0), cartguard.ErrCartUnreadable},
		{"cart line without id", func(s *storetest.Store) { s.Lines = []store.CartLine{{Qty: 1}} }, add(1, 0), cartguard.ErrCartUnreadable},
		{"two cart lines answer to the id", func(s *storetest.Store) {
			s.Lines = []store.CartLine{{ID: "u1", Qty: 1, Aliases: []string{"milk"}}, {ID: "milk", Qty: 1}}
		}, add(1, 0), cartguard.ErrCartUnreadable},
		// --max: an uncertain price never passes the cap
		{"capped, product page fails", nil, cartguard.Request{Op: cartguard.Add, ID: "eggs", Qty: 1, Max: 5}, cartguard.ErrPriceUnverifiable},
		{"capped, zero price", func(s *storetest.Store) { s.Products["milk"].Price = 0 }, add(1, 5), cartguard.ErrPriceUnverifiable},
		{"capped, NaN price", func(s *storetest.Store) { s.Products["milk"].Price = math.NaN() }, add(1, 5), cartguard.ErrPriceUnverifiable},
		{"capped, infinite price", func(s *storetest.Store) { s.Products["milk"].Price = math.Inf(1) }, add(1, 5), cartguard.ErrPriceUnverifiable},
		{"capped, price out of range", func(s *storetest.Store) { s.Products["milk"].Price = 1e300 }, add(1, 5), cartguard.ErrPriceUnverifiable},
		{"capped, other currency", func(s *storetest.Store) { s.Products["milk"].Currency = "GBP" }, add(1, 5), cartguard.ErrPriceUnverifiable},
		{"capped, product without currency", func(s *storetest.Store) { s.Products["milk"].Currency = "" }, add(1, 5), cartguard.ErrPriceUnverifiable},
		{"capped, cart without currency", func(s *storetest.Store) { s.Currency = "" }, add(1, 5), cartguard.ErrPriceUnverifiable},
		{"capped, no currency anywhere", func(s *storetest.Store) { s.Currency, s.Products["milk"].Currency = "", "" }, add(1, 5), cartguard.ErrPriceUnverifiable},
		{"capped, page is another product", func(s *storetest.Store) { s.Products["milk"].ID = "milk-2" }, add(1, 5), cartguard.ErrPriceUnverifiable},
		{"capped, page without id", func(s *storetest.Store) { s.Products["milk"].ID = "" }, add(1, 5), cartguard.ErrPriceUnverifiable},
		{"over cap", nil, add(2, 2.49), cartguard.ErrOverCap},
		{"negative cap", nil, add(1, -1), cartguard.ErrOverCap},
		{"NaN cap", nil, add(1, math.NaN()), cartguard.ErrOverCap},
		{"infinite cap", nil, add(1, math.Inf(1)), cartguard.ErrOverCap},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := fake()
			if c.setup != nil {
				c.setup(st)
			}
			if _, err := cartguard.Write(st, st, c.req); !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want %v", err, c.want)
			}
			if len(st.Writes) != 0 {
				t.Fatalf("cart was written: %v", st.Writes)
			}
		})
	}
}

func TestWriteOutcomes(t *testing.T) {
	boom := errors.New("502")
	cases := []struct {
		name    string
		setup   func(*storetest.Store)
		req     cartguard.Request
		outcome cartguard.Outcome
		want    error
	}{
		{"write fails, cart unchanged", func(s *storetest.Store) { s.WriteErr = boom }, add(2, 5), cartguard.NotApplied, boom},
		{"write fails but lands", func(s *storetest.Store) { s.WriteErr, s.WriteLands = boom, true }, add(2, 5), cartguard.Applied, boom},
		{"write reports success, nothing changes", func(s *storetest.Store) { s.WriteSkew = -2 }, add(2, 5), cartguard.NotApplied, cartguard.ErrDiscrepancy},
		{"wrong quantity lands", func(s *storetest.Store) { s.WriteSkew = 1 }, add(2, 5), cartguard.Uncertain, cartguard.ErrDiscrepancy},
		{"cart charges another price", func(s *storetest.Store) { s.CartPrice = 1.40 }, add(2, 5), cartguard.Applied, cartguard.ErrDiscrepancy},
		{"cart currency changes", func(s *storetest.Store) { s.WriteCurrency = "GBP" }, add(2, 5), cartguard.Applied, cartguard.ErrDiscrepancy},
		{"new line does not carry the requested id", func(s *storetest.Store) { s.CartIDs = map[string]string{"milk": "uuid-1"}; s.DropAliases = true }, add(2, 5), cartguard.Uncertain, cartguard.ErrDiscrepancy},
		{"line comes back under another id", func(s *storetest.Store) {
			s.Lines = []store.CartLine{{ID: "u1", Qty: 1, Price: 1.25, Aliases: []string{"milk"}}}
			s.RekeyTo = "u2"
		}, add(2, 0), cartguard.Uncertain, cartguard.ErrDiscrepancy},
		{"another line changes too", func(s *storetest.Store) { s.Lines = []store.CartLine{{ID: "old", Qty: 1}}; s.SideEffect = true }, add(2, 0), cartguard.Uncertain, cartguard.ErrDiscrepancy},
		{"cart unreadable after write", func(s *storetest.Store) { s.CartErrAfterWrite = boom }, add(2, 5), cartguard.Uncertain, boom},
		{"write fails, cart unreadable", func(s *storetest.Store) { s.WriteErr, s.CartErrAfterWrite = boom, boom }, add(2, 5), cartguard.Uncertain, boom},
		{"clear fails", func(s *storetest.Store) {
			s.Lines = []store.CartLine{{ID: "x", Qty: 1}}
			s.WriteErr = boom
		}, cartguard.Request{Op: cartguard.Clear}, cartguard.NotApplied, boom},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := fake()
			c.setup(st)
			_, err := cartguard.Write(st, st, c.req)
			var we *cartguard.WriteError
			if !errors.As(err, &we) || we.Outcome != c.outcome || !errors.Is(err, c.want) {
				t.Fatalf("err = %v, want outcome %q wrapping %v", err, c.outcome, c.want)
			}
			if len(st.Writes) != 1 {
				t.Fatalf("writes = %v, want exactly one (no retry)", st.Writes)
			}
		})
	}
}

func TestConfirmedWrites(t *testing.T) {
	st := fake()
	st.Lines = []store.CartLine{{ID: "milk", Name: "Leche", Qty: 1, Price: 1.25}, {ID: "old", Qty: 3, Price: 2}}
	cart, err := cartguard.Write(st, st, add(2, 3.75))
	if err != nil {
		t.Fatal(err)
	}
	if cart == nil || len(cart.Lines) != 2 || cart.Lines[0].Qty != 3 {
		t.Fatalf("cart = %+v", cart)
	}
	if _, err := cartguard.Write(st, st, cartguard.Request{Op: cartguard.Set, ID: "old"}); err != nil {
		t.Fatal(err)
	}
	if _, err := cartguard.Write(st, st, cartguard.Request{Op: cartguard.Clear}); err != nil {
		t.Fatal(err)
	}
	if len(st.Lines) != 0 {
		t.Fatalf("cart = %+v", st.Lines)
	}
}

// Without --max the write keeps today's behaviour: no product page is needed,
// so stores without product detail still work, and the cart price is not
// compared against anything.
func TestUncappedNeedsNoProductPage(t *testing.T) {
	st := fake()
	st.CartPrice = 9.99
	if _, err := cartguard.Write(st, st, cartguard.Request{Op: cartguard.Add, ID: "eggs", Qty: 1}); err != nil {
		t.Fatal(err)
	}
	if len(st.Writes) != 1 || len(st.Lines) != 1 {
		t.Fatalf("writes = %v, cart = %+v", st.Writes, st.Lines)
	}
}

// The cart may key a line on another id than the catalog (Bonpreu: short
// retailer id vs UUID). The adapter's alias identifies it, and the public id
// stays the cart's.
func TestAliasIdentifiesTheLine(t *testing.T) {
	st := fake()
	st.CartIDs = map[string]string{"milk": "8f0c-uuid"}
	cart, err := cartguard.Write(st, st, add(2, 2.50))
	if err != nil {
		t.Fatal(err)
	}
	if len(cart.Lines) != 1 || cart.Lines[0].ID != "8f0c-uuid" {
		t.Fatalf("cart = %+v", cart.Lines)
	}
	if _, err := cartguard.Write(st, st, add(1, 1.25)); err != nil {
		t.Fatalf("add to the aliased line: %v", err)
	}
	if _, err := cartguard.Write(st, st, cartguard.Request{Op: cartguard.Set, ID: "milk", Qty: 0}); err != nil {
		t.Fatalf("remove by alias: %v", err)
	}
	if len(st.Lines) != 0 {
		t.Fatalf("cart = %+v", st.Lines)
	}
}

// Pavipama lines answer to barcode, ref or id; asking by any of them matches.
func TestAnyAcceptedAliasMatches(t *testing.T) {
	st := fake()
	st.Lines = []store.CartLine{{ID: "8410001", Qty: 1, Price: 1, Aliases: []string{"REF-9", "77"}}}
	for _, id := range []string{"8410001", "REF-9", "77"} {
		if _, err := cartguard.Write(st, st, cartguard.Request{Op: cartguard.Add, ID: id, Qty: 1}); err != nil {
			t.Fatalf("add by %s: %v", id, err)
		}
	}
	if len(st.Lines) != 1 || st.Lines[0].Qty != 4 {
		t.Fatalf("cart = %+v", st.Lines)
	}
}
