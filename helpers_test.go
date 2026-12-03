package mapbox_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// roundTripFunc adapts a function to [http.RoundTripper]. Tests pass it to
// [mapbox.WithTransport] to answer requests without a server.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// respond returns a transport that answers every request with status and body.
func respond(status int, body string) http.RoundTripper {
	return roundTripFunc(func(*http.Request) (*http.Response, error) {
		return newResponse(status, body), nil
	})
}

// recordRequest returns a transport that stores each request in *got and
// answers it with a 200 response with body. Read the request body afterwards
// with readBody.
func recordRequest(got **http.Request, body string) http.RoundTripper {
	return roundTripFunc(func(req *http.Request) (*http.Response, error) {
		*got = req
		return newResponse(http.StatusOK, body), nil
	})
}

// checkValidation checks that a request was rejected (error, nothing sent) if
// wantErr, and accepted (no error, sent) otherwise.
func checkValidation(t *testing.T, err error, sent, wantErr bool) {
	t.Helper()
	if (err != nil) != wantErr {
		t.Errorf("err = %v, wantErr %v", err, wantErr)
	}
	if sent == wantErr {
		t.Errorf("request sent = %v, want %v", sent, !wantErr)
	}
}

// newResponse returns a response with status and body, set up like one
// net/http receives from a server.
func newResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

// readBody reads and closes the request body.
func readBody(t *testing.T, req *http.Request) string {
	t.Helper()
	b, err := io.ReadAll(req.Body)
	if err != nil {
		t.Errorf("read request body: %v", err)
	}
	_ = req.Body.Close()
	return string(b)
}

// jsonForTest returns v encoded as indented JSON.
func jsonForTest(t *testing.T, v any) string {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(b)
}
