package eroski

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/jgalea/grocery-cli/internal/store"
)

// ErrIdentity means a tile does not name the wanted product consistently: its
// analytics ID and its product link disagree, or the link is not an ordinary
// Eroski product page. Contradictions the T3 parser already rejects, such as
// one product in two tiles or a count that disagrees with the tiles, fail
// earlier as ErrMarkupChanged. Either way it is an error, never an
// unconfirmed ID and never a match.
var ErrIdentity = errors.New("eroski: product identity on the result page is inconsistent")

// productPath is the path of an ordinary product page, /es/productdetail/<id>-<slug>/,
// as the result page links it. The trailing slash is optional.
var productPath = regexp.MustCompile(`^/es/productdetail/([^/-]+)-[^/]+/?$`)

// ExactID picks, from the hits of one Search for id, the product whose ID is
// id, compared as text: "0335687" is not "335687". A tile counts only when its
// analytics ID and the ID in its product link agree; the link is read, never
// followed. A tile where only one of the two is id, or a second tile with id,
// is ErrIdentity. No match returns nil: the ID is unconfirmed on that page,
// which says nothing about the catalog. The hit's price and stock are what
// that guest page showed.
func (c *Client) ExactID(hits []store.Hit, id string) (*store.Hit, error) {
	var found *store.Hit
	for i := range hits {
		h := &hits[i]
		link := linkID(h.URL)
		if h.ID != id && link != id {
			continue
		}
		if h.ID != link {
			// The link may carry anything, so the error names only the ID asked for.
			return nil, fmt.Errorf("%w: a tile for product %s has no matching ordinary product link", ErrIdentity, id)
		}
		if found != nil {
			return nil, fmt.Errorf("%w: product %s appears more than once", ErrIdentity, id)
		}
		found = h
	}
	return found, nil
}

// linkID returns the product ID in a link to an ordinary Eroski product page,
// or "" for anything else. The link is either root-relative or absolute on
// https://supermercado.eroski.es, with or without the explicit port 443, and
// has no query, fragment or user info. Its path has no percent escape, not
// even a canonical one such as %20 that leaves RawPath empty, and nothing
// that would need one.
func linkID(href string) string {
	u, err := url.Parse(href)
	if err != nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || strings.ContainsAny(href, "#%") || u.EscapedPath() != u.Path {
		return ""
	}
	switch {
	case u.Scheme == "" && u.Host == "":
		// root-relative; the path check below requires the leading slash
	case u.Scheme == "https" && (u.Host == host || u.Host == host+":443"):
	default:
		return ""
	}
	m := productPath.FindStringSubmatch(u.Path)
	if m == nil {
		return ""
	}
	return m[1]
}
