# business.feature — what only the business storefront has: the quick order
# (a pasted list of lines into the cart in one submit) and the bulk delivery
# quote, through the real router over the scripted upstream.
Feature: The business buyer's quick order and bulk quote

  Scenario: A quick order opens a cart and adds every line
    Given the upstream answers "POST /carts" with status 201 and body {"cartId":"c9"}
    And the upstream answers "POST /carts/c9/lines" with status 200 and body {}
    When the page sends "POST /api/b2b-storefront/quick-orders" with body {"lines":[{"catalogItemId":"p1","quantity":12},{"catalogItemId":"p2","quantity":90}]} and an Idempotency-Key
    Then the edge answers status 200
    And the edge answers with body {"cartId":"c9","added":[{"catalogItemId":"p1","quantity":12},{"catalogItemId":"p2","quantity":90}],"rejected":[]}
    And 3 upstream calls were made
    And the last upstream call carries a minted Idempotency-Key that is not "k-bdd"

  Scenario: A line the cart refuses is reported, not hidden
    Given the page holds the state cookie "c=c1&s=s1"
    And the upstream answers "POST /carts/c1/lines" with the problem status 422 and body {"type":"/problems/item-unavailable"}
    When the page sends "POST /api/b2b-storefront/quick-orders" with body {"lines":[{"catalogItemId":"p1","quantity":5}]} and an Idempotency-Key
    Then the edge answers status 200
    And the edge answers with body {"cartId":"c1","added":[],"rejected":[{"catalogItemId":"p1","quantity":5,"status":422,"problem":{"type":"/problems/item-unavailable"}}]}

  Scenario: A quick order without an Idempotency-Key is refused before any upstream call
    When the page sends "POST /api/b2b-storefront/quick-orders" with body {"lines":[{"catalogItemId":"p1","quantity":5}]} and no Idempotency-Key
    Then the edge answers status 400
    And the edge answers the problem "idempotency-key-required"
    And no upstream was called

  Scenario: A bulk quote prices the delivery of a basket without a cart
    Given the upstream answers "POST /delivery-estimates" with status 200 and body {"estimates":[]}
    And the upstream answers "GET /delivery-charge-schedules/current" with status 200 and body {"tiers":[{"tier":"STANDARD","charge":{"amount":"0.00","currency":"USD"}}]}
    When the page sends "POST /api/b2b-storefront/bulk-quotes" with body {"postalPrefix":"787","items":[{"catalogItemId":"p1","quantity":120},{"catalogItemId":"p2","quantity":30}]} and no Idempotency-Key
    Then the edge answers status 200
    And the edge answers with body {"postalPrefix":"787","lines":2,"units":150,"delivery":{"estimates":[]},"charges":[{"tier":"STANDARD","charge":{"amount":"0.00","currency":"USD"}}]}

  Scenario: An invalid bulk quote is refused before any upstream call
    When the page sends "POST /api/b2b-storefront/bulk-quotes" with body {"postalPrefix":"787","items":[]} and no Idempotency-Key
    Then the edge answers status 422
    And the edge answers the problem "validation-failed"
    And no upstream was called
