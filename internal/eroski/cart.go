package eroski

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/jgalea/grocery-cli/internal/store"
)

// Cart reading (issue #7, read only). The page and its markup come from a
// reviewed capture of the signed-in cart: GET /es/mycart/?basketType=ALI
// answers 200 with server-rendered HTML. Writes are not implemented and fail
// before any request.

const cartURL = "https://" + host + "/es/mycart/?basketType=ALI"

const (
	logoutPath     = "/areacliente/es/logout"
	loginCheck     = "login-check"
	cartZoneID     = "basketTotalPriceZone"
	cartLinesCount = "shopping-carts-lines"
	cartTotalBox   = "shopping-cart-mobile"
	cartContent    = "shopping-cart-content"
	cartItem       = "shopping-cart-item"
	itemBlockID    = "item-basket-"
	itemRemove     = "remove-item-shopping-btn"
	itemQty        = "quantity"
	itemDesc       = "product-description"
	itemPrice      = "product-price-cart"
)

var (
	// ErrSessionUnconfirmed means the cart page answered but without the
	// signed-in user's logout link, so neither the session nor the cart can be
	// trusted. It is never an empty cart.
	ErrSessionUnconfirmed = errors.New("eroski: the cart page does not show a signed-in session; the cart was not read")
	// ErrCartWriteDisabled is returned by every cart write. No request is made.
	ErrCartWriteDisabled = errors.New("eroski: cart writes are disabled in this version (read only); nothing was sent")
)

// CartGet reads the cart with the local session. It succeeds only when the
// page shows the signed-in user's logout link and the line count Eroski prints
// matches the lines on the page.
func (c *Client) CartGet() (*store.Cart, error) {
	jar, err := c.loadSession()
	if err != nil {
		return nil, err
	}
	if jar.live() == 0 {
		return nil, ErrSessionExpired
	}
	body, ferr := c.fetch(cartURL, jar)
	// Rotated cookies are kept even when the answer is not a cart, so the next
	// call sends what Eroski expects. A failed save does not hide ferr.
	var saveErr error
	if jar.changed {
		saveErr = c.saveSession(jar)
	}
	if ferr != nil {
		var he *HTTPError
		if errors.As(ferr, &he) && isLoginRedirect(he) {
			return nil, ErrSessionExpired
		}
		return nil, ferr
	}
	if saveErr != nil {
		return nil, saveErr
	}
	cart, err := parseCart(body)
	if err != nil {
		return nil, fmt.Errorf("eroski cart: %w", err)
	}
	return cart, nil
}

// isLoginRedirect reports a redirect to the SSO login or the shop's login
// entry, the two places the signed-in flow was seen to send a request without
// a shop session.
func isLoginRedirect(he *HTTPError) bool {
	if he.Status < 300 || he.Status > 399 {
		return false
	}
	h, p, _ := strings.Cut(he.Location, "/")
	p = "/" + p
	return (h == ssoHost && strings.HasPrefix(p, "/areacliente/es/nlrLogin")) ||
		(h == host && strings.HasPrefix(p, "/es/login/"))
}

func (c *Client) CartAdd(productID string, qty float64) (*store.Cart, error) {
	return nil, ErrCartWriteDisabled
}
func (c *Client) CartSet(productID string, qty float64) (*store.Cart, error) {
	return nil, ErrCartWriteDisabled
}
func (c *Client) CartClear() (*store.Cart, error) { return nil, ErrCartWriteDisabled }

// parseCart reads the signed-in cart page.
func parseCart(body []byte) (*store.Cart, error) {
	doc, err := xhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, markup("cart page is not HTML: %v", err)
	}
	if !signedIn(doc) {
		return nil, ErrSessionUnconfirmed
	}

	zones := find(doc, func(n *xhtml.Node) bool { return attr(n, "id") == cartZoneID })
	if len(zones) != 1 {
		return nil, markup("%d cart total zones", len(zones))
	}
	counts := find(zones[0], func(n *xhtml.Node) bool { return hasClass(n, cartLinesCount) })
	if len(counts) != 1 {
		return nil, markup("%d cart line counters", len(counts))
	}
	declared, err := strconv.Atoi(strings.TrimSpace(text(counts[0])))
	if err != nil || declared < 0 {
		return nil, markup("cart line counter is not a number")
	}
	boxes := find(zones[0], func(n *xhtml.Node) bool { return hasClass(n, cartTotalBox) })
	if len(boxes) != 1 {
		return nil, markup("%d cart totals", len(boxes))
	}
	total, err := amount(boxes[0], "price")
	if err != nil {
		return nil, markup("cart total: %v", err)
	}

	// The header counter and total are on every signed-in page; the lines
	// container is what makes this the cart page. An empty cart's page was
	// never captured, so if it lacks the container it fails here rather than
	// reading as empty.
	contents := find(doc, func(n *xhtml.Node) bool { return n.Data == "div" && hasClass(n, cartContent) })
	if len(contents) != 1 {
		return nil, markup("%d cart line containers, expected 1", len(contents))
	}
	isItem := func(n *xhtml.Node) bool { return n.Data == "div" && hasClass(n, cartItem) }
	items := find(contents[0], isItem)
	if all := len(find(doc, isItem)); all != len(items) {
		return nil, markup("%d cart lines outside the lines container", all-len(items))
	}
	if len(items) != declared {
		return nil, markup("the cart says %d lines but the page lists %d (more than one page of lines is not supported)", declared, len(items))
	}
	if declared == 0 && total != 0 {
		return nil, markup("empty cart with a total of %.2f", total)
	}
	cart := &store.Cart{Lines: []store.CartLine{}, Count: declared, Total: total, Currency: "EUR"}
	seen := map[string]bool{}
	for _, it := range items {
		l, err := parseCartLine(it)
		if err != nil {
			return nil, err
		}
		if seen[l.ID] {
			return nil, markup("product %s is in the cart twice", l.ID)
		}
		seen[l.ID] = true
		cart.Lines = append(cart.Lines, l)
	}
	return cart, nil
}

// signedIn looks for the positive signal: a link to the SSO logout inside the
// header's login-check block, which the signed-in pages show and a guest page
// has no reason to.
func signedIn(doc *xhtml.Node) bool {
	for _, box := range find(doc, func(n *xhtml.Node) bool { return hasClass(n, loginCheck) }) {
		links := find(box, func(n *xhtml.Node) bool {
			if n.Data != "a" {
				return false
			}
			u, err := url.Parse(attr(n, "href"))
			return err == nil && u.Scheme == "https" && u.Hostname() == ssoHost && u.Path == logoutPath
		})
		if len(links) > 0 {
			return true
		}
	}
	return false
}

// parseCartLine reads one line. The product ID appears on the quantity block
// and on the remove link, and the quantity on the remove link and in the
// quantity box; each pair must agree.
func parseCartLine(it *xhtml.Node) (store.CartLine, error) {
	blocks := find(it, func(n *xhtml.Node) bool { return strings.HasPrefix(attr(n, "id"), itemBlockID) })
	removes := find(it, func(n *xhtml.Node) bool { return n.Data == "a" && hasClass(n, itemRemove) })
	if len(blocks) != 1 || len(removes) != 1 {
		return store.CartLine{}, markup("cart line has %d quantity blocks and %d remove links, expected 1 each", len(blocks), len(removes))
	}
	id := strings.TrimPrefix(attr(blocks[0], "id"), itemBlockID)
	if !isProductID(id) || attr(removes[0], "data-productid") != id {
		return store.CartLine{}, markup("cart line product IDs disagree or are not numeric")
	}

	boxes := find(blocks[0], func(n *xhtml.Node) bool { return n.Data == "input" && hasClass(n, itemQty) })
	if len(boxes) != 1 {
		return store.CartLine{}, markup("product %s has %d quantity boxes", id, len(boxes))
	}
	shown, onLink := strings.TrimSpace(attr(boxes[0], "value")), strings.TrimSpace(attr(removes[0], "data-current-quantity"))
	if shown != onLink {
		return store.CartLine{}, markup("product %s quantity box and remove link disagree", id)
	}
	qty, err := parseEuro(shown)
	if err != nil || qty <= 0 || math.IsInf(qty, 0) {
		return store.CartLine{}, markup("product %s has no positive quantity", id)
	}

	descs := find(it, func(n *xhtml.Node) bool { return hasClass(n, itemDesc) })
	if len(descs) != 1 {
		return store.CartLine{}, markup("product %s has %d descriptions", id, len(descs))
	}
	var name string
	for c := descs[0].FirstChild; c != nil; c = c.NextSibling {
		if isHTMLElement(c) && c.Data == "p" {
			name = strings.Join(strings.Fields(text(c)), " ")
			break
		}
	}
	if name == "" {
		return store.CartLine{}, markup("product %s has no name", id)
	}

	prices := find(it, func(n *xhtml.Node) bool { return hasClass(n, itemPrice) })
	if len(prices) != 1 {
		return store.CartLine{}, markup("product %s has %d prices", id, len(prices))
	}
	lineAmount, err := amount(prices[0], "price")
	if err != nil || lineAmount <= 0 {
		return store.CartLine{}, markup("product %s price: %v", id, err)
	}

	l := store.CartLine{ID: id, Name: name, Qty: qty, LineTotal: lineAmount}
	// The capture only has lines with quantity 1, where the amount shown is the
	// unit price. For other quantities it may be the line total; unknown.
	if qty == 1 {
		l.Price = lineAmount
	}
	return l, nil
}

// amount reads "<cls><span>1.234,56</span><span class=euro>€</span>" below n:
// exactly one element with class cls whose first child element is a span with
// a Spanish-formatted amount.
func amount(n *xhtml.Node, cls string) (float64, error) {
	boxes := find(n, func(m *xhtml.Node) bool { return hasClass(m, cls) })
	if len(boxes) != 1 {
		return 0, fmt.Errorf("%d price boxes", len(boxes))
	}
	var first *xhtml.Node
	for c := boxes[0].FirstChild; c != nil; c = c.NextSibling {
		if isHTMLElement(c) {
			first = c
			break
		}
	}
	if first == nil || first.Data != "span" {
		return 0, errors.New("no amount")
	}
	m := euroRe.FindStringSubmatch(text(first))
	if m == nil {
		return 0, errors.New("amount not in 0,00 form")
	}
	return parseEuro(m[1])
}

func isProductID(s string) bool {
	if s == "" || len(s) > 12 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
