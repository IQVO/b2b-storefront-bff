package rest

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The exported breaker is the client's: five consecutive 5xx open the circuit
// and the sixth request fails fast without reaching the server.
func TestNewBreakerTransportOpensAfterFiveFailures(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits++
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c := &http.Client{Transport: NewBreakerTransport(http.DefaultTransport)}
	for i := 0; i < breakerThreshold; i++ {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, http.NoBody)
		resp, err := c.Do(req)
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		_ = resp.Body.Close()
	}
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, http.NoBody)
	resp, err := c.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, ErrCircuitOpen) {
		t.Fatalf("err = %v, want the open circuit", err)
	}
	if hits != breakerThreshold {
		t.Fatalf("server hits = %d", hits)
	}
}
