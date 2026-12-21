package eroski

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/jgalea/grocery-cli/internal/store"
)

// Cart reading core (issues #6 and #7, read only, not wired to the CLI).
//
// The page and its markup come from an offline review of one signed-in cart
// capture: GET /es/mycart/?basketType=ALI answers 200 with server-rendered
// HTML. There is no way yet to create a session (the login protocol was never
// observed and browser cookies are not imported), so nothing here is exposed
// as a store.Carter, nothing is saved to disk and no cart write exists. The
// core is exercised only by tests with local doubles.
//
// Diagnostics are fixed strings plus, at most, a status code: no URL, no
// Location, no body and no transport error text, any of which could carry a
// session identifier or an SSO ticket.

const cartURL = "https://" + host + "/es/mycart/?basketType=ALI"

const (
	logoutPath     = "/areacliente/es/logout"
	ssoHost        = "areacliente.eroski.es"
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
	// errSessionExpired: Eroski sent the request to its login.
	errSessionExpired = errors.New("eroski cart: the session has expired or is not valid")
	// errSessionUnconfirmed: the page answered without the signed-in header's
	// logout link, so it is neither a cart nor an empty cart.
	errSessionUnconfirmed = errors.New("eroski cart: the page does not show a signed-in session; the cart was not read")
	errCartTransport      = errors.New("eroski cart: the request failed before an answer was read")
	errCartRead           = errors.New("eroski cart: the answer could not be read completely")
	errCartBlocked        = fmt.Errorf("%w: eroski refused the cart request or answered with a captcha", store.ErrBlocked)
)

// cartStatusError is any other non-2xx answer. Only the status is kept.
type cartStatusError struct{ Status int }

func (e *cartStatusError) Error() string {
	if e.Status >= 300 && e.Status < 400 {
		return fmt.Sprintf("eroski cart: unexpected redirect (http %d)", e.Status)
	}
	return fmt.Sprintf("eroski cart: http %d", e.Status)
}

// cartLine is one line as the page shows it. UnitPrice is set only when the
// quantity is 1: the capture only had such lines, where the amount shown is
// the unit price. For other quantities the amount may be per unit or per line,
// so it stays in ShownAmount and is never presented as a price or a total.
type cartLine struct {
	ID          string
	Name        string
	Qty         float64
	ShownAmount float64
	UnitPrice   float64
}

// cartSnapshot is the cart page read. Total is the cart total Eroski prints in
// the header.
type cartSnapshot struct {
	Lines []cartLine
	Count int
	Total float64
}

// shopSession is the in-memory cookie set for the shop host. It is only ever
// sent to supermercado.eroski.es over HTTPS.
type shopSession struct{ cookies []*http.Cookie }

func (s *shopSession) attach(req *http.Request) {
	if req.URL.Scheme != "https" || req.URL.Hostname() != host {
		return
	}
	for _, ck := range s.cookies {
		req.AddCookie(&http.Cookie{Name: ck.Name, Value: ck.Value})
	}
}

// readCart reads the cart once with s. It succeeds only when the page shows
// the signed-in header's logout link and the line count Eroski prints matches
// the lines on the page.
func (c *Client) readCart(s *shopSession) (*cartSnapshot, error) {
	if s == nil || len(s.cookies) == 0 {
		return nil, errSessionExpired
	}
	body, err := c.fetchCart(s)
	if err != nil {
		return nil, err
	}
	return parseCart(body)
}

// fetchCart GETs the cart through the shared gate without following redirects
// and classifies the answer with fixed diagnostics.
func (c *Client) fetchCart(s *shopSession) ([]byte, error) {
	if err := c.gate.wait(); err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodGet, cartURL, nil)
	if err != nil {
		return nil, errCartTransport
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "es-ES,es;q=0.9")
	req.Header.Set("User-Agent", userAgent)
	s.attach(req)
	// The client's error can quote the Location header (net/http parses it
	// before CheckRedirect), so it is never passed on.
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errCartTransport
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, c.gate.block(errCartBlocked)
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if isChallenge(body) {
		return nil, c.gate.block(errCartBlocked)
	}
	if readErr != nil {
		return nil, errCartRead
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 && isLoginRedirect(req.URL, resp.Header.Get("Location")) {
		return nil, errSessionExpired
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &cartStatusError{Status: resp.StatusCode}
	}
	return body, nil
}

// isLoginRedirect reports a redirect to the SSO login or to the shop's login
// entry, where the observed signed-in flow sends a request without a shop
// session. The target is only inspected, never reported.
func isLoginRedirect(base *url.URL, loc string) bool {
	u, err := base.Parse(loc)
	if err != nil {
		return false
	}
	return (u.Hostname() == ssoHost && strings.HasPrefix(u.Path, "/areacliente/es/nlrLogin")) ||
		(u.Hostname() == host && strings.HasPrefix(u.Path, "/es/login/"))
}

func cartMarkup(format string, args ...any) error {
	return fmt.Errorf("eroski cart: %w: %s", ErrMarkupChanged, fmt.Sprintf(format, args...))
}

// parseCart reads the signed-in cart page.
func parseCart(body []byte) (*cartSnapshot, error) {
	doc, err := xhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return nil, cartMarkup("page is not HTML")
	}
	ok, err := signedIn(doc)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errSessionUnconfirmed
	}

	zones := find(doc, func(n *xhtml.Node) bool { return attr(n, "id") == cartZoneID })
	if len(zones) != 1 {
		return nil, cartMarkup("%d cart total zones", len(zones))
	}
	counts := find(zones[0], func(n *xhtml.Node) bool { return hasClass(n, cartLinesCount) })
	if len(counts) != 1 {
		return nil, cartMarkup("%d cart line counters", len(counts))
	}
	declared, err := strconv.Atoi(strings.TrimSpace(text(counts[0])))
	if err != nil || declared < 0 || declared > 999 {
		return nil, cartMarkup("cart line counter is not a number")
	}
	boxes := find(zones[0], func(n *xhtml.Node) bool { return hasClass(n, cartTotalBox) })
	if len(boxes) != 1 {
		return nil, cartMarkup("%d cart totals", len(boxes))
	}
	total, err := amount(boxes[0], "price")
	if err != nil {
		return nil, cartMarkup("cart total: %v", err)
	}

	// The header counter and total are on every signed-in page; the lines
	// container is what makes this the cart page. An empty cart's page was
	// never captured, so if it lacks the container it fails here rather than
	// reading as empty.
	contents := find(doc, func(n *xhtml.Node) bool { return n.Data == "div" && hasClass(n, cartContent) })
	if len(contents) != 1 {
		return nil, cartMarkup("%d cart line containers, expected 1", len(contents))
	}
	isItem := func(n *xhtml.Node) bool { return n.Data == "div" && hasClass(n, cartItem) }
	items := find(contents[0], isItem)
	if all := len(find(doc, isItem)); all != len(items) {
		return nil, cartMarkup("%d cart lines outside the lines container", all-len(items))
	}
	if len(items) != declared {
		return nil, cartMarkup("the cart says %d lines but the page lists %d (more than one page of lines is not supported)", declared, len(items))
	}
	if declared == 0 && total != 0 {
		return nil, cartMarkup("empty cart with a non-zero total")
	}
	cart := &cartSnapshot{Lines: []cartLine{}, Count: declared, Total: total}
	seen := map[string]bool{}
	for _, it := range items {
		l, err := parseCartLine(it)
		if err != nil {
			return nil, err
		}
		if seen[l.ID] {
			return nil, cartMarkup("a product is in the cart twice")
		}
		seen[l.ID] = true
		cart.Lines = append(cart.Lines, l)
	}
	return cart, nil
}

// signedIn checks the positive signal as observed: exactly one login-check
// block, inside the page's <header> (a child of <body>), holding exactly one
// HTTPS link to the SSO logout, with nothing on the way from the link to the
// root hidden or inert. More than one block, or more than one link inside it,
// is ambiguous and an error.
func signedIn(doc *xhtml.Node) (bool, error) {
	blocks := find(doc, func(n *xhtml.Node) bool { return hasClass(n, loginCheck) })
	switch len(blocks) {
	case 0:
		return false, nil
	case 1:
	default:
		return false, cartMarkup("%d login-check blocks", len(blocks))
	}
	block := blocks[0]
	if !inBodyHeader(block) {
		return false, nil
	}
	links := find(block, func(n *xhtml.Node) bool {
		if n.Data != "a" {
			return false
		}
		u, err := url.Parse(attr(n, "href"))
		return err == nil && u.Scheme == "https" && u.Hostname() == ssoHost && u.Path == logoutPath
	})
	switch len(links) {
	case 0:
		return false, nil
	case 1:
	default:
		return false, cartMarkup("%d logout links in the login-check block", len(links))
	}
	for n := links[0]; n != nil; n = n.Parent {
		if isHTMLElement(n) && concealed(n) {
			return false, nil
		}
	}
	return true, nil
}

// inBodyHeader reports whether n has a <header> ancestor whose parent is <body>.
func inBodyHeader(n *xhtml.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if isHTMLElement(p) && p.Data == "header" && p.Parent != nil && p.Parent.Data == "body" {
			return true
		}
	}
	return false
}

var hiddenStyle = regexp.MustCompile(`(?i)(display\s*:\s*none|visibility\s*:\s*hidden)`)

// concealed reports markup that hides an element or takes it out of
// interaction: hidden, inert, aria-hidden="true", an inline style that hides
// it, or a hiding class (visibility-none is the one Eroski's own pages use).
func concealed(n *xhtml.Node) bool {
	if hasAttr(n, "hidden") || hasAttr(n, "inert") ||
		strings.EqualFold(strings.TrimSpace(attr(n, "aria-hidden")), "true") ||
		hiddenStyle.MatchString(attr(n, "style")) {
		return true
	}
	for _, c := range classes(n) {
		switch c {
		case "hidden", "hide", "d-none", "visibility-none", "sr-only":
			return true
		}
	}
	return false
}

var (
	// cartAmountRe is a strict Spanish amount: thousands groups of three and
	// two decimals, as "1.234,56".
	cartAmountRe = regexp.MustCompile(`^(?:0|[1-9][0-9]{0,2}(?:\.[0-9]{3})*),[0-9]{2}$`)
	// cartQtyRe is a quantity of up to four digits with up to three decimals
	// after a comma. Only integers were observed.
	cartQtyRe = regexp.MustCompile(`^[0-9]{1,4}(?:,[0-9]{1,3})?$`)
)

// parseCartLine reads one line. The product ID appears on the quantity block
// and on the remove link, and the quantity on the remove link and in the
// quantity box; each pair must agree.
func parseCartLine(it *xhtml.Node) (cartLine, error) {
	blocks := find(it, func(n *xhtml.Node) bool { return strings.HasPrefix(attr(n, "id"), itemBlockID) })
	removes := find(it, func(n *xhtml.Node) bool { return n.Data == "a" && hasClass(n, itemRemove) })
	if len(blocks) != 1 || len(removes) != 1 {
		return cartLine{}, cartMarkup("a cart line has %d quantity blocks and %d remove links, expected 1 each", len(blocks), len(removes))
	}
	id := strings.TrimPrefix(attr(blocks[0], "id"), itemBlockID)
	if !isProductID(id) || attr(removes[0], "data-productid") != id {
		return cartLine{}, cartMarkup("cart line product IDs disagree or are not numeric")
	}

	boxes := find(blocks[0], func(n *xhtml.Node) bool { return n.Data == "input" && hasClass(n, itemQty) })
	if len(boxes) != 1 {
		return cartLine{}, cartMarkup("a cart line has %d quantity boxes", len(boxes))
	}
	shown, onLink := strings.TrimSpace(attr(boxes[0], "value")), strings.TrimSpace(attr(removes[0], "data-current-quantity"))
	if shown != onLink {
		return cartLine{}, cartMarkup("a cart line's quantity box and remove link disagree")
	}
	qty, err := strictNumber(shown, cartQtyRe)
	if err != nil || qty <= 0 {
		return cartLine{}, cartMarkup("a cart line has no positive quantity")
	}

	descs := find(it, func(n *xhtml.Node) bool { return hasClass(n, itemDesc) })
	if len(descs) != 1 {
		return cartLine{}, cartMarkup("a cart line has %d descriptions", len(descs))
	}
	var name string
	for c := descs[0].FirstChild; c != nil; c = c.NextSibling {
		if isHTMLElement(c) && c.Data == "p" {
			name = strings.Join(strings.Fields(text(c)), " ")
			break
		}
	}
	if name == "" {
		return cartLine{}, cartMarkup("a cart line has no name")
	}

	prices := find(it, func(n *xhtml.Node) bool { return hasClass(n, itemPrice) })
	if len(prices) != 1 {
		return cartLine{}, cartMarkup("a cart line has %d prices", len(prices))
	}
	shownAmount, err := amount(prices[0], "price")
	if err != nil || shownAmount <= 0 {
		return cartLine{}, cartMarkup("a cart line has no positive amount")
	}

	l := cartLine{ID: id, Name: name, Qty: qty, ShownAmount: shownAmount}
	if qty == 1 {
		l.UnitPrice = shownAmount
	}
	return l, nil
}

// amount reads "<cls><span>1.234,56</span><span class=euro>€</span>" below n:
// exactly one element with class cls whose first child element is a span with
// a strict Spanish amount.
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
	v, err := strictNumber(strings.TrimSpace(text(first)), cartAmountRe)
	if err != nil {
		return 0, errors.New("amount not in 0,00 form")
	}
	return v, nil
}

// strictNumber parses s only if it matches re in full, and only to a finite
// value.
func strictNumber(s string, re *regexp.Regexp) (float64, error) {
	if !re.MatchString(s) {
		return 0, errors.New("not a number in the expected form")
	}
	v, err := parseEuro(s)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, errors.New("not a finite number")
	}
	return v, nil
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
