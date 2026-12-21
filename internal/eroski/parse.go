package eroski

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/jgalea/grocery-cli/internal/store"
)

var (
	countRe    = regexp.MustCompile(`class=["']product-lineal-title["'][^>]*>((?s:.{0,400}?))</h1>`)
	countNumRe = regexp.MustCompile(`\((\d+)\)\s*$`)
	// tileRe matches a product tile's container. Placeholder containers for ads
	// share product-item-lineal but carry no item-type-N class.
	tileRe = regexp.MustCompile(`<div\s+class=["'][^"']*\bproduct-item-lineal\b[^"']*\bitem-type-\d+\b[^"']*["']`)
	// anchorRe matches an <a> opening tag whose quoted attributes may hold '>'.
	anchorRe   = regexp.MustCompile(`<a\s(?:[^>"']|"[^"]*"|'[^']*')*>`)
	classRe    = regexp.MustCompile(`\sclass=(?:"([^"]*)"|'([^']*)')`)
	metricsRe  = regexp.MustCompile(`\sdata-metrics=(?:"([^"]*)"|'([^']*)')`)
	hrefRe     = regexp.MustCompile(`\shref=(?:"([^"]*)"|'([^']*)')`)
	priceNowRe = regexp.MustCompile(`class=["']price-offer-now["']>\s*([0-9.]+,[0-9]{2})\s*<`)
	priceWasRe = regexp.MustCompile(`class=["']price-before["']>([^<]*)<`)
)

const (
	titleLink  = "product-title-link"
	addBlock   = "add-product-btn"
	addControl = "toAddProduct"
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

// parseFirstPage reads the server-rendered first result page. The result count,
// the tile containers and the title links must agree, so a tile whose markup
// changed is an error rather than a missing product.
func parseFirstPage(body []byte) ([]store.Hit, error) {
	doc := string(body)
	m := countRe.FindStringSubmatch(doc)
	if m == nil {
		return nil, markup("no result count header")
	}
	n := countNumRe.FindStringSubmatch(strings.TrimSpace(m[1]))
	if n == nil {
		return nil, markup("result count header without a number")
	}
	total, _ := strconv.Atoi(n[1])

	starts := tileRe.FindAllStringIndex(doc, -1)
	links := len(titleLinks(doc))
	switch {
	case links != len(starts):
		return nil, markup("%d product tiles but %d title links", len(starts), links)
	case total > 0 && len(starts) == 0:
		return nil, markup("count says %d results but the page has no tiles", total)
	case len(starts) > total:
		return nil, markup("count says %d results but the page has %d tiles", total, len(starts))
	}

	hits := make([]store.Hit, 0, len(starts))
	seen := make(map[string]bool)
	for i, s := range starts {
		end := len(doc)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		h, err := parseTile(doc[s[0]:end])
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
func parseTile(tile string) (store.Hit, error) {
	tags := titleLinks(tile)
	if len(tags) != 1 {
		return store.Hit{}, markup("tile has %d title links", len(tags))
	}
	tag := tags[0]

	var mt metrics
	if err := json.Unmarshal([]byte(html.UnescapeString(attr(metricsRe, tag))), &mt); err != nil {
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

	now := priceNowRe.FindStringSubmatch(tile)
	was := priceWasRe.FindStringSubmatch(tile)
	if now == nil || was == nil {
		return store.Hit{}, markup("product %s has no visible price", it.ID)
	}
	shown, err := parseEuro(now[1])
	if err != nil {
		return store.Hit{}, markup("product %s visible price %q: %v", it.ID, now[1], err)
	}
	// The archived pages only show tiles without a previous price, where the
	// visible and analytics prices always agree. Offer tiles are unverified, so
	// they keep the visible price without the cross-check.
	if strings.TrimSpace(was[1]) == "" && math.Abs(shown-it.Price) > 0.005 {
		return store.Hit{}, markup("product %s shows %.2f but metrics say %.2f", it.ID, shown, it.Price)
	}

	return store.Hit{
		ID:        it.ID,
		Name:      name,
		Price:     shown,
		Currency:  cur,
		Brand:     strings.TrimSpace(it.Brand),
		Available: hasAddForm(tile, it.ID),
		URL:       html.UnescapeString(attr(hrefRe, tag)),
	}, nil
}

// hasAddForm reports whether the tile offers the "Añadir" control for this
// product. The tile is read with the HTML tokenizer, so comments and the text
// of script or style elements never count, attribute names, quoting and
// character references read as a browser reads them, a repeated attribute
// keeps its first value, and class lists split on ASCII whitespace only. The
// tile must hold exactly one add-product-btn block with id item-list-<id>, its
// next token must open the form, and up to the form's end tag there must be
// exactly one element whose class list has toAddProduct: an <a> that is not
// disabled. Anything else is unknown stock, so not available.
func hasAddForm(tile, id string) bool {
	z := xhtml.NewTokenizer(strings.NewReader(tile))
	blocks, available := 0, false
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return blocks == 1 && available
		case xhtml.StartTagToken:
			name, _ := z.TagName()
			if string(name) != "div" {
				continue
			}
			a := readAttrs(z)
			if a["id"] != "item-list-"+id || !a.hasClass(addBlock) {
				continue
			}
			blocks++
			available = formHasOneEnabledControl(z)
		}
	}
}

// formHasOneEnabledControl reads from the token after the add block: it must
// open the form, and controls are counted up to the form's end tag.
func formHasOneEnabledControl(z *xhtml.Tokenizer) bool {
	if z.Next() != xhtml.StartTagToken {
		return false
	}
	if name, _ := z.TagName(); string(name) != "form" {
		return false
	}
	controls, enabled := 0, false
	for {
		switch z.Next() {
		case xhtml.ErrorToken:
			return false // the form never closed
		case xhtml.EndTagToken:
			if name, _ := z.TagName(); string(name) == "form" {
				return controls == 1 && enabled
			}
		case xhtml.StartTagToken, xhtml.SelfClosingTagToken:
			raw := strings.ToLower(string(z.Raw()))
			name, _ := z.TagName()
			a := readAttrs(z)
			if !a.hasClass(addControl) {
				continue
			}
			controls++
			enabled = string(name) == "a" && !a.disabled() && !repeats(raw, "class", "aria-disabled")
		}
	}
}

// repeats reports whether any of names occurs more than once in the raw tag.
// The tokenizer keeps only the first of a repeated attribute, as a browser
// does, but a later class or aria-disabled on the control may be how the shop
// marks it disabled, so a repeat is ambiguous. A name that also shows up
// inside a value only makes the reading more conservative.
func repeats(raw string, names ...string) bool {
	for _, n := range names {
		if strings.Count(raw, n) > 1 {
			return true
		}
	}
	return false
}

// attrs maps each attribute name of one start tag, lower-cased, to its first
// value with character references decoded.
type attrs map[string]string

func readAttrs(z *xhtml.Tokenizer) attrs {
	a := attrs{}
	for {
		key, val, more := z.TagAttr()
		if key != nil {
			a[string(key)] = string(val)
		}
		if !more {
			return a
		}
	}
}

// hasClass reports whether the class list has the token want.
func (a attrs) hasClass(want string) bool {
	for _, c := range strings.FieldsFunc(a["class"], isASCIISpace) {
		if c == want {
			return true
		}
	}
	return false
}

// disabled reports a disabled attribute, aria-disabled="true" or a disabled
// class token.
func (a attrs) disabled() bool {
	_, off := a["disabled"]
	return off || a.hasClass("disabled") ||
		strings.EqualFold(strings.Trim(a["aria-disabled"], "\t\n\f\r "), "true")
}

// isASCIISpace matches the whitespace HTML uses to split class lists; a
// no-break space is part of a class name.
func isASCIISpace(r rune) bool { return strings.ContainsRune("\t\n\f\r ", r) }

func titleLinks(doc string) []string {
	var tags []string
	for _, loc := range anchorRe.FindAllStringIndex(doc, -1) {
		tag := doc[loc[0]:loc[1]]
		if hasClass(attr(classRe, tag), titleLink) {
			tags = append(tags, tag)
		}
	}
	return tags
}

func attr(re *regexp.Regexp, tag string) string {
	m := re.FindStringSubmatch(tag)
	if m == nil {
		return ""
	}
	return m[1] + m[2]
}

func hasClass(classes, want string) bool {
	for _, c := range strings.Fields(classes) {
		if c == want {
			return true
		}
	}
	return false
}

// parseEuro reads a Spanish-formatted amount such as "1.234,56".
func parseEuro(s string) (float64, error) {
	return strconv.ParseFloat(strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", "."), 64)
}
