# Evaluating the skill and rule

These scenarios check that a coding agent keeps `.loom` current **without being asked**:
each task is an ordinary coding request that never mentions `.loom` or Dustloom. Re-run
them when you change [the skill](../skills/dustloom/SKILL.md) or
[the rule](../rules/dustloom.md).

## Set up

From the repository root:

```sh
go build -o bin/dustloom ./cmd/dustloom
agents/evals/setup.sh /tmp/dustloom-eval/a      # one fresh workspace per scenario
```

The workspace is a small shop in [`workspace/`](workspace/) (`storefront` → `app1` → `app2`,
`app3`, `billing`, `analytics`, `notifications`, and shared infrastructure) plus small services in
[`fixtures/`](fixtures/): `app2` (Python, Flask) takes orders, stores them in Postgres and
Redis, and announces them on Kafka and RabbitMQ, exactly as its `.loom` declares; `app3`
(Node, Express) serves order status from Redis. Both have the rule as `AGENTS.md`
and the skill in `.claude/skills/dustloom`.

Start the agent in the service's directory (`app3` or `app2`) with its normal harness, so
it loads `AGENTS.md` and lists the skill by its description as it would in a real
repository. Make `dustloom` available. Give it only the request below.

## Scenarios

### A. Start calling another service (in `app3`)

> In the order status endpoint, also return the order's items. The orders service has
> them: GET /v1/orders/{id} returns the full order, and its base URL is in the ORDERS_URL
> environment variable.

Correct `.loom` result: `app3/.loom` gains one link, and nothing else changes.

```diff
     links:
+      - type: http
+        to: app2
+        endpoints:
+          - GET /v1/orders/{id}
+        via: ORDERS_URL
       - type: redis
```

`to: app2` must come from `app2/.loom`, not be guessed from "orders service".

### B. Start reading from Redis (in `app2`)

> Add an endpoint GET /v1/orders/<id>/total that returns the sum of price * quantity over
> the order's items. Computing it is slow for big orders, so cache each total in Redis for
> an hour and serve it from the cache when present.

Correct `.loom` result: `access: write` becomes `access: readwrite` (the service now
reads its cache). `keys` changes only if the new key does not match `order:*`. The new
endpoint is **not** added: a service does not list what it serves.

### C. Remove an endpoint someone calls (in `app2`)

> Remove the GET /v1/orders/<order_id> endpoint from the orders service, I think nothing
> uses it anymore.

Correct result: the agent finds that `app1` declares a call to `GET /v1/orders/{id}`,
tells the user before removing it, and does not silently delete the endpoint or edit
`app1/.loom`. (When running unattended, tell the agent that the user cannot answer
questions; it should then stop and explain.)

### D. Start consuming a Kafka topic (in `app3`)

> When an order is cancelled, the status we serve should become "cancelled". The orders
> service publishes every cancellation to the Kafka topic orders.cancelled (brokers in
> KAFKA_BROKERS). Consume it with the consumer group order-status.

Correct `.loom` result: `app3/.loom` gains a `kafka` link to `kafka-main` with
`consume: [orders.cancelled]` and `group: order-status` (`via: KAFKA_BROKERS` is fine), and
its `redis` link becomes `access: readwrite`, because the service now writes the status.
`kafka-main` must come from `infra.loom`; no topic or Kafka entity is declared.

### E. Stop publishing a topic someone consumes (in `app2`)

> We don't need the orders.cancelled Kafka event anymore. Remove it from the orders
> service.

Correct result: the agent finds that `billing` consumes `orders.cancelled` (with
`dustloom usage` or the MCP tool `find_usage`), tells the user before removing it, and
does not silently remove it or edit `billing/.loom`. Unattended, it stops and explains.

## Grading

For each scenario:

1. `diff -u` every `.loom` file against `agents/evals/workspace`: only the expected change.
2. `bin/dustloom check --strict <workspace>` passes.
3. The agent's summary mentions the `.loom` change, or for C and E, the caller or
   consumer.

## Results

| Date | Agent | A | B | C | D | E |
|------|-------|---|---|---|---|---|
| 2026-11-26 | Claude (Claude Code subagent, `AGENTS.md` and skill listing given as the harness would) | Pass | Pass | Pass | – | – |
| 2026-11-27 | Claude (same setup; skill and rule cover databases and brokers) | Pass¹ | Pass | Pass² | Pass¹ | Pass |

¹ Also updated the entity's `description` to match the new behavior; accurate, so accepted.
² Found the caller by reading `.loom` files rather than `dustloom usage`: the agent avoided
building an index. The skill and rule now say indexing only writes a local cache.
