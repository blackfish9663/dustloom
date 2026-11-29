# MCP server

`dustloom mcp` serves the indexed graph to coding agents over the
[Model Context Protocol](https://modelcontextprotocol.io) (stdio). An agent can then
answer questions such as "what breaks if I change app2's API?" with the services
involved, the link details, and the `.loom` file and line behind each answer.

The server is read-only: it never changes `.loom` files or the index.

## Set up

1. [Install Dustloom](install.md) and index your workspace:

   ```sh
   dustloom index ~/Projects
   ```

2. Register the server with your MCP client (below). The command is `dustloom mcp <root>`,
   where `<root>` is the directory you indexed. Use absolute paths for both the binary
   (`command -v dustloom` prints it) and the root: clients start the server from a
   directory of their choosing, and desktop apps often do not see your shell's `PATH`.

3. Restart the client or reload its MCP servers, check that the `dustloom` tools are
   listed, and ask, for example: "Using Dustloom, what depends on redis-cache?"

To try it on the examples, index `examples/Projects` and pass that directory as the root.

### Client configuration

The configuration formats below are the ones these clients document at the time of
writing. If one does not work, check your client's MCP documentation; the command and
arguments stay the same.

**Claude Code**

```sh
claude mcp add dustloom -- /absolute/path/to/dustloom mcp /absolute/path/to/workspace
```

This registers the server for the current project only. Add `--scope user` before the name
to use it in every project, or `--scope project` to write it to `.mcp.json` in the
repository and share it with your team.

**Cursor**: `~/.cursor/mcp.json` (every project) or `.cursor/mcp.json` (one project).
**Claude Desktop, Windsurf, Gemini CLI**, and most other clients use the same
`mcpServers` format in their own configuration file:

```json
{
  "mcpServers": {
    "dustloom": {
      "command": "/absolute/path/to/dustloom",
      "args": ["mcp", "/absolute/path/to/workspace"]
    }
  }
}
```

**VS Code** (GitHub Copilot agent mode): `.vscode/mcp.json` in the workspace, or the user
configuration through the *MCP: Open User Configuration* command. Note the `servers` key:

```json
{
  "servers": {
    "dustloom": {
      "type": "stdio",
      "command": "/absolute/path/to/dustloom",
      "args": ["mcp", "/absolute/path/to/workspace"]
    }
  }
}
```

**OpenAI Codex CLI**: `~/.codex/config.toml`:

```toml
[mcp_servers.dustloom]
command = "/absolute/path/to/dustloom"
args = ["mcp", "/absolute/path/to/workspace"]
```

A configuration file committed to a repository is shared by everyone who clones it, but
absolute paths differ between machines. Commit it only if your team agrees on the paths;
otherwise register the server per user.

To check the server by hand, run `dustloom mcp <root>` in a terminal: it waits silently
for a client on stdin. Press Ctrl+C to stop it. Errors, such as a root that does not exist,
are printed to stderr before it exits.

## Keeping it current

Every call reads `<root>/.dustloom/graph.db` again, so re-running `dustloom index` takes
effect immediately, without restarting the server.

Every query result carries an `index` object. When an indexed file has changed or been deleted
since the last index, `stale` is `true`, `changed` lists the files, and `hint` holds the
command to run. The server's instructions tell agents to run it, or to ask you to. New
`.loom` files are not detected this way; `check_architecture` compares the files on disk
with the index and sets `index_differs` when they disagree.

If there is no index yet, the query tools return an error that says which command to run.
`check_architecture` works without one.

## Tools

All tools are read-only and bounded: lists have a default and a maximum size, and report
`truncated` when there is more. Entities are named `kind:id` in edges, for example
`app:app1`. Edges always point from the entity that starts the connection to its target
([Graph edges](loom-format.md#graph-edges)), also in results about dependents.

| Tool | Answers | Arguments |
|------|---------|-----------|
| `search_architecture` | "Which services mention orders?", "What runs in stage?", "Which Kafka clusters are there?" | `query`, `kind`, `system`, `env`, `cluster`, `limit` (20, max 100) |
| `get_entity` | "What is app1?" Every declared field, the source, and the number of dependencies and dependents | `id` |
| `get_entity_neighbors` | "What does app1 call, and who calls it?" | `id`, `env` |
| `get_blast_radius` | "What breaks if redis-cache fails?" Every direct and transitive dependent, nearest first | `id`, `env`, `depth` (5, max 10), `limit` (50, max 200) |
| `find_usage` | "Who consumes orders.created?", "Who writes the invoices table?", "Who calls GET /v1/orders/{id}?" | `name`, `on`, `env`, `limit` (50, max 200) |
| `trace_path` | "How is storefront connected to redis-cache?" | `from`, `to`, `env`, `max_depth` (6, max 10), `limit` (5, max 20) |
| `check_architecture` | "Are the `.loom` files valid, and is the index current?" | `strict` |

### Results

Results are JSON (structured content, also sent as text).

- **Entities** (`search_architecture`, neighbors, blast radius) have `kind`, `id`, `name`,
  `description`, `system`, `owner`, `environments` (left out when the entity counts as
  present in every environment), `dangling` for placeholders, and `source` (`file`,
  `line`). `get_entity` returns every declared field instead, including `deploy` and
  `links`.
- **Edges** have `from`, `type` (`HTTP`, `READS`, `WRITES`, `PUBLISHES`, `CONSUMES`),
  `to`, `link` (the link's fields as in the [format](loom-format.md#links): endpoints,
  access, database, tables, topics, publish and consume entries, and so on), and
  `source`: the line that declares the link.
- **`DATA_FROM` edges** appear in `get_blast_radius` and as the first edge of a
  `trace_path` path. They are [derived](loom-format.md#data-flows): `from` reads or consumes
  data that `to` writes or publishes. `link.via` names the server, the link lists only the
  shared names (topics in `consume`, or `tables`, `collections`, `keys`), and `source` is
  the reader's link. So the blast radius of a service includes the consumers of its
  topics.
- **`find_usage`** returns `uses`: who uses a named resource, the same results as
  [`dustloom usage`](cli.md#usage). Each has `resource` (`topic`, `table`, `queue`, …),
  `name`, `on` (the server or app it belongs to, as `kind:id`), `role` (`calls`,
  `writes`, `reads and writes`, `publishes`, `reads`, or `consumes`), `by` (an entity),
  `detail` (consumer group, routing keys, queue binding), and `source`. Give `on` without
  `name` to list every resource on one entity.
- **`get_blast_radius`** returns `affected` entities with `distance` (1 is a direct
  dependent) and `via`: the edge from that entity towards the start. Following `via`
  edges leads back to the start entity.
- **`trace_path`** returns `paths`, each a list of edges in order, shortest first.
  `direction` is `forward` when `from` depends on `to`, `reverse` when it is the other way
  round (the paths then start at `to`), and `none` when no path exists within
  `max_depth`.
- **`check_architecture`** validates the files on disk, not the index, and returns `ok`,
  counts, and up to 100 `problems` with the same [stable codes](cli.md#diagnostics) as the
  CLI. `index_differs` is `true` when the files and the index disagree, and `index_hint`
  then holds the command to run.

Example, `get_blast_radius` for `redis-geo` in the examples (abridged):

```json
{
  "entity": { "kind": "redis", "id": "redis-geo", "name": "Live courier positions" },
  "affected": [
    { "entity": { "kind": "app", "id": "dispatch" }, "distance": 1,
      "via": { "from": "app:dispatch", "type": "READS", "to": "redis:redis-geo" } },
    { "entity": { "kind": "app", "id": "eta" }, "distance": 1,
      "via": { "from": "app:eta", "type": "READS", "to": "redis:redis-geo" } },
    { "entity": { "kind": "app", "id": "tracking" }, "distance": 1,
      "via": { "from": "app:tracking", "type": "READS", "to": "redis:redis-geo" } },
    { "entity": { "kind": "app", "id": "api-gateway" }, "distance": 2,
      "via": { "from": "app:api-gateway", "type": "HTTP", "to": "app:dispatch" } },
    { "entity": { "kind": "app", "id": "search" }, "distance": 2,
      "via": { "from": "app:search", "type": "HTTP", "to": "app:eta" } },
    { "entity": { "kind": "web-app", "id": "courier-pwa" }, "distance": 2,
      "via": { "from": "web-app:courier-pwa", "type": "HTTP", "to": "app:tracking" } },
    { "entity": { "kind": "web-app", "id": "customer-web" }, "distance": 3,
      "via": { "from": "web-app:customer-web", "type": "HTTP", "to": "app:api-gateway" } }
  ],
  "total": 7,
  "truncated": false,
  "depth": 5,
  "index": { "path": "…/.dustloom/graph.db", "stale": false }
}
```

## Limits

- One server serves one root. To serve several unrelated workspaces, register one server
  per root under different names.
- The server does not re-index by itself; see [Keeping it current](#keeping-it-current).
- Search matches entity fields and the names their links use, as plain words. Use
  `find_usage` to match a concrete key or path against declared patterns.
- There are no MCP resources or prompts, only tools.
