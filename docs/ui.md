# Graph explorer (UI)

`dustloom ui` opens a 3D view of the indexed graph in your browser: search for a service,
see what it calls and who calls it, follow a blast radius, trace the path between two
services, and jump to the `.loom` line behind every node and edge.

```sh
dustloom index ~/Projects
dustloom ui ~/Projects
# Dustloom UI for /home/you/Projects: http://127.0.0.1:7749/ (Ctrl+C to stop)
```

Open the printed address; press Ctrl+C to stop the server. Use `--port <n>` for another
port, or `--port 0` for any free one. The UI is part of the binary; it needs no Node.js,
no internet access, and no account.

## What you see

- **Nodes** are entities. The shape shows what they are: a sphere for an `app`, an
  icosahedron for a `web-app`, a cylinder for a data store (`redis`, `postgres`, `mysql`,
  `mongodb`), and an octahedron for a broker (`kafka`, `rabbitmq`). Size grows with the
  number of connections.
- **Color** shows the kind, or, with *Color by: System*, the system. Grey nodes are
  dangling: links point to them, but no `.loom` file declares them.
- **Edges** are colored by type (`HTTP` blue, `READS` green, `WRITES` yellow, `PUBLISHES`
  pink, `CONSUMES` violet). Around a focused entity, teal `DATA_FROM` edges connect it to
  the readers of what it writes or publishes, and to the writers of what it reads (see
  [Data flows](loom-format.md#data-flows)); the details panel lists them with its
  dependencies and dependents. Edges
  brighten towards the target and end in an arrow, because every edge points from the
  entity that starts the connection ([Graph edges](loom-format.md#graph-edges)).
- **A red or yellow cage** around a node means its declaration has a validation error or
  warning.

The layout is flat, like a map: entities lie on one plane that faces you, with only a
little depth, so you can rotate the view without nodes hiding behind each other. Large
graphs keep their structure: the layout groups each system together, and nodes shrink as
the graph grows.

## Exploring

| To | Do |
|----|----|
| Select an entity and see its details | Click it, or find it with the search box |
| Rotate, pan, zoom | Drag, right-drag (or two-finger drag), scroll |
| Show only an entity's neighborhood | Double-click it, or *Explore neighborhood* in its panel |
| See everything that depends on it | *Blast radius* in its panel (dependents, depth 6) |
| See everything it depends on | *Dependencies* in its panel |
| Change how far the neighborhood reaches | *Depth* slider (1 to 6) and *Both / Dependencies / Dependents* |
| See how two entities connect | *Path from* on one, *Path to* on the other |
| Look at one environment, cluster, namespace, system, or kind | *Filters* |
| Read the declaration | *Declared in* in the panel: click the file to show it with the line highlighted, or *Open in editor* (VS Code) |
| Go back | The browser's Back button |

The details panel lists every link in both directions with its details (endpoints,
access, tables, keys, topics, exchanges and queues, consumer group, `via`, environment
limits) and the `.loom` line that declares it. The search box also finds the names links
use: searching `orders.created` finds the Kafka cluster, its producer, and its consumers.

The *Validation* section validates the `.loom` files on disk, as `dustloom check` does,
and says when they differ from the index.

## Sharing a view

The address bar holds the whole view: filters, the explored entity and depth, the
selection, and the path. Copy it to share or bookmark the view. The server runs on your
machine, so a colleague opens the link with their own `dustloom ui` on the same port; with
the same `.loom` files they see the same picture, because the layout is deterministic.

```text
http://127.0.0.1:7749/?focus=redis-cache&dir=up&depth=3&env=prod
```

| Parameter | Meaning |
|-----------|---------|
| `node` | Selected entity id |
| `focus`, `depth`, `dir` | Explore around an entity, up to `depth` hops (1 to 6, default 2); `dir` is `both` (default), `down` (dependencies), or `up` (dependents) |
| `env`, `kind`, `system`, `cluster`, `namespace` | Filters |
| `from`, `to` | Path between two entities |
| `color` | `kind` (default) or `system` |

## Keeping it current

The UI reads the index on every request, so after `dustloom index` click *Refresh* (or
reload the page). The header says when the index is out of date and which command to run.

## Size limits

The full view shows up to 600 entities. When more match, it shows the most connected ones
and says so; explore an entity to see its neighborhood, or use the filters. The layout is
computed by the binary and takes well under a second for a thousand entities.

## Security

The server listens on `127.0.0.1` only and answers only requests addressed to
`localhost`, `127.0.0.1`, or `::1`, which stops other web sites from reading it through
DNS rebinding. It is read-only, and the source view serves only `.loom` files that are in
the index.
