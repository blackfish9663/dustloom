# Recipes

Short answers to "how do I declare…". Field details are in the
[format reference](loom-format.md).

## Set up Dustloom for your repositories

1. [Install Dustloom](install.md).
2. Choose a root: a directory with every repository you want in one graph checked out
   side by side, such as `~/Projects` (see
   [Choosing a root](loom-format.md#choosing-a-root)). Dustloom reads local files only; it
   never clones or fetches anything.
3. Declare the shared servers (Redis, databases, Kafka, RabbitMQ) once, in
   `infra.loom` in a repository that owns them. See
   [Declare shared infrastructure](#declare-shared-infrastructure).
4. Add a `.loom` file to each repository, as in
   [Add Dustloom to a repository](#add-dustloom-to-a-repository).
5. Validate everything together, then build the graph:

   ```sh
   dustloom check ~/Projects
   dustloom index ~/Projects
   ```

   A `dangling-link` warning names a link whose target no file declares yet: a typo, or a
   repository that has no `.loom` file yet.
6. Ask questions: `dustloom trace ~/Projects billing --up`, `dustloom usage ~/Projects
   invoices`, or `dustloom ui ~/Projects`. Run `dustloom index` again after editing
   `.loom` files.
7. Connect your coding agent with the [MCP server](mcp.md), and install the
   [agent skill and rule](agents.md) in each repository so agents keep `.loom` current.
8. [Validate in CI](#validate-in-ci).

The index is written to `<root>/.dustloom/`. It is a local cache: do not commit it. If the
root you scan is itself a Git repository, add `.dustloom/` to its `.gitignore`.

You do not have to start with every repository. Begin with a few that talk to each other;
links to the rest are dangling warnings until those repositories get a `.loom` file.

## Add Dustloom to a repository

1. Create `.loom` at the repository root. Choose the `id` using the
   [naming conventions](loom-format.md#naming-conventions).

   ```yaml
   # yaml-language-server: $schema=<path-to>/loom.schema.json
   loom: 1

   entities:
     - kind: app
       id: billing
       name: Billing Service
       owner: team-payments
   ```

   Point the modeline at `schema/loom.schema.json` (a copy, or its URL; see
   [Editor setup](loom-format.md#editor-setup)), or configure your editor once and leave
   it out.

2. Add a link for each service it calls and each Redis, database, or broker it uses
   (below). Links go on the caller: a service does not list who calls it.
3. Validate the whole workspace with `dustloom check <dir>`, where `<dir>` contains all
   your repositories (see [Choosing a root](loom-format.md#choosing-a-root)).
4. Add the [CI check](#validate-in-ci), and the [agent skill and rule](agents.md) so
   coding agents update the file with the code.

## A backend calls another backend

```yaml
links:
  - type: http
    to: orders
    endpoints:
      - POST /v1/orders
      - GET /v1/orders/{id}
    via: http://orders.orders.svc.cluster.local:8080
```

Use `via` for whatever tells a reader how the call is routed: Kubernetes service DNS, an
ingress host, or the env var that holds the URL (`via: ORDERS_URL`).

## A frontend calls the API

```yaml
- kind: web-app
  id: storefront
  url: https://shop.example.com
  framework: react
  links:
    - type: http
      to: api-gateway
      endpoints: ["* /v1/orders"]
```

A `web-app` can only link to an `app`. Model the browser → backend calls, not backend →
frontend asset serving.

## A service reads and writes Redis

```yaml
links:
  - type: redis
    to: redis-sessions
    access: readwrite
    db: 0
    keys: ["session:*"]
```

Use `read` or `write` when the service only does one. Each access level creates its own
edge (see [Graph edges](loom-format.md#graph-edges)).

## A service uses a database

Link to the database server, and name the database and the tables (or MongoDB
collections) the code uses:

```yaml
links:
  - type: postgres            # or mysql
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

The server is the entity; databases and tables are not. Before you change a table, see
who reads and writes it with `dustloom usage <table>`.

## A service produces or consumes Kafka topics

Producers and consumers both link to the Kafka cluster:

```yaml
# producer
links:
  - type: kafka
    to: kafka-main
    produce: [orders.created, orders.cancelled]

# consumer
links:
  - type: kafka
    to: kafka-main
    consume: [orders.created]
    group: billing
```

One link can list both `produce` and `consume`. `dustloom usage orders.created` lists the
producer and every consumer with its group.

## A service publishes or consumes RabbitMQ messages

The publisher names the exchange and routing keys; the consumer names its queue and, if
it binds the queue, the exchange and binding keys:

```yaml
# publisher
links:
  - type: rabbitmq
    to: rabbit-main
    vhost: /shop
    publish:
      - exchange: orders
        routing_keys: [order.created]
      - queue: emails             # default exchange, straight to a queue

# consumer
links:
  - type: rabbitmq
    to: rabbit-main
    vhost: /shop
    consume:
      - queue: notifications.order-events
        exchange: orders
        routing_keys: ["order.*"]
      - queue: emails
```

`dustloom usage orders` lists the publishers to the `orders` exchange and the queues bound
to it.

## Declare shared infrastructure

Infrastructure that no application repository owns goes in `infra.loom`, usually in a
`loom-platform` repository:

```yaml
# loom-platform/infra.loom
loom: 1

entities:
  - kind: redis
    id: redis-sessions
    mode: sentinel
    owner: team-platform
    deploy:
      - cluster: prod-eu
        namespace: infra
        env: prod
```

Declare each Redis, database server, Kafka cluster, and RabbitMQ broker once, the same
way (`kind: postgres`, `kind: kafka`, …). Applications reference it by `id`. A database
that only one service uses can be declared in that service's own `.loom`.

## A monorepo with several services

List every service in the one `.loom` file at the repository root:

```yaml
loom: 1

entities:
  - kind: app
    id: orders-api
    links:
      - type: http
        to: inventory-api
  - kind: app
    id: inventory-api
```

## One service in several clusters or environments

Use one entity, with the same `id`, and several `deploy` entries. Do not create one entity
per environment.

```yaml
deploy:
  - cluster: prod-eu
    namespace: orders
    env: prod
  - cluster: prod-us
    namespace: orders
    env: prod
  - cluster: stage-eu
    namespace: orders
    env: stage
```

## Topology that differs between environments

Limit a link to the environments where it exists with `env`. A link without `env` applies
everywhere the entity runs.

```yaml
- kind: app
  id: orders
  deploy:
    - { cluster: prod-eu,  env: prod }
    - { cluster: stage-eu, env: stage }
  links:
    - type: redis
      to: redis-sessions          # prod and stage
      access: readwrite
    - type: http
      to: billing
      env: [prod]                 # stage has no billing
    - type: http
      to: billing-mock
      env: [stage]
```

`dustloom check` fails if a target is missing in an environment where its link applies.
Look at one environment with `dustloom trace orders --env stage`. See
[Environments](loom-format.md#environments).

## Link to a service owned by another team

Use its `id` as declared in that team's `.loom`. If it has not declared one yet, the link
is reported as dangling (a warning) and the target is indexed as a placeholder until it
does; agree on the `id` with the owning team.

## See what a change affects

Before you change or remove a service, list everything that depends on it, directly or
through other services:

```sh
dustloom trace redis-sessions --up        # who reads or writes it, and who calls them
dustloom trace orders --up --env prod     # only what exists in prod
```

Before you change one topic, queue, table, key layout, or endpoint, see who uses it:

```sh
dustloom usage orders.created             # producers and consumers of a topic
dustloom usage invoices                   # who reads and writes a table
dustloom usage "GET /v1/orders/42"        # who calls that endpoint
```

After editing `.loom` files, `dustloom diff` shows what the next `index` will change:
added, removed, and changed entities and edges.

## Skip folders that are not part of your system

Hidden, dependency, and build directories are skipped already. For anything else, such as
archived services or vendored copies of other repositories, add a `.loomignore`:

```text
# ~/Projects/.loomignore
archive
sandbox/
```

See [Ignoring paths](loom-format.md#ignoring-paths).

## Validate in CI

In a single repository's CI, links to services in other repositories are dangling. They
are warnings, so `dustloom check .` still passes and catches every other mistake:

```yaml
# .github/workflows/dustloom.yml
name: dustloom
on: [pull_request]
jobs:
  check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
        with:
          path: repo
      - uses: actions/checkout@v4
        with:
          repository: your-org/loom-platform
          path: loom-platform
          # token: ${{ secrets.LOOM_PLATFORM_TOKEN }}  # needed if the repository is private
      - name: Install Dustloom
        run: |
          curl -fsSL https://raw.githubusercontent.com/blackfish9663/dustloom/main/install.sh | sh
          echo "$HOME/.local/bin" >> "$GITHUB_PATH"
      - run: dustloom check .. --format github
        working-directory: repo
```

`--format github` turns each problem into an annotation on the line it is about. GitHub
expects paths relative to the repository, so the check runs inside `repo` and scans its
parent, which also holds `loom-platform`.

To also catch typos in link targets, run `dustloom check --strict` in a job that checks out
every repository your links point to (or a workspace job that has all of them). That is
the only way to verify cross-repository links.

Ready-to-copy files: [GitHub Actions](../examples/ci/github-actions.yml) and
[GitLab CI](../examples/ci/gitlab-ci.yml). In GitLab, the job clones the shared
`loom-platform` repository with the job token, then runs `dustloom check ..`.

`check` fails if it finds no `.loom` or `infra.loom` files, so a wrong path cannot pass
silently. See [cli.md → `check`](cli.md#check).

The install script downloads the latest release binary in a second, with no Go toolchain
needed (see [install.md](install.md)). Pin a version with `DUSTLOOM_VERSION=v0.1.0` in
front of `sh`, so CI and developers use the same rules. If your CI already has Go,
`go install github.com/blackfish9663/dustloom/cmd/dustloom@v0.1.0` works too.
