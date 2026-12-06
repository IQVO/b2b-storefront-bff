---
paths:
  - "internal/adapters/**/kafka/**"
  - "internal/adapters/outbound/events/**"
  - "apis/asyncapi*"
---

# Cross-service integration events (Kafka)

b2b-storefront-bff PUBLISHES nothing and CONSUMES nothing: it is a read/compose
edge with no database and no outbox. No Kafka adapter packages exist in this repo; the CloudEvents helper
template (`templates/cloudevents/`) is kept for the fitness tests and stays
UNUSED at runtime (docs/adr/0002).

If an event is ever added, the fleet rule applies unchanged:

## Events: CloudEvents 1.0 is MANDATORY

Every Kafka message is a CloudEvents 1.0 event in structured content mode,
built and decoded only through the helper generated from
`templates/cloudevents/cloudevents.go.tmpl`:
`type` = `com.retailnetwork.storefront.b2b-storefront-bff.<entity>.<EventName>`,
`source` = `/retailnetwork/b2b-storefront-bff`, `dataschema` =
`urn:retailnetwork:b2b-storefront-bff:events:<EventName>:v1`, topics
`retailnetwork.b2b-storefront-bff.events` / `.analytics`. No flat envelope, no
envelope toggle (`TestNoEventEnvelopeToggleOrFlatEnvelope`). Consumers dispatch
on the full `type`, dedupe on `id`, and take the consumer group id from
configuration, never an inline literal. Never produce or consume a `warehouse.*` topic.

### Published types

None.

### Consumed types

None.
