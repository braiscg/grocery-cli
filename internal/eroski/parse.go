package eroski

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/jgalea/grocery-cli/internal/store"
)

// page is one parsed result page: the shop its prices belong to (empty when
// the page does not say) and its products.
type page struct {
	shop string
	hits []store.Hit
}

// firstPage is the server-rendered search page, which also carries the total
// result count and the loadpage URL for the next pages.
type firstPage struct {
	page
	total   int
	nextURL string
}

var (
	// Attribute values come double-quoted in the HTML page and single-quoted in
	// the loadpage JSON, so every pattern accepts both.
	countRe    = regexp.MustCompile(`class=["']product-lineal-title["'][^>]*>((?s:.{0,400}?))</h1>`)
	countNumRe = regexp.MustCompile(`\((\d+)\)\s*$`)
	pageNumRe  = regexp.MustCompile(`class=["']pageNumber["']\s+page=["'](\d+)["']`)
	// anchorRe matches an <a> opening tag whose quoted attributes may hold '>'.
	anchorRe  = regexp.MustCompile(`<a\s(?:[^>"']|"[^"]*"|'[^']*')*>`)
	classRe   = regexp.MustCompile(`\sclass=(?:"([^"]*)"|'([^']*)')`)
	metricsRe = regexp.MustCompile(`\sdata-metrics=(?:"([^"]*)"|'([^']*)')`)
	hrefRe    = regexp.MustCompile(`\shref=(?:"([^"]*)"|'([^']*)')`)
	priceRe   = regexp.MustCompile(`class=["']price-offer-now["']>\s*([0-9.]+,[0-9]{2})\s*<`)
	shopRe    = regexp.MustCompile(`"shopRef"\s*:\s*"([^"]+)"`)
	nextRe    = regexp.MustCompile(`"(https://supermercado\.eroski\.es(?::443)?/es/[^"\s]*:loadpage\?[^"\s]*)"`)
)

const (
	tileStart = "product-item-lineal"
	titleLink = "product-title-link"
	addForm   = "toAddProduct"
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

func parseFirstPage(body []byte) (firstPage, error) {
	doc := string(body)
	m := countRe.FindStringSubmatch(doc)
	if m == nil {
		return firstPage{}, markup("no result count header")
	}
	n := countNumRe.FindStringSubmatch(strings.TrimSpace(m[1]))
	if n == nil {
		return firstPage{}, markup("result count header without a number")
	}
	total, _ := strconv.Atoi(n[1])
	fp := firstPage{total: total}
	if total == 0 {
		return fp, nil
	}
	p, err := parsePage(doc, 0)
	if err != nil {
		return firstPage{}, err
	}
	fp.page = p
	if next := nextRe.FindStringSubmatch(doc); next != nil {
		fp.nextURL, err = loadpageURL(next[1])
		if err != nil {
			return firstPage{}, err
		}
	}
	return fp, nil
}

// decodeNextPage unwraps the JSON envelope Tapestry returns for loadpage.
func decodeNextPage(body []byte) (string, error) {
	var env struct {
		Content  *string         `json:"content"`
		Tapestry json.RawMessage `json:"_tapestry"`
	}
	if err := json.Unmarshal(body, &env); err != nil || env.Content == nil {
		return "", fmt.Errorf("%w: next page is not a Tapestry zone update", ErrMarkupChanged)
	}
	return *env.Content + string(env.Tapestry), nil
}

func parseNextPage(body []byte, want int) (page, error) {
	doc, err := decodeNextPage(body)
	if err != nil {
		return page{}, err
	}
	return parsePage(doc, want)
}

// parsePage reads one page that must hold products and be page number want.
func parsePage(doc string, want int) (page, error) {
	pn := pageNumRe.FindStringSubmatch(doc)
	if pn == nil {
		return page{}, markup("no pageNumber marker")
	}
	if got, _ := strconv.Atoi(pn[1]); got != want {
		return page{}, markup("got page %d, expected page %d", got, want)
	}
	hits, err := parseTiles(doc)
	if err != nil {
		return page{}, err
	}
	if len(hits) == 0 {
		return page{}, markup("page %d has no product tiles", want)
	}
	shop, err := parseShop(doc)
	if err != nil {
		return page{}, err
	}
	return page{shop: shop, hits: hits}, nil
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

// parseTiles reads every product tile. A tile runs from its title link to the
// next tile container; its visible price and add form sit in that span.
func parseTiles(doc string) ([]store.Hit, error) {
	var hits []store.Hit
	for _, loc := range anchorRe.FindAllStringIndex(doc, -1) {
		tag := doc[loc[0]:loc[1]]
		if !hasClass(attr(classRe, tag), titleLink) {
			continue
		}
		rest := doc[loc[1]:]
		if end := strings.Index(rest, tileStart); end >= 0 {
			rest = rest[:end]
		}
		h, err := parseTile(tag, rest)
		if err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	return hits, nil
}

func parseTile(tag, body string) (store.Hit, error) {
	var mt metrics
	raw := attr(metricsRe, tag)
	if err := json.Unmarshal([]byte(html.UnescapeString(raw)), &mt); err != nil {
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

	m := priceRe.FindStringSubmatch(body)
	if m == nil {
		return store.Hit{}, markup("product %s has no visible price", it.ID)
	}
	shown, err := parseEuro(m[1])
	if err != nil {
		return store.Hit{}, markup("product %s visible price %q: %v", it.ID, m[1], err)
	}
	if math.Abs(shown-it.Price) > 0.005 {
		return store.Hit{}, markup("product %s shows %.2f but metrics say %.2f", it.ID, shown, it.Price)
	}

	return store.Hit{
		ID:        it.ID,
		Name:      name,
		Price:     shown,
		Currency:  cur,
		Brand:     strings.TrimSpace(it.Brand),
		Available: strings.Contains(body, addForm),
		URL:       html.UnescapeString(attr(hrefRe, tag)),
	}, nil
}

// parseShop returns the single shopRef the page's add buttons are bound to.
func parseShop(doc string) (string, error) {
	shop := ""
	for _, m := range shopRe.FindAllStringSubmatch(doc, -1) {
		switch {
		case shop == "":
			shop = m[1]
		case shop != m[1]:
			return "", markup("page mixes shops %s and %s", shop, m[1])
		}
	}
	return shop, nil
}

// loadpageURL decodes the next-page URL found in a script and checks it stays
// on Eroski's host.
func loadpageURL(raw string) (string, error) {
	s := strings.NewReplacer(`\u0026`, "&", `\/`, "/", "&amp;", "&").Replace(raw)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Hostname() != host {
		return "", markup("unexpected next-page URL %q", raw)
	}
	return u.String(), nil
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
