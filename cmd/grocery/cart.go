package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/jgalea/grocery-cli/internal/cartguard"
	"github.com/jgalea/grocery-cli/internal/store"
)

// carterFor resolves the selected store and asserts it supports an authenticated
// cart, with a friendly error otherwise.
func carterFor(cf *common) (store.Carter, store.Store, error) {
	st, err := newStore(cf)
	if err != nil {
		return nil, nil, err
	}
	ca, ok := st.(store.Carter)
	if !ok {
		return nil, st, fmt.Errorf("store %q has no cart — it's read-only (search/compare only)", st.Key())
	}
	return ca, st, nil
}

// cmdLogin authenticates with the user's OWN account. Password stores read the
// password without echo (never stored); cookie stores take a pasted Cookie
// header lifted from the user's logged-in browser session.
func cmdLogin(args []string) error {
	fs, cf := newCommonFlags("login")
	user := fs.String("user", "", "account email/username (password stores)")
	cookie := fs.String("cookie", "", "browser Cookie header (cookie stores; prompted/stdin if omitted)")
	parseFlags(fs, args)
	_, st, err := carterFor(cf)
	if err != nil {
		return err
	}

	switch a := st.(type) {
	case store.PasswordAuth:
		username := *user
		if username == "" {
			fmt.Fprint(os.Stderr, "Email: ")
			line, err := readLine(os.Stdin)
			if err != nil {
				return err
			}
			username = line
		}
		if username == "" {
			return fmt.Errorf("no email provided")
		}
		fmt.Fprintf(os.Stderr, "Password for %s at %s: ", username, st.Key())
		pw, rerr := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if rerr != nil {
			return fmt.Errorf("reading password: %w", rerr)
		}
		if err := a.Login(username, strings.TrimSpace(string(pw))); err != nil {
			return err
		}
	case store.CookieAuth:
		c := *cookie
		if c == "" {
			fmt.Fprintf(os.Stderr, "Paste your %s browser Cookie header (DevTools → Network → a request → Cookie), then Enter:\n", st.Key())
			line, err := readLine(os.Stdin)
			if err != nil {
				return err
			}
			c = line
		}
		if c == "" {
			return fmt.Errorf("no cookie provided")
		}
		if err := a.SetCookie(c); err != nil {
			return err
		}
	default:
		return fmt.Errorf("store %q supports a cart but no known login method", st.Key())
	}
	fmt.Printf("Logged in to %s. The session is cached; the CLI never stores your password.\n", st.Key())
	return nil
}

// readLine reads one trimmed line. EOF after some input is a line; any other
// read error is returned.
func readLine(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !(errors.Is(err, io.EOF) && line != "") {
		return "", fmt.Errorf("reading from the terminal: %w", err)
	}
	return strings.TrimSpace(line), nil
}

// cmdCart handles: cart [get] | cart add <id> <qty> | cart set <id> <qty> | cart clear.
// Writes go through cartguard.Write.
func cmdCart(args []string) error {
	fs, cf := newCommonFlags("cart")
	maxEUR := fs.Float64("max", 0, "refuse a line whose cost exceeds this amount, or whose price cannot be verified (safety cap)")
	parseFlags(fs, args)
	rest := fs.Args()
	sub := "get"
	if len(rest) > 0 {
		sub = rest[0]
		rest = rest[1:]
	}
	ca, st, err := carterFor(cf)
	if err != nil {
		return err
	}
	if !ca.LoggedIn() {
		return fmt.Errorf("not logged in; run `grocery --store %s login` first", st.Key())
	}

	switch sub {
	case "get":
		cart, err := ca.CartGet()
		if err != nil {
			return err
		}
		return showCart(cf, cart)
	case "add", "set":
		if len(rest) < 1 {
			return fmt.Errorf("usage: grocery --store %s cart %s <id> [qty]", st.Key(), sub)
		}
		req := cartguard.Request{Op: cartguard.Op(sub), ID: rest[0], Qty: 1, Max: *maxEUR}
		if len(rest) > 1 {
			q, err := strconv.ParseFloat(rest[1], 64)
			if err != nil {
				return fmt.Errorf("bad quantity %q", rest[1])
			}
			req.Qty = q
		}
		cart, err := cartguard.Write(st, ca, req)
		if err != nil {
			return err
		}
		if sub == "add" {
			recordCartAdd(st, req.ID, req.Qty, cart)
		}
		return showCart(cf, cart)
	case "clear":
		cart, err := cartguard.Write(st, ca, cartguard.Request{Op: cartguard.Clear})
		if err != nil {
			return err
		}
		return showCart(cf, cart)
	default:
		return fmt.Errorf("unknown cart subcommand %q (get|add|set|clear)", sub)
	}
}

func showCart(cf *common, cart *store.Cart) error {
	if done, err := emitStructured(cf, cart); done {
		return err
	}
	if cart.Count == 0 {
		fmt.Println("(cart is empty)")
		return nil
	}
	sym := currencySymbol(cart.Currency)
	for _, l := range cart.Lines {
		fmt.Printf("  [%s] %s — %s × %s%s\n", l.ID, l.Name, fmtQty(l.Qty), centsStr(cents(l.Price)), sym)
	}
	fmt.Printf("  total: %s%s  (%s)\n", centsStr(cents(cart.Total)), sym, plural(cart.Count, "line", "lines"))
	fmt.Println("  (review and pay in the browser — the CLI never places the order)")
	return nil
}
