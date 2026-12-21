package eroski

import (
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jgalea/grocery-cli/internal/store"
)

// brokenBody yields prefix and then fails, like a connection cut mid-body.
type brokenBody struct{ r io.Reader }

func (b *brokenBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	if err == io.EOF {
		return n, errors.New("connection reset")
	}
	return n, err
}
func (b *brokenBody) Close() error { return nil }

// scriptedTransport answers each request with the next response and counts
// requests. It never touches the network.
type scriptedTransport struct {
	mu        sync.Mutex
	responses []*http.Response
	requests  int
}

func (s *scriptedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	if len(s.responses) == 0 {
		return nil, errors.New("unexpected request " + r.URL.String())
	}
	resp := s.responses[0]
	s.responses = s.responses[1:]
	resp.Request = r
	return resp, nil
}

func (s *scriptedTransport) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

func respond(status int, body io.ReadCloser) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: body}
}

func broken(s string) io.ReadCloser { return &brokenBody{strings.NewReader(s)} }

func instantGate() *gate {
	return &gate{now: time.Now, sleep: func(time.Duration) {}}
}

func TestFetchClassifiesBeforeReadingBody(t *testing.T) {
	captcha := fixture(t, "captcha.html")
	cases := []struct {
		name    string
		resp    *http.Response
		blocked bool
	}{
		{"403 with broken body", respond(403, broken("")), true},
		{"429 with broken body", respond(429, broken("partial")), true},
		{"captcha cut mid-body", respond(200, broken(captcha)), true},
		{"captcha with 500", respond(500, io.NopCloser(strings.NewReader(captcha))), true},
		{"captcha with 404", respond(404, io.NopCloser(strings.NewReader(captcha))), true},
		{"200 with broken body", respond(200, broken("<html>")), false},
		{"500 with broken body", respond(500, broken("oops")), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := &scriptedTransport{responses: []*http.Response{tc.resp}}
			g := instantGate()
			c := newClient("eroski", &http.Client{Transport: tr}, g)
			hits, err := c.Search("vinagre", 0, false)
			if err == nil || hits != nil {
				t.Fatalf("hits=%v err=%v, want an error and no hits", hits, err)
			}
			if got := errors.Is(err, store.ErrBlocked); got != tc.blocked {
				t.Fatalf("err = %v, blocked=%v want %v", err, got, tc.blocked)
			}
			// After a block, the next search fails without a request; after
			// any other error it is free to try again.
			_, err = c.Search("leche", 0, false)
			if tc.blocked {
				if !errors.Is(err, store.ErrBlocked) || tr.count() != 1 {
					t.Fatalf("after block: err=%v requests=%d, want ErrBlocked and 1 request", err, tr.count())
				}
			} else if tr.count() != 2 {
				t.Fatalf("after ordinary error: %d requests, want 2", tr.count())
			}
		})
	}
}

// TestBlockDuringWaitStopsTheWaiter holds one search in its rate-limit sleep,
// records a block meanwhile, and checks the block lands at once and the waiter
// then fails without sending its request.
func TestBlockDuringWaitStopsTheWaiter(t *testing.T) {
	inSleep := make(chan struct{})
	release := make(chan struct{})
	g := &gate{now: time.Now, sleep: func(time.Duration) {
		close(inSleep)
		<-release
	}}
	g.admitted = time.Now() // a request just went out: the search must sleep
	tr := &scriptedTransport{}
	c := newClient("eroski", &http.Client{Transport: tr}, g)

	done := make(chan error, 1)
	go func() {
		_, err := c.Search("vinagre", 0, false)
		done <- err
	}()
	select {
	case <-inSleep:
	case err := <-done:
		t.Fatalf("search did not wait for its slot: %v", err)
	case <-time.After(2 * time.Second):
		t.Fatal("search never reached its rate-limit sleep")
	}

	recorded := make(chan struct{})
	go func() {
		g.block(errors.New("403 from another search"))
		close(recorded)
	}()
	select {
	case <-recorded:
	case <-time.After(2 * time.Second):
		t.Fatal("recording the block waited on a sleeping request")
	}

	close(release)
	if err := <-done; !errors.Is(err, store.ErrBlocked) {
		t.Fatalf("waiter err = %v, want ErrBlocked", err)
	}
	if tr.count() != 0 {
		t.Fatalf("waiter sent %d requests after the block", tr.count())
	}
}

// fakeClock advances only when the gate sleeps. Each sleep can wake late by
// the next value in lateness, as a loaded machine would.
type fakeClock struct {
	mu       sync.Mutex
	t        time.Time
	lateness []time.Duration
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) sleep(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.lateness) > 0 {
		d += c.lateness[0]
		c.lateness = c.lateness[1:]
	}
	c.t = c.t.Add(d)
}

// stampTransport records the fake time at which each request goes out.
type stampTransport struct {
	mu    sync.Mutex
	clock *fakeClock
	body  string
	sent  []time.Time
}

func (s *stampTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.sent = append(s.sent, s.clock.now())
	s.mu.Unlock()
	resp := respond(200, io.NopCloser(strings.NewReader(s.body)))
	resp.Request = r
	return resp, nil
}

func (s *stampTransport) assertGaps(t *testing.T, want int) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.sent) != want {
		t.Fatalf("sent %d requests, want %d", len(s.sent), want)
	}
	sorted := append([]time.Time(nil), s.sent...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Before(sorted[j]) })
	for i := 1; i < len(sorted); i++ {
		if gap := sorted[i].Sub(sorted[i-1]); gap < minGap {
			t.Fatalf("requests %d and %d went out %v apart, want at least %v (times %v)", i-1, i, gap, minGap, sorted)
		}
	}
}

func searchWith(t *testing.T, clock *fakeClock, tr *stampTransport) *Client {
	t.Helper()
	tr.clock = clock
	tr.body = fixture(t, "search_page0.html")
	return newClient("eroski", &http.Client{Transport: tr}, &gate{now: clock.now, sleep: clock.sleep})
}

// TestGapCountsFromAdmissionWhenSleepWakesLate makes the first wait wake half
// a second late and the second on time. The third request must still go out a
// full second after the second one, not on a schedule fixed in advance.
func TestGapCountsFromAdmissionWhenSleepWakesLate(t *testing.T) {
	clock := &fakeClock{t: time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), lateness: []time.Duration{500 * time.Millisecond}}
	tr := &stampTransport{}
	c := searchWith(t, clock, tr)
	for range 3 {
		if _, err := c.Search("vinagre", 0, false); err != nil {
			t.Fatal(err)
		}
	}
	tr.assertGaps(t, 3)
}

// TestConcurrentSearchesKeepTheGap runs searches in parallel on the real
// clock. A request leaves a few microseconds after its admission, hence the
// small allowance.
func TestConcurrentSearchesKeepTheGap(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	const n = 3
	var mu sync.Mutex
	var sent []time.Time
	tr := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		sent = append(sent, time.Now())
		mu.Unlock()
		resp := respond(200, io.NopCloser(strings.NewReader(page0)))
		resp.Request = r
		return resp, nil
	})
	c := newClient("eroski", &http.Client{Transport: tr}, &gate{now: time.Now, sleep: time.Sleep})
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := c.Search("vinagre", 0, false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if len(sent) != n {
		t.Fatalf("sent %d requests, want %d", len(sent), n)
	}
	sort.Slice(sent, func(i, j int) bool { return sent[i].Before(sent[j]) })
	for i := 1; i < n; i++ {
		if gap := sent[i].Sub(sent[i-1]); gap < minGap-20*time.Millisecond {
			t.Fatalf("requests %d and %d went out %v apart", i-1, i, gap)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
