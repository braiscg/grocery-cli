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
	anchorRe = regexp.MustCompile(`<a\s(?:[^>"']|"[^"]*"|'[^']*')*>`)
	divRe    = regexp.MustCompile(`<div\s(?:[^>"']|"[^"]*"|'[^']*')*>`)
	idRe     = regexp.MustCompile(`\sid=(?:"([^"]*)"|'([^']*)')`)
	// disabledAttrRe matches a disabled attribute, bare or with a value.
	disabledAttrRe = regexp.MustCompile(`(?i)\sdisabled(?:\s*=|\s|/?>)`)
	ariaDisabledRe = regexp.MustCompile(`\saria-disabled=(?:"([^"]*)"|'([^']*)')`)
	classRe        = regexp.MustCompile(`\sclass=(?:"([^"]*)"|'([^']*)')`)
	metricsRe      = regexp.MustCompile(`\sdata-metrics=(?:"([^"]*)"|'([^']*)')`)
	hrefRe         = regexp.MustCompile(`\shref=(?:"([^"]*)"|'([^']*)')`)
	priceNowRe     = regexp.MustCompile(`class=["']price-offer-now["']>\s*([0-9.]+,[0-9]{2})\s*<`)
	priceWasRe     = regexp.MustCompile(`class=["']price-before["']>([^<]*)<`)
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
// onto its form, and that form must hold exactly one <a> whose class list has
// the token toAddProduct, not explicitly disabled. Anything else is unknown
// stock, so not available.
func hasAddForm(tile, id string) bool {
	for _, loc := range divRe.FindAllStringIndex(tile, -1) {
		tag := tile[loc[0]:loc[1]]
		if attr(idRe, tag) != "item-list-"+id || !hasClass(attr(classRe, tag), addBlock) {
			continue
		}
		rest := tile[loc[1]:]
		if !strings.HasPrefix(rest, "<form") {
			return false
		}
		end := strings.Index(rest, "</form>")
		if end < 0 {
			return false
		}
		controls := 0
		enabled := false
		for _, a := range anchorRe.FindAllString(rest[:end], -1) {
			if hasClass(attr(classRe, a), addControl) {
				controls++
				enabled = !isDisabled(a)
			}
		}
		return controls == 1 && enabled
	}
	return false
}

// isDisabled reports whether a tag is explicitly disabled: a disabled
// attribute, aria-disabled="true" or a disabled class token.
func isDisabled(tag string) bool {
	return disabledAttrRe.MatchString(tag) ||
		strings.EqualFold(strings.TrimSpace(attr(ariaDisabledRe, tag)), "true") ||
		hasClass(attr(classRe, tag), "disabled")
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
