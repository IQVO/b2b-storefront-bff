# ADR 0008: Quick order and bulk quote

## Status

Accepted (2026-12-06). Refines ADR 0006 for one keyed command and one safe POST.

## Context

A business buyer works from a list (a purchase request, a spreadsheet), not from product pages: dozens of lines, large
quantities, and the question "what will delivery of all this cost, and when" before a cart exists. The shopper BFF
offers neither: a cart is built one `POST /carts/{id}/lines` per click, and `POST /delivery-estimates` answers raw
estimates for a listing page with no charge and no totals.

## Decision

**`POST /quick-orders`** (tag Business), a keyed command.

- Body `{lines: [{catalogItemId, quantity}]}`: 1 to 50 distinct catalogItemIds (the batch estimate's limit, so the same
  basket can be quoted) and a quantity of 1 to 99, shopping-cart's own line limit (a larger one would only be refused
  upstream, line by line). Anything else is 422 `validation-failed` before any upstream call.
- With no cart in the `b2b_state` cookie the BFF opens one (owned by the cookie's shopper) and stores its id in the
  cookie; then it relays one shopping-cart `POST /carts/{id}/lines` per line, in request order.
- Each hop mints its own upstream Idempotency-Key from (route, subject, page key, hop number), so a retry of the same
  submit mints the same keys and the cart replays the lines it already took.
- It is **not atomic**: each line is a cart command of its own. The answer is a 200 with `added` and `rejected`
  (a refused line carries the provider's problem+json, relayed unchanged). If the cart service stops answering after the
  cart exists, the untried lines are listed `rejected` with 503 or 504, so the page still learns the cart id; if it stops
  before, the edge problem is returned as is.
- One time budget of the confirm class (15 s) covers the whole submit; each hop still runs under its own command budget.
  Nothing is retried.

**`POST /bulk-quotes`** (tag Business), a safe POST like `POST /delivery-estimates`.

- Body `{postalPrefix, items: [{catalogItemId, quantity}]}`: the batch estimate's limits (quantity 1 to 999, which delivery-promise
  accepts for a basket the cart cannot hold in one line) and the same prefix rule.
- It relays delivery-promise `POST /delivery-estimates` for the basket (answer unchanged under `delivery`) and joins the
  per-tier delivery charge from pricing's current charge schedule (left empty when the schedule cannot be read, as on the
  shopper product page), with `lines` and `units` of the basket.
- Nothing is stored here or upstream and no capacity is reserved, so it takes no Idempotency-Key (one that is sent is
  ignored). Its estimates are advisory (ADR 0002 A10).

Both routes use only allowlisted upstream routes; the allowlist is unchanged.

## Consequences

- A basket of 50 lines costs up to 51 sequential upstream commands; the confirm budget bounds it and the not-atomic answer
  makes a partial result explicit. A batch cart-line route in shopping-cart would make it one call; that is a producer
  change to ask for, not something the edge simulates.
- A quote shows what delivery of the basket costs, not what the goods cost: pricing here has no goods price per buyer.
- A business buying 500 of one item cannot do it in one line: shopping-cart caps a line at 99. Splitting the quantity over
  several lines is not possible either (a catalogItemId appears once). A higher cart limit is a shopping-cart change to ask
  for; the edge does not simulate it.
