# 1. B2B Storefront BFF is a bounded context of the storefront domain

Status: Accepted (2026-12-06). Design source: warehouse-docs `storefront/model/model.yaml`, context `b2b-storefront-bff`.

## Context

The storefront domain of the retail network has one client so far: the shopper storefront (`storefront-web` over
`storefront-bff`). The ecosystem is meant to serve more than one client, so a second, deliberately different one was
added: a **business storefront** for business buyers, who buy in bulk (many lines, large quantities) and want to know
what delivery of a whole basket costs before they open a cart. It is a sample client, not a new business: it sells the
same catalogue through the same retail network.

A backend-for-frontend is shaped by its client. The business buyer's pages (a pasted quick-order list, a basket quote)
are not the shopper's pages, and the two clients will change for different reasons and at different speeds. Sharing one
BFF would couple them; sharing none of its code keeps each context free to evolve (a shared kernel across two
independently released contexts would need its own governance).

## Decision

- `b2b-storefront-bff` is its own bounded context and repository (GitHub org `IQVO`, Go module
  `github.com/IQVO/b2b-storefront-bff`), the edge of the business storefront at `/api/b2b-storefront`. It owns
  composition and edge rules only: no domain model, no database, no Kafka runtime path, like the shopper BFF.
- It started as a copy of the shopper BFF's composition kernel (`internal/domain/composition`: the closed upstream
  allowlist, idempotency-key minting, time budgets, cookie state) and the use cases and routes the two clients share
  (catalogue, cart, checkout, orders, account). From the fork on the two diverge independently; a fix in one is ported
  to the other by hand, as one would between two services.
- It composes the same six upstream services over REST (product-discovery, delivery-promise, pricing, shopping-cart,
  checkout, customer-ordering) through the same closed allowlist: it calls only the network's Open Host Service routes and
  the storefront contexts' own REST, never an in-org or restricted route.
- What is its own: `POST /quick-orders` and `POST /bulk-quotes` (ADR 0008), the cookie `b2b_state` (state, not
  authentication), the edge path, the release line and the observability identity (`b2b-storefront-bff`).
- Events: none published, none consumed. No `warehouse.*` topic is touched.
- No authentication on REST, consistent with the fleet. This context stores no PII and no card data and never logs
  request or response bodies.
- What it does not have, on purpose, in v0.1.0: the MCP surface, the A2A agent and the shopping assistant of the shopper
  BFF (ADR 0009).

## Consequences

- Two storefront clients prove that the ecosystem is not shaped around one UI: the same upstreams answer both, and each
  BFF can be released, scaled and broken independently.
- The composition kernel exists twice. That duplication is the price of independent release lines; the fitness tests
  (`TestNoInOrgNetworkRoute`, `TestAllowlistHoldsNoRestrictedRoute`, `TestBFFNeverLogsBodies`, `TestNoCardDataAnywhere`)
  are copied with it so neither copy can drift into a forbidden call.
- Company accounts, negotiated prices and approval flows are out: the upstream services have no such concept
  (ADR 0002 A9).
