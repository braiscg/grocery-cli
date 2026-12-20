package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jgalea/grocery-cli/internal/store"
)

// scriptedStore answers each Search with the next scripted result.
type scriptedStore struct {
	answers []error
	calls   []string
}

func (s *scriptedStore) Key() string { return "scripted" }
func (s *scriptedStore) Search(term string, limit int, eco bool) ([]store.Hit, error) {
	s.calls = append(s.calls, term)
	err := s.answers[len(s.calls)-1]
	if err != nil {
		return nil, err
	}
	return []store.Hit{{ID: "1", Name: term, Price: 1, Available: true}}, nil
}
func (s *scriptedStore) CategoryProducts(string, int, bool) ([]store.Hit, error) { return nil, nil }
func (s *scriptedStore) Product(string) (*store.Product, error)                  { return nil, nil }
func (s *scriptedStore) Categories(int) ([]store.Category, error)                { return nil, nil }

func TestSearchTermsStopsAtBlock(t *testing.T) {
	blocked := fmt.Errorf("eroski: %w", store.ErrBlocked)
	st := &scriptedStore{answers: []error{nil, blocked, nil}}
	got, err := searchTerms(st, []string{"leche", "huevos", "pan"}, 10, false)
	if !errors.Is(err, store.ErrBlocked) || got != nil {
		t.Fatalf("got %v, %v; want no results and ErrBlocked", got, err)
	}
	if len(st.calls) != 2 {
		t.Fatalf("searched %v after a block, want to stop at the blocked term", st.calls)
	}
}

func TestSearchTermsKeepsOtherErrorsVisible(t *testing.T) {
	markup := errors.New("eroski: result page markup not recognised")
	st := &scriptedStore{answers: []error{nil, markup, nil}}
	got, err := searchTerms(st, []string{"leche", "huevos", "pan"}, 10, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || !got[0].Found || got[1].Found || !errors.Is(got[1].Err, markup) || !got[2].Found {
		t.Fatalf("results = %+v", got)
	}
}
