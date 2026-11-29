## Architecture file (`.loom`)

This repository declares its services, and what each one talks to, in `.loom` (Dustloom
format: https://github.com/blackfish9663/dustloom/blob/main/docs/loom-format.md). Other teams
and tools rely on it to see what breaks when something changes.

- Read `.loom` before changing code that talks to other services, Redis, a database
  (Postgres, MySQL, MongoDB), or a broker (Kafka, RabbitMQ).
- In the same change, update `.loom` when you add, remove, or change an HTTP call to
  another service (client, base URL, `*_URL` / `*_HOST` variable, endpoint method or path),
  Redis use (client, database number, key prefix, reads or writes), the databases and
  tables or collections the code reads or writes, the Kafka topics it produces or consumes
  (and its consumer group), the RabbitMQ exchanges, routing keys, and queues it publishes
  to or consumes, or a service itself.
- Servers are entities; topics, tables, and queues are named on links, not declared.
- Record only what the code shows. Never invent or rename an `id`; if you cannot find the
  target's `id`, ask, or mark it `# assumption: id not confirmed`.
- Keep the file's formatting and comments; one link per target and type.
- Before changing or removing an endpoint this service serves, a message it publishes, or
  a table others read, find who uses it (Dustloom MCP `find_usage`, or `dustloom index
  <dir>` then `dustloom usage <dir> <name>`; indexing only writes a local cache in
  `<dir>/.dustloom/`) and tell the user.
- Run `dustloom check` if it is installed, and say in your summary what changed in
  `.loom`.
