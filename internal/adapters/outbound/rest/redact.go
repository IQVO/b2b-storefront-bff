package rest

import (
	"context"
	"net/http"
)

// otelhttp records the request URL (url.full) on the client span, and a query
// string can carry personal data (the login lookup sends the shopper's e-mail
// upstream as ?email=). hideQuery sits outside otelhttp and takes the query off
// the request; restoreQuery sits inside it and puts it back on the wire.

type hiddenQueryKey struct{}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func hideQuery(next http.RoundTripper) http.RoundTripper {
	return roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.RawQuery == "" {
			return next.RoundTrip(req)
		}
		hidden := req.Clone(context.WithValue(req.Context(), hiddenQueryKey{}, req.URL.RawQuery))
		hidden.URL.RawQuery = ""
		return next.RoundTrip(hidden)
	})
}

func restoreQuery(next http.RoundTripper) http.RoundTripper {
	return roundTripFunc(func(req *http.Request) (*http.Response, error) {
		query, ok := req.Context().Value(hiddenQueryKey{}).(string)
		if !ok {
			return next.RoundTrip(req)
		}
		restored := req.Clone(req.Context())
		restored.URL.RawQuery = query
		return next.RoundTrip(restored)
	})
}
