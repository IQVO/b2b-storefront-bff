# ADR 0010: Fleet observability standard v2

## Status

Accepted (2026-12-25). Extends ADR 0003.

## Context

ADR 0003 brought telemetry to `cmd/api`. An audit against the fleet standard v2 (reference: order-management) found that
probes still produced spans and duration samples, that there was no active-request metric, that the handler-panic log
line carried no trace id, and that the upstream client spans recorded the full URL, query string included. The login
lookup sends the shopper's e-mail upstream as a query parameter, so personal data reached the trace backend.

## Decision

- One HTTP chain, `internal/adapters/httpobs`: RequestID, otelchi, request duration, active requests, request log, panic
  recovery. `/healthz` and `/readyz` are excluded from spans, metrics and logs. The BFF keeps its own `recoverPanic`.
- The outbound REST client takes the query string off the request before `otelhttp` sees it and puts it back below it,
  and drops it from the URL of a `*url.Error`.
- The handler-panic line is logged with the request context.
- A fitness test fails on a JSON log handler without trace ids (and on an untraced pgxpool, should one ever appear).

No Postgres, no Kafka, no MCP/A2A and no business counter: the BFF is an edge.

## Consequences

Client spans no longer show query parameters; the path and the upstream host remain.
