# Example workspace

A fictional food and grocery delivery platform: 3 frontends, 20 backend services, and 13 servers in 18 repositories, owned by
nine teams, running in two prod clusters and one stage cluster.

```sh
./bin/dustloom check --strict examples/Projects
./bin/dustloom index examples/Projects
./bin/dustloom ui    examples/Projects
```

## What it shows

| Pattern | Where |
|---------|-------|
| Several frontends: one through the gateway, one partly around it, one with its own BFF | `customer-web`, `courier-pwa`, `merchant/` |
| Monorepos with several entities in one `.loom` | `merchant/`, `payments/`, `data-platform/` |
| A server owned by a service team, declared in its repo | `payments-db` in `payments/`, `search-mongo` in `search/` |
| One Postgres server shared by several databases | `pg-core`: `identity`, `catalog`, `pricing`, `loyalty` |
| Choreography over Kafka: an order moves through five services by events | `orders.*`, `merchant.*`, `dispatch.*`, `deliveries.*`, `payments.*` |
| A topic exchange with fan-out by routing key | `notifications` exchange on `rabbit-jobs` |
| A work queue on the default exchange | `menu-imports`: `merchant-bff` → `menu-importer` |
| A prod-only service, linked only in prod | `eta`, linked with `env: [prod]` from `search`, `dispatch`, `tracking` |
| A stage-only experiment | `recs`, linked with `env: [stage]` from `api-gateway` |
| Services in one prod region only | `merchant-bff`, `payouts`, `notifications`, `event-sink`, … (prod-eu) |

## The order flow

```text
customer-web ─HTTP→ api-gateway ─HTTP→ orders ─HTTP→ cart, pricing, payments ─HTTP→ fraud
orders ─PUBLISHES→ kafka-events: orders.placed
  merchant-bff  consumes orders.placed,             produces merchant.order-decisions
  orders        consumes merchant.order-decisions,  produces orders.accepted
  dispatch      consumes orders.accepted,           produces dispatch.courier-assigned
  tracking      consumes dispatch.courier-assigned, produces deliveries.status-changed
  orders        consumes deliveries.status-changed, produces orders.delivered
  loyalty, payouts, event-sink consume orders.delivered
orders ─PUBLISHES→ rabbit-jobs (notifications exchange) ←CONSUMES─ notifications
```

## Questions to try

```sh
./bin/dustloom trace examples/Projects redis-geo --up          # who breaks if live positions are lost
./bin/dustloom trace examples/Projects customer-web            # everything the customer site depends on
./bin/dustloom trace examples/Projects api-gateway --env stage # stage includes recs but not eta
./bin/dustloom usage examples/Projects orders.delivered        # one producer, several consumers
./bin/dustloom usage examples/Projects merchant_balances       # who writes and reads a ledger table
./bin/dustloom show  examples/Projects app merchant-bff        # the busiest BFF
```
