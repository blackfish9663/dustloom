---
name: dustloom
description: Keep Dustloom .loom architecture files in sync with code. Use when changing code that calls another service over HTTP (HTTP clients, base URLs, *_URL or *_HOST environment variables, request paths and methods); that uses Redis, Postgres, MySQL, or MongoDB (clients, connection strings, databases, tables, collections, key prefixes, reads and writes, migrations); or that produces or consumes Kafka topics or RabbitMQ exchanges and queues; when adding, renaming, or removing a service, endpoint, table, topic, or queue; or when the repository has a .loom or infra.loom file.
---

# Keep `.loom` files current

A `.loom` file at a repository's root declares the services in that repository and what
each one talks to: other services over HTTP, Redis, Postgres, MySQL, MongoDB, Kafka, and
RabbitMQ. Dustloom joins the `.loom` files of
many repositories into one graph, so people and agents can see what breaks when something
changes. A `.loom` file that disagrees with the code is worse than none, so update it in
the same change as the code.

The format is in [reference.md](reference.md). Read it before your first edit.

## When this applies

Update `.loom` when your change adds, removes, or changes any of these:

| In the code | In `.loom` |
|-------------|------------|
| A call to another service: a new HTTP client, base URL, or `*_URL` / `*_HOST` variable | Add an `http` link to that service's `id` |
| A request to an endpoint: method or path added, changed, or removed | Update the link's `endpoints` (`METHOD /path`) |
| No more calls to a service | Remove the link |
| Redis client setup, or the first use of a Redis instance | Add a `redis` link with `access`, `db`, and `keys` |
| Redis commands that start reading or writing (see the table in reference.md) | Update `access`: `read`, `write`, or `readwrite` |
| A Redis database number or key prefix | Update `db` or `keys` |
| A database client or connection string (Postgres, MySQL, MongoDB) | Add a `postgres`, `mysql`, or `mongodb` link with `access` and `database` |
| Queries, ORM models, or migrations that start using a table or collection | Add it to `tables` or `collections`; update `access` |
| A Kafka producer or consumer: a new topic, a removed topic, a consumer group | Add a `kafka` link, or update `produce`, `consume`, `group` |
| RabbitMQ publishing or consuming: an exchange, routing key, queue, or binding | Add a `rabbitmq` link, or update `publish` and `consume` entries |
| A new service, or one that is renamed or removed | Add, rename (only if asked), or remove the entity |
| Where it runs: a new cluster, namespace, or environment | Update `deploy` |

Refactors that keep the same calls (renaming a client class, moving code) need no `.loom`
change.

## Steps

1. **Before changing code**, read `.loom` (and `infra.loom` if the repository has one) so
   you know the service's `id` and its declared links.
2. **If you change or remove something others use**, find who uses it first: an endpoint
   this service serves, a message it publishes (topic, exchange, routing key, or payload),
   or a table, collection, or key layout other services read. Those services declare
   their links in their own repositories, so this repository's `.loom` does not list them.
   Use the Dustloom MCP tools if they are available (`find_usage` for one topic, table,
   key, or endpoint; `get_blast_radius` for a whole service), or the CLI:
   `dustloom usage <dir> <name>` and `dustloom trace <dir> <id> --up`, where `<dir>`
   contains this repository and its neighbors. These read an index; if
   `<dir>/.dustloom/graph.db` is missing or out of date, run `dustloom index <dir>` first.
   It is safe: it only writes that local cache file and never changes `.loom` files or
   code. Tell the user which services and teams are affected before you remove or rename
   it, or change its format.
3. **Make the code change.**
4. **Update `.loom` in the same change**, following the rules below.
5. **Validate**: if `dustloom` is installed, run `dustloom check` on a directory that
   contains this repository (and, ideally, the repositories it links to). In a single
   repository, links to other repositories are reported as `dangling-link` warnings; that
   is expected. Fix every error.
6. **Report** what you changed in `.loom` in your summary, and which values are
   assumptions.

## Rules

- **Facts from code only.** Record calls, endpoints, commands, queries, tables, topics,
  queues, and key prefixes you can see in the code or configuration. Do not add links for calls you think might exist.
- **Never invent an `id` for another service.** Find the target's `id` in its `.loom`, with
  the MCP tool `search_architecture`, or with `dustloom list`. If you cannot find it, ask
  the user. If you must proceed, use the most likely `id`, add a YAML comment
  `# assumption: id not confirmed`, and say so in your summary.
- **Keep existing `id`s.** Other repositories link to them. Rename only when the user asks,
  and then tell them that callers must be updated too.
- **Edit minimally.** Keep the file's order, comments, and formatting. Add to the existing
  link instead of creating a second link of the same type to the same target.
- **One link per target and type.** Merge endpoints, keys, tables, or topics into the
  existing link. A Kafka link that produces and consumes is one link.
- **Servers are entities; topics, tables, and queues are not.** Link to the Kafka cluster,
  the database server, or the broker by its `id`, and name topics, tables, and queues on
  the link. Never declare a topic or a table as an entity.
- **Shared infrastructure** (a Redis, database, Kafka cluster, or RabbitMQ broker that
  several services use) is declared once, usually in `infra.loom` in a platform
  repository. Link to it by `id`; do not declare a copy. A database that only this service
  uses may be declared in this repository's `.loom`.
- **Environments.** If a call exists only in some environments (for example, behind a
  feature flag enabled only in prod), limit the link with `env: [prod]`. Each value must be
  an `env` from the entity's `deploy` entries.
- **Do not edit `.loom` files in other repositories** unless the user asks.

## Example

The code of `app3` starts calling `GET /v1/orders/{id}` on the orders service through
`ORDERS_URL`. The orders service's `.loom` declares `id: app2`. Add to `app3/.loom`:

```yaml
    links:
      - type: http
        to: app2
        endpoints:
          - GET /v1/orders/{id}
        via: ORDERS_URL
```

If `app3` already had an `http` link to `app2`, add the endpoint to that link instead.
