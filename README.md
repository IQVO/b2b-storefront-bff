# b2b-storefront-bff

[![CI](https://github.com/IQVO/b2b-storefront-bff/actions/workflows/ci.yml/badge.svg?branch=develop)](https://github.com/IQVO/b2b-storefront-bff/actions/workflows/ci.yml?query=branch%3Adevelop) [![coverage gate](https://img.shields.io/badge/coverage%20gate-90%25-brightgreen)](https://github.com/IQVO/b2b-storefront-bff/blob/develop/Makefile) [![Go](https://img.shields.io/badge/go-1.27.3-00ADD8?logo=go&logoColor=white)](https://github.com/IQVO/b2b-storefront-bff/blob/develop/go.mod) [![release](https://img.shields.io/github/v/release/IQVO/b2b-storefront-bff?sort=semver)](https://github.com/IQVO/b2b-storefront-bff/releases) [![docs](https://img.shields.io/badge/docs-iqvo.github.io-blue)](https://iqvo.github.io/b2b-storefront-bff/) [![license](https://img.shields.io/badge/license-MIT-blue)](https://github.com/IQVO/b2b-storefront-bff/blob/develop/LICENSE)

Storefront (e-commerce) domain of the retail-network organisation, bounded
context **B2B Storefront BFF** (Generic, storefront tier): the edge of the
business storefront, the second storefront client of the ecosystem.

Go backend-for-frontend (`/api/b2b-storefront`) for business buyers: besides
the cart-to-order journey it adds a quick order (a pasted list of lines into
the cart in one submit) and a bulk quote (delivery estimates, tier charges and
totals for a whole basket). Composes the six storefront contexts and the network OHS routes, mints
Idempotency-Keys per user action, keeps cart/shopper ids in a cookie (state,
not authentication), passes saved addresses through without storing or logging
them. No database. Never logs request/response bodies. This repository is part
of the storefront domain: it consumes the retail network's Open Host Service
routes and its published `retailnetwork.*` events; it never calls an in-org or
restricted network route (an executable architecture rule, not a convention).

## Disclaimer

This project is a domain-driven design study. It is not associated with, endorsed by or affiliated with any company, and it uses no company's code, data, logos or trademarks. All names, figures and examples are illustrative or synthetic.

---

## Documentation

The documentation site is published at **<https://iqvo.github.io/b2b-storefront-bff/>**
(built from [`docs/`](docs/) by `.github/workflows/docs.yml`; run it locally
with `cd docs && npm ci && npm start`). The fleet-wide view of the storefront
domain lives in [warehouse-docs](https://iqvo.github.io/warehouse-docs/storefront/).

Page map (paths under `docs/docs/`):

| Area | Pages |
|---|---|
| Overview | [Introduction](https://iqvo.github.io/b2b-storefront-bff/docs/overview/introduction) (`overview/introduction.md`), [Architecture](https://iqvo.github.io/b2b-storefront-bff/docs/overview/architecture) (`overview/architecture.md`), [Quickstart](https://iqvo.github.io/b2b-storefront-bff/docs/overview/quickstart) (`overview/quickstart.md`) |
| Operations | [Configuration](https://iqvo.github.io/b2b-storefront-bff/docs/operations/configuration) (`operations/configuration.md`), [Runbook](https://iqvo.github.io/b2b-storefront-bff/docs/operations/runbook) (`operations/runbook.md`), [Observability](https://iqvo.github.io/b2b-storefront-bff/docs/operations/observability) (`operations/observability.md`), [Troubleshooting](https://iqvo.github.io/b2b-storefront-bff/docs/operations/troubleshooting) (`operations/troubleshooting.md`), [Before the first release](https://iqvo.github.io/b2b-storefront-bff/docs/operations/before-first-release) (`operations/before-first-release.md`) |
| Development | [Testing](https://iqvo.github.io/b2b-storefront-bff/docs/development/testing) (`development/testing.md`) |
| Domain-driven design | [Ubiquitous language](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/ubiquitous-language), [Use cases](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/use-cases), [Subdomain classification](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/subdomain-classification), [DDD artifacts index](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/ddd-artifacts) (`ddd/*.md`) |
| DDD artifacts | [Core domain chart](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/core-domain-chart), [Bounded context canvas](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/bounded-context-canvas), [Context map](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/context-map), [Aggregate design canvas](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/aggregate-design-canvas), [Domain message flow](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/domain-message-flow), [EventStorming](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/eventstorming), [Class diagrams](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/class-diagram), [Entity-relationship](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/entity-relationship), [Sequence diagrams](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/sequence-diagrams), [Domain events](https://iqvo.github.io/b2b-storefront-bff/docs/ddd/domain-events) |
| API reference | [API overview](https://iqvo.github.io/b2b-storefront-bff/docs/api-reference) (`api-reference/overview.md`) and the generated [REST reference](https://iqvo.github.io/b2b-storefront-bff/docs/api-reference/rest/b2b-storefront-bff-api) from [`apis/openapi.yaml`](apis/openapi.yaml). No event catalogue: the BFF publishes and consumes nothing |
| Ecosystem | [Integration](https://iqvo.github.io/b2b-storefront-bff/docs/ecosystem/integration) (`ecosystem/integration.md`) |
| Decisions | [ADR index](https://iqvo.github.io/b2b-storefront-bff/docs/adr), sources in [`docs/adr/`](docs/adr/) |
| Fleet context | [Storefront hub](https://iqvo.github.io/warehouse-docs/storefront/), [strategic design](https://iqvo.github.io/warehouse-docs/storefront/strategic-design/) (subdomain classification, context map, CloudEvents standard) |

## Architecture

Hexagonal / ports & adapters, stateless deployables. Dependencies point
inward only:

```
cmd/api/                     the business storefront edge: chi server on /api/b2b-storefront (prefix stripped), composition root
internal/
  domain/composition/        pure Go: the upstream allowlist, call budgets, idempotency-key minting,
                             the b2b_state cookie encoding, card-data rejection, error classification,
                             delivery-offer ranking, checkout assessment
  application/               ports (OUT interfaces), usecases (one per composed screen/action; quick_order.go, bulk_quote.go)
  adapters/
    inbound/http/            routes, DTOs, RFC 9457 problem+json errors, the cookie
    inbound/requestlog/      the body-free request log
    outbound/rest/           the six upstream REST clients (trace-context propagating)
    outbound/telemetry/      OpenTelemetry wiring
  config/                    env parsing and validation (a bad value refuses the boot)
  architecture/              the fitness tests
```

The rules are executable tests in `internal/architecture/`, not conventions:
`architecture_test.go` (hexagonal dependencies),
`bff_no_body_logging_fitness_test.go` (no request/response body is ever
logged), `bff_no_card_data_fitness_test.go` (card data is rejected, never
stored or logged), `bff_no_inorg_route_fitness_test.go` (no in-org or
restricted network route is ever called), `no_go_files_at_root_fitness_test.go`
— run by `make arch-test`.

## Running it

Runtime: Go, hexagonal, stateless. No database and no Kafka: the BFF composes
six upstream REST APIs, and a pod missing an upstream URL refuses to boot and
never pretends to be healthy.

```sh
export PRODUCT_DISCOVERY_URL=http://localhost:<sibling-addr>   # the six sibling base URLs are mandatory
export DELIVERY_PROMISE_URL=http://localhost:<sibling-addr>    # (a boot error names the missing one)
export PRICING_URL=http://localhost:<sibling-addr>
export SHOPPING_CART_URL=http://localhost:<sibling-addr>
export CHECKOUT_URL=http://localhost:<sibling-addr>
export CUSTOMER_ORDERING_URL=http://localhost:<sibling-addr>
go run ./cmd/api                # listens on :8080 (PORT), serves /api/b2b-storefront
curl -i http://localhost:8080/healthz   # liveness; /readyz is served alongside
```

### Configuration

| Env var | Default | Meaning |
|---|---|---|
| `PRODUCT_DISCOVERY_URL` | **required** | product-discovery base URL (catalogue reads) |
| `DELIVERY_PROMISE_URL` | **required** | delivery-promise base URL (delivery estimates) |
| `PRICING_URL` | **required** | pricing base URL (prices and quotes) |
| `SHOPPING_CART_URL` | **required** | shopping-cart base URL (cart commands/reads) |
| `CHECKOUT_URL` | **required** | checkout base URL (order placement) |
| `CUSTOMER_ORDERING_URL` | **required** | customer-ordering base URL (order history) |
| `PORT` | `8080` | Listen address port (`cmd/api`) |
| `COOKIE_SECURE` | `true` | `Secure` flag on the `b2b_state` cookie (the chart defaults it to `false` for the plain-HTTP k3s cluster) |
| `BUDGET_QUERY_MS` | `2000` | Time budget for composed queries |
| `BUDGET_COMMAND_MS` | `5000` | Time budget for composed commands |
| `BUDGET_CONFIRM_MS` | `15000` | Time budget for checkout confirm |
| `LOG_LEVEL` | `info` | `debug`/`info`/`warn`/`error` |
| `OTEL_SERVICE_NAME` | `b2b-storefront-bff` | `service.name` on every span and metric |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | `localhost:4317` | OTel Collector OTLP/gRPC endpoint, `host:port` or URL |
| `SERVICE_VERSION` | `dev` | `service.version` |
| `ENVIRONMENT` | `local` | `deployment.environment.name` |

An unparsable budget or a non-boolean `COOKIE_SECURE` is a boot error.

## Observability

Observability follows the fleet standard ([ADR 0003](docs/adr/0003-fleet-observability-standard.md)): traces and the
request-duration histogram come from the chi middleware, `OTEL_SERVICE_NAME`
(default `b2b-storefront-bff`), `OTEL_EXPORTER_OTLP_ENDPOINT`, `SERVICE_VERSION`
and `ENVIRONMENT` configure the OTLP/gRPC export (which never blocks), and
every upstream call carries the edge request's `traceparent`, so a composed
response's trace spans all six services. Logs are structured and never contain
request or response bodies (enforced by a fitness test); saved addresses pass
through without being logged.

## API

Contract: [`apis/openapi.yaml`](apis/openapi.yaml) (OpenAPI; also mirrored on
the warehouse-docs storefront site). The edge answers with or without the
`/api/b2b-storefront` prefix (the binary strips its `BasePath`). Errors are
RFC 9457 `application/problem+json`. Every `POST` and `PATCH` requires the
page's `Idempotency-Key` (except the safe batch estimate and the bulk quote, which write nothing) (a fresh one per user submit, reused on retry; missing:
400 `idempotency-key-required`). The BFF stores nothing: it forwards a key minted
from (route, subject, page key), relays `Idempotency-Replayed: true` when the
provider replayed, and passes the provider's 409 `idempotency-key-reused`
through unchanged ([ADR 0006](docs/adr/0006-adopt-the-fleet-rest-api-guideline.md)).
Lists answer `{items, nextCursor}` and take `limit` and `cursor`;
cart and shopper ids ride in the `b2b_state` cookie (state, not
authentication) — there is no server-side session store.

| Method and path | Composes |
| --- | --- |
| `GET /products`, `GET /products/{id}`, `GET /categories` | product-discovery (+ pricing) |
| `POST /products/{id}/delivery-date-quotes` | delivery-promise (+ pricing) |
| `POST /delivery-estimates` (batch, up to 50 items, advisory; no Idempotency-Key needed, [ADR 0007](docs/adr/0007-batch-delivery-estimates-capacity-band-and-consolidated-tier.md)) | delivery-promise |
| `POST /quick-orders` (up to 50 lines into the cart in one submit; keyed, not atomic, [ADR 0008](docs/adr/0008-quick-order-and-bulk-quote.md)) | shopping-cart |
| `POST /bulk-quotes` (delivery estimates, tier charges and totals for a basket; a safe POST, no Idempotency-Key, [ADR 0008](docs/adr/0008-quick-order-and-bulk-quote.md)) | delivery-promise + pricing |
| `GET /carts`, `POST /carts`, `GET /carts/{id}` | shopping-cart |
| `POST /carts/{id}/lines`, `PATCH`/`DELETE /carts/{id}/lines/{item}` | shopping-cart |
| `PUT /carts/{id}/destination`, `POST /carts/{id}/delivery-quotes`, `PUT /carts/{id}/delivery-selection` | shopping-cart + delivery-promise + pricing |
| `POST /checkout`, `GET /checkout/{id}`, `POST /checkout/{id}/confirmations` | checkout |
| `GET /orders`, `GET /orders/{id}`, `POST /orders/{id}/cancellations` | customer-ordering |
| `POST /shoppers`, `POST /sessions`, `GET /me`, `POST /me/addresses` | customer-ordering (addresses pass through unlogged) |

## Helm chart

The chart is `charts/b2b-storefront-bff` (one `api` Deployment and Service). It
refuses to render without the six `config.*Url` base URLs of the sibling
services it composes (the failure names the value):

```sh
helm upgrade --install b2b-storefront-bff charts/b2b-storefront-bff \
  --namespace b2b-storefront-bff --create-namespace \
  --set config.productDiscoveryUrl=http://product-discovery.warehouse-systems.svc.cluster.local \
  --set config.deliveryPromiseUrl=http://delivery-promise.warehouse-systems.svc.cluster.local \
  --set config.shoppingCartUrl=http://shopping-cart.warehouse-systems.svc.cluster.local \
  --set config.checkoutUrl=http://checkout.warehouse-systems.svc.cluster.local \
  --set config.customerOrderingUrl=http://customer-ordering.warehouse-systems.svc.cluster.local \
  --set config.pricingUrl=http://pricing.warehouse-systems.svc.cluster.local
```

Values that matter: the six `config.*Url` values, `config.port` (must equal
`service.targetPort`), `config.cookieSecure`, the three `config.budget*Ms`
values and `config.shutdownDrainDelay` (endpoint-removal headstart; the chart
refuses a `terminationGracePeriodSeconds` shorter than drain + 20s); Ingress
and the Gateway API route are optional and off by default. The chart is
packaged by the CI `release` job as `oci://ghcr.io/iqvo/b2b-storefront-bff`.
Render invariants are asserted by `charts/b2b-storefront-bff/tests/` over the
`ci/` values files; linted in CI with `ct lint`.

## Local development / quality gate

Every CI sensor is a `make` target. `make help` lists them all.

| Command | What it runs |
| --- | --- |
| `make check` | format, vet, build, lint and unit tests (the pre-push gate) |
| `make check-fast` | fmt-check, vet, arch-test |
| `make check-all` | check + coverage + arch-test + bdd |
| `make coverage` | 90% gate over the domain, application, inbound adapters, REST client and config packages |
| `make mutation` | gremlins once per package of `MUTATION_FAST_PKGS` (`internal/domain/composition`, `internal/application/usecases`; CI `mutation-fast`) |
| `make prop` | property and model-based tests at 1000 checks (`PBT.md`) |
| `make arch-test` | hexagonal and BFF fitness tests |
| `make integration` | integration suites over fake upstreams (build-tagged) |
| `make vuln` | govulncheck |

Git hooks are managed by [lefthook](https://github.com/evilmartians/lefthook)
(`lefthook.yml`): pre-commit runs `fmt-check` + `vet` + `lint`; pre-push runs
`make check`. Activate once per clone: `lefthook install`.

## Tests

- **Unit** — `go test ./...` (composition domain: allowlist, budgets,
  idempotency, state, card-data rejection; handlers; `make test`).
- **Integration** — `cmd/api` integration suites: per-call budget behavior,
  upstream contract mapping and the shopper journey (`make integration`).
- **Coverage gate** — `make coverage`: ≥ 90% over the domain, application,
  inbound adapters, REST client and config packages.
- **Property and model-based** — rapid properties and the model-based
  `TestBuyerSessionModelProp` / `TestBreakerTransportModelProp` (`make prop`, `PBT.md`).
- **Mutation** — gremlins once per package of `MUTATION_FAST_PKGS`
  (`internal/domain/composition`, `internal/application/usecases`; `make mutation`,
  `MUTATION.md`); the exhaustive `mutation-full` covers `internal/domain`.
- **Architecture fitness** — `internal/architecture/`, including the BFF's
  own sensors (never log bodies, no card data, no in-org routes).

CI (`.github/workflows/ci.yml`) runs `lint`, `guide-lint`, `complexity`,
`test` (with the 90% coverage gate), `bdd`, `integration`, `mutation-fast`,
`api-lint`, `vuln`, `chart-tests` and `arch-test` on every push and PR
(`helm-lint` with `ct lint` on PRs); the exhaustive `mutation` job
(`scheduled.yml`) runs only on the weekly schedule or manual dispatch; `docker-publish` pushes the image
to GHCR on `main` once the gate jobs are green, and `release` then tags the
next version and publishes the chart.

## Architecture Decision Records

The ADR index lives at [docs/adr/](docs/adr/) — 9 decisions: the bounded
context, the design assumptions, the fleet observability standard, the
relaying of the category tree, delivery dates that carry the window's time
zone, the fleet REST guideline, batch delivery estimates, the quick order and
bulk quote, and the absence of agent surfaces in v0.1.0.

## License

MIT — see [LICENSE](LICENSE).
