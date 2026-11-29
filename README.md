<div align="center">

# Dustloom

**A map of how your services talk to each other, for you and your coding agent.**

Small YAML files in each repo. One binary. A local graph you can query from the terminal,
explore in 3D, or hand to your coding agent over MCP.

[![CI](https://github.com/blackfish9663/dustloom/actions/workflows/ci.yml/badge.svg)](https://github.com/blackfish9663/dustloom/actions/workflows/ci.yml)
![Status: early](https://img.shields.io/badge/status-early%20MVP-orange)
![Format: v1 frozen](https://img.shields.io/badge/.loom%20format-v1%20frozen-brightgreen)
![Local only](https://img.shields.io/badge/network%20calls-none-blue)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache%202.0-blue)](LICENSE)

![The Dustloom graph explorer showing the orders service, what it calls, and who calls it](docs/images/explorer.png)

</div>

## The problem

Your coding agent sees one repository at a time. So does every code-graph tool. None of
them knows that:

- `api-gateway` calls `POST /v1/orders` on `orders`,
- `tracking` writes courier positions to a Redis that `dispatch` and `eta` read,
- `payouts`, `loyalty`, and `event-sink` all consume the `orders.delivered` topic.

So when the agent renames that endpoint, changes that key format, or drops that topic, it
cannot tell you what else breaks. Usually nobody can, without asking around.

**Dustloom records those links next to the code and turns them into one graph** that
answers questions like these, with the file and line behind every answer:

- *What breaks if `redis-geo` goes down?*
- *Who consumes `orders.delivered`?*
- *Who calls `GET /v1/orders/{id}`?*
- *Who writes the `merchant_balances` table?*
- *How does `customer-web` end up depending on `redis-cart`?*
- *What exists only in stage?*

## How it works

**1. Declare.** Each repository gets a `.loom` file that says what its services talk to:

```yaml
# orders/.loom
loom: 1
entities:
  - kind: app
    id: orders
    owner: team-checkout
    links:
      - type: http
        to: payments
        endpoints: ["POST /v1/payments/authorize", "POST /v1/payments/{id}/refund"]
      - type: postgres
        to: orders-db
        access: readwrite
        tables: [orders, order_items, outbox]
      - type: kafka
        to: kafka-events
        produce: [orders.placed, orders.delivered]
        consume: [payments.failed]
        group: orders
```

Shared servers such as Redis, Postgres, or Kafka are declared once, in an `infra.loom`.

**2. Index.** Point Dustloom at the folder that holds your repositories:

```sh
dustloom index ~/Projects
```

It validates every file, reports each problem with its file and line, and builds a local
SQLite graph.

**3. Ask.** From the terminal, the browser, or your coding agent:

```console
$ dustloom usage orders.delivered
topic orders.delivered on kafka:kafka-events
  publishes  app:orders                        orders/.loom:37
  consumes   app:event-sink  group event-sink  data-platform/.loom:17
  consumes   app:loyalty     group loyalty     loyalty/.loom:17
  consumes   app:payouts     group payouts     payments/.loom:45
```

## Try it in a minute

The repository ships an [example workspace](examples/Projects/README.md): a fictional food
delivery platform with 23 services and 13 servers across 18 repositories, with Kafka
choreography, RabbitMQ fan-out, monorepos, and prod-only and stage-only services.

Install the binary (macOS and Linux; Windows and other options in [Install](docs/install.md)):

```sh
curl -fsSL https://raw.githubusercontent.com/blackfish9663/dustloom/main/install.sh | sh
# or, with Go: go install github.com/blackfish9663/dustloom/cmd/dustloom@latest
```

Then open the example in the explorer:

```sh
git clone https://github.com/blackfish9663/dustloom && cd dustloom

dustloom index examples/Projects
dustloom ui    examples/Projects                       # http://127.0.0.1:7749/
```

And ask it something:

```sh
dustloom trace examples/Projects redis-geo --up        # who breaks if redis-geo fails
dustloom trace examples/Projects customer-web          # what the website depends on
dustloom usage examples/Projects merchant_balances     # who reads and writes a table
dustloom show  examples/Projects app orders            # one service, every link
dustloom list  examples/Projects --env stage           # what runs in stage
```

## Give your coding agent the whole map

`dustloom mcp` is an [MCP](https://modelcontextprotocol.io) server. Connect it, and your
agent can check the blast radius of a change *before* it makes it.

```sh
claude mcp add dustloom -- /absolute/path/to/dustloom mcp /absolute/path/to/workspace
```

Any MCP client works; see the [MCP guide](docs/mcp.md) for JSON configuration. Then ask:

> *"I want to rename `courier:loc:*` keys in tracking. Using Dustloom, what else reads them?"*

| Tool | Answers |
|------|---------|
| `search_architecture` | Which services mention orders? What runs in stage? |
| `get_entity`, `get_entity_neighbors` | What is this service, what does it call, who calls it? |
| `get_blast_radius` | What breaks if this fails, nearest first? |
| `find_usage` | Who uses this topic, queue, table, key pattern, or endpoint? |
| `trace_path` | How are these two services connected? |
| `check_architecture` | Are the `.loom` files valid, and is the index current? |

Every answer carries the `.loom` file and line it came from, so the agent can open it.

## See the blast radius

`dustloom ui` serves a 3D graph explorer from the binary itself: no Node.js, no account, no
internet. Click a service to see every link and its details, follow a blast radius, trace
the path between two services, filter by environment or cluster, and share any view as a
URL.

The blast radius follows data, not just calls: change what `orders` publishes, and it
lists `payouts`, `loyalty`, and every other consumer of its topics, with the topic that
connects them.

![Blast radius of redis-geo in the graph explorer](docs/images/blast-radius.png)

## Files that stay current

A map is only useful while it is true. Dustloom keeps `.loom` files honest in three ways:

- **Your coding agent updates them.** An [agent skill and rule](docs/agents.md) make
  agents edit `.loom` in the same change as the code: new HTTP call, new Redis key prefix,
  new topic. They also check who uses an endpoint before removing it.
- **CI validates them.** `dustloom check --format github` turns problems into pull request
  annotations. Copy-paste workflows for [GitHub Actions](examples/ci/github-actions.yml) and
  [GitLab CI](examples/ci/gitlab-ci.yml).
- **The format is strict.** Typos, unknown fields, wrong link targets, and links to an
  environment the target does not run in are errors with a file, a line, and a stable code.
  A [JSON Schema](schema/loom.schema.json) gives your editor autocomplete.

## What it covers

| Link | Records |
|------|---------|
| HTTP | Which endpoints one service calls on another (`POST /v1/orders`) |
| Redis | Read or write access, logical database, key patterns (`courier:loc:*`) |
| Postgres, MySQL, MongoDB | Read or write access, database, tables or collections |
| Kafka | Topics produced and consumed, consumer group |
| RabbitMQ | Exchanges, routing keys, queues, bindings, vhost |

Plus where each entity runs (cluster, namespace, environment), owner, system, and tags.
Links can be limited to some environments. See the [format reference](docs/loom-format.md).

## How is this different?

| | Dustloom | Service catalogs (e.g. Backstage) | Tracing / service maps | Code-graph tools |
|---|---|---|---|---|
| What you run | One binary | A portal, a database, plugins | Collectors and a backend | An indexer per repo |
| Source of truth | Files next to the code, reviewed in PRs | Catalog files and plugins | Live traffic | Source code |
| Sees across repos | Yes | Yes | Yes | No |
| Link detail | Endpoints, keys, tables, topics, queues | Mostly "depends on" | Endpoints and timings | Function calls |
| Rarely used paths (cron, failover) | Declared like any other | If declared | Only if they ran recently | Within one repo |
| Built for coding agents | MCP server first | Via plugins | Rarely | Often, single repo |
| Data leaves your machine | Never | Depends on hosting | Usually | Depends |

Dustloom does not replace tracing. Tracing tells you what happened; Dustloom tells you what
is supposed to happen, before you change it.

## Status

Dustloom is an early MVP. The [v1 `.loom` format is frozen](docs/loom-format.md#compatibility):
a file that passes `dustloom check` today keeps passing in later releases. The CLI, MCP
server, and UI work and are tested, with binaries for Linux, macOS, and Windows, but there are
[known gaps](docs/roadmap.md#known-gaps-in-the-mvp). Feedback from real workspaces is the
most useful contribution right now.

## Documentation

| Doc | Read it to |
|-----|------------|
| [Install](docs/install.md) | Install script, binaries for every platform, `go install`, or from source |
| [Recipes](docs/recipes.md) | Add Dustloom to your repositories; declare frontends, Redis, databases, Kafka, RabbitMQ, monorepos; set up CI |
| [Format reference](docs/loom-format.md) | Learn every field, link type, and validation rule |
| [CLI reference](docs/cli.md) | Look up commands, output, exit codes, and error fixes |
| [MCP server](docs/mcp.md) | Connect a coding agent: setup, tools, and results |
| [Graph explorer](docs/ui.md) | Explore in 3D: blast radius, paths, filters, shareable views |
| [Agent skills and rules](docs/agents.md) | Make coding agents keep `.loom` files current |
| [Roadmap](docs/roadmap.md) | Current status, known gaps, and plans |
| [Contributing](CONTRIBUTING.md) | Build, understand the code, and change it |

## Contributing

Issues and pull requests are welcome. Trying Dustloom on your own services and reporting
[what was hard to declare](https://github.com/blackfish9663/dustloom/issues/new?template=hard_to_declare.yml)
is just as valuable as code. Start with [CONTRIBUTING.md](CONTRIBUTING.md), and see the
[changelog](CHANGELOG.md) for what changed. Please follow the
[code of conduct](CODE_OF_CONDUCT.md), and report vulnerabilities privately as described in
[SECURITY.md](SECURITY.md).

## License

Dustloom is free to use, modify, and distribute, including commercially, under the
[Apache License 2.0](LICENSE).
