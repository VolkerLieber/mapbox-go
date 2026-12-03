package mapbox

import (
	"net/http"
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
