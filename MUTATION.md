# Mutation testing

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md` section 4. Tool: gremlins v0.6.0, settings in
> `.gremlins.yaml` (workers 1, timeout coefficient 30, thresholds efficacy 98 and mutant coverage 97).

## What runs where

| Where | Command | Packages |
|---|---|---|
| every PR and push (`mutation-fast` job, blocking, 30 min, `ulimit -v 4000000`) | `make mutation` | each package of `MUTATION_FAST_PKGS` in the Makefile, one `gremlins unleash` per package, the first failure fails the job: `./internal/domain/composition`, `./internal/application/usecases` |
| weekly (`mutation` job in scheduled.yml) | `gremlins unleash ./internal/domain` | the whole domain layer (the composition package) |
| locally | `make mutation` / `make mutation-full` | as above |

The Makefile variable is the single list: the CI job runs `make mutation`, so the two cannot drift.

## Thresholds were not live until wave 2

`.gremlins.yaml` held `efficacy: "98"` and `mutant-coverage: "97"`. gremlins v0.6.0 reads a quoted value as 0, so
the gate could never fail. Wave 2 measured every package first, then unquoted the same values (plain numbers, never
lowered).

## Per package (measured 2026-12-19, `go clean -testcache` first, private GOCACHE, macOS)

| Package | Before (develop) | After (this PR) | In the PR loop |
|---|---|---|---|
| `./internal/domain/composition` | 144 killed, 0 lived, 0 not covered: 100.00% / 100.00% | unchanged: 100.00% / 100.00% | yes (was already the mutation-fast package) |
| `./internal/application/usecases` | 123 killed, 2 lived, 3 not covered: 98.40% / 97.66% | 124 killed, 1 lived, 3 not covered: 99.20% / 97.66% | yes (new) |
| `./internal/adapters/outbound/rest` | 30 killed, 1 lived, 4 not covered: 96.77% / 88.57% | unchanged: 96.77% / 88.57% | no, see below |

Efficacy = killed / (killed + lived); mutant coverage = covered / all. Run time locally: composition ~3 min,
usecases ~6-12 min (machine load), rest ~1 min.

### `./internal/application/usecases`

- Killed by wave 2: `checkout.go:23` CONDITIONALS_BOUNDARY (`len(body) > 0` -> `>= 0`: an empty checkout body would
  be decoded and refused as invalid before the no-session check). `TestBuyerSessionModelProp` sends an empty body
  with and without a shopper and requires ErrNoSession first.
- Equivalent, LIVED: `bulk_quote.go:74:59` CONDITIONALS_BOUNDARY, `out[i].Tier < out[j].Tier` -> `<=` inside
  `sort.Slice` over the values of a map keyed by tier: tier names are unique, so no two elements compare equal and
  the order is the same.
- NOT COVERED (coverage-profile artefact, not a test gap): `quick_order.go:116:12`, `:118:12`, `:120:57`, the
  `case` expressions of the tagless `switch` in `addQuickLines`; `go test -cover` does not instrument `case`
  expressions, so gremlins never schedules them. The cases are exercised (`TestQuickOrderPartitionsEveryLineProp`,
  the session model's quick orders). A behaviour-preserving if-chain rewrite would lift the cap; it is a production
  change, so it is not part of this tests-only PR. These three cap mutant coverage at 97.66%, above the 97 gate.

### `./internal/adapters/outbound/rest` (breaker model, not gated on PRs)

The package now has a model-based test (`TestBreakerTransportModelProp`), but it cannot pass the mutant-coverage
gate honestly, so it stays out of `MUTATION_FAST_PKGS`:

- NOT COVERED `breaker.go:161:11`, `breaker.go:166:23` (x2): the `case` expressions of the tagless `switch` in
  `outcomeOf` (same artefact as above). Both cases are exercised, and the hand mutation "a cancelled request counts as
  failure" is killed by the model.
- NOT COVERED `breaker.go:22:24` ARITHMETIC_BASE: the constant `breakerCooldown = 10 * time.Second`; constant
  expressions are not instrumented either.
- LIVED `client.go:53:31` ARITHMETIC_BASE: `IdleConnTimeout: 90 * time.Second` of the wire transport, which sits
  under the otelhttp transport (unexported field), so no test can observe it without a production seam.

4 of 35 mutants not covered cap the package at 88.57% mutant coverage, far below 97, so adding it to the PR loop
would only turn the job red. An if-chain rewrite of `outcomeOf` plus a seam for the transport settings would lift
it; both are production changes (OPEN DECISION for the owner).
