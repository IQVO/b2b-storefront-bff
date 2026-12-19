package rest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// pbtRT is the wire: it keeps the request it was given and answers with a scripted response or error.
type pbtRT struct {
	got    *http.Request
	body   []byte
	status int
	hdr    http.Header
	answer []byte
	fail   error
}

func (rt *pbtRT) RoundTrip(r *http.Request) (*http.Response, error) {
	rt.got = r
	rt.body = nil
	if r.Body != nil {
		rt.body, _ = io.ReadAll(r.Body)
	}
	if rt.fail != nil {
		return nil, rt.fail
	}
	return &http.Response{StatusCode: rt.status, Header: rt.hdr, Body: io.NopCloser(bytes.NewReader(rt.answer))}, nil
}

// pbtClient is a Client over the given base URL whose transport is rt.
func pbtClient(t interface{ Fatalf(string, ...any) }, base string, rt http.RoundTripper) *Client {
	c, err := New(bases(base))
	if err != nil {
		t.Fatalf("New(%q): %v", base, err)
	}
	c.http = &http.Client{Transport: rt, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c
}

func pbtSegment() *rapid.Generator[string] {
	return rapid.StringMatching(`[A-Za-z0-9][A-Za-z0-9._-]{0,12}`)
}

// TestDoMapsACallToItsRequestProp: the outbound request goes to the call's service base (scheme and host as
// configured, the base path joined with the call path once), with the call's method, the whole query, the body and
// the page-derived Idempotency-Key; Content-Type only with a body, the Idempotency-Key only when there is one.
func TestDoMapsACallToItsRequestProp(t *testing.T) { rapid.Check(t, checkDoMapsACallToItsRequestProp) }

func checkDoMapsACallToItsRequestProp(t *rapid.T) {
	basePath := rapid.StringMatching(`(/[a-z0-9]{1,6}){0,2}/{0,3}`).Draw(t, "basePath")
	segs := rapid.SliceOfN(pbtSegment(), 1, 4).Draw(t, "segments")
	call := composition.Call{
		Service:        rapid.SampledFrom(composition.Services()).Draw(t, "service"),
		Method:         rapid.SampledFrom([]string{"GET", "POST", "PUT", "DELETE", "PATCH"}).Draw(t, "method"),
		Path:           "/" + strings.Join(segs, "/"),
		Body:           rapid.SliceOfN(rapid.Byte(), 0, 40).Draw(t, "body"),
		IdempotencyKey: rapid.OneOf(rapid.Just(""), rapid.StringMatching(`[!-~]{1,40}`)).Draw(t, "key"),
	}
	if rapid.Bool().Draw(t, "hasQuery") {
		call.Query = rapid.MapOfN(rapid.String(), rapid.SliceOfN(rapid.String(), 1, 3), 1, 4).Draw(t, "query")
	}
	rt := &pbtRT{status: 200, hdr: http.Header{}}
	type ctxKey struct{}
	ctx := context.WithValue(context.Background(), ctxKey{}, "marker")
	if _, err := pbtClient(t, "http://up.example:8080"+basePath, rt).Do(ctx, call); err != nil {
		t.Fatalf("Do(%+v): %v", call, err)
	}
	pbtCheckRequestTarget(t, rt.got, call, basePath)
	pbtCheckRequestPayload(t, rt, call)
	if rt.got.Context().Value(ctxKey{}) != "marker" {
		t.Fatalf("the caller's context (budget, trace) was dropped")
	}
}

func pbtCheckRequestTarget(t *rapid.T, got *http.Request, call composition.Call, basePath string) {
	if got.Method != call.Method || got.URL.Scheme != "http" || got.URL.Host != "up.example:8080" {
		t.Fatalf("request %s %s", got.Method, got.URL)
	}
	if want := strings.TrimRight(basePath, "/") + call.Path; got.URL.Path != want {
		t.Fatalf("path %q, want %q", got.URL.Path, want)
	}
	if len(call.Query) > 0 && !reflect.DeepEqual(got.URL.Query(), call.Query) {
		t.Fatalf("query %v, want %v", got.URL.Query(), call.Query)
	}
}

func pbtCheckRequestPayload(t *rapid.T, rt *pbtRT, call composition.Call) {
	if !bytes.Equal(rt.body, call.Body) {
		t.Fatalf("body %q, want %q", rt.body, call.Body)
	}
	h := rt.got.Header
	if h.Get("Accept") != "application/json, application/problem+json" {
		t.Fatalf("Accept = %q", h.Get("Accept"))
	}
	if ct := h.Get("Content-Type"); (ct == "application/json") != (len(call.Body) > 0) || (ct != "" && ct != "application/json") {
		t.Fatalf("Content-Type %q for a body of %d bytes", ct, len(call.Body))
	}
	if k := h.Get("Idempotency-Key"); k != call.IdempotencyKey {
		t.Fatalf("Idempotency-Key %q, want %q", k, call.IdempotencyKey)
	}
}

// TestDoRelaysTheAnswerProp: whatever the upstream answers, a Reply carries its status, content type and the exact
// body bytes; Replayed is true only for the header value "true"; a non-2xx answer is a Reply, not an error.
func TestDoRelaysTheAnswerProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		status := rapid.IntRange(100, 599).Draw(t, "status")
		body := rapid.SliceOfN(rapid.Byte(), 0, 200).Draw(t, "body")
		ct := rapid.SampledFrom([]string{"", "application/json", "application/problem+json", "text/html; charset=utf-8"}).Draw(t, "contentType")
		replayed := rapid.SampledFrom([]string{"", "true", "false", "TRUE", "True", " true", "1"}).Draw(t, "replayed")
		hdr := http.Header{}
		if ct != "" {
			hdr.Set("Content-Type", ct)
		}
		if replayed != "" {
			hdr["Idempotency-Replayed"] = []string{replayed}
		}
		c := pbtClient(t, "http://up.example", &pbtRT{status: status, hdr: hdr, answer: body})
		reply, err := c.Do(context.Background(), composition.Call{Service: composition.Pricing, Method: "GET", Path: "/x"})
		if err != nil {
			t.Fatalf("an answer with status %d is an error: %v", status, err)
		}
		if reply.Status != status || reply.ContentType != ct || !bytes.Equal(reply.Body, body) || reply.Replayed != (replayed == "true") {
			t.Fatalf("reply %+v for status %d ct %q replayed %q", reply, status, ct, replayed)
		}
	})
}

// TestDoCapsTheAnswerSizeProp: an answer of at most maxReplyBytes is relayed whole; one byte more is refused, never truncated.
func TestDoCapsTheAnswerSizeProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.SampledFrom([]int{0, 1, maxReplyBytes - 1, maxReplyBytes, maxReplyBytes + 1, maxReplyBytes + 4096}).Draw(t, "size")
		body := make([]byte, n)
		c := pbtClient(t, "http://up.example", &pbtRT{status: 200, hdr: http.Header{}, answer: body})
		reply, err := c.Do(context.Background(), composition.Call{Service: composition.Pricing, Method: "GET", Path: "/x"})
		if n <= maxReplyBytes {
			if err != nil || len(reply.Body) != n {
				t.Fatalf("answer of %d bytes: %d bytes back, %v", n, len(reply.Body), err)
			}
			return
		}
		if err == nil || reply.Body != nil {
			t.Fatalf("answer of %d bytes was relayed (%d bytes)", n, len(reply.Body))
		}
	})
}

// TestDoReportsFailuresWithoutAnAnswerProp: a transport error comes back as that error and an empty Reply; a call
// for a service the client has no base for is the allowlist refusal.
func TestDoReportsFailuresWithoutAnAnswerProp(t *testing.T) {
	boom := errors.New("connection refused")
	rapid.Check(t, func(t *rapid.T) {
		failure := rapid.SampledFrom([]error{boom, context.Canceled, context.DeadlineExceeded}).Draw(t, "failure")
		c := pbtClient(t, "http://up.example", &pbtRT{fail: failure})
		reply, err := c.Do(context.Background(), composition.Call{Service: composition.Pricing, Method: "GET", Path: "/x"})
		if !errors.Is(err, failure) || reply.Status != 0 || reply.Body != nil {
			t.Fatalf("err = %v, reply %+v", err, reply)
		}
		empty := &Client{bases: map[composition.Service]*url.URL{}, http: c.http}
		if _, err := empty.Do(context.Background(), composition.Call{Service: composition.Pricing, Method: "GET", Path: "/x"}); !errors.Is(err, composition.ErrRouteNotAllowed) {
			t.Fatalf("a service without a base: err = %v", err)
		}
	})
}

// FuzzDoKeepsTheConfiguredHost: whatever path, query and body a call carries, the request Do builds never leaves the
// configured upstream host and never panics; the answer's status and body come back as the upstream sent them.
func FuzzDoKeepsTheConfiguredHost(f *testing.F) {
	f.Add("/carts/c-1", "k", "v", []byte(`{}`), 200, []byte(`{"ok":true}`))
	f.Add("//evil.example/x", "a b", "?#&=", []byte(nil), 409, []byte(`x`))
	f.Add("/a/../b", "", "", []byte(nil), 500, []byte(nil))
	f.Add("@evil.example", "", "", []byte(nil), 204, []byte(nil))
	f.Add(":80/x", "k", "v", []byte(nil), 200, []byte(nil))
	f.Add("/x\r\nHost: evil", "k", "v", []byte(nil), 200, []byte(nil))
	f.Fuzz(func(t *testing.T, p, qk, qv string, body []byte, status int, answer []byte) {
		if status < 200 || status > 599 {
			t.Skip()
		}
		rt := &pbtRT{status: status, hdr: http.Header{}, answer: answer}
		c := pbtClient(t, "http://up.example:8080/base/", rt)
		reply, err := c.Do(context.Background(), composition.Call{
			Service: composition.ShoppingCart, Method: "POST", Path: p, Query: url.Values{qk: {qv}}, Body: body, IdempotencyKey: "k",
		})
		if err != nil {
			return // a path the URL parser refuses (control characters) is an error, never a request
		}
		if rt.got.URL.Host != "up.example:8080" || rt.got.URL.Scheme != "http" || rt.got.URL.User != nil || !strings.HasPrefix(rt.got.URL.Path, "/base") {
			t.Fatalf("call path %q escaped the base: %s", p, rt.got.URL)
		}
		if reply.Status != status || !bytes.Equal(reply.Body, answer) {
			t.Fatalf("reply %+v does not match the upstream's %d %q", reply, status, answer)
		}
	})
}

// pbtInner is the wire under the breaker: it answers a scripted outcome and counts the requests it really saw.
type pbtInner struct {
	outcome string // ok, clientError, serverError, transport, canceled
	calls   int
	err     error
}

func (in *pbtInner) RoundTrip(*http.Request) (*http.Response, error) {
	in.calls++
	switch in.outcome {
	case "ok":
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	case "clientError":
		return &http.Response{StatusCode: 422, Body: http.NoBody}, nil
	case "serverError":
		return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
	case "canceled":
		return nil, context.Canceled
	}
	return nil, in.err
}

// pbtHostModel is the reference of one host's circuit: closed counting consecutive failures, or open since a time.
type pbtHostModel struct {
	open     bool
	failures int
	openedAt time.Time
}

// pbtBreaker drives the breaker transport and its reference model through the same random sequence of requests
// and clock steps.
type pbtBreaker struct {
	bt        *breakerTransport
	inner     *pbtInner
	now       time.Time
	threshold int
	cooldown  time.Duration
	model     map[string]*pbtHostModel
}

func (h *pbtBreaker) request(t *rapid.T) {
	host := rapid.SampledFrom([]string{"a.example", "b.example"}).Draw(t, "host")
	h.inner.outcome = rapid.SampledFrom([]string{"ok", "clientError", "serverError", "transport", "canceled"}).Draw(t, "outcome")
	h.inner.calls = 0
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+host+"/x", http.NoBody)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp, err := h.bt.RoundTrip(req)
	if err == nil {
		_ = resp.Body.Close()
	}

	refused := h.step(host)

	if refused {
		if !errors.Is(err, ErrCircuitOpen) || h.inner.calls != 0 {
			t.Fatalf("an open circuit must refuse at once: err = %v, inner calls %d", err, h.inner.calls)
		}
		return
	}
	if errors.Is(err, ErrCircuitOpen) || h.inner.calls != 1 {
		t.Fatalf("request refused or repeated although the circuit allows it: err = %v, inner calls %d", err, h.inner.calls)
	}
}

// step advances the reference model by the request just made and reports whether its circuit refused it.
func (h *pbtBreaker) step(host string) (refused bool) {
	m := h.model[host]
	if m == nil {
		m = &pbtHostModel{}
		h.model[host] = m
	}
	failure := h.inner.outcome == "serverError" || h.inner.outcome == "transport"
	success := h.inner.outcome == "ok" || h.inner.outcome == "clientError"
	refused = m.open && h.now.Sub(m.openedAt) < h.cooldown
	switch {
	case refused:
	case m.open: // the probe after the cooldown decides alone
		switch {
		case success:
			m.open, m.failures = false, 0
		case failure:
			m.openedAt = h.now
		}
	case failure:
		if m.failures++; m.failures >= h.threshold {
			m.open, m.openedAt = true, h.now
		}
	case success:
		m.failures = 0
	}
	return refused
}

func (h *pbtBreaker) advance(t *rapid.T) {
	step := rapid.OneOf(
		rapid.Int64Range(0, 2*int64(h.cooldown/time.Millisecond)),
		rapid.SampledFrom([]int64{0, int64(h.cooldown/time.Millisecond) - 1, int64(h.cooldown / time.Millisecond), int64(h.cooldown/time.Millisecond) + 1}),
	).Draw(t, "ms")
	h.now = h.now.Add(time.Duration(step) * time.Millisecond)
}

// check compares what the transport remembers per host with the model: closed counts the same failures, open has
// the same opening time, nothing is left half-open between requests.
func (h *pbtBreaker) check(t *rapid.T) {
	for host, m := range h.model {
		b := h.bt.perHost[host]
		if b == nil {
			t.Fatalf("no breaker for %s", host)
		}
		switch {
		case m.open && (b.state != breakerOpen || !b.openedAt.Equal(m.openedAt)):
			t.Fatalf("%s: model open since %v, breaker state %d since %v", host, m.openedAt, b.state, b.openedAt)
		case !m.open && (b.state != breakerClosed || b.failures != m.failures):
			t.Fatalf("%s: model closed with %d failures, breaker state %d with %d", host, m.failures, b.state, b.failures)
		}
	}
}

// TestBreakerTransportFollowsItsStateMachineProp: against a reference model, a random interleaving of requests (to two
// hosts, with success, client error, server error, transport failure and abandoned outcomes) and clock steps always
// agrees on which requests are refused, how many reach the wire, and what each host's circuit remembers: a
// threshold of consecutive failures opens it, a client error counts as success, an abandoned request neither trips
// nor heals, after the cooldown one probe decides, hosts are independent.
func TestBreakerTransportFollowsItsStateMachineProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		h := &pbtBreaker{
			inner:     &pbtInner{err: errors.New("connection refused")},
			now:       time.Unix(1000, 0),
			threshold: rapid.IntRange(1, 6).Draw(t, "threshold"),
			cooldown:  time.Duration(rapid.IntRange(1, 5).Draw(t, "cooldownSeconds")) * time.Second,
			model:     map[string]*pbtHostModel{},
		}
		h.bt = &breakerTransport{inner: h.inner, threshold: h.threshold, cooldown: h.cooldown, now: func() time.Time { return h.now }, perHost: map[string]*hostBreaker{}}
		t.Repeat(map[string]func(*rapid.T){
			"request": h.request,
			"advance": h.advance,
			"":        h.check,
		})
	})
}
