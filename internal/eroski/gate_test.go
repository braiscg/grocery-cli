package eroski

import (
	"errors"
	"io"
	"net/http"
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
	g.next = time.Now().Add(time.Hour) // the next slot is far away: the search must sleep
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

// TestConcurrentSearchesKeepTheGap runs searches in parallel and checks each
// request got its own one-second slot.
func TestConcurrentSearchesKeepTheGap(t *testing.T) {
	page0 := fixture(t, "search_page0.html")
	var mu sync.Mutex
	clock := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	var slept time.Duration
	g := &gate{
		now: func() time.Time { mu.Lock(); defer mu.Unlock(); return clock },
		sleep: func(d time.Duration) {
			mu.Lock()
			defer mu.Unlock()
			slept += d
		},
	}
	const n = 4
	tr := &scriptedTransport{}
	for range n {
		tr.responses = append(tr.responses, respond(200, io.NopCloser(strings.NewReader(page0))))
	}
	c := newClient("eroski", &http.Client{Transport: tr}, g)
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
	// With the clock frozen, slots are 0s, 1s, 2s and 3s away: 6s in total.
	if slept != 6*time.Second || tr.count() != n {
		t.Fatalf("slept %v over %d requests, want 6s over %d", slept, tr.count(), n)
	}
}
