package mapbox

import (
	"net/http"

	"golang.org/x/time/rate"
)

// rateLimiterTransport limits the requests per client.
type rateLimiterTransport struct {
	next        http.RoundTripper
	rateLimiter *rate.Limiter
}

func (tr *rateLimiterTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	err := tr.rateLimiter.Wait(req.Context())
	if err != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}

	resp, err := tr.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}

	return resp, nil
}
