// Package storetest provides an in-memory store with a cart for tests. It never
// touches the network and records every cart write.
package storetest

import (
	"errors"

	"github.com/jgalea/grocery-cli/internal/store"
)

// Store is a fake store.Store and store.Carter. It holds a real cart so tests
// can check what a write left behind.
type Store struct {
	Products   map[string]*store.Product
	CartErr    error   // CartGet fails with it
	WriteErr   error   // CartAdd/CartSet fail with it
	WriteLands bool    // with WriteErr: the change still reaches the cart
	WriteSkew  float64 // the store applies qty+WriteSkew
	CartPrice  float64 // if set, new cart lines get this unit price
	// CartIDs maps a requested id to the id the cart keys the line on (like
	// Bonpreu's short id → UUID); the requested id becomes the line's alias.
	CartIDs map[string]string
	// After a write: DropAliases leaves new lines without the requested id,
	// WriteCurrency changes the cart currency, SideEffect bumps another line,
	// RekeyTo gives the written line a new id (keeping its aliases).
	DropAliases   bool
	WriteCurrency string
	SideEffect    bool
	RekeyTo       string
	// CartErrAfterWrite makes every CartGet fail once a write was attempted.
	CartErrAfterWrite error
	Writes            []string
	Lines             []store.CartLine
	Currency          string
}

// New returns an EUR store with the given products and an empty cart.
func New(products ...store.Product) *Store {
	s := &Store{
		Products: map[string]*store.Product{},
		Currency: "EUR",
	}
	for i := range products {
		p := products[i]
		s.Products[p.ID] = &p
	}
	return s
}

func (s *Store) Key() string { return "fake" }

func (s *Store) Search(string, int, bool) ([]store.Hit, error) { return nil, store.ErrUnsupported }

func (s *Store) CategoryProducts(string, int, bool) ([]store.Hit, error) {
	return nil, store.ErrUnsupported
}

func (s *Store) Categories(int) ([]store.Category, error) { return nil, store.ErrUnsupported }

func (s *Store) Product(id string) (*store.Product, error) {
	p, ok := s.Products[id]
	if !ok {
		return nil, errors.New("product page did not load")
	}
	c := *p
	return &c, nil
}

func (s *Store) LoggedIn() bool { return true }

func (s *Store) CartGet() (*store.Cart, error) {
	if s.CartErr != nil {
		return nil, s.CartErr
	}
	c := &store.Cart{Lines: append([]store.CartLine(nil), s.Lines...), Currency: s.Currency, Count: len(s.Lines)}
	for _, l := range s.Lines {
		c.Total += l.Price * l.Qty
	}
	return c, nil
}

func (s *Store) CartAdd(id string, qty float64) (*store.Cart, error) {
	s.Writes = append(s.Writes, "add "+id)
	return s.write(id, qty, true)
}

func (s *Store) CartSet(id string, qty float64) (*store.Cart, error) {
	s.Writes = append(s.Writes, "set "+id)
	return s.write(id, qty, false)
}

func (s *Store) CartClear() (*store.Cart, error) {
	s.Writes = append(s.Writes, "clear")
	if s.WriteErr != nil && !s.WriteLands {
		return nil, s.WriteErr
	}
	s.Lines = nil
	return s.CartGet()
}

func (s *Store) write(id string, qty float64, add bool) (*store.Cart, error) {
	if s.CartErrAfterWrite != nil {
		s.CartErr = s.CartErrAfterWrite
	}
	if s.WriteErr != nil && !s.WriteLands {
		return nil, s.WriteErr
	}
	qty += s.WriteSkew
	i := -1
	for j, l := range s.Lines {
		if l.Is(id) {
			i = j
		}
	}
	if i < 0 {
		var price float64
		name := id
		if p, ok := s.Products[id]; ok {
			price, name = p.Price, p.Name
		}
		if s.CartPrice != 0 {
			price = s.CartPrice
		}
		line := store.CartLine{ID: id, Name: name, Price: price}
		if cid, ok := s.CartIDs[id]; ok {
			line.ID, line.Aliases = cid, []string{id}
			if s.DropAliases {
				line.Aliases = nil
			}
		}
		s.Lines = append(s.Lines, line)
		i = len(s.Lines) - 1
	}
	if s.WriteCurrency != "" {
		s.Currency = s.WriteCurrency
	}
	if s.SideEffect {
		for j := range s.Lines {
			if j != i {
				s.Lines[j].Qty++
				break
			}
		}
	}
	if s.RekeyTo != "" {
		s.Lines[i].ID = s.RekeyTo
	}
	if add {
		s.Lines[i].Qty += qty
	} else {
		s.Lines[i].Qty = qty
	}
	if s.Lines[i].Qty == 0 {
		s.Lines = append(s.Lines[:i], s.Lines[i+1:]...)
	}
	if s.WriteErr != nil {
		return nil, s.WriteErr
	}
	return s.CartGet()
}
