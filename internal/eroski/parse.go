package eroski

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/jgalea/grocery-cli/internal/store"
)

var (
	countNumRe = regexp.MustCompile(`\((\d+)\)\s*$`)
	itemTypeRe = regexp.MustCompile(`^item-type-\d+$`)
	euroRe     = regexp.MustCompile(`^\s*([0-9.]+,[0-9]{2})\s*$`)
)

const (
	countHeader = "product-lineal-title"
	tileClass   = "product-item-lineal"
	titleLink   = "product-title-link"
	priceNow    = "price-offer-now"
	priceWas    = "price-before"
	addBlock    = "add-product-btn"
	addControl  = "toAddProduct"
	// repeatedMark is added by markRepeats to a start tag that repeats class
	// or aria-disabled.
	repeatedMark = "data-grocery-repeated"
)

// challengeMarkers identify the captcha page Eroski serves with HTTP 200.
var challengeMarkers = [][]byte{
	[]byte("recaptcha/challengepage"),
	[]byte("RecaptchaChallengePageUi"),
}

func isChallenge(body []byte) bool {
	for _, m := range challengeMarkers {
		if bytes.Contains(body, m) {
			return true
		}
	}
	return false
}

func markup(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrMarkupChanged, fmt.Sprintf(format, args...))
}

// parseFirstPage reads the server-rendered first result page. The whole page
// goes through the HTML parser, so a comment, the text of a script and the
// content of an inert <template> never count as a tile, a link, a price or a
// control. The result count, the tile containers and the title links must
// agree, so a tile whose markup changed is an error rather than a missing
// product.
func parseFirstPage(body []byte) ([]store.Hit, error) {
	doc, err := xhtml.Parse(bytes.NewReader(markRepeats(body)))
	if err != nil {
		return nil, markup("page is not HTML: %v", err)
	}
	heads := find(doc, func(n *xhtml.Node) bool { return n.Data == "h1" && hasClass(n, countHeader) })
	if len(heads) == 0 {
		return nil, markup("no result count header")
	}
	if len(heads) > 1 {
		return nil, markup("%d result count headers", len(heads))
	}
	n := countNumRe.FindStringSubmatch(strings.TrimSpace(text(heads[0])))
	if n == nil {
		return nil, markup("result count header without a number")
	}
	total, _ := strconv.Atoi(n[1])

	tiles := find(doc, isTile)
	links := len(find(doc, isTitleLink))
	switch {
	case links != len(tiles):
		return nil, markup("%d product tiles but %d title links", len(tiles), links)
	case total > 0 && len(tiles) == 0:
		return nil, markup("count says %d results but the page has no tiles", total)
	case len(tiles) > total:
		return nil, markup("count says %d results but the page has %d tiles", total, len(tiles))
	}

	hits := make([]store.Hit, 0, len(tiles))
	seen := make(map[string]bool)
	for _, tile := range tiles {
		h, err := parseTile(tile)
		if err != nil {
			return nil, err
		}
		if seen[h.ID] {
			return nil, markup("product %s appears twice", h.ID)
		}
		seen[h.ID] = true
		hits = append(hits, h)
	}
	return hits, nil
}

// metrics mirrors the GA4 select_item payload Eroski embeds per product tile.
type metrics struct {
	Ecommerce struct {
		Currency string `json:"currency"`
		Items    []struct {
			Price float64 `json:"price"`
			Name  string  `json:"item_name"`
			ID    string  `json:"item_id"`
			Brand string  `json:"item_brand"`
		} `json:"items"`
	} `json:"ecommerce"`
}

// parseTile reads one tile container.
func parseTile(tile *xhtml.Node) (store.Hit, error) {
	links := find(tile, isTitleLink)
	if len(links) != 1 {
		return store.Hit{}, markup("tile has %d title links", len(links))
	}
	link := links[0]

	var mt metrics
	if err := json.Unmarshal([]byte(attr(link, "data-metrics")), &mt); err != nil {
		return store.Hit{}, markup("tile metrics are not JSON: %v", err)
	}
	if len(mt.Ecommerce.Items) != 1 {
		return store.Hit{}, markup("tile metrics hold %d items, expected 1", len(mt.Ecommerce.Items))
	}
	it := mt.Ecommerce.Items[0]
	name := strings.TrimSpace(it.Name)
	if it.ID == "" || name == "" || it.Price <= 0 {
		return store.Hit{}, markup("tile metrics lack id, name or price (id %q)", it.ID)
	}
	cur := mt.Ecommerce.Currency
	if cur == "" {
		cur = "EUR"
	}

	now := find(tile, func(n *xhtml.Node) bool { return hasClass(n, priceNow) })
	was := find(tile, func(n *xhtml.Node) bool { return hasClass(n, priceWas) })
	if len(now) != 1 || len(was) != 1 {
		return store.Hit{}, markup("product %s has %d visible and %d previous prices, expected 1 each", it.ID, len(now), len(was))
	}
	m := euroRe.FindStringSubmatch(ownText(now[0]))
	if m == nil {
		return store.Hit{}, markup("product %s has no visible price", it.ID)
	}
	shown, err := parseEuro(m[1])
	if err != nil {
		return store.Hit{}, markup("product %s visible price %q: %v", it.ID, m[1], err)
	}
	// The archived pages only show tiles without a previous price, where the
	// visible and analytics prices always agree. Offer tiles are unverified, so
	// they keep the visible price without the cross-check.
	if strings.TrimSpace(ownText(was[0])) == "" && math.Abs(shown-it.Price) > 0.005 {
		return store.Hit{}, markup("product %s shows %.2f but metrics say %.2f", it.ID, shown, it.Price)
	}

	return store.Hit{
		ID:        it.ID,
		Name:      name,
		Price:     shown,
		Currency:  cur,
		Brand:     strings.TrimSpace(it.Brand),
		Available: hasAddForm(tile, it.ID),
		URL:       attr(link, "href"),
	}, nil
}

// hasAddForm reports whether the tile offers the "Añadir" control for this
// product. The tile must hold exactly one add-product-btn block with id
// item-list-<id>, whose first child is its form, and the form must hold
// exactly one element whose class list has toAddProduct: an <a> that is not
// disabled, is not inert and does not repeat class or aria-disabled. Anything else is
// unknown stock, so not available.
func hasAddForm(tile *xhtml.Node, id string) bool {
	blocks := find(tile, func(n *xhtml.Node) bool {
		return n.Data == "div" && attr(n, "id") == "item-list-"+id && hasClass(n, addBlock)
	})
	if len(blocks) != 1 {
		return false
	}
	form := blocks[0].FirstChild
	if form == nil || !isHTMLElement(form) || form.Data != "form" {
		return false
	}
	controls := find(form, func(n *xhtml.Node) bool { return hasClass(n, addControl) })
	if len(controls) != 1 {
		return false
	}
	c := controls[0]
	return c.Data == "a" && !disabled(c) && !hasAttr(c, repeatedMark) && !inert(c)
}

// inert reports whether n or any ancestor has the boolean inert attribute,
// which makes a browser ignore clicks on everything inside.
func inert(n *xhtml.Node) bool {
	for ; n != nil; n = n.Parent {
		if n.Type == xhtml.ElementNode && hasAttr(n, "inert") {
			return true
		}
	}
	return false
}

func isTile(n *xhtml.Node) bool {
	if n.Data != "div" || !hasClass(n, tileClass) {
		return false
	}
	for _, c := range classes(n) {
		if itemTypeRe.MatchString(c) {
			return true
		}
	}
	return false
}

func isTitleLink(n *xhtml.Node) bool { return n.Data == "a" && hasClass(n, titleLink) }

func isHTMLElement(n *xhtml.Node) bool { return n.Type == xhtml.ElementNode && n.Namespace == "" }

// find returns the HTML elements below root, in document order, that match.
// It does not look inside <template>, whose content a browser never renders,
// nor inside SVG or MathML. Comments and script text are not elements.
func find(root *xhtml.Node, match func(*xhtml.Node) bool) []*xhtml.Node {
	var out []*xhtml.Node
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if !isHTMLElement(c) || c.Data == "template" {
				continue
			}
			if match(c) {
				out = append(out, c)
			}
			walk(c)
		}
	}
	walk(root)
	return out
}

// text is the rendered text below n, skipping templates and comments.
func text(n *xhtml.Node) string {
	var b strings.Builder
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == xhtml.TextNode:
				b.WriteString(c.Data)
			case isHTMLElement(c) && c.Data != "template" && c.Data != "script" && c.Data != "style":
				walk(c)
			}
		}
	}
	walk(n)
	return b.String()
}

// ownText is the text directly inside n, without its child elements.
func ownText(n *xhtml.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == xhtml.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

// attr returns the value of the attribute key. The parser keeps only the first
// of a repeated attribute and has already decoded character references.
func attr(n *xhtml.Node, key string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasAttr(n *xhtml.Node, key string) bool {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == key {
			return true
		}
	}
	return false
}

// classes splits the class list on ASCII whitespace, as HTML does; a no-break
// space is part of a class name.
func classes(n *xhtml.Node) []string {
	return strings.FieldsFunc(attr(n, "class"), func(r rune) bool { return strings.ContainsRune("\t\n\f\r ", r) })
}

func hasClass(n *xhtml.Node, want string) bool {
	for _, c := range classes(n) {
		if c == want {
			return true
		}
	}
	return false
}

// disabled reports a disabled attribute, aria-disabled="true" or a disabled
// class token.
func disabled(n *xhtml.Node) bool {
	return hasAttr(n, "disabled") || hasClass(n, "disabled") ||
		strings.EqualFold(strings.Trim(attr(n, "aria-disabled"), "\t\n\f\r "), "true")
}

// markRepeats returns body with repeatedMark added to every start tag that
// repeats class or aria-disabled. The parser keeps only the first of a
// repeated attribute, as a browser does, but a later class or aria-disabled on
// the add control may be how the shop marks it disabled, so hasAddForm treats
// a marked control as ambiguous. The tokenizer finds the tags, so comments and
// script text are left alone; every other byte is copied unchanged. A name
// that also shows up inside a value only makes the reading more conservative.
func markRepeats(body []byte) []byte {
	z := xhtml.NewTokenizer(bytes.NewReader(body))
	out := make([]byte, 0, len(body))
	for {
		tt := z.Next()
		if tt == xhtml.ErrorToken {
			return out
		}
		raw := bytes.Clone(z.Raw())
		if tt == xhtml.StartTagToken || tt == xhtml.SelfClosingTagToken {
			low := bytes.ToLower(raw)
			if bytes.Count(low, []byte("class")) > 1 || bytes.Count(low, []byte("aria-disabled")) > 1 {
				name, _ := z.TagName()
				end := 1 + len(name)
				out = append(out, raw[:end]...)
				out = append(out, " "+repeatedMark+" "...)
				raw = raw[end:]
			}
		}
		out = append(out, raw...)
	}
}

// parseEuro reads a Spanish-formatted amount such as "1.234,56".
func parseEuro(s string) (float64, error) {
	return strconv.ParseFloat(strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", "."), 64)
}
