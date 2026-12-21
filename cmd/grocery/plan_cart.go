package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// cartPlanNote says what a plan from a cart reading is and is not. It travels
// in every output format.
const cartPlanNote = "offline plan from one local cart reading saved by the browser extension; " +
	"the reading is a capture, not proof of session, account, freshness, stock or current price; " +
	"cart amounts are never used as unit prices; this is not an approval: approval and a fresh " +
	"reading are still required before any cart change, and nothing here writes"

// budgetScope is what --budget limits, spelled out in every output.
const budgetScope = "whole cart total after the proposed additions (existing lines included); a ceiling, not a cost"

// Line statuses of a plan from a cart reading.
const (
	cartLineAdd    = "add"          // target above current: units to add, price unverified
	cartLineMet    = "met"          // current equals target
	cartLineAbove  = "above_target" // current above target: 0 to add, no removal proposed
	priceNotProven = "no verified unit price: cart amounts are never used as one"
)

// Budget statuses.
const (
	budgetPending = "pending" // additions without a verified price: cannot check yet
	budgetWithin  = "within"  // nothing to add and the observed total is within
	budgetOver    = "observed_total_over_ceiling"
)

type cartPlanLine struct {
	ID      string      `json:"id"`
	Current json.Number `json:"current"`
	Target  json.Number `json:"target"`
	ToAdd   json.Number `json:"toAdd"`
	Status  string      `json:"status"`
	Reason  string      `json:"reason"`
}

type cartOtherLine struct {
	ID  string      `json:"id"`
	Qty json.Number `json:"qty"`
}

type cartBudget struct {
	Ceiling  string  `json:"ceiling"`
	Scope    string  `json:"scope"`
	Status   string  `json:"status"`
	Headroom *string `json:"headroomForAdditions"`
}

// cartPlan is a dry-run plan from one local cart reading. ForecastTotal is
// null while any line has units to add: no store can verify their price.
type cartPlan struct {
	Store          string          `json:"store"`
	DryRun         bool            `json:"dryRun"`
	Currency       string          `json:"currency"`
	CartState      string          `json:"cartState"`
	CartTotal      string          `json:"observedCartTotal"`
	CartLines      int             `json:"observedCartLines"`
	Lines          []cartPlanLine  `json:"lines"`
	OtherCartLines []cartOtherLine `json:"otherCartLines"`
	ToAddLines     int             `json:"linesToAdd"`
	ForecastTotal  *string         `json:"forecastTotal"`
	Budget         *cartBudget     `json:"budget"`
	Complete       bool            `json:"complete"`
	Note           string          `json:"note"`
}

// cmdPlanCart plans list targets against one saved cart reading. It reads
// only local files: no store adapter is built.
func cmdPlanCart(cf *common, path string, budgetSet bool, budget string, fileSet bool, file string, positional []string) error {
	key := firstNonEmpty(cf.store, os.Getenv("GROCERY_STORE"))
	if key == "" {
		return fmt.Errorf("plan needs an explicit store: --store <key> or GROCERY_STORE")
	}
	if key != "eroski" {
		return fmt.Errorf("--cart reads an Eroski cart reading; it only supports --store eroski")
	}
	if path == "" {
		return fmt.Errorf("--cart needs a file path ('-' for stdin)")
	}
	if path == "-" && fileSet && file == "-" {
		return fmt.Errorf("--cart and -f cannot both read stdin")
	}
	var ceiling *int64
	if budgetSet {
		c, ok := parseEUR(budget)
		if !ok || c == 0 {
			return fmt.Errorf("--budget: want a positive amount in EUR like '25,50' (',' and two decimals, quoted in PowerShell)")
		}
		ceiling = &c
	}
	want, err := collectPlanLines(fileSet, file, positional)
	if err != nil {
		return err
	}
	for i, l := range want {
		if !validID(l.ID) {
			return fmt.Errorf("entry %d: not an Eroski ID (1 to 12 ASCII digits)", i+1)
		}
	}
	raw, err := readLocalJSON("--cart", path)
	if err != nil {
		return err
	}
	var in cartReading
	if msg := decodeStrict(raw, &in); msg != "" {
		return fmt.Errorf("--cart: %s", msg)
	}
	r, probs := validateReading("cart", &in)
	if len(probs) > 0 {
		return fmt.Errorf("--cart is not a complete reading:\n  %s", strings.Join(probs, "\n  "))
	}
	p := planFromCart(r, *in.Estado, want, ceiling)
	p.Store = key
	done, err := emitStructured(cf, p)
	if err != nil {
		return err
	}
	if !done {
		printCartPlan(p)
	}
	switch {
	case p.Budget != nil && p.Budget.Status == budgetOver:
		return fmt.Errorf("plan: the observed cart total is already over the budget")
	case !p.Complete:
		return fmt.Errorf("plan incomplete: %s to add without a verified price", plural(p.ToAddLines, "line", "lines"))
	}
	return nil
}

// planFromCart compares list targets with the reading. Quantities are exact
// thousandths; nothing is priced from the cart's amounts.
func planFromCart(r *reading, state string, want []planLine, ceiling *int64) cartPlan {
	p := cartPlan{
		DryRun:         true,
		Currency:       "EUR",
		CartState:      state,
		CartTotal:      centsStr(r.total),
		CartLines:      len(r.ids),
		Lines:          []cartPlanLine{},
		OtherCartLines: []cartOtherLine{},
		Note:           cartPlanNote,
	}
	listed := map[string]bool{}
	for _, w := range want {
		listed[w.ID] = true
		target := milli(string(w.Qty))
		current := int64(0)
		cur := json.Number("0")
		if l, ok := r.lines[w.ID]; ok {
			current = milli(l.qty)
			cur = json.Number(l.qty)
		}
		line := cartPlanLine{ID: w.ID, Current: cur, Target: w.Qty, ToAdd: "0"}
		switch {
		case target > current:
			line.ToAdd = json.Number(milliStr(target - current))
			line.Status, line.Reason = cartLineAdd, priceNotProven
			p.ToAddLines++
		case target == current:
			line.Status, line.Reason = cartLineMet, "the reading already has the target quantity"
		default:
			line.Status, line.Reason = cartLineAbove, "the reading has more than the target; no removal is proposed"
		}
		p.Lines = append(p.Lines, line)
	}
	for _, id := range r.ids {
		if !listed[id] {
			p.OtherCartLines = append(p.OtherCartLines, cartOtherLine{ID: id, Qty: json.Number(r.lines[id].qty)})
		}
	}
	p.Complete = p.ToAddLines == 0
	if p.Complete {
		p.ForecastTotal = strp(centsStr(r.total))
	}
	if ceiling != nil {
		b := &cartBudget{Ceiling: centsStr(*ceiling), Scope: budgetScope}
		switch {
		case r.total > *ceiling:
			b.Status = budgetOver
		case p.Complete:
			b.Status = budgetWithin
		default:
			b.Status = budgetPending
			b.Headroom = strp(centsStr(*ceiling - r.total))
		}
		p.Budget = b
	}
	return p
}

// milli reads a canonical plan quantity ("2", "0.125") as thousandths.
func milli(q string) int64 {
	whole, frac, _ := strings.Cut(q, ".")
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt((frac + "000")[:3], 10, 64)
	return w*1000 + f
}

// milliStr writes thousandths in the canonical plan form.
func milliStr(m int64) string {
	s := strconv.FormatInt(m/1000, 10)
	if f := m % 1000; f != 0 {
		s += "." + strings.TrimRight(fmt.Sprintf("%03d", f), "0")
	}
	return s
}

func printCartPlan(p cartPlan) {
	fmt.Printf("Plan from a local cart reading for %s (dry run, offline: nothing is read from or written to the store)\n", p.Store)
	fmt.Printf("  cart reading: %s, observed total %s EUR (a capture; not proof of session, stock or current price)\n", plural(p.CartLines, "line", "lines"), p.CartTotal)
	fmt.Println("  list quantities are targets: current → target, units to add")
	for _, l := range p.Lines {
		fmt.Printf("  [%s] %s → %s  add %s", l.ID, l.Current, l.Target, l.ToAdd)
		switch l.Status {
		case cartLineAdd:
			fmt.Printf("  PENDING: %s\n", l.Reason)
		case cartLineAbove:
			fmt.Printf("  above target: %s\n", l.Reason)
		default:
			fmt.Println("  target met")
		}
	}
	for _, o := range p.OtherCartLines {
		fmt.Printf("  other cart line [%s] qty %s: not in the list, left as is\n", o.ID, o.Qty)
	}
	if p.ForecastTotal != nil {
		fmt.Printf("  forecast total: %s EUR (nothing to add; same as the observed total)\n", *p.ForecastTotal)
	} else {
		fmt.Printf("  forecast total: PENDING — %s to add without a verified price\n", plural(p.ToAddLines, "line", "lines"))
	}
	if b := p.Budget; b != nil {
		fmt.Printf("  budget: ceiling %s EUR for the %s\n", b.Ceiling, b.Scope)
		switch b.Status {
		case budgetOver:
			fmt.Printf("    OVER: the observed total %s EUR is already above the ceiling\n", p.CartTotal)
		case budgetWithin:
			fmt.Printf("    within: nothing to add and the observed total %s EUR is not above it\n", p.CartTotal)
		default:
			fmt.Printf("    PENDING: %s EUR of room left for the additions; cannot check until their prices are verified\n", *b.Headroom)
		}
	}
	fmt.Printf("  note: %s\n", p.Note)
}
