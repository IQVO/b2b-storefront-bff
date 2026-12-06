package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// maxCartLineQuantity is shopping-cart's own per-line limit (its LineInput and
// CartLine quantity maximum): a line above it would only be refused upstream, so
// the edge refuses it first.
const maxCartLineQuantity = 99

// quickOrderRequest is the edge request of POST /quick-orders: the lines a
// buyer typed or pasted into the quick-order form. 1 to 50 distinct
// catalogItemIds (the batch estimate's limit, so the same basket can be quoted
// by POST /bulk-quotes before or after), quantity 1 to maxCartLineQuantity.
type quickOrderRequest struct {
	Lines []estimateItem `json:"lines"`
}

// quickOrderLine reports one line of a quick order that was added to the cart.
type quickOrderLine struct {
	CatalogItemID string `json:"catalogItemId"`
	Quantity      int    `json:"quantity"`
}

// quickOrderRejected reports one line the cart did not take. Status is the
// upstream HTTP status (or 503/504 when the cart service could not answer);
// Problem is the provider's problem+json body, relayed unchanged when it sent
// valid JSON.
type quickOrderRejected struct {
	CatalogItemID string          `json:"catalogItemId"`
	Quantity      int             `json:"quantity"`
	Status        int             `json:"status"`
	Problem       json.RawMessage `json:"problem,omitempty"`
}

type quickOrderAnswer struct {
	CartID   string               `json:"cartId"`
	Added    []quickOrderLine     `json:"added"`
	Rejected []quickOrderRejected `json:"rejected"`
}

// QuickOrder adds a list of lines to the buyer's cart in one submit (the
// business buyer's quick-order form). It opens the cart when the cookie has
// none (owned by the cookie's shopper, like CreateCart) and then issues one
// shopping-cart POST /carts/{id}/lines per line, in request order, each with
// its own upstream Idempotency-Key minted from (route, subject, page key,
// line number), so a retry of the same submit replays the lines the cart
// already took.
//
// It is NOT atomic: each line is its own cart command, and the answer lists
// what was added and what the cart refused. A refusal is a 200 with the line
// in "rejected" (the provider's problem relayed), not an edge failure. When
// the cart service cannot answer after at least one line was added, the
// remaining lines are reported rejected with 503/504 so the page still learns
// the cart id; when it cannot answer before anything was added, the edge
// failure is returned as is.
func (g *Gateway) QuickOrder(ctx context.Context, a Actor, body []byte) (Outcome, error) {
	var req quickOrderRequest
	if err := decodeStrict(body, &req); err != nil || !validQuickLines(req.Lines) {
		return Outcome{}, composition.Invalid("lines must list 1 to 50 distinct catalogItemIds with a quantity of 1 to 99")
	}
	// One budget for the whole submit: confirm-sized, because it is up to 50
	// sequential commands; each hop still runs under its own, shorter, one.
	ctx, cancel := context.WithTimeout(ctx, g.budgets.Confirm)
	defer cancel()

	state, opened, out, err := g.quickOrderCart(ctx, a)
	if err != nil || out.Reply.Status != 0 {
		return out, err
	}
	ans, err := g.addQuickLines(ctx, a, state.CartID, req.Lines, opened)
	if err != nil {
		return Outcome{}, err
	}
	raw, err := json.Marshal(ans)
	if err != nil {
		return Outcome{}, err
	}
	return Outcome{Reply: jsonReply(raw), State: state, SetState: opened}, nil
}

// quickOrderCart returns the cart the lines go to: the cookie's, or a new one
// (opened reports it, so the cookie is set). A non-zero out.Reply.Status is the
// refusal of the cart opening, to be relayed as it is.
func (g *Gateway) quickOrderCart(ctx context.Context, a Actor) (state composition.State, opened bool, out Outcome, err error) {
	if a.State.CartID != "" {
		return a.State, false, Outcome{}, nil
	}
	out, err = g.CreateCart(ctx, withKey(a, "cart"), nil)
	if err != nil || !out.Reply.OK() {
		return a.State, false, out, err
	}
	if !out.SetState {
		return a.State, false, Outcome{}, composition.UpstreamError(composition.ErrUpstreamUnavailable, composition.ShoppingCart)
	}
	return out.State, true, Outcome{}, nil
}

// addQuickLines relays one cart command per line and sorts the outcomes. An
// edge failure of a hop before anything was added and with the cart not opened
// here is returned as an error; after that it only turns the line into a
// rejected one with 503 or 504.
func (g *Gateway) addQuickLines(ctx context.Context, a Actor, cartID string, lines []estimateItem, opened bool) (quickOrderAnswer, error) {
	ans := quickOrderAnswer{CartID: cartID, Added: []quickOrderLine{}, Rejected: []quickOrderRejected{}}
	for i, it := range lines {
		line, _ := json.Marshal(it)
		out, err := g.AddLine(ctx, withKey(a, strconv.Itoa(i)), cartID, line)
		switch {
		case err == nil && out.Reply.OK():
			ans.Added = append(ans.Added, quickOrderLine(it))
		case err == nil:
			ans.Rejected = append(ans.Rejected, rejection(it, out.Reply.Status, out.Reply.Body))
		case errors.Is(err, context.Canceled), len(ans.Added) == 0 && !opened:
			return quickOrderAnswer{}, err
		default:
			ans.Rejected = append(ans.Rejected, rejection(it, edgeStatus(err), nil))
		}
	}
	return ans, nil
}

// validQuickLines accepts what the batch estimate accepts (validEstimateItems)
// with the quantity capped at the cart's own line limit.
func validQuickLines(lines []estimateItem) bool {
	if !validEstimateItems(lines) {
		return false
	}
	for _, l := range lines {
		if l.Quantity > maxCartLineQuantity {
			return false
		}
	}
	return true
}

// withKey derives the page key of one hop of a multi-call submit, so each
// upstream command mints a distinct Idempotency-Key and a retry of the whole
// submit mints the same ones again.
func withKey(a Actor, hop string) Actor {
	a.IdempotencyKey += "." + hop
	return a
}

func rejection(it estimateItem, status int, problem []byte) quickOrderRejected {
	r := quickOrderRejected{CatalogItemID: it.CatalogItemID, Quantity: it.Quantity, Status: status}
	if json.Valid(problem) {
		r.Problem = append(json.RawMessage(nil), problem...)
	}
	return r
}

// edgeStatus is the HTTP status of an edge failure of one hop.
func edgeStatus(err error) int {
	if errors.Is(err, composition.ErrUpstreamTimeout) {
		return http.StatusGatewayTimeout
	}
	return http.StatusServiceUnavailable
}
