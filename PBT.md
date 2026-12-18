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
| `TestBreakerTransportFollowsItsStateMachineProp` | `internal/adapters/outbound/rest` | TestBreakerTransportFollowsItsStateMachineProp: against a reference model, a random interleaving of requests (to two hosts, with success, client error, server error, transport failure and abandoned outcomes) and clock steps always |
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

- Aggregates and consumers not listed above have example and BDD tests only; they are the next targets.
- Projector replay and database-backed behaviour: integration tests (testcontainers) cover them.

## Findings

- Bug (fixed, own seed): `Gateway.GetOrder` panicked (nil-map write) when the order service answered the JSON literal `null` and tracking answered a success. A `null` order is now an unreadable answer (503 upstream-unavailable), like an array. Found by `FuzzGetOrderComposition`; regression test `TestGetOrderOfANullAnswerIsUnavailable` and seed in `internal/application/usecases/testdata/fuzz/FuzzGetOrderComposition/`.
- Bug (fixed, kit): `decodeStrict` used `dec.More()` to reject trailing data, which is false before a closing bracket, so `{}}` was accepted; the second token must now be EOF.
- Observation O1: `composition.MintKey` separates its three fields with a NUL byte, so it is injective only for NUL-free inputs. Every caller passes a route, an id validated by `ValidID` and a client key validated by `ValidClientKey` (visible ASCII), so no collision is reachable; the property draws from those domains. Not changed.
- Observation O2: `composition.ValidWebBase` accepts a base ending in a bare `#` (`http://h#`: `url.Parse` leaves Fragment empty), and `ContinueURL` then appends its path after the `#`, so the link reads as a fragment. The base is operator configuration, not user input; the fuzz oracle skips that one shape. Not changed.
