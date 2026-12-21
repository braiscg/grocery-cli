package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// pendingReason is why every line stays pending: no adapter can yet confirm a
// product's ID, zone price and availability by ID alone (see #8).
const pendingReason = "store cannot verify price and availability by ID yet"

// planQtyRe is the accepted quantity: 1 to 4 integer digits and up to 3
// decimals, so it fits groceries (units or kg) and is printed exactly as read.
var planQtyRe = regexp.MustCompile(`^([0-9]{1,4})(?:\.([0-9]{1,3}))?$`)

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
func collectPlanLines(file string, positional []string) ([]planLine, error) {
	if file != "" && len(positional) > 0 {
		return nil, fmt.Errorf("use either -f <file> or IDs as arguments, not both")
	}
	var raw []string
	if file == "" {
		for _, a := range positional {
			if strings.TrimSpace(a) == "" {
				return nil, fmt.Errorf("empty ID argument")
			}
			if f := strings.Fields(a); len(f) > 1 {
				return nil, fmt.Errorf("argument %q: pass one ID per argument, or quantities with -f", a)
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
			return nil, fmt.Errorf("line %d: want '<id> [qty]', got %q", i+1, line)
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
			return nil, fmt.Errorf("line %d: ID %s appears twice; give one line per product", i+1, l.ID)
		}
		seen[l.ID] = true
		out = append(out, l)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no plan lines (use -f file, stdin, or '<id> [<id>...]' args)")
	}
	return out, nil
}

// parsePlanQty accepts a positive quantity of at most 9999.999 with up to 3
// decimals and returns it in canonical form ("02.50" → "2.5"), so no output
// format can print a different value than the one read.
func parsePlanQty(s string) (json.Number, error) {
	m := planQtyRe.FindStringSubmatch(s)
	if m == nil {
		return "", fmt.Errorf("quantity %q must be a positive number up to 9999.999 with at most 3 decimals", s)
	}
	whole := strings.TrimLeft(m[1], "0")
	frac := strings.TrimRight(m[2], "0")
	if whole == "" && frac == "" {
		return "", fmt.Errorf("quantity %q must be greater than 0", s)
	}
	if whole == "" {
		whole = "0"
	}
	if frac != "" {
		return json.Number(whole + "." + frac), nil
	}
	return json.Number(whole), nil
}
