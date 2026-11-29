# `.loom` format cheat sheet (v1)

Full reference: <https://github.com/blackfish9663/dustloom/blob/main/docs/loom-format.md>.

## File

YAML, at the repository root, named `.loom`. Shared infrastructure goes in `infra.loom`.

```yaml
loom: 1
entities:
  - kind: app                  # app (backend) or web-app (browser frontend); servers below
    id: orders                 # lowercase letters, digits, . - _ ; globally unique; never change it
    name: Orders Service       # optional display name
    description: Takes and stores orders.
    system: shop               # optional group, an id-like value
    owner: team-orders
    tags: [orders]
    language: go               # app only
    deploy:                    # optional; where it runs
      - cluster: prod-eu
        namespace: orders
        env: prod
      - cluster: stage-eu
        namespace: orders
        env: stage
    links:                     # what this entity calls; app and web-app only
      - type: http
        to: billing            # target app id
        endpoints:
          - POST /v1/invoices
          - GET /v1/invoices/{id}
        via: BILLING_URL       # how it is reached: env var, service DNS, or host
      - type: redis
        to: redis-orders       # target redis id
        access: readwrite      # read, write, or readwrite
        db: 0
        keys: ["order:*"]
      - type: postgres         # also mysql; mongodb uses collections instead of tables
        to: orders-db          # target postgres id
        access: readwrite
        database: orders
        tables: [orders, order_items]
        via: DATABASE_URL
      - type: kafka
        to: kafka-main         # target kafka id
        produce: [orders.created]
        consume: [payments.settled]
        group: orders          # consumer group; only with consume
      - type: rabbitmq
        to: rabbit-main        # target rabbitmq id
        vhost: /shop
        publish:
          - exchange: orders
            routing_keys: [order.created]
          - queue: emails      # default exchange: a queue alone, no routing_keys
        consume:
          - queue: orders.refunds
            exchange: payments # the binding, optional
            routing_keys: ["refund.*"]
```

- Kinds: `app`, `web-app`, and the servers apps use: `redis`, `postgres`, `mysql`,
  `mongodb`, `kafka`, `rabbitmq`. A server is one entity; databases, tables, topics,
  exchanges, and queues are named on links, never declared as entities.
- `web-app` fields: `url`, `framework`. It may only have `http` links to an `app`.
- `redis` fields: `mode` (`standalone`, `sentinel`, `cluster`). Servers have no links.
- A link's `type` is its target's kind (`http` targets an `app`).
- Every link may have `via`, `env` (a list, limits the link to some of the entity's
  deploy environments), and `note` (free text).
- Quote values that YAML would read as a number or boolean: `name: "2048"`.
- Unknown fields are errors. Do not add fields that are not listed here.

## Direction

A link is written on the entity that **starts** the connection: the caller of an HTTP
request, the app that uses a data store, and both the producer and the consumer of a
topic or queue (each links to the broker). The service that receives requests does not
list its callers.

## Endpoints

`METHOD /path`, with path parameters in braces: `GET /v1/orders/{id}`. Methods: `GET`,
`POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS`, or `*` for any. Use the path as the
target serves it, without the host or query string.

## Redis access

Decide `access` from the commands the code sends to that Redis instance:

| Reads | Writes |
|-------|--------|
| `GET`, `MGET`, `HGET`, `HGETALL`, `HMGET`, `EXISTS`, `TTL`, `KEYS`, `SCAN`, `LRANGE`, `LINDEX`, `SMEMBERS`, `SISMEMBER`, `ZRANGE`, `ZSCORE`, `XREAD`, `SUBSCRIBE` | `SET`, `SETEX`, `SETNX`, `MSET`, `DEL`, `EXPIRE`, `HSET`, `HDEL`, `INCR`, `DECR`, `LPUSH`, `RPUSH`, `SADD`, `SREM`, `ZADD`, `XADD`, `PUBLISH` |

Both kinds: `readwrite`. Commands that read and write in one step (`GETSET`, `LPOP`,
`RPOP`, `BLPOP`, `SPOP`, `INCR` used as a counter that is also read) count as
`readwrite`. Use `keys` for the key patterns, with `*` for the variable part
(`session:*`), and `db` for the database number when it is not 0.

## Database access

`read` for `SELECT` (or ORM finds and queries), `write` for `INSERT`, `UPDATE`, `DELETE`,
`UPSERT` and schema changes in migrations the service runs, `readwrite` for both. List the
tables the code uses, with a schema prefix when the code uses one (`billing.invoices`),
not every table in the database. For MongoDB, list `collections`; `find` and `aggregate`
read, `insert`, `update`, `delete`, and `bulkWrite` write.

## Kafka and RabbitMQ

- Kafka: topics passed to a producer's `send`/`produce` go in `produce`; topics a consumer
  subscribes to go in `consume`, and its `group.id` in `group`. A topic pattern
  subscription is written as the pattern.
- RabbitMQ: a `basic_publish` / `publish` to an exchange is a `publish` entry with that
  `exchange` and the routing keys used; publishing to the default exchange (`""`) is a
  `publish` entry with `queue` set to the routing key. A consumer's queue is a `consume`
  entry; if the code binds it (`queue_bind`), add the `exchange` and the binding keys as
  `routing_keys`.

## Validate

```sh
dustloom check <dir>        # <dir> contains this repository
```

Errors name the file, line, and a code such as `unknown-field`. A `dangling-link` warning
means the target `id` is not declared under `<dir>`: expected when the target lives in a
repository you have not checked out, a typo otherwise.
