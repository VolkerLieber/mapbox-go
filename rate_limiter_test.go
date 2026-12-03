package mapbox

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/time/rate"
)

// roundTripperFunc adapts a function to [http.RoundTripper]
type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func Test_RateLimiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var callCount atomic.Int32
		transport := roundTripperFunc(func(*http.Request) (*http.Response, error) {
			callCount.Add(1)
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})

		client := NewClient(WithTransport(transport), WithRateLimiter(rate.Every(time.Second), 1))

		start := time.Now()
		var wg sync.WaitGroup
		for range 4 {
			wg.Go(func() {
				for range 4 {
					req, err := http.NewRequest(http.MethodGet, "https://example.com", nil)
					if err != nil {
						t.Error(err)
						return
					}
					resp, err := client.do(req)
					if err != nil {
						t.Error(err)
						return
					}

					_ = resp.Body.Close()
				}
			})
		}
		wg.Wait()

		if got, want := callCount.Load(), int32(16); got != want {
			t.Errorf("calls = %d, want %d", got, want)
		}

		// Burst 1 at 1 req/s: the first request passes instantly, the other 15 wait 1s each.
		if got, want := time.Since(start), 15*time.Second; got != want {
			t.Errorf("elapsed = %v, want %v", got, want)
		}
	})
}

// closeTracker is a request body that records whether it was closed.
type closeTracker struct {
	io.Reader
	closed bool
}

func (c *closeTracker) Close() error {
	c.closed = true
	return nil
}

func Test_RateLimiter_WaitPastDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		transport := roundTripperFunc(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})
		client := NewClient(
			WithTransport(transport),
			WithRateLimiter(rate.Every(time.Second), 1),
			WithTimeout(500*time.Millisecond),
		)

		// The first request takes the only token.
		req, err := http.NewRequest(http.MethodGet, "https://example.com", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()

		// The next token is 1s away, past the 500ms timeout.
		body := &closeTracker{Reader: strings.NewReader("x")}
		req, err = http.NewRequest(http.MethodPost, "https://example.com", body)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		_, err = client.do(req)
		if err == nil {
			t.Fatal("expected error")
		}
		if elapsed := time.Since(start); elapsed != 0 {
			t.Errorf("failed after %v, want immediately", elapsed)
		}
		if want := "rate: Wait(n=1) would exceed context deadline"; !strings.Contains(err.Error(), want) {
			t.Errorf("err = %v, want it to contain %q", err, want)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			t.Error("errors.Is(err, context.DeadlineExceeded) = true, want false")
		}
		if IsRateLimited(err) {
			t.Error("IsRateLimited(err) = true, want false")
		}
		var urlErr *url.Error
		if !errors.As(err, &urlErr) {
			t.Fatalf("err = %T, want it to wrap *url.Error", err)
		}
		if urlErr.Timeout() {
			t.Error("(*url.Error).Timeout() = true, want false")
		}
		if calls != 1 {
			t.Errorf("transport calls = %d, want 1", calls)
		}
		if !body.closed {
			t.Error("request body not closed")
		}
	})
}

func Test_RateLimiter_RetriesNotLimited(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		transport := roundTripperFunc(func(*http.Request) (*http.Response, error) {
			calls++
			if calls < 3 {
				return &http.Response{StatusCode: http.StatusInternalServerError, Body: http.NoBody}, nil
			}
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		})
		client := NewClient(
			WithTransport(transport),
			WithRateLimiter(rate.Every(time.Second), 1),
			WithRetryCount(2),
			withRetrySleep(func(context.Context, time.Duration) bool { return true }),
		)

		req, err := http.NewRequest(http.MethodGet, "https://example.com", nil)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		resp, err := client.do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()

		if resp.StatusCode != http.StatusOK || calls != 3 {
			t.Errorf("status = %d after %d calls, want 200 after 3", resp.StatusCode, calls)
		}
		// Retries taking tokens would wait 1s each at 1 req/s.
		if elapsed := time.Since(start); elapsed != 0 {
			t.Errorf("elapsed = %v, want 0", elapsed)
		}
	})
}
