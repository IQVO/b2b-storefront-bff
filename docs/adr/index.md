---
id: index
title: Architecture decision records
sidebar_label: ADR index
slug: /
sidebar_position: 0
---

# Architecture decision records

The decisions of `b2b-storefront-bff`, in the order they were taken. The ADR bodies are
immutable; a changed decision gets a new ADR that supersedes the old one. The
*Status* column is copied from each ADR's own status line.

| ADR | Title | Status |
| --- | --- | --- |
| [0001](/docs/adr/0001-b2b-storefront-bff-bounded-context) | B2B Storefront BFF is a bounded context of the storefront domain | Accepted (2026-12-06). Design source: warehouse-docs `storefront/model/model.yaml`, context `b2b-storefront-bff`. |
| [0002](/docs/adr/0002-b2b-storefront-bff-assumptions) | B2B Storefront BFF design assumptions | Accepted. Inherited from the shopper BFF at the fork (A1 to A8), plus A9 (a business buyer is a shopper) and A10 (a quote is advisory). |
| [0003](/docs/adr/0003-fleet-observability-standard) | Adopt the fleet observability standard (logs, metrics, traces) | Accepted (2026-10-29). |
| [0004](/docs/adr/0004-bff-relays-the-category-tree) | The BFF relays the category tree | Accepted (2026-10-29). |
| [0005](/docs/adr/0005-delivery-dates-carry-the-window-time-zone) | Delivery dates carry the window's time zone | Accepted (2026-10-30). |
| [0006](/docs/adr/0006-adopt-the-fleet-rest-api-guideline) | Adopt the fleet REST API guideline | Accepted (2026-11-01). Supersedes ADR 0002 A3. |
| [0007](/docs/adr/0007-batch-delivery-estimates-capacity-band-and-consolidated-tier) | Batch delivery estimates, the capacity band and the CONSOLIDATED tier | Accepted (2026-11-18). Refines ADR 0006 for one safe POST. |
| [0008](/docs/adr/0008-quick-order-and-bulk-quote) | Quick order and bulk quote | Accepted (2026-12-06). Refines ADR 0006. `POST /quick-orders` (keyed, not atomic, one cart line per hop) and `POST /bulk-quotes` (safe POST: batch estimates plus tier charges plus totals). |
| [0009](/docs/adr/0009-no-agent-surfaces-in-v0-1-0) | No agent surfaces in v0.1.0 | Accepted (2026-12-06). One binary, `cmd/api`; no MCP, A2A or shopping assistant. |
| [0010](/docs/adr/0010-fleet-observability-standard-v2) | Fleet observability standard v2 | Accepted (2026-12-25). Extends ADR 0003. |
