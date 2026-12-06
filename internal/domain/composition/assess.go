package composition

// Checkout preparation statuses (the vocabulary of agent checkout protocols:
// `requires_escalation` hands the buyer to the merchant UI). There is no
// "complete" status: this service never places an order for an agent.
const (
	// StatusIncomplete means the cart is not ready for the shopper to review;
	// the messages say what is missing.
	StatusIncomplete = "incomplete"
	// StatusRequiresEscalation means the cart is ready and the shopper
	// continues on the web storefront (sign in, address, payment, confirm).
	StatusRequiresEscalation = "requires_escalation"
	// StatusNotOpen means the cart can no longer be checked out.
	StatusNotOpen = "not_open"
)

// Message severities.
const (
	MessageError   = "error"
	MessageWarning = "warning"
	MessageInfo    = "info"
)

// Message is one deterministic statement about a preparation: a stable code
// for programs and a fixed text for a model to word.
type Message struct {
	Type string
	Code string
	Text string
}

// CartFacts are the facts about a cart that decide whether it can go to the
// shopper for review. The use case reads them from the cart's own answer.
type CartFacts struct {
	Open              bool
	Lines             int
	DestinationSet    bool
	QuoteIssued       bool
	AllGroupsSelected bool
	NoOfferExpired    bool
	Ready             bool
}

// Assessment is the status of a preparation and the messages behind it.
type Assessment struct {
	Status   string
	Messages []Message
}

// AssessCheckout is the pure rule of prepare_checkout: which status the cart
// is in and why. Errors come in a fixed order; a ready cart carries exactly
// one informational message naming who confirms the purchase.
func AssessCheckout(f CartFacts) Assessment {
	if !f.Open {
		return Assessment{Status: StatusNotOpen, Messages: []Message{
			{MessageError, "cart-not-open", "The cart is no longer open; create a new cart."},
		}}
	}
	var msgs []Message
	if f.Lines == 0 {
		msgs = append(msgs, Message{MessageError, "cart-empty", "The cart has no lines; add products with update_cart."})
	}
	if !f.DestinationSet {
		msgs = append(msgs, Message{MessageError, "destination-required", "The cart has no destination; set a postal code with update_cart."})
	}
	if f.DestinationSet && f.Lines > 0 && !f.QuoteIssued {
		msgs = append(msgs, Message{MessageError, "delivery-quote-required", "The cart has no delivery quote; call update_cart to request one."})
	}
	if f.QuoteIssued && !f.AllGroupsSelected {
		msgs = append(msgs, Message{MessageError, "delivery-selection-required", "Choose a delivery offer for every shipment group with update_cart (see rank_delivery_options)."})
	}
	if f.QuoteIssued && !f.NoOfferExpired {
		msgs = append(msgs, Message{MessageError, "delivery-offer-expired", "A selected delivery offer expired; request a new quote with update_cart and choose again."})
	}
	if len(msgs) == 0 && !f.Ready {
		msgs = append(msgs, Message{MessageError, "checkout-not-ready", "The cart service does not report the cart as ready for checkout."})
	}
	if len(msgs) > 0 {
		return Assessment{Status: StatusIncomplete, Messages: msgs}
	}
	return Assessment{Status: StatusRequiresEscalation, Messages: []Message{
		{MessageInfo, "shopper-confirms-on-web", "The cart is ready. The shopper reviews it, signs in, chooses an address and a payment method and confirms on the web storefront; an agent cannot place the order."},
	}}
}
