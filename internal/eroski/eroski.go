// Package eroski is an adapter for Eroski (supermercado.eroski.es), whose
// storefront is a server-rendered Apache Tapestry app with no clean guest JSON
// catalog. Search reads the first page of the guest search; parse.go turns it
// into hits and fails loudly when the page does not look like a result page.
//
// Scope (issue #4): prices are the guest shop's, not the user's zone. There is
// no pagination and no postcode or shop selection yet. Within that scope:
//   - HTTP errors are errors. 403, 429 and captcha pages are store.ErrBlocked,
//     and after one every Eroski request in the process fails without network.
//   - Markup we do not recognise is ErrMarkupChanged, never an empty result.
//   - A product is Available only when its own tile offers the "Añadir" form.
//   - All Eroski requests in the process are at least one second apart.
//     Redirects are not followed; a 3xx is an HTTPError.
package eroski

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/jgalea/grocery-cli/internal/store"
)

const (
	host      = "supermercado.eroski.es"
	searchURL = "https://" + host + "/es/search/results/?q=%s&suggestionActive=false"
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126 Safari/537.36"

	// minGap is the minimum time between two requests to Eroski.
	minGap = time.Second
)

// ErrMarkupChanged means the response is not a result page we recognise.
var ErrMarkupChanged = errors.New("eroski: result page markup not recognised")

// HTTPError is a non-2xx answer from Eroski. Location is the host and path of
// a redirect target, without its query, which can carry SSO tickets.
type HTTPError struct {
	Status   int
	URL      string
	Location string
}

func (e *HTTPError) Error() string {
	if e.Location != "" {
		return fmt.Sprintf("eroski: http %d for %s (redirect to %s)", e.Status, e.URL, e.Location)
	}
	return fmt.Sprintf("eroski: http %d for %s", e.Status, e.URL)
}

// redirectTarget reduces a Location header to host and path.
func redirectTarget(base *url.URL, loc string) string {
	if loc == "" {
		return ""
	}
	u, err := base.Parse(loc)
	if err != nil {
		return "(unparseable Location)"
	}
	return u.Host + u.Path
}

// gate spaces every request to Eroski and remembers a block. One gate serves
// the whole process, because the CLI and MCP build a new Client per call. A
// request is admitted at the clock time read under the mutex, at least minGap
// after the previous admission, so a sleep that wakes late only delays it. The
// mutex is never held while sleeping, so a block is recorded at once and every
// waiter sees it before its request goes out.
type gate struct {
	mu       sync.Mutex
	now      func() time.Time
	sleep    func(time.Duration)
	admitted time.Time // when the last request was let through
	blocked  error
}

var shared = &gate{now: time.Now, sleep: time.Sleep}

// wait returns once a request may go out, or with the recorded block.
func (g *gate) wait() error {
	for {
		g.mu.Lock()
		if g.blocked != nil {
			g.mu.Unlock()
			return g.blocked
		}
		now := g.now()
		d := minGap - now.Sub(g.admitted)
		if g.admitted.IsZero() || d <= 0 {
			g.admitted = now
			g.mu.Unlock()
			return nil
		}
		g.mu.Unlock()
		g.sleep(d)
	}
}

func (g *gate) block(err error) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.blocked == nil {
		g.blocked = fmt.Errorf("%w (earlier in this process: %v)", store.ErrBlocked, err)
	}
	return err
}

type Client struct {
	key         string
	http        *http.Client
	gate        *gate
	sessionPath string // where the local session lives; see session.go
}

func New(key string, logf func(string, ...any)) *Client {
	return newClient(key, &http.Client{Timeout: 30 * time.Second}, shared)
}

// newClient never follows redirects: the guest first page answers directly,
// and a 3xx is classified like any other response and then reported.
func newClient(key string, hc *http.Client, g *gate) *Client {
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{key: key, http: hc, gate: g, sessionPath: defaultSessionPath()}
}

func (c *Client) Key() string { return c.key }

// fetch GETs u through the gate. With a non-nil jar, the request carries the
// jar's cookies for u and the jar takes the cookies the answer sets; the
// caller decides whether to save them.
func (c *Client) fetch(u string, jar *cookieJar) ([]byte, error) {
	if err := c.gate.wait(); err != nil {
		return nil, err
	}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "es-ES,es;q=0.9")
	req.Header.Set("User-Agent", userAgent)
	if jar != nil {
		jar.attach(req)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if jar != nil {
		jar.take(req.URL, resp.Cookies())
	}
	// A refusal is known from the status line alone, before any body read.
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, c.gate.block(fmt.Errorf("%w: %w", store.ErrBlocked, &HTTPError{Status: resp.StatusCode, URL: u}))
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	// A challenge page counts whatever its status, even if the read broke off.
	if isChallenge(body) {
		return nil, c.gate.block(fmt.Errorf("%w: eroski answered %s with a captcha page (http %d)", store.ErrBlocked, u, resp.StatusCode))
	}
	if readErr != nil {
		return nil, fmt.Errorf("eroski: reading %s: %w", u, readErr)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &HTTPError{Status: resp.StatusCode, URL: u, Location: redirectTarget(req.URL, resp.Header.Get("Location"))}
	}
	return body, nil
}

// Search returns up to limit hits from the first page of the guest search.
func (c *Client) Search(term string, limit int, eco bool) ([]store.Hit, error) {
	body, err := c.fetch(fmt.Sprintf(searchURL, url.QueryEscape(term)), nil)
	if err != nil {
		return nil, err
	}
	hits, err := parseFirstPage(body)
	if err != nil {
		return nil, fmt.Errorf("eroski search %q: %w", term, err)
	}
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

// CategoryProducts, Product and Categories aren't scraped yet: Eroski gates the
// category tree and detail pages behind heavier Tapestry state. Search + batch
// work today.
func (c *Client) CategoryProducts(categoryID string, limit int, eco bool) ([]store.Hit, error) {
	return nil, store.ErrUnsupported
}
func (c *Client) Product(id string) (*store.Product, error)      { return nil, store.ErrUnsupported }
func (c *Client) Categories(depth int) ([]store.Category, error) { return nil, store.ErrUnsupported }
