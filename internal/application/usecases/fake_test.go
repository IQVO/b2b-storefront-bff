package usecases

import (
	"context"
	"sync"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// fakeUp is a scripted Upstream: replies are keyed by "METHOD path".
type fakeUp struct {
	mu      sync.Mutex
	replies map[string]composition.Reply
	seq     map[string][]composition.Reply
	errs    map[string]error
	calls   []composition.Call
}

func newFake() *fakeUp {
	return &fakeUp{replies: map[string]composition.Reply{}, seq: map[string][]composition.Reply{}, errs: map[string]error{}}
}

func (f *fakeUp) on(key string, status int, body string) *fakeUp {
	f.replies[key] = composition.Reply{Status: status, ContentType: "application/json", Body: []byte(body)}
	return f
}

// then scripts successive answers for one route: each call takes the next one
// and the last answer repeats.
func (f *fakeUp) then(key string, status int, body string) *fakeUp {
	f.seq[key] = append(f.seq[key], composition.Reply{Status: status, ContentType: "application/json", Body: []byte(body)})
	return f
}

func (f *fakeUp) fail(key string, err error) *fakeUp {
	f.errs[key] = err
	return f
}

func (f *fakeUp) Do(_ context.Context, c composition.Call) (composition.Reply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
	key := c.Method + " " + c.Path
	if err, ok := f.errs[key]; ok {
		return composition.Reply{}, err
	}
	if q := f.seq[key]; len(q) > 0 {
		r := q[0]
		if len(q) > 1 {
			f.seq[key] = q[1:]
		}
		return r, nil
	}
	if r, ok := f.replies[key]; ok {
		return r, nil
	}
	return composition.Reply{Status: 404, Body: []byte(`{"type":"/problems/not-found"}`)}, nil
}

func (f *fakeUp) last() composition.Call { return f.calls[len(f.calls)-1] }

// keyed is an actor whose page sent an Idempotency-Key.
var keyed = Actor{IdempotencyKey: "k-1"}

func newGateway(f *fakeUp) *Gateway {
	return NewGateway(f, composition.DefaultBudgets())
}

// keys lists the "METHOD path" of every call in order.
func (f *fakeUp) keys() []string {
	out := make([]string, 0, len(f.calls))
	for _, c := range f.calls {
		out = append(out, c.Method+" "+c.Path)
	}
	return out
}
