package usecases

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/IQVO/b2b-storefront-bff/internal/domain/composition"
)

// bulkQuoteRequest is the edge request of POST /bulk-quotes: the basket of a
// business buyer (the same 1 to 50 distinct lines as the quick order) and the
// destination as a postal prefix.
type bulkQuoteRequest struct {
	PostalPrefix string         `json:"postalPrefix"`
	Items        []estimateItem `json:"items"`
}

// bulkQuoteAnswer is what the quote page renders: the provider's batch
// estimates untouched (under "delivery"), the delivery charge of each tier from the current
// charge schedule, and the totals of the basket the buyer sent.
type bulkQuoteAnswer struct {
	PostalPrefix string          `json:"postalPrefix"`
	Lines        int             `json:"lines"`
	Units        int             `json:"units"`
	Delivery     json.RawMessage `json:"delivery"`
	Charges      []tierCharge    `json:"charges"`
}

// BulkQuote prices the delivery of a whole basket for a destination, before
// any cart exists. It composes delivery-promise POST /delivery-estimates (one
// call for the basket, relayed unchanged under "delivery") with the current
// delivery charge schedule of pricing (the per-tier charge, left out when the
// schedule cannot be read, as on the product page).
//
// A quote is a query: nothing is stored here or upstream and no capacity is
// reserved, so it takes no Idempotency-Key, and its estimates are ADVISORY
// (delivery-promise ADR 0019): the offer the buyer promises against is the
// cart's delivery quote at checkout. An upstream refusal is relayed unchanged.
func (g *Gateway) BulkQuote(ctx context.Context, body []byte) (Outcome, error) {
	var req bulkQuoteRequest
	if err := decodeStrict(body, &req); err != nil || !validPostalPrefix(req.PostalPrefix) || !validEstimateItems(req.Items) {
		return Outcome{}, composition.Invalid("postalPrefix is required (a postal prefix, not an address) and items must list 1 to 50 distinct catalogItemIds with a quantity of 1 to 999")
	}
	upstream, err := json.Marshal(estimateUpstreamRequest{DestinationPostalPrefix: req.PostalPrefix, Items: req.Items})
	if err != nil {
		return Outcome{}, err
	}
	ctx, cancel := g.begin(ctx, composition.Query)
	defer cancel()
	reply, err := g.call(ctx, Actor{}, composition.Call{
		Service: composition.DeliveryPromise, Method: methodPost, Path: "/delivery-estimates", Body: upstream,
	})
	if err != nil || !reply.OK() {
		return Outcome{Reply: reply}, err
	}
	ans := bulkQuoteAnswer{PostalPrefix: req.PostalPrefix, Lines: len(req.Items), Delivery: json.RawMessage(reply.Body), Charges: sortedCharges(g.chargesByTier(ctx))}
	for _, it := range req.Items {
		ans.Units += it.Quantity
	}
	raw, err := json.Marshal(ans)
	if err != nil {
		return Outcome{}, composition.UpstreamError(composition.ErrUpstreamUnavailable, composition.DeliveryPromise)
	}
	return Outcome{Reply: jsonReply(raw)}, nil
}

// sortedCharges lists the tier charges by tier name, so the answer is stable.
func sortedCharges(by map[string]tierCharge) []tierCharge {
	out := make([]tierCharge, 0, len(by))
	for _, c := range by {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tier < out[j].Tier })
	return out
}
