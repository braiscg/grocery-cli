package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// pendingReason is why every line stays pending: no adapter can yet confirm a
// product's ID, zone price and availability by ID alone (see #8).
const pendingReason = "store cannot verify price and availability by ID yet"

// planHelp is the plan grammar, shown both by `grocery help` and by
// `grocery plan --help`.
const planHelp = `  plan -f <file> | <id>...  read-only plan preview for one explicit --store
                            -f <file>: one '<id> [qty]' per line, '#' comments ok;
                            -f - reads stdin. Or IDs as arguments, qty 1. Not both.
                            qty: digits with an optional '.' and 1-3 decimals
                            (2, 0.125, 0002.50 = 2.5); greater than 0, up to 9999.999.
                            Never writes the cart or searches by name. No store can
                            verify lines yet: every line is pending, there is no
                            total and the command exits 1.
  plan --compare-carts <file>
                            offline check of two local Eroski cart readings
                            (antes, despues) against a one-unit proposal (ID,
                            card price, ceiling); see docs/eroski/comparar-cestas.md.
                            Reads only the file; exit 0 only on a match. Not an
                            approval or proof of session.
  plan --cart <file> [--budget <EUR>] -f <file> | <id>...
                            offline plan against one cart reading saved by the
                            Eroski browser extension (--store eroski only). List
                            quantities are targets: shows current, target and
                            units to add (never a removal). IDs: 1-12 digits,
                            zeros kept. --budget '50,00' is a ceiling for the
                            whole cart total after the additions, not a cost.
                            Cart amounts are never used as unit prices, so any
                            addition leaves the forecast total pending (exit 1).
                            Reads only local files; not an approval. See
                            docs/eroski/plan-desde-cesta.md.
`

// planQtyRe is the quantity grammar: digits, then optionally '.' and 1 to 3
// decimals. Range is checked after dropping leading zeros.
var planQtyRe = regexp.MustCompile(`^([0-9]+)(?:\.([0-9]{1,3}))?$`)

type planLine struct {
	ID     string      `json:"id"`
	Qty    json.Number `json:"qty"`
	Status string      `json:"status"`
	Reason string      `json:"reason"`
}

// planPreview is a read-only proposal. Until a store can verify lines, every
// line is pending, the plan is incomplete and there is no total.
type planPreview struct {
	Store    string     `json:"store"`
	DryRun   bool       `json:"dryRun"`
	Lines    []planLine `json:"lines"`
	Complete bool       `json:"complete"`
	Total    *string    `json:"total"`
}

// cmdPlan previews '<id> [qty]' lines for one explicit store. It makes no store
// request: no cart access, no name search, no product lookup.
func cmdPlan(args []string) error {
	fs, cf, pf := newPlanFlags()
	parseFlags(fs, args)
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	fileSet := set["f"]
	if set["compare-carts"] {
		if fileSet || len(fs.Args()) > 0 || set["cart"] || set["budget"] {
			return fmt.Errorf("--compare-carts takes no -f, IDs, --cart or --budget: the proposal is inside the file")
		}
		return cmdPlanCompare(cf, *pf.compare)
	}
	if set["cart"] {
		return cmdPlanCart(cf, *pf.cart, set["budget"], *pf.budget, fileSet, *pf.file, fs.Args())
	}
	if set["budget"] {
		return fmt.Errorf("--budget needs --cart: without a cart reading there is no total to hold it against")
	}

	if cf.store == "" && os.Getenv("GROCERY_STORE") == "" {
		return fmt.Errorf("plan needs an explicit store: --store <key> or GROCERY_STORE")
	}
	lines, err := collectPlanLines(fileSet, *pf.file, fs.Args())
	if err != nil {
		return err
	}
	st, err := newStore(cf)
	if err != nil {
		return err
	}
	p := planPreview{Store: st.Key(), DryRun: true, Lines: lines}
	done, err := emitStructured(cf, p)
	if err != nil {
		return err
	}
	if !done {
		printPlan(p)
	}
	return fmt.Errorf("plan incomplete: %d of %d lines pending", len(lines), len(lines))
}

// planFlags are the plan options besides the common ones.
type planFlags struct {
	file, compare, cart, budget *string
}

func newPlanFlags() (*flag.FlagSet, *common, planFlags) {
	fs, cf := newCommonFlags("plan")
	pf := planFlags{
		file:    fs.String("f", "", "file with one '<id> [qty]' per line ('-' for stdin)"),
		compare: fs.String("compare-carts", "", "JSON file with two local cart readings and a one-unit proposal ('-' for stdin)"),
		cart:    fs.String("cart", "", "JSON cart reading saved by the Eroski browser extension (offline; --store eroski)"),
		budget:  fs.String("budget", "", "with --cart: ceiling in EUR for the whole cart total after the additions, like '50,00'"),
	}
	fs.Usage = func() {
		fmt.Fprint(fs.Output(), "usage: grocery --store <key> plan [--json|--toon] -f <file> | <id>... | --compare-carts <file> | --cart <file> [--budget <EUR>] -f <file> | <id>...\n\n"+planHelp+"\nflags:\n")
		fs.PrintDefaults()
	}
	return fs, cf, pf
}

func printPlan(p planPreview) {
	fmt.Printf("Plan preview for %s (dry run: nothing is written to the cart)\n", p.Store)
	for _, l := range p.Lines {
		fmt.Printf("  [%s] × %s  PENDING: %s\n", l.ID, l.Qty, l.Reason)
	}
	fmt.Printf("  total: INCOMPLETE — %s pending, no total\n", plural(len(p.Lines), "line", "lines"))
}

// collectPlanLines reads the '<id> [qty]' format of `total` from a file or
// stdin, or takes IDs as positional arguments with quantity 1, never both. It
// rejects what `total` silently repairs: a bad quantity, extra fields or a
// repeated ID would otherwise change what the plan proposes.
func collectPlanLines(fileSet bool, file string, positional []string) ([]planLine, error) {
	if fileSet && file == "" {
		return nil, fmt.Errorf("-f needs a file path ('-' for stdin)")
	}
	if fileSet && len(positional) > 0 {
		return nil, fmt.Errorf("use either -f <file> or IDs as arguments, not both")
	}
	var raw []string
	if !fileSet {
		for _, a := range positional {
			if strings.TrimSpace(a) == "" {
				return nil, fmt.Errorf("empty ID argument")
			}
			if f := strings.Fields(a); len(f) > 1 {
				return nil, fmt.Errorf("an argument has spaces: pass one ID per argument, or quantities with -f")
			}
			raw = append(raw, strings.TrimSpace(a))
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
	var out []planLine
	seen := map[string]bool{}
	for i, line := range raw {
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		if len(f) > 2 {
			return nil, fmt.Errorf("line %d: want '<id> [qty]', got %d fields", i+1, len(f))
		}
		l := planLine{ID: f[0], Qty: "1", Status: "pending", Reason: pendingReason}
		if len(f) == 2 {
			q, err := parsePlanQty(f[1])
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", i+1, err)
			}
			l.Qty = q
		}
		if seen[l.ID] {
			return nil, fmt.Errorf("line %d: an ID appears twice; give one line per product", i+1)
		}
		seen[l.ID] = true
		out = append(out, l)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no plan lines (use -f file, stdin, or '<id> [<id>...]' args)")
	}
	return out, nil
}

// parsePlanQty accepts the planHelp grammar and returns the quantity in
// canonical form ("0002.50" → "2.5"), so no output format can print a
// different value than the one read.
func parsePlanQty(s string) (json.Number, error) {
	m := planQtyRe.FindStringSubmatch(s)
	if m == nil {
		return "", fmt.Errorf("quantity: want digits with an optional '.' and 1-3 decimals, like 2 or 0.125")
	}
	whole := strings.TrimLeft(m[1], "0")
	frac := strings.TrimRight(m[2], "0")
	if len(whole) > 4 {
		return "", fmt.Errorf("quantity is over the maximum of 9999.999")
	}
	if whole == "" && frac == "" {
		return "", fmt.Errorf("quantity must be greater than 0")
	}
	if whole == "" {
		whole = "0"
	}
	if frac != "" {
		return json.Number(whole + "." + frac), nil
	}
	return json.Number(whole), nil
}
