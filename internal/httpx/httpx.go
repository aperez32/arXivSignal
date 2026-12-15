// Package httpx is the HTTP client every source uses: retries with jittered exponential
// backoff, Retry-After support, and per-host politeness (a minimum gap between requests, and
// optionally one request at a time, as arXiv's terms require).
package httpx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

// Statuses worth another try.
var retryStatus = map[int]bool{408: true, 425: true, 429: true, 500: true, 502: true, 503: true, 504: true}

// HostPolicy limits how hard one host is hit.
type HostPolicy struct {
	MinInterval time.Duration // minimum gap between the starts of two requests
	Serial      bool          // hold the host for the whole request (one connection at a time)
}

type Client struct {
	HTTP          *http.Client
	UserAgent     string
	Attempts      int           // total tries, including the first
	BaseDelay     time.Duration // retry n waits ~BaseDelay * 2^n, jittered
	MaxDelay      time.Duration
	MaxRetryAfter time.Duration

	mu    sync.Mutex
	hosts map[string]*host

	// sleep waits for d or until ctx ends; tests replace it.
	sleep func(ctx context.Context, d time.Duration) error
	now   func() time.Time
}

type host struct {
	policy HostPolicy
	gate   chan struct{} // 1-slot semaphore: serializes reservations (and whole requests if Serial)
	last   time.Time
}

func New(userAgent string) *Client {
	return &Client{
		HTTP:          &http.Client{Timeout: 60 * time.Second},
		UserAgent:     userAgent,
		Attempts:      4,
		BaseDelay:     2 * time.Second,
		MaxDelay:      30 * time.Second,
		MaxRetryAfter: 60 * time.Second,
		hosts:         map[string]*host{},
		sleep:         sleepCtx,
		now:           time.Now,
	}
}

// SetHostPolicy applies a politeness policy to every request to hostname.
func (c *Client) SetHostPolicy(hostname string, p HostPolicy) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hosts[hostname] = &host{policy: p, gate: make(chan struct{}, 1)}
}

// HTTPError is a non-2xx response after retries ran out (or one not worth retrying).
type HTTPError struct {
	Status int
	URL    string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("HTTP %d from %s", e.Status, e.URL) }

// Get fetches url and returns the whole body. For large downloads use Open.
func (c *Client) Get(ctx context.Context, rawURL string, header http.Header) ([]byte, error) {
	resp, err := c.Open(ctx, rawURL, header)
	if err != nil {
		return nil, err
	}
	defer resp.Close()
	return io.ReadAll(resp)
}

// Open performs a GET with retries and returns the body for streaming. Retries cover failures
// before a 2xx arrives; once the body is handed over, a broken read is the caller's to handle.
// The caller must Close it, which also releases a Serial host.
func (c *Client) Open(ctx context.Context, rawURL string, header http.Header) (io.ReadCloser, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for attempt := range c.Attempts {
		release, err := c.acquire(ctx, u.Hostname())
		if err != nil {
			return nil, err
		}
		resp, err := c.do(ctx, rawURL, header)
		if err == nil && resp.StatusCode/100 == 2 {
			return &body{ReadCloser: resp.Body, release: release}, nil
		}

		var wait time.Duration
		retryable := false
		switch {
		case err != nil:
			lastErr = err
			retryable = transient(err)
		default:
			lastErr = &HTTPError{Status: resp.StatusCode, URL: rawURL}
			retryable = retryStatus[resp.StatusCode]
			wait = c.retryAfter(resp.Header.Get("Retry-After"))
			resp.Body.Close() // free the connection before waiting
		}
		release()
		if !retryable || attempt == c.Attempts-1 {
			break
		}
		if wait == 0 {
			wait = c.backoff(attempt)
		}
		if err := c.sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
	return nil, lastErr
}

func (c *Client) do(ctx context.Context, rawURL string, header http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if c.UserAgent != "" && req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	return c.HTTP.Do(req)
}

// acquire waits until the host's policy allows a new request. The returned func releases the
// host; for non-serial hosts it is a no-op because the gate is released right after reserving.
func (c *Client) acquire(ctx context.Context, hostname string) (release func(), err error) {
	c.mu.Lock()
	h := c.hosts[hostname]
	c.mu.Unlock()
	if h == nil {
		return func() {}, nil
	}
	select {
	case h.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if gap := h.policy.MinInterval - c.now().Sub(h.last); !h.last.IsZero() && gap > 0 {
		if err := c.sleep(ctx, gap); err != nil {
			<-h.gate
			return nil, err
		}
	}
	h.last = c.now()
	if !h.policy.Serial {
		<-h.gate
		return func() {}, nil
	}
	var once sync.Once
	return func() { once.Do(func() { <-h.gate }) }, nil
}

// backoff: between half and all of BaseDelay*2^attempt, capped. The jitter keeps workers that
// failed together from retrying in lockstep.
func (c *Client) backoff(attempt int) time.Duration {
	ceiling := min(c.MaxDelay, c.BaseDelay<<attempt)
	return ceiling/2 + rand.N(ceiling/2+1)
}

// retryAfter reads the seconds or HTTP-date form of Retry-After, capped; 0 if absent or invalid.
func (c *Client) retryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	var d time.Duration
	if s, err := strconv.Atoi(v); err == nil {
		d = time.Duration(s) * time.Second
	} else if t, err := http.ParseTime(v); err == nil {
		d = t.Sub(c.now())
	} else {
		return 0
	}
	return min(max(d, time.Second), c.MaxRetryAfter)
}

func transient(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) && !isTimeout(err) {
		return false
	}
	var ne net.Error
	return errors.As(err, &ne) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
}

func isTimeout(err error) bool {
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// Describe gives a short, groupable label for an error, e.g. "HTTP 404" or "timeout".
func Describe(err error) string {
	var he *HTTPError
	switch {
	case errors.As(err, &he):
		return fmt.Sprintf("HTTP %d", he.Status)
	case isTimeout(err):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	default:
		for {
			inner := errors.Unwrap(err)
			if inner == nil {
				return fmt.Sprintf("%T", err)
			}
			err = inner
		}
	}
}

type body struct {
	io.ReadCloser
	release func()
}

func (b *body) Close() error {
	err := b.ReadCloser.Close()
	b.release()
	return err
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
