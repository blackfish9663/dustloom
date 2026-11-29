# CLI reference

```text
dustloom <command> [root] [arguments] [options]
```

`root` is the directory to scan (see [Choosing a root](loom-format.md#choosing-a-root)).
It defaults to the current directory for every command. Paths in output are absolute;
they are shortened to `…/` below. Options can go anywhere after the command, as
`--env prod` or `--env=prod`. Installation is covered in [install.md](install.md).

| Command | Reads `.loom` files | Reads the graph | Writes `<root>/.dustloom/graph.db` |
|---------|---------------------|-----------------|------------------------------------|
| `check` | yes | no | no |
| `index` | yes | no | yes, only when there are no errors (warnings are allowed, unless `--strict`) |
| `list`, `show`, `trace`, `usage` | no | yes | no |
| `diff` | yes | yes | no |
| `version` | no | no | no |
| `mcp` | only `check_architecture` | yes, on every tool call | no |
| `ui` | only for its validation panel | yes, on every request | no |

Run `index` again after editing `.loom` files. `list`, `show`, `trace`, and `usage` print a warning
when an indexed file has changed or disappeared since then. They do not notice new files;
`diff` does.

| Option | Commands | Effect |
|--------|----------|--------|
| `--format text\|json` | all except `mcp` and `ui` | Output format; see [Output formats](#output-formats). Default `text`. |
| `--format github` | `check`, `index` | Print problems as GitHub Actions annotations. |
| `--strict` | `check`, `index` | Treat warnings, such as dangling links, as errors. |
| `--env <name>` | `list`, `trace`, `usage` | Only entities and links that exist in this environment. |
| `--on <id>` | `usage` | Only names on this entity, such as a Kafka cluster; without a name, list all of them. |
| `--up` | `trace` | Follow incoming edges: who depends on the entity. |
| `--port <n>` | `ui` | Port on 127.0.0.1; default `7749`, `0` for any free port. |
| `-h`, `--help` | | Show help. `dustloom help` does the same. |

## Commands

### `check`

```text
dustloom check [root] [--strict] [--format text|json|github]
```

Validate all `.loom` and `infra.loom` files under `root`. With `--strict`, warnings count
as errors.

```console
$ dustloom check examples/Projects
OK: 36 entities and 95 edges under …/examples/Projects
```

Each problem is printed to stderr with its file, line, and [code](#diagnostics), and the
exit code is `1`:

```console
$ dustloom check
ERROR: …/bad/.loom:5: unknown field "langauge" in entity [unknown-field]
ERROR: …/bad/.loom:7: app "app2": invalid access "banana": use read, write, or readwrite [invalid-access]
ERROR: …/bad/.loom:3: duplicate id "app2": also declared at …/app2/.loom:5 [duplicate-id]
Found 3 error(s)
```

Warnings are printed to stderr but do not fail `check`. The most common one is a dangling
link: its target is not declared under the root, so it is counted as a placeholder entity.
With `--strict`, the same warning is an error:

```console
$ dustloom check
WARNING: …/audit/.loom:6: app "audit": links to dangling id "payments": it is not declared under … [dangling-link]
OK: 15 entities (1 dangling) and 16 edges under …

$ dustloom check --strict
ERROR: …/audit/.loom:6: app "audit": links to dangling id "payments": it is not declared under … [dangling-link]
Found 1 error(s)
```

`check` fails when it finds no `.loom` or `infra.loom` files, so a wrong path cannot pass
silently. In CI, use `--format github` so problems appear on the changed lines of a pull
request; see [Validate in CI](recipes.md#validate-in-ci).

### `index`

```text
dustloom index [root] [--strict] [--format text|json|github]
```

Validate, then replace the graph in `<root>/.dustloom/graph.db`. Dangling link targets are
stored as placeholder entities, so the rest of the graph is still indexed. The
`.dustloom/` directory is a local cache: do not commit it.

```console
$ dustloom index examples/Projects
Indexed 36 entities and 95 edges into …/examples/Projects/.dustloom/graph.db
```

If there are errors (or, with `--strict`, warnings), `index` prints them the same way as
`check`, ends with
`Found N error(s); the graph was not updated`, exits with `1`, and leaves the previous
graph unchanged.

### `list`

```text
dustloom list [root] [--env <name>] [--format text|json]
```

List all indexed entities, sorted by kind and id. With `--env`, list only entities that
exist in that environment (see [Environments](loom-format.md#environments)). Each line is the display name, a
tab, then `kind:id`, the system, the description, and the source file.

```console
$ dustloom list examples/Projects
API gateway       app:api-gateway system=edge - Public API for the customer and courier apps. Auth, rate limits, routing. (…/edge-gateway/.loom:5)
Cart              app:cart system=checkout - Carts and basket validation. (…/cart/.loom:5)
…
Orders            app:orders system=checkout - Order lifecycle state machine. Writes events through a transactional outbox. (…/orders/.loom:5)
…
Event bus         kafka:kafka-events - Domain events between teams. Topics are named <domain>.<event>. (…/platform-infra/infra.loom:106)
Event lake        mongodb:events-lake - Raw domain events, ML features, and notification logs. (…/platform-infra/infra.loom:96)
…
Customer web      web-app:customer-web system=marketplace - Browse restaurants and shops, order, and follow the delivery live. (…/customer-web/.loom:5)
Merchant portal   web-app:merchant-portal system=merchant - Restaurants and shops manage menus, accept orders, and see payouts. (…/merchant/.loom:6)

$ dustloom list examples/Projects --env stage
API gateway       app:api-gateway system=edge - Public API for the customer and courier apps. Auth, rate limits, routing. (…/edge-gateway/.loom:5)
Cart              app:cart system=checkout - Carts and basket validation. (…/cart/.loom:5)
Catalog           app:catalog system=marketplace - Merchants, menus, items, stock, and opening hours. (…/catalog/.loom:5)
Dispatch          app:dispatch system=logistics - Matches accepted orders to nearby couriers and offers them jobs. (…/dispatch/.loom:5)
Event sink        app:event-sink system=data - Archives domain events to the event lake for ML and reporting. (…/data-platform/.loom:6)
…
```

`eta` runs only in prod, so it is missing from the stage list. The web apps have no
`deploy` entries, so they count as present in every environment.
A dangling placeholder is listed as `payments  app:payments (dangling: not declared in any file)`.

### `show`

```text
dustloom show [root] <kind> <id> [--format text|json]
```

Show one indexed entity: its common and kind-specific fields, its deployments
(`cluster/namespace (env)`), where it is declared, and its links, one per line.

```console
$ dustloom show examples/Projects app orders
app:orders
name: Orders
description: Order lifecycle state machine. Writes events through a transactional outbox.
system: checkout
owner: team-checkout
tags: tier-0
language: java
environments: prod, stage
deploy:
  prod-eu/checkout (prod)
  prod-us/checkout (prod)
  stage-eu/checkout (stage)
source: …/orders/.loom:5
links:
  http -> cart: GET /v1/carts/{id}, DELETE /v1/carts/{id}
  http -> pricing: POST /v1/quotes/{id}/lock
  http -> payments: POST /v1/payments/authorize, POST /v1/payments/{id}/capture, POST /v1/payments/{id}/refund; via http://payments.payments.svc.cluster.local:8443
  postgres -> orders-db: access readwrite; database orders; tables orders, order_items, order_status_history, outbox; via DATABASE_URL
  kafka -> kafka-events: produce orders.placed, orders.accepted, orders.cancelled, orders.delivered; consume merchant.order-decisions, dispatch.courier-assigned, deliveries.status-changed, payments.failed; group orders
  rabbitmq -> rabbit-jobs: vhost /notify; publish to exchange notifications (order.confirmed, order.on-the-way, order.delivered, order.cancelled)
```

`environments` is printed when the entity's `deploy` entries name them. For a dangling
placeholder, `show` prints `dangling: not declared in any file; links point here` instead
of `source`. The JSON output has every declared field as in the file.

### `trace`

```text
dustloom trace [root] <id> [depth] [--up] [--env <name>] [--format text|json]
```

Follow edges from an entity, depth-first, up to `depth` hops (default `3`). By default
`trace` follows outgoing edges: what the entity depends on. With `--up` it follows incoming
edges: who depends on it, and so what is affected if it changes or fails.
With two arguments, a number in second place is read as the depth:
`trace search 2` traces `search` two hops from the current directory, while
`trace examples/Projects search` traces `search` in `examples/Projects`.

```console
$ dustloom trace examples/Projects search 1
search --CONSUMES--> kafka:kafka-events (Event bus)
search --HTTP--> app:eta (ETA prediction)
search --READS--> mongodb:search-mongo (Search index)
search --WRITES--> mongodb:search-mongo (Search index)
search --DATA_FROM--> app:catalog (Catalog) via kafka-events: catalog.items-changed
search --DATA_FROM--> app:merchant-bff (Merchant BFF) via kafka-events: merchant.status-changed
```

The `DATA_FROM` lines are [data flows](loom-format.md#data-flows), derived rather than
declared: `search` consumes `catalog.items-changed`, which `catalog` produces, so it
depends on `catalog` even though neither calls the other. `trace` follows data flows from
the start entity only, then declared edges. With `--up`, the flows lead to the readers and
consumers of what the entity writes or publishes:

```console
$ dustloom trace examples/Projects orders --up 1
orders <--HTTP-- app:api-gateway (API gateway)
orders <--HTTP-- app:merchant-bff (Merchant BFF)
orders <--DATA_FROM-- app:dispatch (Dispatch) via kafka-events: orders.accepted, orders.cancelled
orders <--DATA_FROM-- app:event-sink (Event sink) via kafka-events: orders.placed, orders.delivered, orders.cancelled
orders <--DATA_FROM-- app:loyalty (Loyalty) via kafka-events: orders.delivered, orders.cancelled
orders <--DATA_FROM-- app:merchant-bff (Merchant BFF) via kafka-events: orders.placed, orders.cancelled
orders <--DATA_FROM-- app:notifications (Notifications) via rabbit-jobs: queue notify.push, queue notify.email, queue notify.sms
orders <--DATA_FROM-- app:payments (Payments) via kafka-events: orders.cancelled
orders <--DATA_FROM-- app:payouts (Payouts) via kafka-events: orders.delivered
```

With `--env`, `trace` follows only edges that exist in that environment: the link applies
there and both ends are deployed there. In the examples, `eta` and search's link to it are
prod-only:

```console
$ dustloom trace examples/Projects search 1 --env stage
search --CONSUMES--> kafka:kafka-events (Event bus)
search --READS--> mongodb:search-mongo (Search index)
search --WRITES--> mongodb:search-mongo (Search index)
search --DATA_FROM--> app:catalog (Catalog) via kafka-events: catalog.items-changed
search --DATA_FROM--> app:merchant-bff (Merchant BFF) via kafka-events: merchant.status-changed

$ dustloom trace examples/Projects eta --env stage
ERROR: app:eta is not deployed in stage
```

Edges point from the initiator to the target (see
[Graph edges](loom-format.md#graph-edges)), so `trace` shows what an entity depends on:

```console
$ dustloom trace examples/Projects eta 1
eta --READS--> mongodb:events-lake (Event lake)
eta --READS--> redis:redis-geo (Live courier positions)
eta --DATA_FROM--> app:tracking (Tracking) via redis-geo: courier:loc:*
```

A dangling target is labeled `(dangling)`, for example
`audit --HTTP--> app:payments (dangling)`.

Tracing a target with no outgoing links, such as a `redis` or a `kafka`, prints
`No outgoing edges from <kind>:<id>`.

`trace` follows entities. To see who uses one topic, queue, table, Redis key, or endpoint,
use [`usage`](#usage).

With `--up`, each line reads from the entity reached back to the one that depends on it.
The edge type keeps its direction: `eta <--HTTP-- app:search` means search calls eta.

```console
$ dustloom trace examples/Projects redis-geo --up
redis-geo <--READS-- app:dispatch (Dispatch)
dispatch <--HTTP-- app:api-gateway (API gateway)
api-gateway <--HTTP-- web-app:courier-pwa (Courier app)
api-gateway <--HTTP-- web-app:customer-web (Customer web)
redis-geo <--READS-- app:eta (ETA prediction)
eta <--HTTP-- app:dispatch (Dispatch)
eta <--HTTP-- app:search (Search)
search <--HTTP-- app:api-gateway (API gateway)
eta <--HTTP-- app:tracking (Tracking)
tracking <--HTTP-- app:api-gateway (API gateway)
tracking <--HTTP-- web-app:courier-pwa (Courier app)
redis-geo <--READS-- app:tracking (Tracking)
redis-geo <--WRITES-- app:tracking (Tracking)

$ dustloom trace examples/Projects customer-web --up
No incoming edges to web-app:customer-web
```

An entity reached twice, such as api-gateway above, is listed each time but expanded once.
`--up` works with `--env` and `depth` the same way as the default direction.

### `usage`

```text
dustloom usage [root] <name> [--on <id>] [--env <name>] [--format text|json]
dustloom usage [root] --on <id>
```

Show who uses a named resource. Topics, exchanges, queues, tables, collections, databases,
Redis keys, and endpoints are not entities: links name them. `usage` finds every link that
names one, and groups the results by what the name is and where it lives. Writers and
publishers come before readers and consumers.

```console
$ dustloom usage examples/Projects orders.delivered
topic orders.delivered on kafka:kafka-events
  publishes  app:orders                        examples/Projects/orders/.loom:37
  consumes   app:event-sink  group event-sink  examples/Projects/data-platform/.loom:17
  consumes   app:loyalty     group loyalty     examples/Projects/loyalty/.loom:17
  consumes   app:payouts     group payouts     examples/Projects/payments/.loom:45
```

Use it before you change a message format, a table, a key layout, or an endpoint: the
consumers and readers listed are what may break. Names match without case, and:

- a concrete Redis key matches declared patterns: `usage courier:loc:42` finds `courier:loc:*`;
- a concrete path matches endpoints with parameters: `usage "GET /v1/orders/7"` finds
  `GET /v1/orders/{id}`; a path without a method matches any method;
- a table matches with or without its schema: `invoices` finds `billing.invoices`;
- one name can match several things, such as the `orders` database and table.

```console
$ dustloom usage examples/Projects courier:loc:42
key courier:loc:* on redis:redis-geo
  reads and writes  app:tracking    examples/Projects/tracking/.loom:17
  reads             app:dispatch    examples/Projects/dispatch/.loom:23
  reads             app:eta         examples/Projects/eta/.loom:17
```

`--on` keeps only names on one entity. Without a name, it lists all of them:

```console
$ dustloom usage examples/Projects --on rabbit-jobs
exchange notifications on rabbitmq:rabbit-jobs
  publishes  app:orders         routing keys order.confirmed, order.on-the-way, order.delivered, order.cancelled     examples/Projects/orders/.loom:46
  publishes  app:payouts        routing keys payout.sent                                                             examples/Projects/payments/.loom:54
  consumes   app:notifications  through queue notify.push, routing keys order.*                                      examples/Projects/notifications/.loom:16
  consumes   app:notifications  through queue notify.email, routing keys order.confirmed, order.cancelled, payout.*  examples/Projects/notifications/.loom:16
  consumes   app:notifications  through queue notify.sms, routing keys order.on-the-way                              examples/Projects/notifications/.loom:16

queue menu-imports on rabbitmq:rabbit-jobs
  publishes  app:merchant-bff   through the default exchange  examples/Projects/merchant/.loom:60
  consumes   app:menu-importer                                examples/Projects/merchant/.loom:78

queue notify.email on rabbitmq:rabbit-jobs
  consumes  app:notifications  bound to exchange notifications (order.confirmed, order.cancelled, payout.*)  examples/Projects/notifications/.loom:16

queue notify.push on rabbitmq:rabbit-jobs
  consumes  app:notifications  bound to exchange notifications (order.*)  examples/Projects/notifications/.loom:16

queue notify.sms on rabbitmq:rabbit-jobs
  consumes  app:notifications  bound to exchange notifications (order.on-the-way)  examples/Projects/notifications/.loom:16
```

A RabbitMQ consumer is listed under its queue and, when the queue is bound to an exchange,
under that exchange too. A link with `access: readwrite` is listed once, as `reads and
writes`. With `--env`, only links that exist in that environment count. With two
arguments, the first is the root; a lone argument is the name, unless it is a directory
that has an index. Source paths are relative to the working directory when they are inside
it. When nothing matches, `usage` prints `No links use "<name>"` and exits with `0`.

### `diff`

```text
dustloom diff [root] [--format text|json]
```

Compare the `.loom` files under `root` with the graph written by the last `index`: what
`index` would change. Moving a declaration to another file or line is not a change. Link
changes are shown as edge changes.

```console
$ dustloom diff examples/Projects
No changes since the last index

$ dustloom diff
~ app:app2: owner
+ app:audit
- web-app:storefront
+ app2 --READS--> redis-cache
~ app2 --WRITES--> redis-cache: access
+ audit --HTTP--> app2
- storefront --HTTP--> app1
```

`+` is added, `-` removed, and `~` changed, followed by the fields that differ. In this
example app2's owner changed and its Redis access went from `write` to `readwrite`,
`audit` was added, and storefront's file was deleted.

`diff` needs an index; it exits with `1` if there is none, or if the files have errors.
Otherwise it exits with `0`, whether or not there are changes.

### `version`

```text
dustloom version [--format text|json]
dustloom --version
```

```console
$ dustloom version
dustloom dev
format: loom 1
index schema: 5
go: go1.27.4
```

The first line is the release version, the module version for a binary built with
`go install …@<version>`, or `dev` for a local build, followed by the commit when the build
has one. `format` is the `.loom` format version the binary reads, and `index schema` the
database version it writes. Include this output in bug reports.

### `mcp`

```text
dustloom mcp [root]
```

Serve the graph of `root` to a coding agent over the Model Context Protocol, on stdin and
stdout, until the client disconnects. Setup, tools, and results are in the
[MCP guide](mcp.md).

### `ui`

```text
dustloom ui [root] [--port <n>]
```

Serve the 3D graph explorer for `root` on `http://127.0.0.1:7749/` until interrupted
(Ctrl+C). `--port 0` picks a free port; the address is printed at start. It starts without
an index too, and asks you to run `dustloom index`. See the
[graph explorer guide](ui.md).

## Output formats

`--format json` prints one JSON document to stdout. Errors that stop a command before it
produces a result, such as a missing index, are still printed as text to stderr. Paths
are absolute.

**`check`, `index`**: the result and every problem. `ok` is `false` when there are errors
(with `--strict`, warnings count as errors). `index` is set when the graph was written.

```json
{
  "ok": false,
  "root": "…",
  "entities": 15,
  "dangling": 1,
  "edges": 16,
  "errors": 1,
  "warnings": 0,
  "problems": [
    {
      "severity": "error",
      "code": "dangling-link",
      "file": "…/audit/.loom",
      "line": 6,
      "entity_kind": "app",
      "entity": "audit",
      "message": "links to dangling id \"payments\": it is not declared under …"
    }
  ]
}
```

`file`, `line`, `entity_kind`, and `entity` are left out when they do not apply. `message`
does not repeat the entity; the text output prefixes it, as in `app "audit": …`.

**`list`, `show`**: an entity is an object with its declared fields as in the
[format](loom-format.md#entity-kinds), plus `source` (`file`, `line`), or
`"dangling": true` and no `source` for a placeholder. `list` prints an array of them.

**`trace`**: the start entity, the direction, and each edge reached, in the same order as
the text output. `from` and `to` keep the edge's real direction, also with `--up`.

```json
{
  "start": "app:payments",
  "direction": "up",
  "depth": 3,
  "edges": [
    {
      "depth": 1,
      "from": "app:orders",
      "type": "HTTP",
      "to": "app:payments",
      "link": {
        "endpoints": ["POST /v1/payments/authorize", "POST /v1/payments/{id}/capture", "POST /v1/payments/{id}/refund"],
        "via": "http://payments.payments.svc.cluster.local:8443"
      },
      "source": { "file": "…/orders/.loom", "line": 24 }
    }
  ]
}
```

`env` is included when `--env` is given, and `"dangling": true` on an edge to or from a
placeholder.

**`usage`**: an array of uses, in the text order. Each has `resource` (`endpoint`, `key`,
`database`, `table`, `collection`, `topic`, `exchange`, or `queue`), `name` as declared,
`on` and `by` (`kind:id`), `role` (`calls`, `writes`, `reads and writes`, `publishes`,
`reads`, or `consumes`), `detail` when there is one, and `source`.

```json
[
  {
    "resource": "topic",
    "name": "orders.delivered",
    "on": "kafka:kafka-events",
    "role": "consumes",
    "by": "app:loyalty",
    "detail": "group loyalty",
    "source": { "file": "…/loyalty/.loom", "line": 17 }
  }
]
```

**`diff`**: `entities` and `edges`, each a list of changes with `change` (`added`,
`removed`, or `changed`), the entity's `kind` and `id` or the edge's `from`, `type`, and
`to` (ids), and `fields` for changed ones.

**`version`**: `dustloom`, `format`, `index_schema`, and `go`.

`--format github` (for `check` and `index`) prints each problem to stdout as a
[GitHub Actions annotation](https://docs.github.com/en/actions/reference/workflow-commands-for-github-actions#setting-an-error-message),
with the file path relative to the working directory:

```text
::warning file=audit/.loom,line=6,title=dustloom dangling-link::app "audit": links to dangling id "payments": it is not declared under …
OK: 15 entities (1 dangling) and 16 edges under …
```

## Exit codes

| Code | Meaning |
|------|---------|
| `0`  | Success, including `-h` / `--help`, and `diff` with or without changes. Warnings may have been printed. |
| `1`  | Validation errors (`check`, `index`, `diff`), or warnings with `--strict`; no index yet; entity not found; no command, unknown command or option, or wrong arguments; I/O or database error. |

## Diagnostics

Problems are printed as `ERROR: <file>:<line>: <message> [<code>]` or `WARNING: …`.
Errors fail `check` and stop `index`; warnings do not, unless `--strict`. Messages about an
entity start with its kind and id, for example `app "svc":`.

The code identifies the kind of problem. Codes are stable: match on them in scripts and CI
instead of on the message, which may be reworded.

**File and YAML**

| Code | Message | Fix |
|------|---------|-----|
| `yaml-syntax` | `invalid YAML: …` | Fix the syntax at the reported line. |
| `empty-file` | `file is empty: add loom: 1 and at least one entity` | Add content, or delete the file. |
| `wrong-version` | `loom must equal 1` | Add `loom: 1` at the top level. |
| `no-entities` | `entities must not be empty` | Declare at least one entity. |
| `unknown-field` | `unknown field "<name>" in entity` (or `link`, `publish entry`, `consume entry`, `deploy entry`, `file`) | Fix the typo, or remove the field. See the [field reference](loom-format.md#entity-kinds). |
| `wrong-type` | `cannot unmarshal …` | The value has the wrong type, for example a string where a list is expected. |
| `wrong-type` | `<field> must be text, not the number 5: quote it as "5"` (or `boolean`, `empty`) | Quote the value, or remove the empty field. |
| `read-failed` | the operating system's error for a file that could not be read | Check the file's permissions. |
| `read-failed` | `file is <n> bytes; .loom files are limited to 1048576 (1 MiB)` | Split the file: one `.loom` per repository or service. |
| `read-failed` (warning) | `skipped: symbolic link to a file outside the root` or `skipped: broken symbolic link` | The link is not read. Copy the file into the root, or point the link at a file inside it. |

**Entities**

| Code | Message | Fix |
|------|---------|-----|
| `missing-id` | `entity is missing id` | Add an `id`. |
| `missing-kind` | `missing kind: use app, web-app, redis, postgres, mysql, mongodb, kafka, or rabbitmq` | Add a `kind`. |
| `unknown-kind` | `unsupported kind "<kind>"` | Use one of the [kinds](loom-format.md#entity-kinds). |
| `invalid-id` | `invalid id`, `invalid system`, `invalid cluster`, `invalid link target` | Use lowercase letters, digits, `.`, `-`, `_`, starting with a letter or digit, at most 128 characters. |
| `duplicate-id` | `duplicate id "<id>": also declared at <file>:<line>` | Rename one, or remove the copy. The duplicate's links are checked once it is fixed. |
| `field-not-allowed` | `field "<name>" is not allowed on <kind>` | The field belongs to another kind, such as `mode` on an `app`, or `links` on a `redis` or `kafka`. |
| `invalid-mode` | `invalid mode "<mode>"` | Use `standalone`, `sentinel`, or `cluster`. |
| `invalid-deploy` | `deploy must have at least one entry` / `deploy entry is missing cluster` | Remove the empty `deploy`, or give each entry a `cluster`. |
| `duplicate-tag` | `duplicate tag "<tag>"` | Remove the repeated tag. |

**Links**

| Code | Message | Fix |
|------|---------|-----|
| `missing-link-type` | `link is missing type` | Add a `type`, such as `http` or `postgres`. |
| `unknown-link-type` | `unsupported link type "<type>"` | Use one of the [link types](loom-format.md#links). |
| `missing-target` | `<type> link is missing to` | Add the target `id`. |
| `dangling-link` (warning) | `links to dangling id "<to>": it is not declared under <root>` | Fix the typo, declare the target (shared infrastructure goes in `infra.loom`), or scan a wider root. Until then the target is a placeholder. An error with `--strict`. |
| `dangling-kind-conflict` | `links to dangling id "<to>" as a redis, but another link uses it as an app` | Two links expect different kinds for the same missing `id`. Declare it, or fix the wrong link. |
| `wrong-target-kind` | `HTTP link must target an app, not <kind> "<to>"` / `kafka link must target a kafka, …` | Point an `http` link at the backend `app` that serves the request, and every other link at an entity of the kind it is named after. |
| `link-not-allowed` | `redis links are only allowed on app, not web-app` | Move the link to the backend that uses Redis, the database, or the broker. |
| `invalid-access` | `postgres link to "<to>" is missing access` / `invalid access "<access>"` | Use `read`, `write`, or `readwrite`. |
| `invalid-endpoint` | `invalid endpoint "<value>"` | Use `METHOD /path`, for example `GET /v1/orders`. |
| `field-not-allowed` | `field "<name>" is not allowed on <type> links` | The field belongs to another link type, such as `tables` on a `mongodb` link (use `collections`). See [Links](loom-format.md#links). |
| `field-not-allowed` | `field "group" needs consume` | A Kafka consumer group belongs to a link that consumes. |
| `invalid-name` | `tables must not contain an empty name` / `duplicate name "<name>" in produce` | Remove the empty or repeated topic, table, or collection. |
| `missing-direction` | `kafka link to "<to>" must list the topics it produces, consumes, or both` / `rabbitmq link … must list what it publishes, consumes, or both` | Add `produce`, `consume`, or `publish`. |
| `invalid-publish` | `publish entry needs exchange, or queue for the default exchange` / `publish entry has both exchange and queue` / `routing_keys needs exchange` | Give each entry one `exchange` (with its `routing_keys`) or one `queue`. |
| `invalid-consume` | `consume entries on kafka links are topic names, not queue entries` / `consume entries on rabbitmq links are queue entries such as {queue: billing}, not names` / `consume entry is missing queue` / `routing_keys needs exchange` | Kafka consumes topic names; RabbitMQ consumes queues, with the `exchange` and `routing_keys` they are bound to. |
| `invalid-db` | `db must be 0 or greater` | Use a valid Redis database number. |
| `duplicate-link` | `duplicate <type> link to "<to>": merge them into one link` | Combine the endpoints, keys, tables, or topics into one link. |
| `invalid-env` | `env "<name>" is not one of its deploy environments (…)` | Use an environment from the entity's `deploy` entries, or add a `deploy` entry for it. |
| `invalid-env` | `env must list at least one environment` / `env must not contain an empty name` / `duplicate env "<name>"` | Remove the empty `env`, the empty name, or the repeated value. |
| `env-target-missing` | `links to "<to>" in <env>, but <to> is not deployed in <env>` | Limit the link with `env`, or add a `deploy` entry for the target in that environment. |

**Scanning**

| Code | Message | Fix |
|------|---------|-----|
| `no-files` | `no .loom or infra.loom files found` | Check the root path. |
| `invalid-root` | `root <path> does not exist` / `is not a directory` | Check the root path. |
| `dir-unreadable` (warning) | `<dir>: skipped: permission denied` | The directory could not be read; files inside it are not indexed. |
| `ignore-pattern` (warning) | `…/.loomignore:<line>: negation (!) is not supported` / `invalid pattern` | Rewrite the line; see [Ignoring paths](loom-format.md#ignoring-paths). |

**Command errors** have no code. They are printed as `ERROR: <message>` and stop the
command:

| Message | Fix |
|---------|-----|
| `no index at <path>: run 'dustloom index' first` | Run `dustloom index` for that root. |
| `index at <path> was built by a different Dustloom version` | Run `dustloom index` again. |
| `WARNING: the index is out of date` | Run `dustloom index` again. This one is a warning; the command continues. |
| `entity <kind>:<id> not found` / `entity "<id>" not found` | Check the id with `dustloom list`. |
| `<kind>:<id> is not deployed in <env>` | `trace --env` started from an entity that does not exist in that environment. |
| `--<option> is only supported by …` | Use the option with the commands listed in the [options table](#cli-reference). |
| `--env needs a value` / `--format needs a value` / `unknown format "<name>"` | Give the option a value, such as `--env prod` or `--format json`. |
| `unknown command "<name>"` / `unknown option "<name>"` | Check the spelling with `dustloom --help`. |
| `invalid depth "<value>"` | `trace` takes a whole number of 1 or more as its depth. |
| `invalid port "<value>"` / `… address already in use (choose another port with --port)` | Use a free port from 0 to 65535; `--port 0` picks one. |
| `usage: dustloom usage [root] <name> [--on <id>]` | Give `usage` a name, `--on`, or both. |
| `Found N error(s); fix them to compare with the index` | `diff` compares only valid files; fix the errors first. |
