// Package cartguard wraps every cart write from the CLI and the MCP server
// with checks that work on today's adapters. It validates the quantity, reads
// the cart first, and, for a capped line, refuses a product whose identity,
// currency or price it cannot verify. It writes once and reads the cart back:
// a write is only reported as done when the line the request names (by ID or
// adapter alias) has the expected quantity, every other line is unchanged and,
// for a capped line, the currency and unit price match. It never retries.
//
// It does not prove that a person approved the write or that the session
// belongs to a logged-in account rather than a guest: see issue #3.
package cartguard

import (
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/jgalea/grocery-cli/internal/money"
	"github.com/jgalea/grocery-cli/internal/store"
)

var (
	ErrInvalidQty        = errors.New("invalid quantity")
	ErrCartUnreadable    = errors.New("could not read the cart before writing")
	ErrPriceUnverifiable = errors.New("price could not be verified")
	ErrOverCap           = errors.New("line exceeds --max")
	ErrDiscrepancy       = errors.New("cart does not show the expected change")
)

// MaxQty bounds a line quantity. With money.MaxCents it keeps every cents
// product far below 2^53.
const MaxQty = 999

type Op string

const (
	Add   Op = "add"
	Set   Op = "set"
	Clear Op = "clear"
)

// Request is one write. Max is an optional cap on qty × unit price; 0 means no
// cap. When set, the price must be verifiable or the write is refused.
type Request struct {
	Op  Op
	ID  string
	Qty float64
	Max float64
}

// Write performs r once and returns the cart read back after it.
func Write(st store.Store, ca store.Carter, r Request) (*store.Cart, error) {
	if err := validate(r); err != nil {
		return nil, err
	}
	before, err := readCart(ca)
	if err == nil && r.Op != Clear {
		_, _, err = before.target(r.ID)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCartUnreadable, err)
	}
	var q *quote
	if r.Max != 0 && r.Qty > 0 {
		if q, err = checkCap(st, r, before.currency); err != nil {
			return nil, err
		}
	}

	var werr error
	switch r.Op {
	case Add:
		_, werr = ca.CartAdd(r.ID, r.Qty)
	case Set:
		_, werr = ca.CartSet(r.ID, r.Qty)
	case Clear:
		_, werr = ca.CartClear()
	}

	after, rerr := readCart(ca)
	switch {
	case rerr != nil:
		return nil, &WriteError{Req: r, Outcome: Uncertain, Err: errors.Join(werr, rerr)}
	case after.shows(before, r):
		if q != nil {
			if err := q.confirm(after, r.ID); err != nil {
				return nil, &WriteError{Req: r, Outcome: Applied, Err: err}
			}
		}
		if werr != nil {
			return nil, &WriteError{Req: r, Outcome: Applied, Err: werr}
		}
		return after.raw, nil
	case after.sameAs(before):
		if werr == nil {
			werr = ErrDiscrepancy
		}
		return nil, &WriteError{Req: r, Outcome: NotApplied, Err: werr}
	default:
		return nil, &WriteError{Req: r, Outcome: Uncertain, Err: errors.Join(werr, ErrDiscrepancy)}
	}
}

func validate(r Request) error {
	if r.Op == Clear {
		return nil
	}
	if r.Op != Add && r.Op != Set {
		return fmt.Errorf("unknown cart operation %q", r.Op)
	}
	if r.ID == "" {
		return fmt.Errorf("%w: missing product id", ErrInvalidQty)
	}
	if math.IsNaN(r.Qty) || r.Qty < 0 || r.Qty > MaxQty || (r.Op == Add && r.Qty == 0) {
		return fmt.Errorf("%w: %s %s × %v (allowed: more than 0 up to %d, or 0 with set)", ErrInvalidQty, r.Op, r.ID, r.Qty, MaxQty)
	}
	return nil
}

// quote is the evidence --max was checked against.
type quote struct {
	unit     int64 // unit price in cents
	currency string
}

// checkCap verifies the product's identity, currency and unit price, and
// applies the cap. currency is the cart's.
func checkCap(st store.Store, r Request, currency string) (*quote, error) {
	capCents, ok := money.Cents(r.Max)
	if !ok || capCents == 0 {
		return nil, fmt.Errorf("%w: --max must be a positive amount, got %v", ErrOverCap, r.Max)
	}
	pd, err := st.Product(r.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: product %s: %v", ErrPriceUnverifiable, r.ID, err)
	}
	switch {
	case pd == nil:
		return nil, fmt.Errorf("%w: product %s: empty response", ErrPriceUnverifiable, r.ID)
	case pd.ID != r.ID:
		return nil, fmt.Errorf("%w: asked for product %s, the store returned %q", ErrPriceUnverifiable, r.ID, pd.ID)
	case pd.Currency == "" || currency == "":
		return nil, fmt.Errorf("%w: product %s currency %q, cart currency %q: both must be known", ErrPriceUnverifiable, r.ID, pd.Currency, currency)
	case pd.Currency != currency:
		return nil, fmt.Errorf("%w: product %s is priced in %s, the cart in %s", ErrPriceUnverifiable, r.ID, pd.Currency, currency)
	}
	unit, ok := money.Cents(pd.Price)
	if !ok || unit == 0 {
		return nil, fmt.Errorf("%w: product %s has no usable price (%v)", ErrPriceUnverifiable, r.ID, pd.Price)
	}
	if cost := int64(math.Round(float64(unit) * r.Qty)); cost > capCents {
		return nil, fmt.Errorf("%w: %s × %s = %s exceeds %s", ErrOverCap, pd.Name, fmtQty(r.Qty), money.Format(cost), money.Format(capCents))
	}
	return &quote{unit: unit, currency: currency}, nil
}

// confirm checks that the cart read back charges the verified price, in the
// verified currency, on the line for id.
func (q *quote) confirm(after snapshot, id string) error {
	if after.currency != q.currency {
		return fmt.Errorf("%w: the cart now reports currency %q, the verified price was in %q", ErrDiscrepancy, after.currency, q.currency)
	}
	l, _, _ := after.target(id) // shows already required the line
	if got, ok := money.Cents(l.Price); !ok || got != q.unit {
		return fmt.Errorf("%w: the cart charges %v for %s, the verified price was %s", ErrDiscrepancy, l.Price, id, money.Format(q.unit))
	}
	return nil
}

// Outcome is what the cart showed after a write that failed or did not match.
type Outcome string

const (
	Applied    Outcome = "the line is in the cart, but not as confirmed"
	NotApplied Outcome = "the cart is unchanged"
	Uncertain  Outcome = "the cart state is uncertain"
)

// WriteError reports a write that failed or could not be confirmed.
type WriteError struct {
	Req     Request
	Outcome Outcome
	Err     error
}

func (e *WriteError) Error() string {
	what := string(e.Req.Op)
	if e.Req.Op != Clear {
		what = fmt.Sprintf("%s %s × %s", e.Req.Op, e.Req.ID, fmtQty(e.Req.Qty))
	}
	return fmt.Sprintf("%s: %v; after reading the cart back, %s. Nothing was retried; check the cart before writing again",
		what, e.Err, e.Outcome)
}

func (e *WriteError) Unwrap() error { return e.Err }

type snapshot struct {
	lines    []store.CartLine
	currency string
	raw      *store.Cart
}

func readCart(ca store.Carter) (snapshot, error) {
	c, err := ca.CartGet()
	if err != nil {
		return snapshot{}, err
	}
	if c == nil {
		return snapshot{}, errors.New("empty cart response")
	}
	seen := map[string]bool{}
	for _, l := range c.Lines {
		if math.IsNaN(l.Qty) || math.IsInf(l.Qty, 0) || l.Qty < 0 {
			return snapshot{}, fmt.Errorf("cart line %s has quantity %v", l.ID, l.Qty)
		}
		if l.ID == "" || seen[l.ID] {
			return snapshot{}, fmt.Errorf("cart line id %q is empty or repeated", l.ID)
		}
		seen[l.ID] = true
	}
	return snapshot{lines: c.Lines, currency: c.Currency, raw: c}, nil
}

// target finds the one line that id names (by ID or alias).
func (s snapshot) target(id string) (store.CartLine, bool, error) {
	var hit store.CartLine
	n := 0
	for _, l := range s.lines {
		if l.Is(id) {
			hit, n = l, n+1
		}
	}
	if n > 1 {
		return store.CartLine{}, false, fmt.Errorf("%d cart lines answer to %s", n, id)
	}
	return hit, n == 1, nil
}

// others maps every line that id does not name to its quantity.
func (s snapshot) others(id string) map[string]float64 {
	out := map[string]float64{}
	for _, l := range s.lines {
		if !l.Is(id) {
			out[l.ID] = l.Qty
		}
	}
	return out
}

// shows reports whether s is what r should leave behind from before: the
// target line (same identity) at the expected quantity, and every other line
// untouched.
func (s snapshot) shows(before snapshot, r Request) bool {
	if r.Op == Clear {
		return len(s.lines) == 0
	}
	if !sameQty(s.others(r.ID), before.others(r.ID)) {
		return false
	}
	was, had, _ := before.target(r.ID)
	now, has, err := s.target(r.ID)
	if err != nil {
		return false
	}
	want := r.Qty
	if r.Op == Add {
		want += was.Qty
	}
	switch {
	case want == 0:
		return !has
	case !has || (had && now.ID != was.ID):
		return false
	default:
		return math.Abs(now.Qty-want) <= 1e-9
	}
}

// sameAs reports whether s has exactly before's lines and quantities.
func (s snapshot) sameAs(before snapshot) bool {
	return sameQty(s.others(""), before.others(""))
}

func sameQty(a, b map[string]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for id, q := range a {
		p, ok := b[id]
		if !ok || math.Abs(q-p) > 1e-9 {
			return false
		}
	}
	return true
}

func fmtQty(q float64) string { return strconv.FormatFloat(q, 'f', -1, 64) }
