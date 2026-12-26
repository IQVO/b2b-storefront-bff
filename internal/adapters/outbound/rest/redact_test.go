package rest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// The upstream receives the query; neither the client span nor a transport
// error carries it.
func TestClientKeepsQueryStringsOutOfSpansAndErrors(t *testing.T) {
	rec := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(rec)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	const email = "buyer@example.com"
	var got string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query().Get("email")
		w.WriteHeader(http.StatusOK)
	}))
	bases := map[composition.Service]string{}
	for _, s := range composition.Services() {
		bases[s] = upstream.URL
	}
	c, err := New(bases)
	if err != nil {
		t.Fatal(err)
	}
	call := composition.Call{Service: composition.CustomerOrdering, Method: http.MethodGet, Path: "/shoppers", Query: url.Values{"email": {email}}}

	if _, err := c.Do(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	if got != email {
		t.Fatalf("upstream got email %q, want %q", got, email)
	}
	upstream.Close()
	_, err = c.Do(context.Background(), call)
	if err == nil {
		t.Fatal("want a transport error from the closed upstream")
	}
	if strings.Contains(err.Error(), "buyer") {
		t.Errorf("error quotes the query: %v", err)
	}

	spans := rec.Ended()
	if len(spans) != 2 {
		t.Fatalf("spans = %d, want 2", len(spans))
	}
	for _, s := range spans {
		dump := s.Name() + s.Status().Description + fmt.Sprint(s.Events())
		for _, kv := range s.Attributes() {
			dump += " " + kv.Value.String()
		}
		if strings.Contains(dump, "buyer") {
			t.Errorf("span carries the query: %s", dump)
		}
	}
}
