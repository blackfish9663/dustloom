# Changelog

Notable changes for users of Dustloom. The `.loom` format has its own
[compatibility rules](docs/loom-format.md#compatibility): format v1 is frozen, so a file
that passes `dustloom check` keeps passing in later releases.

This project uses [semantic versioning](https://semver.org). Before 1.0, a minor version
(0.x) may change CLI output, MCP results, and the index schema; it never breaks valid v1
`.loom` files.

## Unreleased

First public release, under the [Apache License 2.0](LICENSE).

### Added

- The `.loom` v1 format: apps, web apps, Redis, Postgres, MySQL, MongoDB, Kafka, and
  RabbitMQ, with HTTP, database, cache, and messaging links; environments, clusters,
  owners, systems, and tags; a JSON Schema for editors.
- CLI: `index`, `check`, `list`, `show`, `trace`, `usage`, `diff`, `version`, `mcp`, and
  `ui`, with text and JSON output, and GitHub annotations for `check`.
- MCP server with seven read-only tools: `search_architecture`, `get_entity`,
  `get_entity_neighbors`, `get_blast_radius`, `find_usage`, `trace_path`, and
  `check_architecture`.
- Graph explorer (`dustloom ui`): a 3D view served by the binary, with blast radius, paths,
  environment and cluster filters, and shareable URLs.
- Agent skill and rule that keep `.loom` files current, and CI examples for GitHub Actions
  and GitLab CI.
- Example workspace: a food delivery platform with 36 entities across 18 repositories.
- Data flows: `trace`, `get_blast_radius`, `trace_path`, and the explorer follow derived
  `DATA_FROM` edges from a consumer or reader to the producer or writer of the same topic,
  queue, table, collection, or Redis key, so the blast radius of a service includes the
  consumers of what it publishes. They are followed one hop, from the start only.
- Release binaries for Linux, macOS, and Windows (amd64 and arm64), `checksums.txt`, and
  an install script that verifies them.

### Security

- Indexing skips `.loom`, `infra.loom`, and `.loomignore` files that are symbolic links to
  files outside the root, and rejects `.loom` files larger than 1 MiB.
- `dustloom ui` listens on `127.0.0.1` and answers only requests addressed to a loopback
  host name.
