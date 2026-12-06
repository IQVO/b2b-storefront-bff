# ADR 0009: No agent surfaces in v0.1.0

## Status

Accepted (2026-12-06). Revisit when the business storefront has a use case an outside agent should reach.

## Context

The shopper BFF also serves a shopper-shaped MCP server, an A2A agent and a conversational shopping assistant. They were
built for the shopper's journey (find a product, rank delivery, hand the purchase to the shopper) and each carries
fitness tests, goldens, a Deployment and an Agent Router route.

## Decision

`b2b-storefront-bff` v0.1.0 ships **one binary, `cmd/api`**, and none of the three. The business buyer's journey (quick
order, bulk quote) has not been designed for an agent, and copying surfaces whose tools describe a shopper would make
the contract lie. There is no model call, so no model API key and no `anthropic_api_key` dependency.

## Consequences

- One Deployment, one Service, one route (Kong, `/api/b2b-storefront`); the chart renders nothing for the binaries that
  do not exist.
- Adding an MCP server later is additive (a new `cmd/mcp`, an inbound adapter over the same use cases, its own ADR),
  exactly as in the shopper BFF.
