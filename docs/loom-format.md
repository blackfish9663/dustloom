# `.loom` format — v1

A `.loom` file declares the architecture a repository owns: which services it contains and
what each one talks to: other services over HTTP, Redis, Postgres, MySQL, and MongoDB, and
Kafka and RabbitMQ. Dustloom joins `.loom` files from many repositories into one graph.

- Schema: [`schema/loom.schema.json`](../schema/loom.schema.json)
- Examples: [`examples/Projects`](../examples/Projects)
- How-to examples for common setups: [recipes.md](recipes.md)
- CLI and diagnostics: [cli.md](cli.md)

> Status: frozen. Files written for v1 stay valid in later releases; see
> [Compatibility](#compatibility).

## Quick example

`app2/.loom`:

```yaml
# yaml-language-server: $schema=https://raw.githubusercontent.com/blackfish9663/dustloom/main/schema/loom.schema.json
loom: 1

entities:
  - kind: app
    id: app2
    name: Orders Service
    system: shop
    language: python
    deploy:
      - cluster: prod-eu
        namespace: orders
        env: prod
    links:
      - type: redis
        to: redis-cache
        access: write
        keys: ["order:*"]
      - type: postgres
        to: orders-db
        access: readwrite
        database: orders
        tables: [orders, order_items]
      - type: kafka
        to: kafka-main
        produce: [orders.created]
```

`loom-platform/infra.loom`:

```yaml
loom: 1

entities:
  - kind: redis
    id: redis-cache
    name: Redis cache
    mode: sentinel
  - kind: postgres
    id: orders-db
  - kind: kafka
    id: kafka-main
```

## Concepts

| Term          | Meaning |
|---------------|---------|
| Entity        | Something that runs: a backend `app`, a `web-app`, or a server apps use: Redis, Postgres, MySQL, MongoDB, Kafka, RabbitMQ. |
| Link          | A declared interaction, written under `links:` on the entity that starts it. |
| Edge          | A directed relationship in the graph, created from a link: `HTTP`, `READS`, `WRITES`, `PUBLISHES`, or `CONSUMES`. Traversals also derive `DATA_FROM` edges; see [Data flows](#data-flows). |
| Resource      | Something a link names on its target: an endpoint, Redis key, database, table, collection, topic, exchange, or queue. Resources are not entities; [`dustloom usage`](cli.md#usage) finds who uses one. |
| Root          | The directory Dustloom scans. Everything found under it forms one graph. |
| Dangling link | A link whose `to` names an entity that is not declared under the root. The target is indexed as a placeholder. |
| System        | A logical group of entities, such as a product or domain. Used for grouping and filters. |
| Environment   | Where an entity runs, such as `prod` or `stage`, taken from its `deploy` entries. The same ID is used in every environment. |

## Files and discovery

```text
~/Projects/
  app1/.loom
  app2/.loom
  app3/.loom
  loom-platform/infra.loom
```

- `dustloom` scans the root recursively for files named exactly `.loom` or `infra.loom`.
- Put one `.loom` file at the root of each source repository.
- Put infrastructure that no source repository owns (Redis, database servers, Kafka,
  RabbitMQ) in `infra.loom`, ideally in a dedicated `loom-platform` repository.
- A file contains `loom: 1` and a non-empty list of `entities`. A monorepo lists several
  entities in one file.
- Content is plain YAML.

### Choosing a root

Use a directory that contains every repository you want in one graph, plus the
infrastructure inventory. Links to entities declared outside the root are reported as
dangling (a warning), and their targets are indexed as placeholders.

Scanning behavior:

- Hidden directories (`.git`, `.venv`, `.idea`, …) and the dependency and build
  directories `node_modules`, `vendor`, `venv`, `__pycache__`, `dist`, `build`, and
  `target` are skipped, at any depth below the root.
- `.loomignore` files skip more; see [Ignoring paths](#ignoring-paths).
- The root may be a symbolic link. Symbolic links to directories inside the root are not
  followed.
- A `.loom`, `infra.loom`, or `.loomignore` file may be a symbolic link to a file inside the
  root. Links to files outside the root, and broken links, are skipped with a warning, so
  indexing a workspace never reads files beyond it.
- A `.loom` file larger than 1 MiB is an error (`read-failed`).
- Directories that cannot be read are skipped with a warning.

The Dustloom repository has a `.loomignore` that skips its `examples/` directory, so a
Dustloom checkout inside your root adds nothing to your graph.

### Ignoring paths

A `.loomignore` file in any directory under the root lists paths to skip below that
directory, one pattern per line:

```text
# old services that are no longer deployed
legacy
archive/2023/
*.draft
```

- A pattern without `/` matches a file or directory name at any depth: `legacy` skips
  every directory named `legacy`.
- A pattern with `/` in the middle matches a path relative to the `.loomignore`:
  `archive/2023` skips only that one directory.
- A trailing `/` matches directories only.
- `*`, `?`, and `[…]` work as in shell globs, within one path segment. `**` and negation
  (`!`) are not supported; a line with `!` or an invalid pattern is skipped with a
  warning.
- Lines starting with `#` and empty lines are ignored.

### Editor setup

Editors need to be told that `.loom` is YAML, and where the schema is. Use a copy of
[`schema/loom.schema.json`](../schema/loom.schema.json), or its URL in the Dustloom
repository:
`https://raw.githubusercontent.com/blackfish9663/dustloom/main/schema/loom.schema.json`.

**VS Code** (with the Red Hat YAML extension), in `.vscode/settings.json`:

```json
{
  "files.associations": { ".loom": "yaml", "*.loom": "yaml" },
  "yaml.schemas": {
    "https://raw.githubusercontent.com/blackfish9663/dustloom/main/schema/loom.schema.json": [".loom", "*.loom"]
  }
}
```

Alternatively, put a modeline on the first line of each file:
`# yaml-language-server: $schema=<path-or-URL>/loom.schema.json`.

**JetBrains:** Settings → Editor → File Types → YAML, add `.loom` and `*.loom`. Then map the
schema under Languages & Frameworks → Schemas and DTDs → JSON Schema Mappings.

## Entity kinds

| kind       | What it is                                   | Allowed links              | Kind-specific fields |
|------------|----------------------------------------------|----------------------------|----------------------|
| `app`      | Backend service                              | every link type            | `language`           |
| `web-app`  | Browser frontend / website                   | `http` → `app`             | `url`, `framework`   |
| `redis`    | Redis server (also Valkey, KeyDB)            | none (apps link to it)     | `mode`               |
| `postgres` | PostgreSQL server (also Aurora PostgreSQL, Timescale, Citus) | none       |                      |
| `mysql`    | MySQL server (also MariaDB, Aurora MySQL)    | none                       |                      |
| `mongodb`  | MongoDB deployment (also Atlas, DocumentDB)  | none                       |                      |
| `kafka`    | Kafka cluster (also Redpanda, MSK, Confluent) | none                      |                      |
| `rabbitmq` | RabbitMQ broker                              | none                       |                      |

A server is one entity, however many databases, tables, topics, or queues it holds: those
are named on the links that use them. Declare shared servers in an `infra.loom` file in the
repository that owns them (see [recipes](recipes.md)). Use `tags` for anything the kind
does not say, such as a version or a managed service.

### Common fields

| Field         | Required | Type            | Notes |
|---------------|----------|-----------------|-------|
| `kind`        | yes      | enum            | One of the kinds above. |
| `id`          | yes      | id              | Globally unique. See [Identity](#identity). |
| `name`        | no       | string          | Display name. Defaults to `id`. |
| `description` | no       | string          | |
| `system`      | no       | id              | Logical group or domain, used for grouping and filters. |
| `owner`       | no       | string          | Team or person. |
| `tags`        | no       | list of strings | Unique values. |
| `deploy`      | no       | list            | Where the entity runs. If present, at least one entry. See below. |

### `deploy[]`

| Field       | Required | Type   | Notes |
|-------------|----------|--------|-------|
| `cluster`   | yes      | id     | |
| `namespace` | no       | string | |
| `env`       | no       | string | For example `prod`, `stage`, `dev`. |

Deployment data does not create edges. Its `env` values define the entity's environments;
see [Environments](#environments).

### Kind-specific fields

| Kind      | Field       | Type   | Notes |
|-----------|-------------|--------|-------|
| `app`     | `language`  | string | |
| `web-app` | `url`       | string | Public URL users open. |
| `web-app` | `framework` | string | For example `react`, `vue`, `next`. |
| `redis`   | `mode`      | enum   | `standalone` (default), `sentinel`, `cluster`. |

Fields that belong to another kind are invalid (for example `mode` on an `app`).

## Links

Links are declared on the entity that initiates the interaction. A link's `type` names
the kind of its target, except `http`, which targets an `app`. Every link type has `type`,
`to`, and the optional `via`, `env`, and `note`; the tables list the other fields.

| type       | Target     | Allowed on         | Fields |
|------------|------------|--------------------|--------|
| `http`     | `app`      | `app`, `web-app`   | `endpoints` |
| `redis`    | `redis`    | `app`              | `access`, `db`, `keys` |
| `postgres` | `postgres` | `app`              | `access`, `database`, `tables` |
| `mysql`    | `mysql`    | `app`              | `access`, `database`, `tables` |
| `mongodb`  | `mongodb`  | `app`              | `access`, `database`, `collections` |
| `kafka`    | `kafka`    | `app`              | `produce`, `consume`, `group` |
| `rabbitmq` | `rabbitmq` | `app`              | `vhost`, `publish`, `consume` |

| Common field | Required | Type            | Notes |
|--------------|----------|-----------------|-------|
| `type`       | yes      | string          | One of the types above. |
| `to`         | yes      | id              | Target entity. |
| `via`        | no       | string          | How the target is reached: ingress host, Kubernetes service DNS, or env var name such as `DATABASE_URL`. |
| `env`        | no       | list of strings | Environments where this link exists. Default: everywhere the entity runs. See [Environments](#environments). |
| `note`       | no       | string          | |

### `http`

Allowed on `app` and `web-app`. The target must be an `app`.

| Field       | Required | Type            | Notes |
|-------------|----------|-----------------|-------|
| `endpoints` | no       | list of strings | `METHOD /path`, for example `POST /v1/orders`. `*` matches any method. Write path parameters in braces: `GET /v1/orders/{id}`. |

### `redis`

Allowed on `app` only. The target must be a `redis` entity.

| Field    | Required | Type            | Notes |
|----------|----------|-----------------|-------|
| `access` | yes      | enum            | `read`, `write`, `readwrite`. |
| `db`     | no       | integer ≥ 0     | Redis logical database. |
| `keys`   | no       | list of strings | Key patterns, for example `session:*`. |

### `postgres`, `mysql`, `mongodb`

Allowed on `app` only. The target must be an entity of the same kind.

| Field         | Required | Type            | Notes |
|---------------|----------|-----------------|-------|
| `access`      | yes      | enum            | `read`, `write`, `readwrite`. |
| `database`    | no       | string          | Database name on that server. |
| `tables`      | no       | list of strings | `postgres` and `mysql`. Unique. A schema may be included: `billing.invoices`. |
| `collections` | no       | list of strings | `mongodb`. Unique. |

```yaml
- type: postgres
  to: orders-db
  access: readwrite
  database: orders
  tables: [orders, order_items]
  via: DATABASE_URL
- type: mongodb
  to: events-mongo
  access: write
  database: analytics
  collections: [order_events]
```

List the tables the app's code uses, not every table in the database. Reads through a view
or a stored procedure count as reads of the tables behind them only if you list those
tables.

### `kafka`

Allowed on `app` only. The target must be a `kafka` entity. List `produce`, `consume`, or
both.

| Field     | Required | Type            | Notes |
|-----------|----------|-----------------|-------|
| `produce` | one of   | list of strings | Topics the app produces to. Unique. |
| `consume` | one of   | list of strings | Topics the app consumes. Unique. |
| `group`   | no       | string          | The app's consumer group. Only with `consume`. |

```yaml
- type: kafka
  to: kafka-main
  produce: [orders.created, orders.cancelled]
  consume: [payments.settled]
  group: orders-service
  via: KAFKA_BROKERS
```

### `rabbitmq`

Allowed on `app` only. The target must be a `rabbitmq` entity. List `publish`, `consume`,
or both.

| Field     | Required | Type            | Notes |
|-----------|----------|-----------------|-------|
| `vhost`   | no       | string          | Virtual host, for example `/shop`. |
| `publish` | one of   | list of entries | Where the app publishes. Each entry has `exchange` and optional `routing_keys`, or `queue` alone for the default exchange, which routes by queue name. |
| `consume` | one of   | list of entries | Queues the app consumes. Each entry has `queue`, and optionally the `exchange` it is bound to and the binding `routing_keys` (patterns such as `order.*`). |

```yaml
- type: rabbitmq
  to: rabbit-main
  vhost: /shop
  publish:
    - exchange: orders
      routing_keys: [order.created, order.cancelled]
    - queue: emails             # default exchange
  consume:
    - queue: billing.order-events
      exchange: orders
      routing_keys: ["order.*"]
```

Declare bindings on the consumer, where the code that binds the queue usually lives.
Exchange-to-exchange bindings and headers exchanges are not modeled; describe them in
`note`.

## Environments

An entity has one ID in every environment. Its environments come from the `env` values of
its `deploy` entries; links can be limited to some of them.

```yaml
- kind: app
  id: app1
  deploy:
    - { cluster: prod-eu,  env: prod }
    - { cluster: stage-eu, env: stage }
  links:
    - type: http
      to: app2             # no env: in prod and stage
    - type: http
      to: app3
      env: [prod]          # only in prod
```

Rules:

1. An entity exists in the environments named in its `deploy` entries. With no `deploy`,
   or with an entry that has no `env`, it counts as present in every environment.
2. A link without `env` applies in every environment of its entity. With `env`, it applies
   only there, and each value must be one of the entity's environments.
3. The target must exist in every environment where the link applies. Otherwise `check`
   reports, for example, `links to "app3" in stage, but app3 is not deployed in stage`.
4. `dustloom list`, `trace`, and `usage` with `--env <name>`, the MCP tools' `env`
   argument, and the UI's environment filter show only entities and links that exist in
   that environment.

Infrastructure that is a separate instance per environment, such as a Redis per
environment, can be one entity with one `deploy` entry per environment, or one entity per
instance when the instances serve different purposes.

## Identity

- `id` matches `^[a-z0-9][a-z0-9._-]*$`, maximum 128 characters.
- `id` is globally unique across all scanned files. It is the only thing that joins files.
- The graph key is `<kind>:<id>`, for example `app:app1` or `redis:redis-cache`.

### Naming conventions

IDs share one namespace across every repository, so choose them deliberately:

- Use the name the service runs under, such as its Kubernetes Deployment name, so the graph
  matches what operators see.
- Prefix generic names with the system: `shop.api`, not `api`.
- Keep environment and cluster out of the ID: `orders`, not `orders-prod`. The same ID is
  used in every environment; `deploy` says where it runs.
- Name infrastructure by purpose, not by host: `redis-sessions`, not `redis-10-0-3-7`.
- Do not rename a published ID; other repositories link to it. If you must, change every
  link in the same rollout and run `dustloom check` over the whole workspace.

## Graph edges

Every link becomes a directed edge that points **from the entity that starts the
connection to its target**, the same way the link is written:

| `.loom` link                                   | Edge                        |
|------------------------------------------------|-----------------------------|
| `http` → `to`                                  | entity `HTTP` → app         |
| `redis`, `postgres`, `mysql`, `mongodb`, access `write` | app `WRITES` → server |
| the same, access `read`                        | app `READS` → server        |
| the same, access `readwrite`                   | both of the above           |
| `kafka` with `produce`, `rabbitmq` with `publish` | app `PUBLISHES` → broker |
| `kafka` or `rabbitmq` with `consume`           | app `CONSUMES` → broker     |

A link that both produces and consumes creates both edges. Each edge keeps the link's
fields that concern it: the `PUBLISHES` edge has the topics produced, the `CONSUMES` edge
the topics consumed and the group.

Part of the graph for `examples/Projects`:

```text
customer-web ─HTTP→ api-gateway ─HTTP→ orders ─WRITES→ orders-db
                    api-gateway ─HTTP→ recs                      (stage only)
                                         orders ─PUBLISHES→ kafka-events ←CONSUMES─ dispatch, loyalty, payouts
                                         orders ─PUBLISHES→ rabbit-jobs ←CONSUMES─ notifications
tracking ─WRITES→ redis-geo ←READS─ dispatch, eta
```

One rule answers both common questions:

- **What does X depend on?** Follow outgoing edges: `eta` → `redis-geo`, `events-lake`.
- **What is affected if X fails?** Follow incoming edges: `redis-geo` ← `tracking`, `dispatch`, `eta`.

The edge type still tells which way data moves: `WRITES` and `PUBLISHES` send data to the
target, and `READS` and `CONSUMES` bring data back from it. A producer and its consumers
both point at the broker, so declared edges alone do not lead from a producer to its
consumers. Data flows do.

### Data flows

Dustloom derives a `DATA_FROM` edge from a reader to a writer when both name the same
resource on the same server. Like every edge, it points from the entity that depends to
the one it depends on: `payouts DATA_FROM orders` means payouts consumes a topic that
orders produces.

| Shared resource | A flow exists when |
|-----------------|--------------------|
| Kafka topic | one app's `produce` and another's `consume` name the topic (without case) |
| RabbitMQ queue | a `publish` entry names the queue (default exchange), or names an exchange the consumed queue is bound to, with a routing key its bindings match (`*` is one word, `#` any number); without routing keys on either side, every message matches. Both links use the same `vhost` |
| Table, collection | a `write` and a `read` link list it, on the same database if both name one. A table matches with or without its schema |
| Redis key | a written and a read key match, as patterns or concrete keys (`order:*` matches `order:{id}` and `order:42`), on the same `db` if both name one |

A flow exists in the environments where both links do. It is not stored in the index:
`trace`, `get_blast_radius`, `trace_path`, and the explorer derive it when they run, and
`dustloom usage` lists the same pairs per resource.

Traversals follow data flows **from their start only**, then declared edges. The blast
radius of `orders` includes `payouts` and `loyalty`, which consume `orders.delivered`, and
whoever calls them, but not the consumers of what `payouts` publishes in turn. Services
that exchange events form cycles (`orders` publishes to `dispatch`, which publishes back),
so following flows further would connect almost every service to every other.

## Validation

`dustloom check` and `dustloom index` enforce the rules of the JSON Schema: required
fields, unknown fields, field types, enum values, ID formats, the `endpoints` pattern, and
which fields and links each kind and link type allows. A number or boolean where text is expected is an
error, as in the schema: write `name: "5"`, not `name: 5`.

On top of the schema they check rules that span files or links:

- every `id` is unique across all files;
- `http` links target an `app`, and every other link targets an entity of the kind it is
  named after;
- `kafka` and `rabbitmq` links say what they publish, consume, or both; a RabbitMQ
  publish entry names one exchange or one queue, and a consume entry names its queue;
- topics, tables, and collections are not empty or repeated within a link;
- an entity has at most one link of each type to the same target;
- a link's `env` values are environments of its entity, and its target exists in every
  environment where the link applies.

A link whose target is not declared under the root is a warning, not an error: the target
is indexed as a placeholder whose kind comes from the link type (`app` for `http`, the
type's own kind otherwise), so one missing repository does not block the rest of the graph. Use
`check --strict` to fail on it, for example in CI over a full workspace. Two links that
need different kinds for the same missing `id` are an error.

Each problem names the file and line. Exact messages and fixes are in
[cli.md → Diagnostics](cli.md#diagnostics).

Planned:

- warn about links between entities in different clusters, which may be unintended (in the
  examples, `eta` runs in `prod-us` and reads `events-lake`, which runs only in `prod-eu`);
- warn about servers that nothing uses, and Kafka topics that are consumed but never
  produced under the root.

## Limitations

- **Properties are the same in every environment.** Links can differ per environment, but
  fields such as Redis `mode` cannot: a Redis that is `sentinel` in prod and `standalone`
  in stage is declared once with one `mode`.
- **An entity is declared in exactly one file.** Other repositories can link to it, but
  cannot add fields or links to it.
- **One link per server.** An app has at most one link of each type to the same target,
  so an app that uses two databases on one Postgres server declares one `database`. List
  both databases' tables in `tables`, with a schema prefix if that helps.
- **Data flows go one hop.** [Data flows](#data-flows) are followed from the start of a
  traversal only. For the consumers of a topic further away, use
  [`dustloom usage`](cli.md#usage) on that topic.
- **Not modeled yet:** external APIs, gRPC, object storage, search engines, and other
  brokers such as NATS or SQS.

## Compatibility

v1 is frozen: a file with `loom: 1` that passes `dustloom check` today keeps passing in
later releases. Within v1, the format only grows:

- new optional fields;
- new entity kinds and link types;
- new values for `mode` and `access`;
- new checks, reported as warnings.

Renaming or removing a field, making a field required, or changing what a field or edge
means requires `loom: 2`, and Dustloom will keep reading `loom: 1` files.

Validation is strict, so an older Dustloom rejects a file that uses a field added later.
Upgrade Dustloom everywhere it runs (CI included) before you use a new field.

## Extending the format

Adding a kind or link type is a v1-compatible change (see
[Compatibility](#compatibility)). It touches the schema, the Go model, the validation rules in the
indexer, the tests, the examples, and these docs. The steps are in
[CONTRIBUTING.md](../CONTRIBUTING.md#adding-an-entity-kind-or-link-type).
