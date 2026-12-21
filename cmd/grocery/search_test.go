package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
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
// Eroski adapter and its process-wide gate, so the cases run one second
// apart. None of them blocks the gate; the 403 runs in its own process below.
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
		if code != 0 || r.Status != "found_on_first_page" || r.Hit == nil || r.Hit.ID != "900001" || r.Hit.Price != 1.95 ||
			r.Hit.URL != "https://supermercado.eroski.es:443/es/productdetail/900001-producto-ficticio/" {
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
	t.Run("an argument with two ids sends nothing", func(t *testing.T) {
		fake.answers = []fakeAnswer{ok}
		before := len(fake.terms)
		for _, arg := range []string{"900001 900002", "0900001 900001", "900001\t900002", " 900001", "900001\u00a0"} {
			for _, format := range []string{"--json", "--toon", "--exact-id"} {
				if code, out := runCLI(t, "--store", "eroski", "search", "--exact-id", format, arg); code != 1 || out != "" {
					t.Fatalf("%q %s: exit %d, stdout %q; want 1 and nothing", arg, format, code, out)
				}
			}
		}
		if got := fake.terms[before:]; len(got) != 0 {
			t.Fatalf("requests %v, want none", got)
		}
	})
	// The two links the review reproduced: a foreign host that copies the
	// product path, and a product path under a prefix or with a segment after
	// it. The analytics still say 900001, so the tile is inconsistent.
	for name, body := range map[string]string{
		"foreign host":     strings.Replace(page, "https://supermercado.eroski.es:443/es/productdetail/900001-", "https://evil.example/es/productdetail/900001-", 1),
		"prefixed path":    strings.Replace(page, "eroski.es:443/es/productdetail/900001-", "eroski.es:443/promo/es/productdetail/900001-", 1),
		"segment after it": strings.Replace(page, "/es/productdetail/900001-producto-ficticio/", "/es/productdetail/900001-producto-ficticio/reviews/", 1),
	} {
		t.Run("link "+name+" fails", func(t *testing.T) {
			if body == page {
				t.Fatal("fixture changed")
			}
			if code, out := call(t, fakeAnswer{status: 200, body: body}, "--exact-id", "--json", "900001"); code != 1 || out != "" {
				t.Fatalf("exit %d, stdout %q; want 1 and nothing", code, out)
			}
		})
	}
	// A rejected link never reaches any output: not the JSON, not the text,
	// not the error on stderr.
	t.Run("a rejected link stays out of every output", func(t *testing.T) {
		const marker = "MARCADOR-SINTETICO-7Q4Z"
		body := strings.Replace(page, "/es/productdetail/900001-producto-ficticio/", "/es/productdetail/900001-producto-ficticio/?leak="+marker, 1)
		if body == page {
			t.Fatal("fixture changed")
		}
		for _, format := range []string{"--json", "--toon", "--exact-id"} {
			fake.answers = []fakeAnswer{{status: 200, body: body}}
			before := len(fake.terms)
			code, out, errOut := runCLIBoth(t, "--store", "eroski", "search", "--exact-id", format, "900001")
			if code != 1 || out != "" || len(fake.terms)-before != 1 {
				t.Fatalf("%s: exit %d, stdout %q, %d requests; want 1, nothing, 1", format, code, out, len(fake.terms)-before)
			}
			if strings.Contains(out+errOut, marker) || strings.Contains(errOut, "leak") {
				t.Fatalf("%s: the rejected link leaked:\nstdout %q\nstderr %q", format, out, errOut)
			}
		}
	})
	t.Run("an escaped slug is not a product link", func(t *testing.T) {
		body := strings.Replace(page, "/es/productdetail/900001-producto-ficticio/", "/es/productdetail/900001-producto%20ficticio/", 1)
		if code, out := call(t, fakeAnswer{status: 200, body: body}, "--exact-id", "--json", "900001"); code != 1 || out != "" {
			t.Fatalf("exit %d, stdout %q; want 1 and nothing", code, out)
		}
	})
	t.Run("a tile twice fails in T3, before exact selection", func(t *testing.T) {
		i := strings.Index(page, `<div class="col border-0 product-item-lineal item-type-1">`)
		j := strings.Index(page, `</div></body>`)
		dup := strings.Replace(page[:j]+page[i:j]+page[j:], "(2)", "(4)", 1)
		if code, out := call(t, fakeAnswer{status: 200, body: dup}, "--exact-id", "--json", "900001"); code != 1 || out != "" {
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

// runCLIBoth runs the real entry point and returns its exit code, stdout and
// stderr.
func runCLIBoth(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	prev := os.Stderr
	os.Stderr = w
	code, out := runCLI(t, args...)
	os.Stderr = prev
	w.Close()
	errOut, _ := io.ReadAll(r)
	return code, out, string(errOut)
}

// blockedChild marks the child process of TestSearchExactIDBlocked.
const blockedChild = "GROCERY_TEST_EXACT_ID_403"

// A 403 is an error, never "unconfirmed", and blocks Eroski for the rest of
// the process, so a second search sends nothing. The block lives in the
// adapter's process-wide gate, so the case runs in a child process and leaves
// this test binary's gate untouched.
func TestSearchExactIDBlocked(t *testing.T) {
	if os.Getenv(blockedChild) == "1" {
		fake := &fakeEroski{answers: []fakeAnswer{{status: 403}}}
		http.DefaultTransport = fake
		for i := 0; i < 2; i++ {
			if code, out := runCLI(t, "--store", "eroski", "search", "--exact-id", "--json", "900001"); code != 1 || out != "" {
				t.Fatalf("call %d: exit %d, stdout %q; want 1 and nothing", i+1, code, out)
			}
		}
		if len(fake.terms) != 1 {
			t.Fatalf("requests %v, want exactly one and no retry", fake.terms)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSearchExactIDBlocked$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), blockedChild+"=1")
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "--- PASS: TestSearchExactIDBlocked") {
		t.Fatalf("child: %v\n%s", err, out)
	}
}
