// Package store defines the store-agnostic types and the Store interface that
// every retailer adapter implements. The CLI and every command speak only these
// types, so adding a supermarket means adding an adapter, not touching commands.
package store

import "errors"

// ErrUnsupported is returned by an adapter for a command it does not implement
// (e.g. an SSR-scraped store without a product-detail path yet).
var ErrUnsupported = errors.New("not supported for this store yet")

// ErrBlocked is returned (wrapped) by an adapter when the store refused the
// request or answered with a challenge. Callers must stop querying that store.
var ErrBlocked = errors.New("store blocked the request")

// ErrNotFound and ErrOutOfStock are returned (wrapped) by Verifier.Verify only
// when the store itself confirms that the product does not exist or has no
// stock. Any other failure means the product is unverified, not absent.
var (
	ErrNotFound   = errors.New("store confirmed the product does not exist")
	ErrOutOfStock = errors.New("store confirmed the product is out of stock")
)

// Verifier is implemented by stores that can confirm one product by ID alone:
// the ID matches, and the price and availability are those of the user's zone.
// A nil error means all of that was verified; Product.Available and Price from
// Search or Product carry no such guarantee.
type Verifier interface {
	Verify(id string) (*Product, error)
}

// Hit is one product in a search or category listing.
type Hit struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Price        float64 `json:"price"`
	PricePerUnit float64 `json:"pricePerUnit,omitempty"`
	Unit         string  `json:"unit,omitempty"` // kg | L | u (normalised)
	Currency     string  `json:"currency,omitempty"`
	Brand        string  `json:"brand,omitempty"`
	Category     string  `json:"category,omitempty"`
	Eco          bool    `json:"eco,omitempty"`
	Available    bool    `json:"available"`
	URL          string  `json:"url,omitempty"`
}

// Product is full product detail. Fields an adapter can't supply stay empty.
type Product struct {
	Hit
	EAN          string `json:"ean,omitempty"`
	Origin       string `json:"origin,omitempty"`
	Ingredients  string `json:"ingredients,omitempty"`
	Nutrients    string `json:"nutrients,omitempty"`
	Conservation string `json:"conservation,omitempty"`
	OnSale       bool   `json:"onSale,omitempty"`
}

// Category is a node in the store's category tree.
type Category struct {
	ID       string     `json:"id"`
	Name     string     `json:"name"`
	Children []Category `json:"children,omitempty"`
}

// Store is one supermarket backend. limit 0 means the backend default; eco keeps
// only ecological products where the store supports that facet.
type Store interface {
	Key() string
	Search(term string, limit int, eco bool) ([]Hit, error)
	CategoryProducts(categoryID string, limit int, eco bool) ([]Hit, error)
	Product(id string) (*Product, error)
	Categories(depth int) ([]Category, error)
}

// CartLine is one line in an authenticated cart.
type CartLine struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Qty   float64 `json:"qty"`
	Price float64 `json:"price"` // unit price
}

// Cart is a snapshot of the user's authenticated cart.
type Cart struct {
	Lines    []CartLine `json:"lines"`
	Count    int        `json:"count"`
	Total    float64    `json:"total"`
	Currency string     `json:"currency"`
}

// Carter is implemented by stores that support an authenticated shopping cart.
// The account is the user's own; the CLI fills the cart but never places an
// order — the user reviews and pays in the browser. Authentication is a separate
// concern (see PasswordAuth / CookieAuth) because stores differ.
type Carter interface {
	// LoggedIn reports whether a usable cached session exists.
	LoggedIn() bool
	CartGet() (*Cart, error)
	CartAdd(productID string, qty float64) (*Cart, error)
	CartSet(productID string, qty float64) (*Cart, error)
	CartClear() (*Cart, error)
}

// PasswordAuth is a Carter that logs in with the user's own username + password
// (e.g. Mercadona). The CLI keeps the resulting token, never the password.
type PasswordAuth interface {
	Login(username, password string) error
}

// CookieAuth is a Carter authenticated by pasting the user's own browser Cookie
// header (e.g. Bonpreu, whose login is cookie/SSO-based). The user copies it from
// their logged-in session; the CLI never sees the password.
type CookieAuth interface {
	SetCookie(cookieHeader string) error
}
