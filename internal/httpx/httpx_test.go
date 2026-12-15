package httpx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeSleep records requested waits instead of sleeping.
type fakeSleep struct {
	mu    sync.Mutex
	waits []time.Duration
}

func (f *fakeSleep) sleep(_ context.Context, d time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.waits = append(f.waits, d)
	return nil
}

func newTestClient() (*Client, *fakeSleep) {
	c := New("arXivSignal-test")
	fs := &fakeSleep{}
	c.sleep = fs.sleep
	return c, fs
}

func TestRetriesTransientStatusThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "arXivSignal-test" {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c, fs := newTestClient()
	b, err := c.Get(context.Background(), srv.URL, nil)
	if err != nil || string(b) != "ok" {
		t.Fatalf("got %q, %v", b, err)
	}
	if calls.Load() != 3 || len(fs.waits) != 2 {
		t.Fatalf("calls=%d waits=%v", calls.Load(), fs.waits)
	}
	// Backoff is jittered between half and all of BaseDelay*2^n.
	for n, w := range fs.waits {
		ceiling := c.BaseDelay << n
		if w < ceiling/2 || w > ceiling {
			t.Errorf("wait %d = %v, want in [%v, %v]", n, w, ceiling/2, ceiling)
		}
	}
}

func TestHonoursRetryAfter(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	c, fs := newTestClient()
	if _, err := c.Get(context.Background(), srv.URL, nil); err != nil {
		t.Fatal(err)
	}
	if len(fs.waits) != 1 || fs.waits[0] != 7*time.Second {
		t.Fatalf("waits = %v, want [7s]", fs.waits)
	}
}

func TestDoesNotRetry404(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c, _ := newTestClient()
	_, err := c.Get(context.Background(), srv.URL, nil)
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 404 || calls.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}
	if Describe(err) != "HTTP 404" {
		t.Errorf("Describe = %q", Describe(err))
	}
}

func TestGivesUpAfterAttempts(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	c, fs := newTestClient()
	_, err := c.Get(context.Background(), srv.URL, nil)
	if Describe(err) != "HTTP 502" || int(calls.Load()) != c.Attempts || len(fs.waits) != c.Attempts-1 {
		t.Fatalf("err=%v calls=%d waits=%d", err, calls.Load(), len(fs.waits))
	}
}

func TestHostMinInterval(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)

	c, fs := newTestClient()
	now := time.Unix(1_000_000, 0)
	c.now = func() time.Time { return now } // the clock stands still, so every gap is the full interval
	c.SetHostPolicy(u.Hostname(), HostPolicy{MinInterval: 3 * time.Second, Serial: true})

	for range 3 {
		if _, err := c.Get(context.Background(), srv.URL, nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(fs.waits) != 2 || fs.waits[0] != 3*time.Second || fs.waits[1] != 3*time.Second {
		t.Fatalf("waits = %v, want two 3s gaps", fs.waits)
	}
}

func TestSerialHostAllowsOneRequestAtATime(t *testing.T) {
	var inFlight, peak atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := inFlight.Add(1)
		for {
			p := peak.Load()
			if n <= p || peak.CompareAndSwap(p, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		inFlight.Add(-1)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)

	c, _ := newTestClient()
	c.SetHostPolicy(u.Hostname(), HostPolicy{Serial: true})
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if _, err := c.Get(context.Background(), srv.URL, nil); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if peak.Load() != 1 {
		t.Fatalf("peak concurrency = %d, want 1", peak.Load())
	}
}
