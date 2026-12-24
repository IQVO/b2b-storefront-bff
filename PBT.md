# Property-based and fuzz tests

> Fleet rule: `.claude/rules/fleet/property-and-fuzz-testing.md`. Run: `make prop` (rapid, 1000 checks), `make fuzz-smoke` (every `Fuzz*`, 10s each).

## Fuzz targets (Go native fuzzing)

| Target | Package | Contract |
|---|---|---|
| `FuzzDecodeCursor` | `internal/adapters/inbound/http/page` | FuzzDecodeCursor: any string is either rejected with ErrInvalidCursor or decodes to a position with a non-empty id that re-encodes to a cursor decoding to the same position. |
| `FuzzLimitAndCursorQuery` | `internal/adapters/inbound/http/page` | FuzzLimitAndCursorQuery: any raw query string never panics the query readers, and Limit only ever returns a value inside 1..MaxLimit. |
| `FuzzDoKeepsTheConfiguredHost` | `internal/adapters/outbound/rest` | FuzzDoKeepsTheConfiguredHost: whatever path, query and body a call carries, the request Do builds never leaves the configured upstream host and never panics; the answer's status and body come back as the upstream sent them. |
| `FuzzDecodeStrictAcceptsOnlyOneJSONValue` | `internal/application/usecases` | FuzzDecodeStrictAcceptsOnlyOneJSONValue: any bytes either decode or are rejected; an accepted document is one JSON value (trailing data, including a stray closing bracket, is never accepted), or empty (documented: an absent docume |
| `FuzzDeliveryDatesComposition` | `internal/application/usecases` | FuzzDeliveryDatesComposition: any quote and any charge schedule bytes from the upstream either compose into an answer that is one JSON object (postalPrefix, a tiers array, an unavailable array) or fail as upstream-unavailable; nev |
| `FuzzBulkQuoteComposition` | `internal/application/usecases` | FuzzBulkQuoteComposition: any estimate and schedule bytes either compose into one JSON object with a charges array or fail as upstream-unavailable; the estimate travels under "delivery" as the same JSON value. |
| `FuzzGetOrderComposition` | `internal/application/usecases` | FuzzGetOrderComposition: any order, tracking and checkout-session bytes either join into one JSON document or fail as upstream-unavailable; the answer always parses and, when the order reply was an object, keeps its fields. |
| `FuzzStateAdoptionFromAnswers` | `internal/application/usecases` | FuzzStateAdoptionFromAnswers: any upstream answer body to the use cases that remember an id: the state they set only ever holds valid ids, and the answer they relay is the upstream's own. |
| `FuzzRequestBodies` | `internal/application/usecases` | FuzzRequestBodies: any request body handed to every use case that reads one: no panic; a refusal is ErrInvalid (or the session error) with no upstream call at all; whatever reaches the cart or checkout service is a body the edge a |
| `FuzzValidIDNeverAltersAPath` | `internal/domain/composition` | FuzzValidIDNeverAltersAPath: any string either is refused or is a single, plain path segment: it needs no escaping, holds none of the characters that start a verb, query, fragment or traversal, and survives path cleaning. |
| `FuzzDecodeState` | `internal/domain/composition` | FuzzDecodeState: any cookie value decodes without panic into ids that are empty or valid, and the decoded state is a fixed point of Encode then DecodeState. |
| `FuzzAllowedNeverReachesAnOddPath` | `internal/domain/composition` | FuzzAllowedNeverReachesAnOddPath: any call is judged without panic, and one that is allowed names a service's own route with a plain path: absolute, no empty or dot segment, no escape, query, fragment or control character. |
| `FuzzValidWebBaseAndContinueURL` | `internal/domain/composition` | FuzzValidWebBaseAndContinueURL: any base is judged without panic; for an accepted one the hand-off link parses and keeps the base's scheme and host, and carries the cart id back unchanged. |
| `FuzzPostalPrefixOf` | `internal/domain/composition` | FuzzPostalPrefixOf: never panics; a prefix is exactly three upper-case ASCII letters or digits and is stable. |
| `FuzzLooksLikeCardNumber` | `internal/domain/composition` | FuzzLooksLikeCardNumber: never panics; a number it recognises is 13..19 digits (spaces and dashes aside) that pass Luhn. |
| `FuzzEdgeKeyAndCookie` | `internal/adapters/inbound/http` | FuzzEdgeKeyAndCookie (wave 2): any Idempotency-Key header, state cookie and body on every keyed route never panics the router; a NUL body is malformed-request ahead of the key guard; a missing key is idempotency-key-required and an off-shape one (spec: 1..128 visible ASCII) idempotency-key-invalid, both with no upstream call; a passed request sends commands only with a minted key; a cookie the BFF sets holds only valid ids and is its own encoding. |
| `FuzzValidateLinesAndReorder` | `internal/domain/composition` | FuzzValidateLinesAndReorder: arbitrary line lists never panic either rule; a reorder plan is always a valid cart. |

## Properties (pgregory.net/rapid)

| Test | Package | Property |
|---|---|---|
| `TestCursorRoundTripProp` | `internal/adapters/inbound/http/page` | TestCursorRoundTripProp: Decode(Encode(p)) == p for every position with a non-empty id. |
| `TestPagesConcatenateToTheFullListProp` | `internal/adapters/inbound/http/page` | TestPagesConcatenateToTheFullListProp: walking a keyset-ordered collection page by page returns every row once, in order, never more than `limit` per page, and ends on a page without a cursor. |
| `TestLimitProp` | `internal/adapters/inbound/http/page` | TestLimitProp: Limit accepts exactly the integers 1..MaxLimit and rejects everything else. |
| `TestDoMapsACallToItsRequestProp` | `internal/adapters/outbound/rest` | TestDoMapsACallToItsRequestProp: the outbound request goes to the call's service base (scheme and host as configured, the base path joined with the call path once), with the call's method, the whole query, the body and the page-de |
| `TestDoRelaysTheAnswerProp` | `internal/adapters/outbound/rest` | TestDoRelaysTheAnswerProp: whatever the upstream answers, a Reply carries its status, content type and the exact body bytes; Replayed is true only for the header value "true"; a non-2xx answer is a Reply, not an error. |
| `TestDoCapsTheAnswerSizeProp` | `internal/adapters/outbound/rest` | TestDoCapsTheAnswerSizeProp: an answer of at most maxReplyBytes is relayed whole; one byte more is refused, never truncated. |
| `TestDoReportsFailuresWithoutAnAnswerProp` | `internal/adapters/outbound/rest` | TestDoReportsFailuresWithoutAnAnswerProp: a transport error comes back as that error and an empty Reply; a call for a service the client has no base for is the allowlist refusal. |
| `TestBreakerTransportModelProp` (+ `...Coverage`) | `internal/adapters/outbound/rest` | Model-based (wave 2, replaces wave 1's `TestBreakerTransportFollowsItsStateMachineProp`): requests to two hosts with every outcome, requests issued while another request to the same host is in flight (a probe in flight refuses them; failures that trip the circuit make the first request's outcome late and ignored), failure bursts and clock steps agree with a closed/open/probing model on refusals (ErrCircuitOpen naming the host, wire never reached), on the wire answer coming back unchanged, and on what each host remembers. |
| `TestBuyerSessionModelProp` (+ `...Coverage`) | `internal/application/usecases` | Model-based (wave 2): a buyer session over a simulated upstream (register, login, me, cart, lines, quick order, checkout, confirmation, order read, retry, page-key reuse under another cookie, cookie edits, outages) matches the model on every answer, error, cookie update, upstream hop and Idempotency-Key, and on what the services hold. See "Model-based coverage". |
| `TestActorSubjectProp` | `internal/application/usecases` | TestActorSubjectProp: the owner part of a minted key is the shopper, else the cart, else "anonymous". |
| `TestUpstreamAnswersAreRelayedUntouchedProp` | `internal/application/usecases` | TestUpstreamAnswersAreRelayedUntouchedProp: for every relaying use case the reply handed back is the upstream's own (status, content type, body, replay flag), whatever it holds; the call is on the allowlist, and a command carries  |
| `TestQueryForwardingProp` | `internal/application/usecases` | TestQueryForwardingProp: a collection read forwards only its declared parameters, never an empty one, with the first value of a repeated one; the shopper defaults to the cookie's. |
| `TestEstimateRequestsAreMappedOrRefusedProp` | `internal/application/usecases` | TestEstimateRequestsAreMappedOrRefusedProp: a delivery estimate and a bulk quote forward exactly the validated postal prefix and items as the producer's request, in order; an invalid request is an ErrInvalid before any call. |
| `TestQuickOrderPartitionsEveryLineProp` | `internal/application/usecases` | TestQuickOrderPartitionsEveryLineProp: a quick order relays one cart command per line in request order and sorts each line into added or rejected exactly once, whatever the cart service answers: a refusal keeps its status and its  |
| `TestStateAdoptionOnlyTakesValidIDsProp` | `internal/application/usecases` | TestStateAdoptionOnlyTakesValidIDsProp: a use case that remembers an id from the upstream answer sets the state exactly when the answer is a success carrying a valid id there; it keeps every other field of the state and relays the |
| `TestGetOrderJoinsTrackingAndTotalsProp` | `internal/application/usecases` | TestGetOrderJoinsTrackingAndTotalsProp: the order document keeps every field the upstream sent and gains "tracking" exactly when the tracking answer is a success holding JSON, and "totals" exactly when the cookie's checkout sessio |
| `TestBulkQuoteComposesTheBasketProp` | `internal/application/usecases` | TestBulkQuoteComposesTheBasketProp: the quote page answer carries the postal prefix, the number of lines, the total units of the basket, the provider's estimate untouched, and one charge per tier of the schedule ordered by tier na |
| `TestConfirmCheckoutNeverForwardsCardDataProp` | `internal/application/usecases` | TestConfirmCheckoutNeverForwardsCardDataProp: a confirmation reaches the payment saga only when it is exactly the PSP token (1..256 characters, not a card number) and no card-shaped field in any letter case; then the caller's byte |
| `TestBodyLimitsOfCancelAndLoginProp` | `internal/application/usecases` | TestBodyLimitsOfCancelAndLoginProp: a cancellation needs a reason of 1..200 bytes and a login an e-mail of 1..254 bytes; nothing else in the body; refusals are ErrInvalid with no upstream call. |
| `TestDecodeStrictRefusesWhatFollowsTheDocumentProp` | `internal/application/usecases` | TestDecodeStrictRefusesWhatFollowsTheDocumentProp: a document followed by anything but white space, or holding an unknown field, is refused; the document alone decodes to what was encoded. |
| `TestValidIDMatchesItsDocumentedShapeProp` | `internal/domain/composition` | TestValidIDMatchesItsDocumentedShapeProp: ValidID accepts exactly 1..128 characters of [A-Za-z0-9._-] starting with an alphanumeric, and nothing it accepts can alter an upstream path. |
| `TestStateCookieRoundTripProp` | `internal/domain/composition` | TestStateCookieRoundTripProp: a state whose fields are empty or valid ids survives Encode then DecodeState. |
| `TestDecodeStateNeverCarriesAnInvalidIDProp` | `internal/domain/composition` | TestDecodeStateNeverCarriesAnInvalidIDProp: whatever the cookie holds, every id of the decoded state is empty or valid, and decoding what was decoded changes nothing. |
| `TestMintKeyProp` | `internal/domain/composition` | TestMintKeyProp: the minted key is deterministic, is itself an acceptable client key of fixed shape, and two different (route, subject, clientKey) triples never mint the same key (the field separator cannot be forged). |
| `TestValidClientKeyProp` | `internal/domain/composition` | TestValidClientKeyProp: 1..128 visible ASCII characters, nothing else. |
| `TestDiffLinesTurnsCurrentIntoDesiredProp` | `internal/domain/composition` | TestDiffLinesTurnsCurrentIntoDesiredProp: applying the operations to the current lines gives exactly the desired lines; the operations are minimal (nothing for a line already as desired), disjoint and sorted; and diffing a cart ag |
| `TestValidateLinesProp` | `internal/domain/composition` | TestValidateLinesProp: ValidateLines accepts exactly at most 50 lines, each with a valid id of at most 64 characters appearing once and a quantity of 1..99; every refusal is an ErrInvalid. |
| `TestValidateLinesQuantityBoundsProp` | `internal/domain/composition` | TestValidateLinesQuantityBoundsProp: with everything else valid, a quantity is accepted exactly within 1..MaxLineQuantity. |
| `TestValidateLinesCapProp` | `internal/domain/composition` | TestValidateLinesCapProp: the number of distinct lines is capped at MaxCartLines, the empty cart is valid. |
| `TestReorderLinesMatchesItsModelProp` | `internal/domain/composition` | TestReorderLinesMatchesItsModelProp: the plan merges an order's lines per item in first-appearance order, ignores lines without a positive quantity, cuts to MaxCartLines (Dropped counts the rest) and caps quantities at MaxLineQuan |
| `TestUnavailableReasonProp` | `internal/domain/composition` | TestUnavailableReasonProp: not found beats not purchasable beats out of stock; "" exactly when the product can be bought. |
| `TestPriceAdjustedProp` | `internal/domain/composition` | TestPriceAdjustedProp: false when either price is unknown, otherwise exactly when the prices differ. |
| `TestRankOffersIsATotalDeterministicOrderProp` | `internal/domain/composition` | TestRankOffersIsATotalDeterministicOrderProp: the ranking is a permutation of the input numbered 1..n, ordered by (earliest day, known charge before unknown then lowest, latest day, tier speed, offer id), independent of the order  |
| `TestAssessCheckoutProp` | `internal/domain/composition` | see the test's doc |
| `TestContinueURLProp` | `internal/domain/composition` | TestContinueURLProp: for a valid web base the hand-off link keeps the base's scheme, host and path, points to the checkout page when the cart is ready and to the cart page otherwise, carries the cart id as its only query parameter |
| `TestValidWebBaseRefusesRedirectingPartsProp` | `internal/domain/composition` | TestValidWebBaseRefusesRedirectingPartsProp: user info, a query or a fragment appended to a valid base make it invalid. |
| `TestPostalPrefixOfProp` | `internal/domain/composition` | TestPostalPrefixOfProp: the prefix is the first three ASCII letters or digits of the code, upper-cased; fewer than three and there is none; a prefix is its own prefix. |
| `TestLooksLikeCardNumberProp` | `internal/domain/composition` | TestLooksLikeCardNumberProp: every Luhn-valid 13..19 digit number is recognised, with spaces and dashes between the digits; changing one digit, dropping or adding digits beyond the range, or any other character, is not. |
| `TestIsCardFieldNameIgnoresCaseProp` | `internal/domain/composition` | TestIsCardFieldNameIgnoresCaseProp: every card key is recognised in any letter case, and a name that is not one is not. |
| `TestAllowlistProp` | `internal/domain/composition` | TestAllowlistProp: every listed route is allowed when its ids are valid, for its own service only; a route with an extra segment, a different method, or a path-altering id is refused. |
| `TestAllowedRoutesIsACopyProp` | `internal/domain/composition` | TestAllowedRoutesIsACopyProp: editing what AllowedRoutes returns does not edit the allowlist. |
| `TestBudgetsProp` | `internal/domain/composition` | TestBudgetsProp: For gives each class its own budget and an unknown class the command budget; Validate refuses exactly the budgets with a non-positive class. |
| `TestReplyOKIsExactlyTheSuccessClassProp` | `internal/domain/composition` | TestReplyOKIsExactlyTheSuccessClassProp: OK is true for 200..299 and for nothing else. |

## Not covered, and why

- The BFF has no aggregate, no database, no Kafka consumer and no projection: every package is classified in "Model-based coverage" below.
- `internal/adapters/inbound/requestlog`, `internal/adapters/outbound/telemetry`, `internal/config`: wiring and logging, class E (example tests and the log-hygiene fitness tests).

## Findings

- Bug (fixed, own seed): `Gateway.GetOrder` panicked (nil-map write) when the order service answered the JSON literal `null` and tracking answered a success. A `null` order is now an unreadable answer (503 upstream-unavailable), like an array. Found by `FuzzGetOrderComposition`; regression test `TestGetOrderOfANullAnswerIsUnavailable` and seed in `internal/application/usecases/testdata/fuzz/FuzzGetOrderComposition/`.
- Bug (fixed, kit): `decodeStrict` used `dec.More()` to reject trailing data, which is false before a closing bracket, so `{}}` was accepted; the second token must now be EOF.
- Observation O1: `composition.MintKey` separates its three fields with a NUL byte, so it is injective only for NUL-free inputs. Every caller passes a route, an id validated by `ValidID` and a client key validated by `ValidClientKey` (visible ASCII), so no collision is reachable; the property draws from those domains. Not changed.
- Observation O2: `composition.ValidWebBase` accepts a base ending in a bare `#` (`http://h#`: `url.Parse` leaves Fragment empty), and `ContinueURL` then appends its path after the `#`, so the link reads as a fragment. The base is operator configuration, not user input; the fuzz oracle skips that one shape. Not changed.

## Model-based coverage

Wave 2 (fleet rule sections 1-2). The BFF stores nothing: its only domain package is pure rules, and the state
that changes over time is the buyer's cookie (`composition.State`) as the use cases rewrite it, plus the
per-host circuit breaker of the upstream client. Those two get the model-based tests.

| Package | Class | Test |
|---|---|---|
| `internal/domain/composition` (allowlist, assess, budget, call, card, destination, handoff, idempotency, lines, ranking, reorder, state) | B (pure policies, value objects) + D (`DecodeState`, `ValidID`, `PostalPrefixOf`, `LooksLikeCardNumber`, `ValidWebBase`, `Allowed`, lines) | wave 1 properties (invariants, round trips, reference oracles: table above) and 7 fuzz targets. `State` has no command methods (a value encoded into the cookie), so the package has no class-A aggregate. Mutation 100% / 100% (MUTATION.md). |
| `internal/application/usecases` (the `Gateway`: the buyer-session state machine) | A (application layer) | `TestBuyerSessionModelProp` + `TestBuyerSessionModelPropCoverage` (new) |
| `internal/adapters/outbound/rest`, breaker (`breakerTransport`, `hostBreaker`) | A (stateful adapter) | `TestBreakerTransportModelProp` + `...Coverage` (upgraded from wave 1) |
| `internal/adapters/outbound/rest`, client (`Client.Do`) | B + D | wave 1 properties + `FuzzDoKeepsTheConfiguredHost` |
| `internal/adapters/inbound/http` | D (router: Idempotency-Key header, state cookie, bodies) | `FuzzEdgeKeyAndCookie` (new); use case bodies via `FuzzRequestBodies` |
| `internal/adapters/inbound/http/page` | B + D | wave 1 (cursor round trip, page walk, limit) |
| `internal/adapters/inbound/requestlog`, `internal/adapters/outbound/telemetry`, `internal/config`, `internal/application/ports` | E | logging, wiring, one interface: example and fitness tests only |

### `TestBuyerSessionModelProp` (application layer)

- Environment, not model: `sessWorld` (session_world_test.go) simulates customer-ordering (shoppers, orders),
  shopping-cart and checkout. It mints server ids and, like the fleet's producers, stores every final (non-5xx)
  answer of a keyed command under its Idempotency-Key and answers a repeat with the stored reply marked Replayed.
- Model: the cookie, sets of what the services should hold (e-mails, carts with their distinct items, checkout
  sessions and their order, orders) and, per (route, owner, page key) triple, the first keyed answer.
- Actions: register, login (incl. unknown and empty e-mail), me, createCart, addLine (cookie cart, unknown cart,
  malformed id, an item no longer sold), quickOrder (1..3 lines at quantities 1/7/99 with and without a cart in
  the cookie, and refused forms: no lines, 0 or 100, a repeated item), openCheckout (no shopper, no cart, malformed
  or missing address, a cart without lines), confirm (unknown, placed, malformed id, a card number as token),
  getOrder (known, unknown, malformed; with or without the totals of the cookie's checkout), `retry` (the last
  submit again: same cookie, page key and body), `reuse` (the same page key and body under the current cookie:
  same owner replays, another owner is a new command), `outage` (the next upstream call fails: refused connection
  is upstream-unavailable, the route budget upstream-timeout), `tamper` (each cookie field kept, cleared, an
  unknown id, or a malformed id the decoder must drop) and `advance` (the next happy-path submit through the same
  checked code, so the deep states are reached).
- Postconditions on every call: the error (`errors.Is` ErrInvalid / ErrNoSession / ErrUpstreamUnavailable /
  ErrUpstreamTimeout; a refusal reaches no upstream and answers nothing), status, Replayed flag, the stored body on
  a replay, whether the cookie is set and to exactly what, minted ids fresh, the exact list of upstream hops, no key
  on a read, the cart body owning the cart to the cookie's shopper, the quick-order answer (cart, added, rejected
  with status and problem) and the order document (tracking; totals exactly when the cookie's session placed it).
- Idempotency: a BFF publishes no CloudEvents, so the "event" postcondition is the upstream request log. Every hop
  of a submit carries the key its (route, owner, page key) triple minted before, or a key no other triple ever got;
  a retry replays every hop (stored answer, Replayed, no new upstream state). Invariant: the services hold exactly
  the model's counts (shoppers, carts, lines, sessions, orders, stored answers) and the cookie is its own encoding.
- The coverage twin pools 3 runs at the default 100 checks (the deepest outcomes, a confirmation replayed or an
  order read with its totals, sit five submits deep) and requires every action, 36 outcomes and 6 cookie states;
  `-count=300` showed no miss.
- Hand mutations (`go test -overlay`), all killed: hop keys collapse, owner prefers the cart, login drops the
  cookie, totals of any order, cart not owned, checkout ignores the cookie cart, reads carry keys, Replayed dropped,
  quick-order cart not remembered, timeout reported as unavailable, an empty checkout body decoded (ErrInvalid
  before ErrNoSession; the same test kills the gremlins survivor `checkout.go:23`).

### `TestBreakerTransportModelProp` (upgrade of wave 1)

Wave 1's model never had a request in flight while another arrived, so it never checked "a probe in flight refuses
everything else" nor an outcome arriving after a trip, and it had no coverage twin. The upgrade issues nested
requests from inside the wire (as parallel callers do), checks the answer and error identity of every admitted
request, and requires both refusal kinds, every probe outcome, a trip and every late outcome (a `race` action trips
the circuit while a request is in flight; `-count=1000` of the twin showed no miss). Hand mutations
killed: probe in flight admitted, neutral probe restarts the cooldown, a late outcome closes, a cancelled request
counts as failure, a probe success keeps the failure count.

### `FuzzEdgeKeyAndCookie`

Hand mutation killed: the key guard accepting an off-shape key. Its first run hit the guard order (rejectNUL runs
ahead of the key guard, so a NUL body is malformed-request whatever the key): that is the documented middleware
order, the oracle states it, and the input is kept as a seed.

### Observations (wave 2)

- Observation O3: the owner part of a minted upstream key is the shopper, else the cart, else the constant
  `anonymous`. Every anonymous `POST /carts` (and an anonymous quick order's cart hop) shares that owner, so two
  anonymous browsers that send the same page Idempotency-Key get the same upstream key, and the second is handed
  the first one's stored answer (its cart id). Page keys are fresh client-side random values, so it takes a key
  collision or a client re-using someone else's key. Not changed (contract of the key derivation); for the owner.
- Observation O4: a retry after the cookie changed in between (a sign-in, another tab) is a new command when the
  owner changed (e.g. a second cart) and a replay when it did not; on a replay the cookie adopts the stored id on top
  of the current cookie (a replayed sign-up keeps the current cart). Documented derivation; the model pins both.
