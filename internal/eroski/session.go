package eroski

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/jgalea/grocery-cli/internal/store"
)

// Authenticated requests (issues #6 and #7). Nothing here is wired to the CLI
// yet and nothing is written to disk: the session lives in memory for one
// process and ends with it.
//
// Every authenticated request is one hop: it goes through the shared gate (one
// request per second to Eroski), only to the shop or the SSO host over HTTPS,
// never follows a redirect and never reports a URL, a Location, a body or Go's
// transport error text, any of which can carry a ticket or a session id.

const ssoHost = "areacliente.eroski.es"

// authHosts are the only hosts the authenticated flow may talk to.
var authHosts = map[string]bool{host: true, ssoHost: true}

var (
	errHostNotAllowed     = errors.New("eroski: request to a host outside the shop and its SSO refused; nothing was sent")
	errRedirectNotAllowed = errors.New("eroski: redirect to a host outside the shop and its SSO; not followed")
	errHopTransport       = errors.New("eroski: the request failed before an answer was read")
	errHopRead            = errors.New("eroski: the answer could not be read completely")
	errHopBlocked         = fmt.Errorf("%w: eroski refused the request or answered with a captcha", store.ErrBlocked)
)

// statusError is a non-2xx answer the caller did not expect. Only the status
// is kept.
type statusError struct{ Status int }

func (e *statusError) Error() string {
	if e.Status >= 300 && e.Status < 400 {
		return fmt.Sprintf("eroski: unexpected redirect (http %d)", e.Status)
	}
	return fmt.Sprintf("eroski: http %d", e.Status)
}

func allowedHost(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.User == nil && u.Port() == "" && authHosts[u.Hostname()]
}

// memSession holds the cookies of the shop and SSO hosts in memory. A cookie
// is only sent back to the host that set it, over HTTPS; Domain never widens
// it. Its String never shows a value.
type memSession struct {
	cookies map[string][]*http.Cookie // by host
}

func newMemSession() *memSession { return &memSession{cookies: map[string][]*http.Cookie{}} }

func (s *memSession) String() string   { return "eroski session (in memory, values hidden)" }
func (s *memSession) GoString() string { return s.String() }

func (s *memSession) has(h string) bool { return s != nil && len(s.cookies[h]) > 0 }

func (s *memSession) attach(req *http.Request) {
	if s == nil || !allowedHost(req.URL) {
		return
	}
	for _, ck := range s.cookies[req.URL.Hostname()] {
		req.AddCookie(&http.Cookie{Name: ck.Name, Value: ck.Value})
	}
}

// take records the cookies an answer from u set, replacing by name, and drops
// the ones it expires.
func (s *memSession) take(u *url.URL, set []*http.Cookie) {
	if !allowedHost(u) {
		return
	}
	h := u.Hostname()
	for _, sc := range set {
		if sc.Name == "" {
			continue
		}
		kept := s.cookies[h][:0]
		for _, old := range s.cookies[h] {
			if old.Name != sc.Name {
				kept = append(kept, old)
			}
		}
		if sc.MaxAge >= 0 && sc.Value != "" {
			kept = append(kept, &http.Cookie{Name: sc.Name, Value: sc.Value})
		}
		s.cookies[h] = kept
	}
}

// hopResult is a classified answer. Location is set for a 3xx whose target is
// an allowed host; it is for the caller to inspect, never to report.
type hopResult struct {
	Status   int
	Location *url.URL
	Body     []byte
}

// hop sends req once. Cookies the answer sets are kept in s.
func (c *Client) hop(s *memSession, req *http.Request) (*hopResult, error) {
	if !allowedHost(req.URL) {
		return nil, errHostNotAllowed
	}
	if err := c.gate.wait(); err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "es-ES,es;q=0.9")
	req.Header.Set("User-Agent", userAgent)
	s.attach(req)
	// The client's error can quote the Location header (net/http parses it
	// before CheckRedirect), so it is never passed on.
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errHopTransport
	}
	defer resp.Body.Close()
	if s != nil {
		s.take(req.URL, resp.Cookies())
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return nil, c.gate.block(errHopBlocked)
	}
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if isChallenge(body) {
		return nil, c.gate.block(errHopBlocked)
	}
	if readErr != nil {
		return nil, errHopRead
	}
	res := &hopResult{Status: resp.StatusCode, Body: body}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc, err := req.URL.Parse(resp.Header.Get("Location"))
		if err != nil || !allowedHost(loc) {
			return nil, errRedirectNotAllowed
		}
		res.Location = loc
	}
	return res, nil
}
