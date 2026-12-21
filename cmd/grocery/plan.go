package main

import (
	"bufio"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/jgalea/grocery-cli/internal/store"
)

// planStatus is what the store confirmed about one plan line.
type planStatus string

const (
	planVerified   planStatus = "verified"     // ID, zone price and availability confirmed
	planNotFound   planStatus = "not_found"    // the store confirmed the ID does not exist
	planOutOfStock planStatus = "out_of_stock" // the store confirmed there is no stock
	planPending    planStatus = "pending"      // not verified: unsupported, blocked, error or unknown data
)

type planLine struct {
	ID       string     `json:"id"`
	Qty      float64    `json:"qty"`
	Status   planStatus `json:"status"`
	Name     string     `json:"name,omitempty"`
	Price    string     `json:"price,omitempty"`
	Subtotal string     `json:"subtotal,omitempty"`
	Reason   string     `json:"reason,omitempty"`
}

// planPreview is a read-only proposal. Total is set only when every line is
// verified; otherwise it is null and KnownSubtotal covers the verified lines.
type planPreview struct {
	Store         string     `json:"store"`
	DryRun        bool       `json:"dryRun"`
	Lines         []planLine `json:"lines"`
	Complete      bool       `json:"complete"`
	Total         *string    `json:"total"`
	KnownSubtotal string     `json:"knownSubtotal"`
	Currency      string     `json:"currency"`
}

// cmdPlan previews '<id> [qty]' lines for one explicit store. It only reads:
// it never touches the cart, never searches by name and never changes store.
func cmdPlan(args []string) error {
	fs, cf := newCommonFlags("plan")
	file := fs.String("f", "", "file with one '<id> [qty]' per line ('-' for stdin); else ids are positional")
	parseFlags(fs, args)

	if cf.store == "" && os.Getenv("GROCERY_STORE") == "" {
		return fmt.Errorf("plan needs an explicit store: --store <key> or GROCERY_STORE")
	}
	lines, err := collectPlanLines(*file, fs.Args())
	if err != nil {
		return err
	}
	st, err := newStore(cf)
	if err != nil {
		return err
	}
	v, _ := st.(store.Verifier)
	p := previewPlan(st.Key(), v, lines)
	done, err := emitStructured(cf, p)
	if err != nil {
		return err
	}
	if !done {
		printPlan(p)
	}
	if !p.Complete {
		return fmt.Errorf("plan incomplete: %d of %d lines not verified", countUnverified(p), len(p.Lines))
	}
	return nil
}

// previewPlan gets only a Verifier, so it cannot reach cart writes or name
// search. A nil v (store without verification) leaves every line pending. The
// first failure that is not a confirmed absence stops further requests.
func previewPlan(key string, v store.Verifier, lines []basketLine) planPreview {
	p := planPreview{Store: key, DryRun: true, Currency: "EUR", Lines: make([]planLine, 0, len(lines))}
	stop := ""
	if v == nil {
		stop = "store cannot verify price and availability by ID yet"
	}
	currency := ""
	var known int64
	for _, bl := range lines {
		l := planLine{ID: bl.id, Qty: bl.qty, Status: planPending, Reason: stop}
		if stop != "" {
			p.Lines = append(p.Lines, l)
			continue
		}
		pd, err := v.Verify(bl.id)
		switch {
		case errors.Is(err, store.ErrNotFound):
			l.Status, l.Reason = planNotFound, "store confirmed the ID does not exist; alternatives need their own approval"
		case errors.Is(err, store.ErrOutOfStock):
			l.Status, l.Reason = planOutOfStock, "store confirmed no stock; alternatives need their own approval"
		case err != nil:
			l.Reason = err.Error()
			stop = "not queried after an earlier failure: " + err.Error()
		default:
			l.Name = pd.Name
			cur := strings.ToUpper(firstNonEmpty(pd.Currency, "EUR"))
			switch {
			case pd.ID != bl.id:
				l.Reason = fmt.Sprintf("store answered for a different ID %q", pd.ID)
			case !pd.Available:
				l.Reason = "availability not confirmed"
			case pd.Price <= 0 || math.IsNaN(pd.Price) || math.IsInf(pd.Price, 0):
				l.Reason = "price not confirmed"
			case currency != "" && cur != currency:
				l.Reason = fmt.Sprintf("currency %s differs from %s", cur, currency)
			default:
				currency = cur
				sub := lineCents(cents(pd.Price), bl.qty)
				known += sub
				l.Status, l.Reason = planVerified, ""
				l.Price, l.Subtotal = centsStr(cents(pd.Price)), centsStr(sub)
			}
		}
		p.Lines = append(p.Lines, l)
	}
	if currency != "" {
		p.Currency = currency
	}
	p.KnownSubtotal = centsStr(known)
	p.Complete = countUnverified(p) == 0
	if p.Complete {
		t := p.KnownSubtotal
		p.Total = &t
	}
	return p
}

func countUnverified(p planPreview) int {
	n := 0
	for _, l := range p.Lines {
		if l.Status != planVerified {
			n++
		}
	}
	return n
}

func printPlan(p planPreview) {
	sym := currencySymbol(p.Currency)
	fmt.Printf("Plan preview for %s (dry run: nothing is written to the cart)\n", p.Store)
	for _, l := range p.Lines {
		switch l.Status {
		case planVerified:
			fmt.Printf("  [%s] %s — %s × %s%s = %s%s\n", l.ID, l.Name, fmtQty(l.Qty), l.Price, sym, l.Subtotal, sym)
		default:
			fmt.Printf("  [%s] × %s  %s: %s\n", l.ID, fmtQty(l.Qty), strings.ToUpper(string(l.Status)), l.Reason)
		}
	}
	if p.Total != nil {
		fmt.Printf("  total: %s%s  (%s)\n", *p.Total, sym, plural(len(p.Lines), "line", "lines"))
		return
	}
	fmt.Printf("  total: INCOMPLETE — %d of %s not verified; verified lines add up to %s%s\n",
		countUnverified(p), plural(len(p.Lines), "line", "lines"), p.KnownSubtotal, sym)
}

// collectPlanLines reads the same '<id> [qty]' format as `total`, but rejects
// what `total` silently repairs: a bad quantity, extra fields or a repeated ID
// would otherwise change what the plan proposes.
func collectPlanLines(file string, positional []string) ([]basketLine, error) {
	var raw []string
	if file == "" {
		for _, a := range positional {
			if s := strings.TrimSpace(a); s != "" {
				raw = append(raw, s)
			}
		}
	} else {
		r, closer, err := openSource(file)
		if err != nil {
			return nil, err
		}
		defer closer()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			raw = append(raw, stripComment(sc.Text()))
		}
		if err := sc.Err(); err != nil {
			return nil, err
		}
	}
	var out []basketLine
	seen := map[string]bool{}
	for i, line := range raw {
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		bl := basketLine{id: f[0], qty: 1}
		if file == "" && len(f) > 1 {
			return nil, fmt.Errorf("argument %q: pass one ID per argument, or quantities with -f", line)
		}
		if len(f) > 2 {
			return nil, fmt.Errorf("line %d: want '<id> [qty]', got %q", i+1, line)
		}
		if len(f) == 2 {
			q, err := strconv.ParseFloat(f[1], 64)
			if err != nil || q <= 0 || math.IsNaN(q) || math.IsInf(q, 0) {
				return nil, fmt.Errorf("line %d: quantity %q must be a positive number", i+1, f[1])
			}
			bl.qty = q
		}
		if seen[bl.id] {
			return nil, fmt.Errorf("line %d: ID %s appears twice; give one line per product", i+1, bl.id)
		}
		seen[bl.id] = true
		out = append(out, bl)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no plan lines (use -f file, stdin, or '<id> [<id>...]' args)")
	}
	return out, nil
}
