package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
)

// fakeEroski stands in for the default transport, which the Eroski adapter
// uses. It answers each request with the next canned response and records the
// search term. Nothing leaves the process.
type fakeEroski struct {
	mu      sync.Mutex
	answers []fakeAnswer
	terms   []string
}

type fakeAnswer struct {
	status int
	body   string
}

func (f *fakeEroski) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.terms = append(f.terms, r.URL.Host+" q="+r.URL.Query().Get("q"))
	a := fakeAnswer{status: http.StatusTeapot}
	if len(f.answers) > 0 {
		a, f.answers = f.answers[0], f.answers[1:]
	}
	return &http.Response{StatusCode: a.status, Body: io.NopCloser(strings.NewReader(a.body)), Header: http.Header{}, Request: r}, nil
}

// The whole path runs as a user would call it: entry point, registry, the
// Eroski adapter and its process-wide gate, so the cases run in order, one
// second apart, and the 403 comes last because it blocks Eroski for the rest
// of the test binary.
func TestSearchExactIDThroughTheCLI(t *testing.T) {
	b, err := os.ReadFile("../../internal/eroski/testdata/search_exact_id.html")
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	fake := &fakeEroski{}
	prev := http.DefaultTransport
	http.DefaultTransport = fake
	t.Cleanup(func() { http.DefaultTransport = prev })

	// call runs one search; the ID is the last argument and the only term sent.
	call := func(t *testing.T, a fakeAnswer, args ...string) (int, string) {
		t.Helper()
		fake.answers = []fakeAnswer{a}
		before := len(fake.terms)
		code, out := runCLI(t, append([]string{"--store", "eroski", "search"}, args...)...)
		if got := fake.terms[before:]; len(got) != 1 || got[0] != "supermercado.eroski.es q="+args[len(args)-1] {
			t.Fatalf("%v: requests %v, want exactly one search", args, got)
		}
		return code, out
	}
	decode := func(t *testing.T, out string) exactIDResult {
		t.Helper()
		var r exactIDResult
		if err := json.Unmarshal([]byte(out), &r); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return r
	}
	ok := fakeAnswer{status: 200, body: page}

	t.Run("plain search is unchanged", func(t *testing.T) {
		code, out := call(t, ok, "--limit", "1", "--json", "900001")
		var hits []map[string]any
		if err := json.Unmarshal([]byte(out), &hits); code != 0 || err != nil || len(hits) != 1 || hits[0]["id"] != "0900001" {
			t.Fatalf("exit %d, %v: %s", code, err, out)
		}
	})
	t.Run("exact id beats the other hit, before the limit", func(t *testing.T) {
		code, out := call(t, ok, "--exact-id", "--limit", "1", "--json", "900001")
		r := decode(t, out)
		if code != 0 || r.Status != "found_on_first_page" || r.Hit == nil || r.Hit.ID != "900001" || r.Hit.Price != 1.95 {
			t.Fatalf("exit %d: %s", code, out)
		}
	})
	t.Run("text output says what the price is", func(t *testing.T) {
		code, out := call(t, ok, "--exact-id", "0900001")
		if code != 0 || !strings.Contains(out, "[0900001] Producto ficticio B") || !strings.Contains(out, "not your zone") {
			t.Fatalf("exit %d: %s", code, out)
		}
	})
	t.Run("id not on the page is unconfirmed", func(t *testing.T) {
		code, out := call(t, ok, "--exact-id", "--json", "900002")
		if r := decode(t, out); code != 0 || r.Status != "unconfirmed_on_first_page" || r.Hit != nil {
			t.Fatalf("exit %d: %s", code, out)
		}
		code, out = call(t, ok, "--exact-id", "900002")
		if code != 0 || !strings.Contains(out, "unconfirmed") || !strings.Contains(out, "does not mean it is missing") {
			t.Fatalf("exit %d: %s", code, out)
		}
	})
	t.Run("a block is an error, not unconfirmed", func(t *testing.T) {
		code, out := call(t, fakeAnswer{status: 403}, "--exact-id", "--json", "900001")
		if code != 1 || out != "" {
			t.Fatalf("exit %d, stdout %q; want 1 and nothing", code, out)
		}
	})
}

// Misuse fails before the store is asked anything.
func TestSearchExactIDRejectsMisuse(t *testing.T) {
	noNetwork(t)
	spy := &spyStore{}
	useStore(t, spy)
	for _, args := range [][]string{
		{"search", "--exact-id"},
		{"search", "--exact-id", "900001", "900002"},
		{"search", "--exact-id", "900001 "},
		{"search", "--exact-id", "--eco", "900001"},
		{"search", "--exact-id", "--cheapest", "900001"},
		{"search", "--exact-id", "900001"}, // spyStore has no exact-ID support
	} {
		if code, out := runCLI(t, args...); code != 1 || out != "" {
			t.Errorf("%v: exit %d, stdout %q", args, code, out)
		}
	}
	for _, c := range spy.calls {
		if c == "Search" {
			t.Fatalf("misuse reached Search: %v", spy.calls)
		}
	}
}
