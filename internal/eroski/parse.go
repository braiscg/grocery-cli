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
	divRe      = regexp.MustCompile(`<div\s(?:[^>"']|"[^"]*"|'[^']*')*>`)
	idRe       = regexp.MustCompile(`\sid=(?:"([^"]*)"|'([^']*)')`)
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
// product. The add-product-btn block with id item-list-<id> must open directly
// onto its form, and that form must hold exactly one element whose class list
// has the token toAddProduct: an <a> that is not disabled. Anything else is
// unknown stock, so not available.
func hasAddForm(tile, id string) bool {
	for _, loc := range divRe.FindAllStringIndex(tile, -1) {
		tag := tile[loc[0]:loc[1]]
		if attr(idRe, tag) != "item-list-"+id || !hasClass(attr(classRe, tag), addBlock) {
			continue
		}
		return formHasOneEnabledControl(tile[loc[1]:])
	}
	return false
}

// formHasOneEnabledControl reads the markup right after the add block. The
// first tag must open the form; controls are counted up to its end tag.
func formHasOneEnabledControl(markup string) bool {
	first, ok := readStartTag(markup)
	if !ok || first.name != "form" {
		return false
	}
	controls, enabled := 0, false
	for i := first.end; i < len(markup); {
		lt := strings.IndexByte(markup[i:], '<')
		if lt < 0 {
			return false // the form never closed
		}
		i += lt
		rest := markup[i:]
		switch {
		case strings.HasPrefix(rest, "<!--"):
			end := strings.Index(rest, "-->")
			if end < 0 {
				return false
			}
			i += end + 3
		case strings.HasPrefix(rest, "</"):
			end := strings.IndexByte(rest, '>')
			if end < 0 {
				return false
			}
			if name, _, _ := strings.Cut(strings.TrimSpace(rest[2:end]), " "); strings.EqualFold(name, "form") {
				return controls == 1 && enabled
			}
			i += end + 1
		default:
			t, ok := readStartTag(rest)
			if !ok {
				i++
				continue
			}
			if c := t.control(); c.isAdd {
				controls++
				enabled = t.name == "a" && !c.disabled
			}
			i += t.end
		}
	}
	return false
}

// startTag is one start tag read with the HTML tokenizer's rules: lower-case
// names, values double-quoted, single-quoted or unquoted, spaces around '=',
// character references decoded, and duplicate attributes all kept.
type startTag struct {
	name  string
	attrs [][2]string
	end   int // offset just past '>'
}

const htmlSpace = "\t\n\f\r "

// readStartTag reads the start tag at the beginning of s.
func readStartTag(s string) (startTag, bool) {
	if len(s) < 2 || s[0] != '<' || !isASCIILetter(s[1]) {
		return startTag{}, false
	}
	i := 1
	for i < len(s) && !strings.ContainsRune(htmlSpace+"/>", rune(s[i])) {
		i++
	}
	t := startTag{name: strings.ToLower(s[1:i])}
	skip := func() {
		for i < len(s) && strings.IndexByte(htmlSpace, s[i]) >= 0 {
			i++
		}
	}
	for {
		skip()
		if i >= len(s) {
			return startTag{}, false
		}
		switch s[i] {
		case '>':
			t.end = i + 1
			return t, true
		case '/':
			i++
			continue
		}
		start := i
		i++ // a leading '=' belongs to the name
		for i < len(s) && !strings.ContainsRune(htmlSpace+"/>=", rune(s[i])) {
			i++
		}
		name := strings.ToLower(s[start:i])
		skip()
		value := ""
		if i < len(s) && s[i] == '=' {
			i++
			skip()
			if i >= len(s) {
				return startTag{}, false
			}
			switch q := s[i]; q {
			case '"', '\'':
				end := strings.IndexByte(s[i+1:], q)
				if end < 0 {
					return startTag{}, false
				}
				value = s[i+1 : i+1+end]
				i += end + 2
			case '>':
			default:
				start := i
				for i < len(s) && !strings.ContainsRune(htmlSpace+">", rune(s[i])) {
					i++
				}
				value = s[start:i]
			}
		}
		t.attrs = append(t.attrs, [2]string{name, html.UnescapeString(value)})
	}
}

func isASCIILetter(b byte) bool { return 'a' <= b|0x20 && b|0x20 <= 'z' }

type control struct{ isAdd, disabled bool }

// control reads the tag as an add control. Duplicates count conservatively:
// any class value naming toAddProduct makes it a candidate, and any
// occurrence that disables it wins.
func (t startTag) control() control {
	var c control
	for _, a := range t.attrs {
		switch a[0] {
		case "class":
			c.isAdd = c.isAdd || hasClass(a[1], addControl)
			c.disabled = c.disabled || hasClass(a[1], "disabled")
		case "disabled":
			c.disabled = true
		case "aria-disabled":
			c.disabled = c.disabled || strings.EqualFold(strings.TrimSpace(a[1]), "true")
		}
	}
	return c
}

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
