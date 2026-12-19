package usecases

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// sessWorld is a small simulation of the upstream services a buyer's session talks to (customer-ordering
// shoppers and orders, shopping-cart, checkout). It is the ENVIRONMENT of the session model test, not its
// model: it mints server ids, keeps what the services keep, and stores every final (non-5xx) answer of a
// keyed command under its Idempotency-Key, answering a repeat with the stored reply marked Replayed (the
// fleet's upstream contract). down, when set, fails the next call with that transport error.
type sessWorld struct {
	mu       sync.Mutex
	seq      int
	shoppers map[string]string         // e-mail -> shopper id
	known    map[string]bool           // shopper ids
	carts    map[string]map[string]int // cart id -> item -> quantity
	sessions map[string]*sessWorldSession
	orders   map[string]string // order id -> shopper id
	keyed    map[string]composition.Reply
	down     error
	calls    []composition.Call
}

type sessWorldSession struct {
	cart, shopper, order string
	total                int64
}

func newSessWorld() *sessWorld {
	return &sessWorld{
		shoppers: map[string]string{}, known: map[string]bool{}, carts: map[string]map[string]int{},
		sessions: map[string]*sessWorldSession{}, orders: map[string]string{}, keyed: map[string]composition.Reply{},
	}
}

// sessGoneItem is the catalog item the cart service refuses (no longer sold).
const sessGoneItem = "gone"

func (w *sessWorld) Do(_ context.Context, c composition.Call) (composition.Reply, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, c)
	if err := w.down; err != nil {
		w.down = nil
		return composition.Reply{}, err
	}
	command := c.Method != methodGet && c.IdempotencyKey != ""
	if stored, ok := w.keyed[c.IdempotencyKey]; command && ok {
		stored.Replayed = true
		return stored, nil
	}
	r := w.serve(c)
	if command && r.Status < 500 {
		w.keyed[c.IdempotencyKey] = r
	}
	return r, nil
}

func (w *sessWorld) mint(prefix string) string {
	w.seq++
	return fmt.Sprintf("%s%d", prefix, w.seq)
}

func sessAnswer(status int, v any) composition.Reply {
	b, _ := json.Marshal(v)
	return composition.Reply{Status: status, ContentType: "application/json", Body: b}
}

func sessProblem(status int, slug string) composition.Reply {
	return composition.Reply{Status: status, ContentType: "application/problem+json",
		Body: []byte(`{"type":"/problems/` + slug + `","status":` + fmt.Sprint(status) + `}`)}
}

// serve routes one call; seg is the path split on "/" without the leading empty part.
func (w *sessWorld) serve(c composition.Call) composition.Reply {
	seg := strings.Split(strings.TrimPrefix(c.Path, "/"), "/")
	switch seg[0] {
	case "shoppers":
		return w.serveShoppers(c, seg)
	case "carts":
		return w.serveCarts(c, seg)
	case "checkout-sessions":
		return w.serveSessions(c, seg)
	case "orders":
		return w.serveOrders(seg)
	}
	return sessProblem(404, "not-found")
}

func (w *sessWorld) serveShoppers(c composition.Call, seg []string) composition.Reply {
	switch {
	case len(seg) == 1 && c.Method == methodPost:
		var in struct {
			Email string `json:"email"`
		}
		_ = json.Unmarshal(c.Body, &in)
		if _, dup := w.shoppers[in.Email]; dup {
			return sessProblem(409, "email-already-registered")
		}
		id := w.mint("s")
		w.shoppers[in.Email], w.known[id] = id, true
		return sessAnswer(201, map[string]string{"shopperId": id, "email": in.Email})
	case len(seg) == 1:
		if id, ok := w.shoppers[c.Query.Get("email")]; ok {
			return sessAnswer(200, map[string]string{"shopperId": id})
		}
	case w.known[seg[1]]:
		return sessAnswer(200, map[string]string{"shopperId": seg[1]})
	}
	return sessProblem(404, "shopper-not-found")
}

func (w *sessWorld) serveCarts(c composition.Call, seg []string) composition.Reply {
	if len(seg) == 1 {
		id := w.mint("c")
		w.carts[id] = map[string]int{}
		return sessAnswer(201, map[string]string{"cartId": id, "state": "OPEN"})
	}
	lines, ok := w.carts[seg[1]]
	if !ok {
		return sessProblem(404, "cart-not-found")
	}
	var in struct {
		CatalogItemID string `json:"catalogItemId"`
		Quantity      int    `json:"quantity"`
	}
	_ = json.Unmarshal(c.Body, &in)
	if in.CatalogItemID == sessGoneItem {
		return sessProblem(422, "item-not-purchasable")
	}
	lines[in.CatalogItemID] += in.Quantity
	return sessAnswer(201, map[string]any{"cartId": seg[1], "lines": len(lines)})
}

func (w *sessWorld) serveSessions(c composition.Call, seg []string) composition.Reply {
	if len(seg) == 1 {
		var in struct {
			CartID    string `json:"cartId"`
			ShopperID string `json:"shopperId"`
		}
		_ = json.Unmarshal(c.Body, &in)
		if len(w.carts[in.CartID]) == 0 {
			return sessProblem(409, "cart-not-checkout-ready")
		}
		id := w.mint("k")
		total := int64(0)
		for _, q := range w.carts[in.CartID] {
			total += int64(q) * 100
		}
		w.sessions[id] = &sessWorldSession{cart: in.CartID, shopper: in.ShopperID, total: total}
		return sessAnswer(201, map[string]string{"sessionId": id, "state": "OPEN"})
	}
	s, ok := w.sessions[seg[1]]
	switch {
	case !ok:
		return sessProblem(404, "checkout-session-not-found")
	case len(seg) == 2:
		return sessAnswer(200, map[string]any{"sessionId": seg[1], "orderId": s.order, "currency": "USD", "totalMinor": s.total, "groups": []any{}})
	case s.order != "":
		return sessProblem(409, "checkout-session-not-open")
	}
	s.order = w.mint("o")
	w.orders[s.order] = s.shopper
	return sessAnswer(201, map[string]string{"sessionId": seg[1], "orderId": s.order, "state": "PLACED"})
}

func (w *sessWorld) serveOrders(seg []string) composition.Reply {
	shopper, ok := w.orders[seg[1]]
	switch {
	case !ok:
		return sessProblem(404, "order-not-found")
	case len(seg) == 3:
		return sessAnswer(200, map[string]any{"orderId": seg[1], "groups": []any{}})
	}
	return sessAnswer(200, map[string]string{"orderId": seg[1], "shopperId": shopper, "status": "PROMISED"})
}

// sessCounts is what the services hold, compared with the model after every step.
type sessCounts struct {
	Shoppers, Carts, Lines, Sessions, Orders, Stored int
}

func (w *sessWorld) counts() sessCounts {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := sessCounts{Shoppers: len(w.shoppers), Carts: len(w.carts), Sessions: len(w.sessions), Orders: len(w.orders), Stored: len(w.keyed)}
	for _, l := range w.carts {
		n.Lines += len(l)
	}
	return n
}

// since returns the calls logged from index i on.
func (w *sessWorld) since(i int) []composition.Call {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]composition.Call(nil), w.calls[i:]...)
}

func (w *sessWorld) logged() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.calls)
}
