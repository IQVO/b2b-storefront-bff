package usecases

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

const quickBody = `{"lines":[{"catalogItemId":"p1","quantity":12},{"catalogItemId":"p2","quantity":90}]}`

func TestQuickOrderOpensACartAndAddsEveryLine(t *testing.T) {
	f := newFake().on("POST /carts", 201, `{"cartId":"c-1"}`).on("POST /carts/c-1/lines", 200, `{}`)
	a := Actor{IdempotencyKey: "k-1", State: composition.State{ShopperID: "s1"}}
	out, err := newGateway(f).QuickOrder(context.Background(), a, []byte(quickBody))
	if err != nil || out.Reply.Status != 200 || !out.SetState || out.State.CartID != "c-1" || out.State.ShopperID != "s1" {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	const want = `{"cartId":"c-1","added":[{"catalogItemId":"p1","quantity":12},{"catalogItemId":"p2","quantity":90}],"rejected":[]}`
	if string(out.Reply.Body) != want {
		t.Fatalf("body = %s", out.Reply.Body)
	}
	if got := strings.Join(f.keys(), ","); got != "POST /carts,POST /carts/c-1/lines,POST /carts/c-1/lines" {
		t.Fatalf("calls = %s", got)
	}
	if string(f.calls[1].Body) != `{"catalogItemId":"p1","quantity":12}` {
		t.Fatalf("line body = %s", f.calls[1].Body)
	}
}

func TestQuickOrderMintsADistinctStableKeyPerHop(t *testing.T) {
	run := func() []string {
		f := newFake().on("POST /carts", 201, `{"cartId":"c-1"}`).on("POST /carts/c-1/lines", 200, `{}`)
		if _, err := newGateway(f).QuickOrder(context.Background(), keyed, []byte(quickBody)); err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, c := range f.calls {
			keys = append(keys, c.IdempotencyKey)
		}
		return keys
	}
	first, again := run(), run()
	seen := map[string]bool{}
	for i, k := range first {
		if k == "" || seen[k] || k != again[i] {
			t.Fatalf("hop %d: key %q must be set, distinct and stable on a retry (%v vs %v)", i, k, first, again)
		}
		seen[k] = true
	}
}

func TestQuickOrderUsesTheCookieCartWithoutOpeningOne(t *testing.T) {
	f := newFake().on("POST /carts/c-7/lines", 200, `{}`)
	a := Actor{IdempotencyKey: "k-1", State: composition.State{CartID: "c-7"}}
	out, err := newGateway(f).QuickOrder(context.Background(), a, []byte(quickBody))
	if err != nil || out.SetState {
		t.Fatalf("an existing cart must not be re-set: out=%+v err=%v", out, err)
	}
	if got := strings.Join(f.keys(), ","); got != "POST /carts/c-7/lines,POST /carts/c-7/lines" {
		t.Fatalf("calls = %s", got)
	}
}

func TestQuickOrderReportsRefusedLinesWithTheProvidersProblem(t *testing.T) {
	f := newFake().on("POST /carts", 201, `{"cartId":"c-1"}`).
		then("POST /carts/c-1/lines", 200, `{}`).
		then("POST /carts/c-1/lines", 422, `{"type":"/problems/item-unavailable"}`)
	out, err := newGateway(f).QuickOrder(context.Background(), keyed, []byte(quickBody))
	if err != nil || out.Reply.Status != 200 {
		t.Fatalf("a refused line is not an edge failure: out=%+v err=%v", out, err)
	}
	const want = `{"cartId":"c-1","added":[{"catalogItemId":"p1","quantity":12}],"rejected":[{"catalogItemId":"p2","quantity":90,"status":422,"problem":{"type":"/problems/item-unavailable"}}]}`
	if string(out.Reply.Body) != want {
		t.Fatalf("body = %s", out.Reply.Body)
	}
}

func TestQuickOrderDropsAProblemThatIsNotJSON(t *testing.T) {
	f := newFake().on("POST /carts/c-1/lines", 502, `<html>bad gateway</html>`)
	a := Actor{IdempotencyKey: "k-1", State: composition.State{CartID: "c-1"}}
	out, err := newGateway(f).QuickOrder(context.Background(), a, []byte(`{"lines":[{"catalogItemId":"p1","quantity":1}]}`))
	if err != nil || !strings.Contains(string(out.Reply.Body), `"rejected":[{"catalogItemId":"p1","quantity":1,"status":502}]`) {
		t.Fatalf("out=%s err=%v", out.Reply.Body, err)
	}
}

func TestQuickOrderRelaysAFailedCartOpening(t *testing.T) {
	f := newFake().on("POST /carts", 422, `{"type":"/problems/validation-failed"}`)
	out, err := newGateway(f).QuickOrder(context.Background(), keyed, []byte(quickBody))
	if err != nil || out.Reply.Status != 422 || out.SetState || len(f.calls) != 1 {
		t.Fatalf("out=%+v err=%v calls=%d", out, err, len(f.calls))
	}
	f = newFake().on("POST /carts", 201, `nope`)
	if _, err = newGateway(f).QuickOrder(context.Background(), keyed, []byte(quickBody)); !errors.Is(err, composition.ErrUpstreamUnavailable) {
		t.Fatalf("a cart reply without an id is an upstream failure: %v", err)
	}
}

func TestQuickOrderEdgeFailures(t *testing.T) {
	cases := []struct {
		name string
		fail string
		cart string
		err  error
		want error
	}{
		{"timeout opening the cart", "POST /carts", "", context.DeadlineExceeded, composition.ErrUpstreamTimeout},
		{"unavailable on the first line of an existing cart", "POST /carts/c-1/lines", "c-1", errors.New("refused"), composition.ErrUpstreamUnavailable},
		{"cancelled", "POST /carts/c-1/lines", "c-1", context.Canceled, context.Canceled},
	}
	for _, c := range cases {
		f := newFake().on("POST /carts", 201, `{"cartId":"c-1"}`).fail(c.fail, c.err)
		a := Actor{IdempotencyKey: "k-1", State: composition.State{CartID: c.cart}}
		if _, err := newGateway(f).QuickOrder(context.Background(), a, []byte(quickBody)); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
}

func TestQuickOrderKeepsTheCartWhenTheCartServiceStopsAnswering(t *testing.T) {
	for _, c := range []struct {
		err    error
		status string
	}{{context.DeadlineExceeded, `"status":504`}, {errors.New("refused"), `"status":503`}} {
		f := newFake().on("POST /carts", 201, `{"cartId":"c-1"}`).fail("POST /carts/c-1/lines", c.err)
		out, err := newGateway(f).QuickOrder(context.Background(), keyed, []byte(quickBody))
		if err != nil || !out.SetState || out.State.CartID != "c-1" || strings.Count(string(out.Reply.Body), c.status) != 2 {
			t.Errorf("out=%+v body=%s err=%v", out, out.Reply.Body, err)
		}
	}
}

func TestQuickOrderValidation(t *testing.T) {
	long := `{"catalogItemId":"p%d","quantity":1}`
	bodies := []string{
		``, `{}`, `{"lines":[]}`, `[]`, `{"lines":[{"catalogItemId":"p1","quantity":0}]}`,
		`{"lines":[{"catalogItemId":"p1","quantity":100}]}`,
		`{"lines":[{"catalogItemId":"p1","quantity":1},{"catalogItemId":"p1","quantity":2}]}`,
		`{"lines":[{"catalogItemId":"a b","quantity":1}]}`,
		`{"lines":[{"catalogItemId":"p1","quantity":1,"x":1}]}`,
		`{"lines":[{"catalogItemId":"p1","quantity":1}],"cartId":"c"}`,
		`{"lines":[{"catalogItemId":"p1","quantity":1}]} {}`,
		`{"lines":[` + strings.Repeat(strings.Replace(long, "%d", "x", 1)+",", 50) + strings.Replace(long, "%d", "y", 1) + `]}`,
	}
	for _, b := range bodies {
		f := newFake()
		if _, err := newGateway(f).QuickOrder(context.Background(), keyed, []byte(b)); !errors.Is(err, composition.ErrInvalid) || len(f.calls) != 0 {
			t.Errorf("%.60q: err=%v calls=%d", b, err, len(f.calls))
		}
	}
}
