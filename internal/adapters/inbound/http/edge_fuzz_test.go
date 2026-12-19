package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// edgeKeySpec is the documented Idempotency-Key shape (fleet REST guideline 2.7, pKeyInvalid's detail): 1..128
// visible ASCII characters. Written from the spec, not from composition.ValidClientKey.
func edgeKeySpec(k string) bool {
	if k == "" || len(k) > 128 {
		return false
	}
	for i := 0; i < len(k); i++ {
		if k[i] < '!' || k[i] > '~' {
			return false
		}
	}
	return true
}

// FuzzEdgeKeyAndCookie: any Idempotency-Key header, state cookie and body on any keyed route (every POST and
// PATCH of the edge) never panics the router; a body with a NUL is malformed-request ahead of the key guard; a missing key is idempotency-key-required and an off-shape one
// idempotency-key-invalid, both with no upstream call; a request that passes the guard reaches the upstream only
// with commands that carry a minted key; every problem is JSON; a cookie the BFF sets holds only valid ids and is
// a fixed point of its own decoding.
func FuzzEdgeKeyAndCookie(f *testing.F) {
	for i, r := range keyedRoutes {
		f.Add(uint8(i), "k-1", "c=c1&s=s1&k=k1", r.body)
	}
	f.Add(uint8(1), "", "", "")
	f.Add(uint8(2), "has space", "c=%zz", "{}")
	f.Add(uint8(3), strings.Repeat("k", 129), "c=a/b&s=..", "null")
	f.Add(uint8(9), "\x7f", "s=s1;k=k1", `{"email":"x"}`)
	f.Fuzz(func(t *testing.T, route uint8, key, cookie, body string) {
		r := keyedRoutes[int(route)%len(keyedRoutes)]
		g := newRig()
		req := httptest.NewRequest(r.method, r.target, strings.NewReader(body))
		if key != "" {
			req.Header.Set(idempotencyKeyHeader, key)
		}
		req.Header.Set("Cookie", composition.CookieName+"="+cookie)
		rec := httptest.NewRecorder()
		g.h.ServeHTTP(rec, req)
		switch {
		case len(body) > maxBodyBytes:
			edgeWantProblem(t, rec, g, http.StatusRequestEntityTooLarge, "/problems/payload-too-large")
		case strings.ContainsRune(body, 0) || strings.Contains(body, "%00") || strings.Contains(body, `\u0000`):
			// rejectNUL runs ahead of every route: a NUL in the body is a malformed request whatever the key
			edgeWantProblem(t, rec, g, http.StatusBadRequest, "/problems/malformed-request")
		case key == "":
			edgeWantProblem(t, rec, g, http.StatusBadRequest, "/problems/idempotency-key-required")
		case !edgeKeySpec(key):
			edgeWantProblem(t, rec, g, http.StatusBadRequest, "/problems/idempotency-key-invalid")
		default:
			edgeCheckPassed(t, rec, g)
		}
	})
}

func edgeWantProblem(t *testing.T, rec *httptest.ResponseRecorder, g *rig, status int, slug string) {
	t.Helper()
	var p struct {
		Type string `json:"type"`
	}
	if rec.Code != status || json.Unmarshal(rec.Body.Bytes(), &p) != nil || p.Type != slug {
		t.Fatalf("want %d %s, got %d %s", status, slug, rec.Code, rec.Body)
	}
	if len(g.up.calls) != 0 || rec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("a refused key reached the upstream (%d calls) or set the cookie", len(g.up.calls))
	}
}

func edgeCheckPassed(t *testing.T, rec *httptest.ResponseRecorder, g *rig) {
	t.Helper()
	for _, c := range g.up.calls {
		if c.Method != http.MethodGet && c.IdempotencyKey == "" {
			t.Fatalf("command %s %s reached the upstream without a minted key", c.Method, c.Path)
		}
	}
	if rec.Code >= 400 && !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("problem %d is not JSON: %q", rec.Code, rec.Body)
	}
	for _, ck := range rec.Result().Cookies() {
		if ck.Name != composition.CookieName {
			continue
		}
		st := composition.DecodeState(ck.Value)
		for _, id := range []string{st.CartID, st.ShopperID, st.CheckoutID} {
			if id != "" && !composition.ValidID(id) {
				t.Fatalf("cookie %q carries the invalid id %q", ck.Value, id)
			}
		}
		if st.Encode() != ck.Value {
			t.Fatalf("cookie %q is not its own encoding %q", ck.Value, st.Encode())
		}
	}
}
