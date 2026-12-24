package rest

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// The breaker transport's model-based test (wave 2; it replaces wave 1's TestBreakerTransportFollowsItsStateMachineProp,
// which had no nested requests, so it never saw a request refused while the probe was in flight nor a late outcome
// arriving after the circuit tripped, and no coverage twin).
//
// Model: per host an enum (closed / open / probing), a consecutive-failure counter and the instant it opened. The
// harness drives real requests through breakerTransport; the wire under it (bmWire) answers a scripted outcome and,
// while answering, can issue further requests to the same host through the breaker, as parallel callers do. Every
// request's postconditions: refused (ErrCircuitOpen naming the host, the wire never reached) exactly when the model
// refuses, otherwise the wire is reached once and its answer or error comes back unchanged.

type bmState int

const (
	bmClosed bmState = iota
	bmOpen
	bmProbing
)

type bmHost struct {
	state    bmState
	failures int
	openedAt time.Time
}

// bmFrame is one request in flight: what the wire answers it and the nested requests the wire issues meanwhile.
type bmFrame struct {
	outcome string
	nested  []string
	entered int
}

var errBMTransport = errors.New("connection refused")

type bmHarness struct {
	t         *rapid.T
	bt        *breakerTransport
	now       time.Time
	threshold int
	cooldown  time.Duration
	hosts     map[string]*bmHost
	stack     []*bmFrame
	cov       *bmCoverage
}

// bmWire answers the request on top of the stack, after running the nested requests it carries.
type bmWire struct{ h *bmHarness }

func (w bmWire) RoundTrip(r *http.Request) (*http.Response, error) {
	f := w.h.stack[len(w.h.stack)-1]
	f.entered++
	for _, o := range f.nested {
		w.h.send(w.h.t, r.URL.Host, o, nil)
	}
	switch f.outcome {
	case "ok":
		return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
	case "clientError":
		return &http.Response{StatusCode: 422, Body: http.NoBody}, nil
	case "serverError":
		return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
	case "canceled":
		return nil, context.Canceled
	}
	return nil, errBMTransport
}

var bmOutcomes = []string{"ok", "clientError", "serverError", "transport", "canceled"}

// kind classifies a scripted outcome by the documented rule: 5xx and transport errors fail, 2xx and 4xx
// succeed, a request its caller abandoned is neutral.
func bmKind(o string) string {
	switch o {
	case "serverError", "transport":
		return "failure"
	case "canceled":
		return "neutral"
	}
	return "success"
}

func (h *bmHarness) host(name string) *bmHost {
	m := h.hosts[name]
	if m == nil {
		m = &bmHost{}
		h.hosts[name] = m
	}
	return m
}

// allow is the model's admission: closed admits, open refuses until the cooldown has passed and then admits
// one probe, a probe in flight refuses everything else.
func (h *bmHarness) allow(m *bmHost) bool {
	switch {
	case m.state == bmClosed:
		return true
	case m.state == bmProbing:
		h.cov.ran("refused:probeInFlight")
		return false
	case h.now.Sub(m.openedAt) < h.cooldown:
		h.cov.ran("refused:open")
		return false
	}
	m.state = bmProbing
	return true
}

// record is the model's bookkeeping of an admitted request's outcome.
func (h *bmHarness) record(m *bmHost, kind string) {
	switch m.state {
	case bmProbing:
		h.cov.ran("probe:" + kind)
		switch kind {
		case "success":
			m.state, m.failures = bmClosed, 0
		case "failure":
			m.state, m.openedAt = bmOpen, h.now
		default: // an abandoned probe reopens with the old instant: the next request probes again
			m.state = bmOpen
		}
	case bmOpen:
		h.cov.ran("late:" + kind) // an outcome that raced the trip changes nothing
	case bmClosed:
		h.recordClosed(m, kind)
	}
}

func (h *bmHarness) recordClosed(m *bmHost, kind string) {
	switch kind {
	case "failure":
		m.failures++
		if m.failures >= h.threshold {
			m.state, m.openedAt = bmOpen, h.now
			h.cov.ran("trip")
		}
	case "success":
		m.failures = 0
	}
}

// send makes one request through the breaker and checks it against the model.
func (h *bmHarness) send(t *rapid.T, host, outcome string, nested []string) {
	m := h.host(host)
	admitted := h.allow(m)
	f := &bmFrame{outcome: outcome, nested: nested}
	h.stack = append(h.stack, f)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://"+host+"/x", http.NoBody)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	resp, err := h.bt.RoundTrip(req)
	h.stack = h.stack[:len(h.stack)-1]
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !admitted {
		if !errors.Is(err, ErrCircuitOpen) || !strings.Contains(err.Error(), host) || f.entered != 0 || resp != nil {
			t.Fatalf("%s: the model refuses, the breaker answered err=%v resp=%v wire=%d", host, err, resp, f.entered)
		}
		return
	}
	h.checkAnswer(t, host, f, resp, err)
	h.record(m, bmKind(outcome))
}

// checkAnswer: an admitted request reaches the wire once and comes back as the wire answered it.
func (h *bmHarness) checkAnswer(t *rapid.T, host string, f *bmFrame, resp *http.Response, err error) {
	want := map[string]int{"ok": 200, "clientError": 422, "serverError": 503}[f.outcome]
	var wantErr error
	switch f.outcome {
	case "transport":
		wantErr = errBMTransport
	case "canceled":
		wantErr = context.Canceled
	}
	switch {
	case f.entered != 1:
		t.Fatalf("%s: admitted request reached the wire %d times", host, f.entered)
	case wantErr != nil && (!errors.Is(err, wantErr) || errors.Is(err, ErrCircuitOpen) || resp != nil):
		t.Fatalf("%s: wire error %v came back as err=%v resp=%v", host, wantErr, err, resp)
	case wantErr == nil && (err != nil || resp == nil || resp.StatusCode != want):
		t.Fatalf("%s: wire answer %d came back as err=%v resp=%v", host, want, err, resp)
	}
}

func (h *bmHarness) request(t *rapid.T) {
	host := rapid.SampledFrom([]string{"a.example", "b.example"}).Draw(t, "host")
	h.send(t, host, rapid.SampledFrom(bmOutcomes).Draw(t, "outcome"), nil)
}

// parallel makes one request during which 1..threshold+1 other requests to the same host run: they meet a
// probe in flight, or trip the circuit before the first request's outcome arrives.
func (h *bmHarness) parallel(t *rapid.T) {
	host := rapid.SampledFrom([]string{"a.example", "b.example"}).Draw(t, "host")
	nested := rapid.SliceOfN(rapid.SampledFrom([]string{"serverError", "transport", "ok", "canceled"}), 1, h.threshold+1).Draw(t, "nested")
	h.send(t, host, rapid.SampledFrom(bmOutcomes).Draw(t, "outcome"), nested)
}

// race makes one request during which threshold failures to the same host trip the circuit, so its own outcome
// (abandoned more often than not) arrives late, after the trip.
func (h *bmHarness) race(t *rapid.T) {
	host := rapid.SampledFrom([]string{"a.example", "b.example"}).Draw(t, "host")
	nested := make([]string, h.threshold)
	for i := range nested {
		nested[i] = "serverError"
	}
	h.send(t, host, rapid.SampledFrom([]string{"canceled", "canceled", "ok", "transport"}).Draw(t, "outcome"), nested)
}

// hammer sends threshold failures in a row, so open (and, after advance, the probe) is reached often.
func (h *bmHarness) hammer(t *rapid.T) {
	host := rapid.SampledFrom([]string{"a.example", "b.example"}).Draw(t, "host")
	for range h.threshold {
		h.send(t, host, rapid.SampledFrom([]string{"serverError", "transport"}).Draw(t, "failure"), nil)
	}
}

func (h *bmHarness) advance(t *rapid.T) {
	cd := int64(h.cooldown / time.Millisecond)
	step := rapid.OneOf(rapid.Int64Range(0, 2*cd), rapid.SampledFrom([]int64{0, cd - 1, cd, cd + 1})).Draw(t, "ms")
	h.now = h.now.Add(time.Duration(step) * time.Millisecond)
}

// check compares what the transport remembers per host with the model; between requests no probe is in flight.
func (h *bmHarness) check(t *rapid.T) {
	if len(h.bt.perHost) != len(h.hosts) {
		t.Fatalf("breakers for %d hosts, model %d", len(h.bt.perHost), len(h.hosts))
	}
	for host, m := range h.hosts {
		b := h.bt.perHost[host]
		switch {
		case b == nil:
			t.Fatalf("no breaker for %s", host)
		case m.state == bmProbing:
			t.Fatalf("%s: the model left a probe in flight", host)
		case m.state == bmOpen && (b.state != breakerOpen || !b.openedAt.Equal(m.openedAt)):
			t.Fatalf("%s: model open since %v, breaker state %d since %v", host, m.openedAt, b.state, b.openedAt)
		case m.state == bmClosed && (b.state != breakerClosed || b.failures != m.failures):
			t.Fatalf("%s: model closed with %d failures, breaker state %d with %d", host, m.failures, b.state, b.failures)
		}
	}
}

func (h *bmHarness) labels() []string {
	var out []string
	for _, m := range h.hosts {
		switch {
		case m.state == bmOpen:
			out = append(out, "open")
		case m.failures > 0:
			out = append(out, "closedWithFailures")
		}
	}
	return out
}

// TestBreakerTransportModelProp: against the model, a random interleaving of requests to two hosts (every
// outcome), requests that run while other requests to the same host are in flight, failure bursts and clock
// steps always agrees on which requests are refused, that admitted ones reach the wire once and come back
// unchanged, and what each host's circuit remembers: a threshold of consecutive failures opens it, a client
// error counts as success, an abandoned request neither trips nor heals, after the cooldown one probe decides
// and every other request meanwhile is refused, an outcome that arrives after the trip changes nothing.
func TestBreakerTransportModelProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) { runBreakerModel(t, nil) })
}

// TestBreakerTransportModelPropCoverage: every action runs and every outcome (both refusals, each probe
// outcome, a trip, each late outcome) and state is reached at the default 100 checks.
func TestBreakerTransportModelPropCoverage(t *testing.T) {
	cov := &bmCoverage{counts: map[string]int{}}
	rapid.Check(t, func(t *rapid.T) { runBreakerModel(t, cov) })
	var missing []string
	for _, want := range []string{"request", "parallel", "hammer", "race", "advance", "refused:open", "refused:probeInFlight",
		"probe:success", "probe:failure", "probe:neutral", "trip", "late:success", "late:failure", "late:neutral",
		"state:open", "state:closedWithFailures"} {
		if cov.counts[want] == 0 {
			missing = append(missing, want)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("generator never reached %v (%v)", missing, cov.counts)
	}
}

// bmCoverage counts actions, outcomes and states; a nil one counts nothing.
type bmCoverage struct{ counts map[string]int }

func (c *bmCoverage) ran(name string) {
	if c != nil {
		c.counts[name]++
	}
}

func runBreakerModel(t *rapid.T, cov *bmCoverage) {
	h := &bmHarness{
		t: t, now: time.Unix(1000, 0), hosts: map[string]*bmHost{}, cov: cov,
		threshold: rapid.IntRange(1, 6).Draw(t, "threshold"),
		cooldown:  time.Duration(rapid.IntRange(1, 5).Draw(t, "cooldownSeconds")) * time.Second,
	}
	h.bt = &breakerTransport{inner: bmWire{h}, threshold: h.threshold, cooldown: h.cooldown, now: func() time.Time { return h.now }, perHost: map[string]*hostBreaker{}}
	counted := func(name string, act func(*rapid.T)) func(*rapid.T) {
		return func(t *rapid.T) { h.t = t; act(t); cov.ran(name) }
	}
	t.Repeat(map[string]func(*rapid.T){
		"request":  counted("request", h.request),
		"parallel": counted("parallel", h.parallel),
		"hammer":   counted("hammer", h.hammer),
		"race":     counted("race", h.race),
		"advance":  counted("advance", h.advance),
		"": func(t *rapid.T) {
			h.check(t)
			for _, s := range h.labels() {
				cov.ran("state:" + s)
			}
		},
	})
}
