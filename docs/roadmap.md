# Dustloom roadmap

## Product direction

Dustloom is an architecture context tool for distributed systems. It indexes declared
architecture files from many repositories into one local graph and exposes that graph to
people (CLI, UI) and to coding agents (MCP).

```text
.loom files → indexer → local graph → CLI / MCP / UI
```

Dustloom is an **open-source, local product**: no accounts, no servers.

### Positioning

- **Lighter than a service catalog.** No portal or server to run: YAML files in each repo,
  plus one binary.
- **Built for agents.** The primary consumer is an LLM through MCP, answering questions
  such as "what breaks if `redis-cache` goes down?" with source file references.
- **More precise links.** Links record HTTP endpoints, Redis key patterns, database
  tables, Kafka topics, and RabbitMQ exchanges and queues, not just "depends on".
- **Kept current by workflow.** Agent skills and rules update `.loom` files alongside code
  changes, and CI validates them.

## Current status

| Area | Status |
|------|--------|
| `.loom` format and JSON Schema | v1 frozen ([compatibility rules](loom-format.md#compatibility)); the examples use every field. Kinds: `app`, `web-app`, `redis`, `postgres`, `mysql`, `mongodb`, `kafka`, `rabbitmq` |
| File discovery and YAML parsing | Done |
| Reference validation (duplicates, dangling, wrong kind) | Done; dangling targets are warnings and indexed as placeholders |
| Discovery skip list and `.loomignore` | Done |
| JSON Schema rules in the CLI | Done, as Go rules mirroring the schema, with file and line in every message; a test fails if they drift apart |
| SQLite store | Full rebuild on `index`, only when valid; read-only for queries; stale-file warning |
| CLI: `index`, `check`, `list`, `show`, `trace` (both directions), `usage`, `diff`, `version` | Done |
| Output: text and JSON for every query command, GitHub annotations for `check` and `index` | Done |
| Diagnostics: file, line, entity, and a stable code | Done |
| MCP server | Done: seven read-only tools over stdio; see [mcp.md](mcp.md) |
| UI | Done: 3D graph explorer served by the binary; see [ui.md](ui.md) |
| Agent skills and rules | Done: skill, rule, and CI examples; see [agents.md](agents.md) |
| Tests | Unit, CLI, MCP (through a real client session), UI API, and layout tests (`go test ./...`); no automated browser tests yet |
| CI | [`.github/workflows/ci.yml`](../.github/workflows/ci.yml): format, vet, tests with `-race`, strict check of the examples, UI build matches `web/dist` |
| Releases | Automated: pushing a `v*` tag publishes binaries for Linux, macOS, and Windows (amd64 and arm64) and `checksums.txt`; `install.sh` installs them. No version tagged yet |
| License | [Apache 2.0](../LICENSE) |
| Community files | `SECURITY.md`, `CODE_OF_CONDUCT.md`, `CHANGELOG.md`, issue and pull request templates |
| Docs: install, format, CLI, recipes, MCP, agents, UI, contributing | Done; kept in sync with the code |

### Known gaps in the MVP

**Graph and queries**

- Entity properties are the same in every environment (for example Redis `mode`).
- The MCP server and the UI do not re-index by themselves; they report a stale index.
- The UI's full view shows at most 600 entities (the most connected); larger graphs are
  explored by neighborhood or filters.
- Data flows (`DATA_FROM`, from a producer or writer to its consumers or readers) are
  followed one hop, from the start of a traversal only; following them further connects
  almost everything in event-driven systems. `usage` answers it per topic, queue, table,
  or key.
- An app has one link per server and type, so two databases on one server share one
  link.
- The agent skill was tested on a small evaluation workspace with service code, not yet on
  a real repository.

**Validation and diagnostics**

- Validation rules exist twice: in the JSON Schema for editors and in Go for the CLI.
  `TestSchemaMatchesGo` catches drift in fields, enums, and patterns, but not in every rule
  (for example `minItems`).
- Links of an entity with a duplicate `id` are checked only after the duplicate is fixed.

**Scanning and storage**

- The out-of-date warning covers changed and deleted files, not new ones.
- `.loomignore` supports a subset of `.gitignore`: no `**` and no negation.
- The database lives at `<root>/.dustloom/graph.db`, so different roots give different
  graphs.

## Open decisions

1. **Edge direction: decided.** Every edge points from the entity that starts the
   connection to its target (`app READS → redis`), the same way links are written.
   Dependencies are outgoing edges and the affected set is incoming edges, with no special
   case per edge type. Data flow follows from the edge type.
2. **How reads stay fast: partly decided.** The MCP server reads the SQLite index on every
   call and reports when it is stale; it does not re-index by itself. Still open: whether
   to refresh automatically, incrementally from file hashes or with a file watcher. Read
   paths stay read-only either way.
3. **SQLite driver: decided.** `modernc.org/sqlite`, which is pure Go: no C compiler to
   build or install, and every platform cross-compiles. Indexing 3,000 services takes
   about the same time as with the cgo driver it replaced.
4. **Database location.** A per-root database (current: the MCP server takes the root as
   an argument), or one user-level database (for example `~/.dustloom/graph.db`).
5. **Environments: decided.** One ID per service in every environment. An entity's
   environments come from its `deploy` entries, and a link can be limited with `env`.
   `check` verifies the target exists wherever a link applies; `list` and `trace` take
   `--env`. See [Environments](loom-format.md#environments). Properties that differ per
   environment (such as Redis `mode`) come later, with richer entity properties.
6. **ID namespace: decided.** IDs stay global and flat, guided by the
   [naming conventions](loom-format.md#naming-conventions); collisions fail `check` with
   both files named. Enforcing a `system.service` form was rejected because systems get
   reorganized and IDs must stay stable.
7. **Ignore rules: decided.** Both: a built-in skip list (hidden, dependency, and build
   directories) and `.loomignore` files. See [Ignoring paths](loom-format.md#ignoring-paths).
8. **Go version: decided.** `go.mod` targets the oldest supported Go release (now 1.26),
   so both supported releases build it; CI uses the version in `go.mod`. Raise it when
   that release reaches end of support.

## Design

### Format

- Keep `.loom` files readable YAML, validated by JSON Schema.
- Applications declare architecture in `<repository>/.loom`.
- Shared infrastructure goes in `infra.loom`, typically in a `loom-platform` repository.
- Entity IDs are globally unique and stable.
- v1 kinds: `app`, `web-app`, `redis`, `postgres`, `mysql`, `mongodb`, `kafka`,
  `rabbitmq`. Servers are entities; topics, tables, and queues are named on links.

Full reference: [loom-format.md](loom-format.md).

### Indexer

The indexer recursively scans the given roots for files named `.loom` or `infra.loom` and
must:

- parse every file and validate it against the JSON Schema;
- report each problem with the file, line, entity `id`, and a stable code;
- detect duplicate IDs, dangling references, and references to entities of the wrong kind;
- record the source file of every entity and edge;
- publish nothing if validation fails, leaving the previous graph unchanged;
- remove stale entities and edges when declarations change or disappear;
- skip dependency and build directories, and honor ignore rules;
- produce deterministic output;
- support incremental re-indexing based on file hashes (later).

### Graph model

Node kinds: `app`, `web-app`, `redis`, `postgres`, `mysql`, `mongodb`, `kafka`,
`rabbitmq`.
Edge kinds: `HTTP`, `WRITES`, `READS`, `PUBLISHES`, `CONSUMES`; traversals also derive
`DATA_FROM` edges, which are not stored ([data flows](loom-format.md#data-flows)).

Node identity is `<kind>:<id>`, for example `app:app1`. Systems, clusters, namespaces,
environments, owners, and tags are metadata for filtering and grouping, not nodes.

Data store access must stay explicit: `write` creates `WRITES`, `read` creates `READS`,
and `readwrite` creates both. Producing or publishing creates `PUBLISHES`, consuming
creates `CONSUMES`. Every edge points from the initiator to the target.

### Storage

The index is a SQLite database at `<root>/.dustloom/graph.db`: local, transactional, WAL
for concurrent readers, no server to run. It is a cache of the `.loom` files, and its
tables keep the graph explicit and portable rather than hidden in a graph database:

| Table   | Contents |
|---------|----------|
| `nodes` | `kind`, `id`, declared fields (JSON), source file and line |
| `edges` | Type, source and target node, link fields (JSON), source file and line |
| `files` | Path, size, and modification time of each indexed file, for the out-of-date warning |

`index` validates first and replaces the whole graph in one transaction only when there
are no errors. The schema version is stored in the database; a binary with another version
rebuilds it on `index` and asks for a re-index on reads. Planned: incremental re-indexing
from file hashes, and full-text search if plain matching gets too slow. A graph query
language (such as Cypher) is not planned; typed traversal APIs come first.

### CLI

```text
dustloom index [root]              build and publish the graph
dustloom check [root]              validate only; non-zero exit on errors (CI)
dustloom list  [root]              list entities
dustloom show  [root] <kind> <id>  show one indexed entity
dustloom trace [root] <id> [depth] follow edges down (dependencies) or --up (dependents)
dustloom usage [root] <name>       who uses a topic, queue, exchange, table, key, or endpoint
dustloom diff  [root]              changes compared with the published graph
dustloom version                   binary, format, and index versions
dustloom mcp   [root]              MCP server over stdio
dustloom ui    [root]              3D graph explorer on a loopback port
```

Every command except `mcp` and `ui` supports `--format json`; `check` and `index` also
support `--format github` for CI annotations. Full current behavior: [cli.md](cli.md).

Validation covers:

- JSON Schema failures;
- duplicate entity IDs;
- dangling link targets;
- links to entities of the wrong kind, and non-HTTP links declared outside apps;
- servers that nothing uses, and Kafka topics consumed but never produced (warnings,
  planned);
- links between entities deployed in different clusters (warning, planned);
- indexed files changed or deleted since the last index (a warning on reads).

### MCP server

Expose focused, read-only tools instead of raw database access:

| Tool                    | Answers |
|-------------------------|---------|
| `get_entity`            | Details and source file of one entity |
| `get_entity_neighbors`  | Direct upstream and downstream entities |
| `trace_path`            | Paths between two entities |
| `search_architecture`   | Entities matching text, kind, system, or deployment filters |
| `get_blast_radius`      | Everything transitively affected if an entity fails |
| `find_usage`            | Who produces, consumes, reads, writes, or calls one topic, queue, table, key, or endpoint |
| `check_architecture`    | Current validation problems |

Every response includes the source `.loom` file for each result, deployment metadata
where available, and validation state (for example dangling). Depth and result counts are
bounded; the default answer is a small useful subgraph, not the whole database. Current
behavior: [mcp.md](mcp.md).

### Agent integration

Agent skills and rules are the main mechanism for keeping `.loom` files current. They
should tell agents to:

- read the repository's `.loom` file before changing service-to-service code;
- update `.loom` in the same change when they add, remove, or change:
  - an HTTP client base URL or a `*_URL` / `*_HOST` environment variable;
  - Redis client setup, a Redis database number, or a key prefix;
- preserve existing IDs and formatting;
- run `dustloom check` before finishing;
- distinguish facts found in code from assumptions.

Skills only fire when an agent works in the repository, so CI must run `dustloom check`
as well. The indexer must work without any agent integration.

### UI

The UI is optional; CLI and MCP are the primary interfaces. It comes after search and
bounded traversal work.

Requirements:

- search for entities, and inspect details and source files;
- show direct and transitive dependencies with a depth limit;
- highlight dangling nodes and validation problems;
- filter by system, cluster, namespace, environment, and kind;
- highlight shortest paths between two entities;
- encode project, selected node, and depth in shareable URLs.

Implementation notes:

- React, Vite, and Tailwind, with a 3D graph rendered by three.js through
  `@react-three/fiber` and `drei`: instanced nodes, line-segment edges, bloom, and orbit
  controls;
- graph layout computed by the server (`/api/graph` returns positions), not in the browser;
- built as a static bundle and served by the Dustloom binary on a loopback port, through
  the same read-only query layer as MCP;
- the UI never writes graph data;
- expand the graph incrementally instead of rendering every node at once;
- side panel with source file, deployment metadata, freshness, and validation state.

Current behavior: [ui.md](ui.md). "Project" in shareable URLs is the root the server was
started with; one `dustloom ui` serves one root.

### Distribution

- Standalone binary releases (and optionally an npm wrapper).
- MCP setup instructions for common clients.
- VS Code and JetBrains schema setup.
- CI examples.
- Example workspace.
- License: Apache 2.0, chosen.

## Milestones

### 1. Format freeze — done

- Done: edge direction (initiator → target), environments (`env` on links), and the ID
  namespace (global IDs with naming conventions).
- Done: v1 schema and edge semantics frozen, with
  [compatibility rules](loom-format.md#compatibility).
- Done: the examples use every field in the schema, and tests check that the schema and
  the Go rules agree.
- Done: numbers and booleans where text is expected are errors, as in the schema.

### 2. Reliable indexer — done

- Done: enforce the JSON Schema rules in the CLI.
- Done: do not publish on validation failure.
- Done: make read commands read-only, and never mistake an argument for `root`.
- Done: store full link properties and the source line of every entity and edge.
- Done: tests over the example workspace.
- Done: store dangling targets as placeholder nodes; dangling links are warnings, and
  `--strict` makes them errors.
- Done: skip hidden, dependency, and build directories; `.loomignore` files.
- Done: tests that re-indexing is idempotent, and that changing or deleting a file gives
  the same graph as a fresh index.
- Done: CI workflow.
- Done: Go 1.26 in `go.mod` (tested with 1.27.4), `modernc.org/sqlite` (pure Go), and code
  modernized with `go fix`.

Done when indexing is idempotent, and changing or deleting a file updates the graph
deterministically.

### 3. Checks and CLI — done

- Done: stable codes for diagnostics, with file, line, and entity `id`.
- Done: upstream and downstream traversal (`trace --up`).
- Done: `diff`, `version`, JSON output for every command, and GitHub annotations.

Done when a repository can be validated locally and in CI.

### 4. MCP — done

- Done: seven read-only MCP tools with bounded traversal, source references, and index
  freshness in every result (`dustloom mcp`).
- Done: setup instructions and examples in [mcp.md](mcp.md).

Done when an MCP client can answer dependency, neighbor, blast-radius, and search questions.

### 5. Agent skills and rules — done

- Done: skill and rule package as described in [Agent integration](#agent-integration):
  [`agents/`](../agents/), installation in [agents.md](agents.md).
- Done: CI examples for GitHub Actions and GitLab CI in [`examples/ci/`](../examples/ci/).
- Done: five scenarios in which an agent, given a plain coding task, updated `.loom`
  correctly or warned about a caller or consumer; see [`agents/evals/`](../agents/evals/README.md).
  Tested on a small evaluation workspace with service code, not yet on a real
  repository.

Done when a coding agent updates `.loom` correctly in a real repository without prompting.

### 6. UI — done

- Done: `dustloom ui`, a 3D graph explorer (React, three.js, bloom), embedded in the
  binary and served on loopback only.
- Done: search, entity details with every link and its `.loom` line, source view,
  neighborhood, blast radius, and dependencies with a depth limit, paths between two
  entities, filters by environment, cluster, namespace, system, and kind, coloring by
  system, dangling and validation highlights, and shareable URLs.
- Done: a deterministic server-side layout that groups systems; tested on the examples
  and on a generated workspace of about 300 services.

Done when a user can explore the example workspace without a graph hairball.

### 6a. Databases and brokers — done (phase 1)

- Done: `postgres`, `mysql`, `mongodb`, `kafka`, and `rabbitmq` kinds and link types
  (v1-compatible), with `PUBLISHES` and `CONSUMES` edges. A server is one entity; tables,
  collections, topics, exchanges, and queues are named on links.
- Done: `dustloom usage` and the MCP tool `find_usage`; search covers the names links use;
  `show` prints links; UI shapes, colors, and link details; agent skill and rule.
- Phase 2, done: derived `DATA_FROM` edges from readers and consumers to writers and
  producers, through a shared topic, queue (with RabbitMQ binding patterns), table,
  collection, or key; followed from the start of `trace`, `get_blast_radius`,
  `trace_path`, and the explorer's focus view.
- Phase 2, planned: warnings for unused servers and for topics consumed but never
  produced.

### 7. OSS release

- Release automation, published binaries, schema, and docs.
- Installation and upgrade instructions.
- Feedback from real multi-repository workspaces.

## Future direction (after the MVP)

Not part of the current milestones. Revisit once the MVP is used on real workspaces.

> "Your coding agent knows what else breaks before it changes an API, and your PR shows
> it too."

The idea: build around one question, "what is affected if this changes?", instead of a
general architecture map.

- **Resource-level impact.** `usage` already answers "who calls `POST /v1/orders`?" and
  "who consumes `orders.created`?". MCP tools and the CLI would center on such impact
  queries, building on the data flows of phase 2.
- **PR impact check.** Callers declare their links, so a service learns its consumers
  without writing anything. A CI check would diff `.loom` files and report, for example:
  "this PR removes `GET /v1/orders/{id}`, which app1 (team-x) calls."
- **Draft generation.** A skill or `dustloom init` reads HTTP client URLs,
  `*_URL`/`*_HOST` environment variables, Redis client setup, and Helm values, then proposes
  a draft `.loom` for a human to confirm. It reads only the local repository.
- **Declarations checked against code.** Flag declared endpoints missing from the
  target's routes, or `via` environment variables the code never uses.
- **Shared Redis state checks.** Several writers to one key pattern, readers without
  writers, writers without readers, and links that cross clusters.

Demo to aim for: an agent renames an endpoint in app2, finds app1 and storefront through
MCP, updates their callers and `.loom` files, and CI posts the impact on the PR.

## Guiding principles

- Start with the format and a reliable indexer, not UI complexity.
- Keep Dustloom useful without accounts or servers.
- Prefer focused MCP tools over raw database access.
- Never serve stale or ghost entries.
- Keep declarations human-readable; treat `.loom` as a living contract, not a diagram.
- Let real systems decide which entity kinds come next: external APIs, gRPC, object
  storage, and other brokers wait for a real need.
