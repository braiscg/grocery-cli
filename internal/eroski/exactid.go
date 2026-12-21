package eroski

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/jgalea/grocery-cli/internal/store"
)

// ErrIdentity means a tile on the result page does not name one product
// consistently, or names the wanted ID more than once.
var ErrIdentity = errors.New("eroski: product identity on the result page is inconsistent")

// ExactID picks, from the hits of one Search for id, the product whose ID is
// id, compared as text: "0335687" is not "335687". A tile counts only when its
// analytics ID and the ID in its product link agree. A tile where only one of
// the two is id, or a second tile with id, is ErrIdentity. No match returns
// nil: the ID is unconfirmed on that page, which says nothing about the
// catalog. The hit's price and stock are what that guest page showed.
func (c *Client) ExactID(hits []store.Hit, id string) (*store.Hit, error) {
	var found *store.Hit
	for i := range hits {
		h := &hits[i]
		link := linkID(h.URL)
		if h.ID != id && link != id {
			continue
		}
		if h.ID != link {
			return nil, fmt.Errorf("%w: tile with analytics id %q links to product %q", ErrIdentity, h.ID, link)
		}
		if found != nil {
			return nil, fmt.Errorf("%w: product %s appears more than once", ErrIdentity, id)
		}
		found = h
	}
	return found, nil
}

// linkID returns the product ID in a link such as
// https://supermercado.eroski.es/es/productdetail/318410-vinagre-.../, or ""
// when the link is not a product page.
func linkID(href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return ""
	}
	_, rest, ok := strings.Cut(u.Path, "/productdetail/")
	if !ok {
		return ""
	}
	seg, _, _ := strings.Cut(rest, "/")
	id, _, _ := strings.Cut(seg, "-")
	return id
}
