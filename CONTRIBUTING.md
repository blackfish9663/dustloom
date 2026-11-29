# Contributing

Issues and pull requests are welcome. When you report a bug, include the output of
`dustloom version`, the command you ran, and, if you can, a minimal `.loom` file that
shows the problem. For a larger change, such as a new entity kind or a new command, open an
issue first to agree on the approach. Feedback on what was hard to declare in your own
workspace is as useful as code; there is an issue template for it.

Report security problems privately, as described in [SECURITY.md](SECURITY.md), not in a
public issue. Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).

When your change is visible to users, add a line under **Unreleased** in
[CHANGELOG.md](CHANGELOG.md).

Dustloom is licensed under the [Apache License 2.0](LICENSE). By sending a pull request,
you agree that your contribution is licensed under it too (section 5 of the license).

## Setup

Requires Go 1.26+ only: the SQLite driver (`modernc.org/sqlite`) is pure Go, so no C
compiler is needed and every platform cross-compiles (`scripts/build-release.sh`). Keep it
that way: CI builds with `CGO_ENABLED=0`. See [install.md](docs/install.md#from-source). `go.mod` targets the oldest Go release that is still supported
upstream; raise it when that release reaches end of support. To try a release without
replacing your system Go:

```sh
go install golang.org/dl/go1.27.4@latest && go1.27.4 download
```

```sh
go build -o bin/dustloom ./cmd/dustloom
```

## Tests

Run these before sending a change; all must pass:

```sh
gofmt -l .        # prints nothing when formatted
go vet ./...
go test ./...
go test -race ./...   # optional locally; CI runs it
```

| Test file | Covers |
|-----------|--------|
| `internal/loom/index_test.go` | The examples validate; one case per validation rule, with its message and line |
| `internal/loom/schema_test.go` | The JSON Schema and the Go rules agree on fields, kinds, enums, and patterns; the examples use every schema field |
| `internal/store/store_test.go` | Queries, stored link properties, dangling placeholders, read-only access, stale files, schema rebuild, idempotent re-indexing |
| `cmd/dustloom/main_test.go` | Argument parsing, options per command, exit codes, text, JSON, and GitHub output, `diff`, and that nothing is written on errors or reads |
| `internal/loom/diff_test.go`, `codes_test.go` | Graph comparison; every code is documented |
| `internal/loom/docs_test.go` | Every complete `.loom` example in the docs and the skill is valid; skill metadata; CI examples parse |
| `internal/graph/graph_test.go` | Search, neighbors, blast radius, and paths over the examples, with limits and environments |
| `internal/layout/layout_test.go` | Layout: deterministic, no overlaps, systems clustered, fast on 1,000 nodes |
| `internal/ui/server_test.go` | Every API endpoint, limits, the no-index state, static files, the Host check, and read-only access |
| `internal/mcpserver/server_test.go` | Every tool through a real MCP client session (in memory), including errors, limits, and stale indexes |

A new validation rule needs a case in `TestProblems` and a code: reuse a fitting one from
`codes.go`, or add a new one there and to `AllCodes`, and document it in
[cli.md → Diagnostics](docs/cli.md#diagnostics) (`TestCodesAreDocumented` checks this).
Never rename or reuse a code. A bug fix needs a test that fails
without the fix.

The repository's `.loomignore` skips `examples/`, so a checkout inside a workspace you scan,
such as `~/Projects`, adds nothing to that graph. Scan `examples/Projects` directly to use
the examples.

CI ([`.github/workflows/ci.yml`](.github/workflows/ci.yml)) runs the same checks, plus
`dustloom check --strict examples/Projects`.

## Code layout

| Path | Contents |
|------|----------|
| `cmd/dustloom/main.go` | CLI: argument and option parsing, commands (`run` is testable) |
| `cmd/dustloom/output.go` | CLI output: text, JSON, and GitHub annotations; the version string |
| `internal/loom/model.go` | Go types for the `.loom` file, the in-memory graph, and `Problem` |
| `internal/loom/codes.go` | Stable diagnostic codes |
| `internal/loom/index.go` | File discovery, strict YAML parsing, validation, edge creation |
| `internal/loom/consumer.go` | Decoding of `consume` entries: Kafka topic names or RabbitMQ queue entries |
| `internal/loom/diff.go` | Comparison of two graphs, for `diff` |
| `internal/graph/graph.go` | Bounded traversal over a loaded graph: search, neighbors, dependents, paths |
| `internal/graph/usage.go` | Named resources on links (endpoints, keys, tables, topics, queues), for `usage` and `find_usage` |
| `internal/mcpserver/server.go` | MCP tools (`dustloom mcp`), built on the store and `graph` |
| `internal/layout/layout.go` | Deterministic 3D force-directed layout for the UI |
| `internal/ui/server.go` | `dustloom ui`: the read-only JSON API and the embedded bundle |
| `web/` | The UI: React, Vite, Tailwind, three.js (`@react-three/fiber`); `web/dist` is the built bundle, embedded by `web/embed.go` |
| `internal/store/store.go` | SQLite schema and versioning, graph replacement, read-only queries that return data (`Node`, `Step`), not text |
| `schema/loom.schema.json` | JSON Schema for editors |
| `agents/` | Agent skill, rule, and their evaluation scenarios ([agents.md](docs/agents.md)) |
| `examples/Projects` | Example workspace (a delivery platform) covering every entity kind and link type |
| `examples/ci` | CI examples for GitHub Actions and GitLab CI |
| `docs/` | Install, format reference, CLI reference, recipes, MCP, UI, agents, roadmap |

Data flow: `IndexRoot` walks the root and decodes each file strictly, so unknown fields
are reported with their line. Each entity is validated against the schema rules and
collected into a `Workspace` keyed by `id`. Valid links then become `Edge`s once their
targets are known. The CLI writes the workspace only when there are no errors:
`store.Replace` swaps the whole graph in one transaction. `list`, `show`, `trace`, `usage`,
`diff`, `mcp`, and `ui` open the database read-only. The store returns data and the CLI
formats it, so the MCP server and the UI reuse the same queries.

The database is a cache of the `.loom` files. When you change its schema, bump
`SchemaVersion` in `store.go`: `index` then rebuilds old databases, and read commands ask
for a re-index.

## Adding an entity kind or link type

New kinds wait for a real need (see [roadmap](docs/roadmap.md)). The v1
format is frozen, so a change must follow the
[compatibility rules](docs/loom-format.md#compatibility): add, never rename or remove.
When a kind is agreed:

1. Schema: add the `kind` to the enum, a `$defs` block with its fields and allowed links,
   and a `oneOf` entry.
2. Model: add fields to `loom.Entity` or `loom.LinkProperties`.
3. Indexer: add the kind to `kinds` and, for a link type, an entry to `linkTypes` (its
   target kind and allowed fields) and `linkTypeNames`. Mirror any other schema rules in
   `validateEntity`, `fieldsOfOtherKinds`, and `validateLink`, and create its edges in
   `edgesOf`. Name what the link uses in `graph.Resources` so `usage` and search find it.
   `TestSchemaMatchesGo` fails until the schema and these rules agree.
4. Tests and examples: add cases to `TestProblems`, and an entity that uses it to
   `examples/Projects`. Several package tests count the examples' entities and edges;
   update them.
5. UI: a color and shape in `web/src/theme.ts`, then rebuild `web/dist`.
6. Docs and agents: update [loom-format.md](docs/loom-format.md) (kinds table, fields,
   links, edges), [cli.md](docs/cli.md) diagnostics, [recipes.md](docs/recipes.md), and
   the skill's `reference.md`.

## Changing the skill or rule

The skill (`agents/skills/dustloom`) and rule (`agents/rules/dustloom.md`) are prompts:
tests check their format, not whether agents follow them. After changing either, re-run
the scenarios in [agents/evals](agents/evals/README.md) and add a row to its results
table. When the format changes, update the skill's `reference.md` too.

## Documentation rules

- Docs describe what the code does today. Planned behavior is labeled "planned" or lives
  in the roadmap.
- When you change behavior, update the affected doc in the same change, including the
  [current status](docs/roadmap.md#current-status) and
  [known gaps](docs/roadmap.md#known-gaps-in-the-mvp) in the roadmap.
- CLI output in docs is copied from a real run, with absolute paths shortened to `…/`.
- Every example in `examples/` must pass `dustloom check`.

## Working on the UI

Requires Node.js 18 or later.

```sh
cd web
npm ci
npm run build          # type-checks, then writes web/dist
```

`web/dist` is committed so that `go build` and `go install` work without Node.js. Rebuild
and commit it with every change under `web/src`; CI fails if it does not match the source.
The build is reproducible.

For live reloading, run `dustloom ui <root>` (port 7749) and `npm run dev` in `web/`; the
development server proxies `/api` to it.

The API (`internal/ui/server.go`) returns data; the browser only draws. Layout is computed
in Go, so it is deterministic and shared URLs show the same picture.

## Generated files

`bin/`, `web/node_modules/`, and any `.dustloom/` directory are build and index output. Do
not commit them. `web/dist` is the exception: see [Working on the UI](#working-on-the-ui).
