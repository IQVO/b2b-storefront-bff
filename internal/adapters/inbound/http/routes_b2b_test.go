package http

import (
	"net/http"
	"strings"
	"testing"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

const (
	quickOrderBody = `{"lines":[{"catalogItemId":"p1","quantity":12}]}`
	bulkQuoteBody  = `{"postalPrefix":"787","items":[{"catalogItemId":"p1","quantity":120}]}`
)

// A quick order is a keyed command: no Idempotency-Key is refused before any
// upstream call, exactly like the other cart writes.
func TestQuickOrderRequiresTheIdempotencyKey(t *testing.T) {
	g := newRig()
	rec := newRecorder()
	g.h.ServeHTTP(rec, g.reqWithKey("POST", "/quick-orders", quickOrderBody, ""))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "idempotency-key-required") || len(g.up.calls) != 0 {
		t.Fatalf("-> %d %s with %d upstream calls", rec.Code, rec.Body, len(g.up.calls))
	}
}

// With no cart in the cookie the quick order opens one and stores its id in
// the b2b_state cookie, then adds the lines to it.
func TestQuickOrderOpensACartAndSetsTheStateCookie(t *testing.T) {
	g := newRig()
	g.up.replies["POST /carts"] = reply(201, `{"cartId":"c-9"}`)
	g.up.replies["POST /carts/c-9/lines"] = reply(200, `{}`)
	rec := g.do("POST", "/quick-orders", quickOrderBody, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"cartId":"c-9"`) || !strings.Contains(rec.Body.String(), `"added":[{"catalogItemId":"p1","quantity":12}]`) {
		t.Fatalf("-> %d %s", rec.Code, rec.Body)
	}
	set := rec.Header().Get("Set-Cookie")
	if !strings.HasPrefix(set, composition.CookieName+"=") || !strings.Contains(set, "HttpOnly") || !strings.Contains(set, "Path="+BasePath) {
		t.Fatalf("Set-Cookie = %q", set)
	}
}

func TestQuickOrderIsRefusedBeforeAnyUpstreamCallWhenInvalid(t *testing.T) {
	g := newRig()
	for _, body := range []string{`{}`, `{"lines":[]}`, `{"lines":[{"catalogItemId":"p1","quantity":0}]}`} {
		rec := g.do("POST", "/quick-orders", body, "")
		if rec.Code != 422 || !strings.Contains(rec.Body.String(), "validation-failed") || len(g.up.calls) != 0 {
			t.Errorf("%s -> %d %s with %d upstream calls", body, rec.Code, rec.Body, len(g.up.calls))
		}
	}
}

// A bulk quote is a safe POST: it takes no Idempotency-Key, forwards none and
// is never a replay.
func TestBulkQuoteTakesNoIdempotencyKey(t *testing.T) {
	g := newRig()
	g.up.replies["POST /delivery-estimates"] = reply(200, `{"estimates":[]}`)
	for _, key := range []string{"", "page-key-1", "not visible \x01"} {
		rec := newRecorder()
		g.h.ServeHTTP(rec, g.reqWithKey("POST", "/bulk-quotes", bulkQuoteBody, key))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"units":120`) || !strings.Contains(rec.Body.String(), `"delivery":{"estimates":[]}`) {
			t.Fatalf("key %q -> %d %s", key, rec.Code, rec.Body)
		}
		if _, set := rec.Header()[replayedHeader]; set {
			t.Errorf("key %q: a quote is never a replay", key)
		}
		for _, c := range g.up.calls {
			if c.IdempotencyKey != "" {
				t.Errorf("key %q: upstream Idempotency-Key = %q, want none", key, c.IdempotencyKey)
			}
		}
		g.up.calls = nil
	}
	rec := g.do("POST", "/bulk-quotes", `{"postalPrefix":"787","items":[]}`, "")
	if rec.Code != 422 || len(g.up.calls) != 0 {
		t.Fatalf("invalid quote -> %d %s with %d upstream calls", rec.Code, rec.Body, len(g.up.calls))
	}
}
