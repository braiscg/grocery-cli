// Package cartguard wraps every cart write from the CLI and the MCP server
// with checks that work on today's adapters. It validates the quantity, reads
// the cart first (an expired session fails there), refuses a capped line whose
// price it cannot verify, writes once, and reads the cart back. A write is only
// reported as done when the cart shows the expected line, quantity and, for a
// capped line, the verified price. It never retries.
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
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCartUnreadable, err)
	}
	var unit int64 // verified unit price in cents; 0 when uncapped
	if r.Max != 0 && r.Qty > 0 {
		if unit, err = checkCap(st, r, before.currency); err != nil {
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
	if rerr != nil {
		return nil, &WriteError{Req: r, Outcome: Uncertain, Err: errors.Join(werr, rerr)}
	}
	switch {
	case after.sameQty(before.expect(r)):
		if l, ok := after.lines[r.ID]; ok && unit > 0 {
			if got, ok := money.Cents(l.Price); !ok || got != unit {
				return nil, &WriteError{Req: r, Outcome: Applied, Err: fmt.Errorf("%w: the cart charges %v for %s, the verified price was %s",
					ErrDiscrepancy, l.Price, r.ID, money.Format(unit))}
			}
		}
		if werr != nil {
			return nil, &WriteError{Req: r, Outcome: Applied, Err: werr}
		}
		return after.raw, nil
	case after.sameQty(before):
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

// checkCap verifies the unit price and applies the cap. currency is the
// cart's; a product priced in another currency is refused.
func checkCap(st store.Store, r Request, currency string) (int64, error) {
	capCents, ok := money.Cents(r.Max)
	if !ok || capCents == 0 {
		return 0, fmt.Errorf("%w: --max must be a positive amount, got %v", ErrOverCap, r.Max)
	}
	pd, err := st.Product(r.ID)
	if err != nil {
		return 0, fmt.Errorf("%w: product %s: %v", ErrPriceUnverifiable, r.ID, err)
	}
	if pd == nil {
		return 0, fmt.Errorf("%w: product %s: empty response", ErrPriceUnverifiable, r.ID)
	}
	if pd.Currency != "" && currency != "" && pd.Currency != currency {
		return 0, fmt.Errorf("%w: product %s is priced in %s, the cart in %s", ErrPriceUnverifiable, r.ID, pd.Currency, currency)
	}
	unit, ok := money.Cents(pd.Price)
	if !ok || unit == 0 {
		return 0, fmt.Errorf("%w: product %s has no usable price (%v)", ErrPriceUnverifiable, r.ID, pd.Price)
	}
	if cost := int64(math.Round(float64(unit) * r.Qty)); cost > capCents {
		return 0, fmt.Errorf("%w: %s × %s = %s exceeds %s", ErrOverCap, pd.Name, fmtQty(r.Qty), money.Format(cost), money.Format(capCents))
	}
	return unit, nil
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
	lines    map[string]store.CartLine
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
	s := snapshot{currency: c.Currency, lines: map[string]store.CartLine{}, raw: c}
	for _, l := range c.Lines {
		if math.IsNaN(l.Qty) || math.IsInf(l.Qty, 0) || l.Qty < 0 {
			return snapshot{}, fmt.Errorf("cart line %s has quantity %v", l.ID, l.Qty)
		}
		if _, dup := s.lines[l.ID]; dup {
			return snapshot{}, fmt.Errorf("cart lists %s twice", l.ID)
		}
		s.lines[l.ID] = l
	}
	return s, nil
}

// expect is the cart r should leave behind, by quantity.
func (s snapshot) expect(r Request) snapshot {
	out := snapshot{lines: map[string]store.CartLine{}}
	if r.Op == Clear {
		return out
	}
	for id, l := range s.lines {
		out.lines[id] = l
	}
	l := out.lines[r.ID]
	if r.Op == Add {
		l.Qty += r.Qty
	} else {
		l.Qty = r.Qty
	}
	if l.Qty == 0 {
		delete(out.lines, r.ID)
	} else {
		out.lines[r.ID] = l
	}
	return out
}

func (s snapshot) sameQty(o snapshot) bool {
	if len(s.lines) != len(o.lines) {
		return false
	}
	for id, l := range s.lines {
		m, ok := o.lines[id]
		if !ok || math.Abs(l.Qty-m.Qty) > 1e-9 {
			return false
		}
	}
	return true
}

func fmtQty(q float64) string { return strconv.FormatFloat(q, 'f', -1, 64) }
