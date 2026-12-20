// Package eroski is an adapter for Eroski (supermercado.eroski.es), whose
// storefront is a server-rendered Apache Tapestry app with no clean guest JSON
// catalog. Search scrapes the result page; parse.go turns it into hits and
// fails loudly when the page does not look like a result page.
//
// Reliability contract (issue #4):
//   - HTTP errors, captcha pages, 403 and 429 are errors, never empty results.
//   - Markup Eroski no longer serves the way we expect is ErrMarkupChanged.
//   - A product is Available only when its tile offers the "Añadir" form.
//   - Every page names the shop (zone) its prices belong to. When
//     GROCERY_EROSKI_SHOP is set, a page from any other shop is ErrWrongZone.
//   - Later pages come from the page's own loadpage event, at most maxPages
//     pages and one request per second.
package eroski

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jgalea/grocery-cli/internal/store"
)

const (
	host      = "supermercado.eroski.es"
	searchURL = "https://" + host + "/es/search/results/?q=%s&suggestionActive=false"
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126 Safari/537.36"

	// pageSize is how many tiles Eroski renders per result page.
	pageSize = 20
	// maxPages bounds one search so it can never walk the whole catalogue.
	maxPages = 5
	// minGap is the minimum time between two requests to Eroski.
	minGap = time.Second

	// shopEnv names the env var holding the Eroski shop (zone) the user expects.
	shopEnv = "GROCERY_EROSKI_SHOP"
)

var (
	// ErrBlocked means Eroski refused the request or answered with a captcha.
	// Callers must stop; the adapter never retries or works around it.
	ErrBlocked = errors.New("eroski: request blocked or challenged; stopping")
	// ErrMarkupChanged means the response is not a result page we recognise.
	ErrMarkupChanged = errors.New("eroski: result page markup not recognised")
	// ErrWrongZone means the prices on the page belong to another shop.
	ErrWrongZone = errors.New("eroski: prices are not for the configured shop")
)

// HTTPError is a non-2xx answer from Eroski.
type HTTPError struct {
	Status int
	URL    string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("eroski: http %d for %s", e.Status, e.URL) }

type Client struct {
	key  string
	shop string // expected shopRef; empty means "accept the guest default"
	http *http.Client
	logf func(string, ...any)

	now   func() time.Time
	sleep func(time.Duration)
	last  time.Time
}

func New(key string, logf func(string, ...any)) *Client {
	jar, _ := cookiejar.New(nil)
	return newClient(key, strings.TrimSpace(os.Getenv(shopEnv)), logf,
		&http.Client{Timeout: 30 * time.Second, Jar: jar}, time.Now, time.Sleep)
}

func newClient(key, shop string, logf func(string, ...any), hc *http.Client, now func() time.Time, sleep func(time.Duration)) *Client {
	return &Client{key: key, shop: shop, http: hc, logf: logf, now: now, sleep: sleep}
}

func (c *Client) Key() string { return c.key }

func (c *Client) log(format string, args ...any) {
	if c.logf != nil {
		c.logf(format, args...)
	}
}

// throttle keeps at least minGap between requests.
func (c *Client) throttle() {
	if !c.last.IsZero() {
		if wait := minGap - c.now().Sub(c.last); wait > 0 {
			c.sleep(wait)
		}
	}
	c.last = c.now()
}

func (c *Client) fetch(u string, ajax bool) ([]byte, error) {
	c.throttle()
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Language", "es-ES,es;q=0.9")
	req.Header.Set("User-Agent", userAgent)
	if ajax {
		req.Header.Set("Accept", "application/json")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
	} else {
		req.Header.Set("Accept", "text/html,application/xhtml+xml")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	switch {
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("%w: %w", ErrBlocked, &HTTPError{Status: resp.StatusCode, URL: u})
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return nil, &HTTPError{Status: resp.StatusCode, URL: u}
	case isChallenge(body):
		return nil, fmt.Errorf("%w: captcha page for %s", ErrBlocked, u)
	}
	return body, nil
}

// Search returns up to limit hits (one page when limit is 0), following
// Eroski's pagination when the first page does not hold enough.
func (c *Client) Search(term string, limit int, eco bool) ([]store.Hit, error) {
	want := limit
	if want <= 0 {
		want = pageSize
	}
	want = min(want, pageSize*maxPages)

	body, err := c.fetch(fmt.Sprintf(searchURL, url.QueryEscape(term)), false)
	if err != nil {
		return nil, err
	}
	first, err := parseFirstPage(body)
	if err != nil {
		return nil, fmt.Errorf("search %q: %w", term, err)
	}
	if err := c.checkZone(first.page); err != nil {
		return nil, err
	}

	var out []store.Hit
	seen := make(map[string]bool)
	add := func(p page) {
		for _, h := range p.hits {
			if !seen[h.ID] && len(out) < want {
				seen[h.ID] = true
				out = append(out, h)
			}
		}
	}
	add(first.page)

	target := min(want, first.total)
	for n := 1; len(out) < target && n < maxPages; n++ {
		if first.nextURL == "" {
			return nil, fmt.Errorf("search %q: %w: %d of %d results and no next-page link", term, ErrMarkupChanged, len(out), first.total)
		}
		body, err := c.fetch(first.nextURL, true)
		if err != nil {
			return nil, err
		}
		p, err := parseNextPage(body, n)
		if err != nil {
			return nil, fmt.Errorf("search %q page %d: %w", term, n, err)
		}
		if err := c.checkZone(p); err != nil {
			return nil, err
		}
		before := len(out)
		add(p)
		if len(out) == before {
			return nil, fmt.Errorf("search %q page %d: %w: no new products at %d of %d", term, n, ErrMarkupChanged, len(out), first.total)
		}
	}
	if out == nil {
		out = []store.Hit{}
	}
	return out, nil
}

// checkZone enforces that the page's prices belong to the configured shop.
func (c *Client) checkZone(p page) error {
	if len(p.hits) == 0 {
		return nil // no prices to vouch for
	}
	if c.shop == "" {
		if p.shop != "" {
			c.log("eroski: %s not set; prices are for shop %s", shopEnv, p.shop)
		}
		return nil
	}
	if p.shop != c.shop {
		got := p.shop
		if got == "" {
			got = "unknown"
		}
		return fmt.Errorf("%w: page is for shop %s, %s=%s", ErrWrongZone, got, shopEnv, c.shop)
	}
	return nil
}

// CategoryProducts, Product and Categories aren't scraped yet: Eroski gates the
// category tree and detail pages behind heavier Tapestry state. Search + batch
// work today.
func (c *Client) CategoryProducts(categoryID string, limit int, eco bool) ([]store.Hit, error) {
	return nil, store.ErrUnsupported
}
func (c *Client) Product(id string) (*store.Product, error)      { return nil, store.ErrUnsupported }
func (c *Client) Categories(depth int) ([]store.Category, error) { return nil, store.ErrUnsupported }
