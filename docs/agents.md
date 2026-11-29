# Agent skills and rules

A `.loom` file is only useful while it matches the code. Dustloom ships two pieces that
make coding agents update it in the same change as the code, without being asked:

| Piece | What it is | Where |
|-------|------------|-------|
| Skill | Step-by-step instructions and a format cheat sheet. Agents load it when a task touches HTTP calls, Redis, a database, Kafka, RabbitMQ, or a `.loom` file. | [`agents/skills/dustloom/`](../agents/skills/dustloom/) |
| Rule | A short paragraph for the instructions file agents always read (`AGENTS.md`, `CLAUDE.md`, or your agent's equivalent). | [`agents/rules/dustloom.md`](../agents/rules/dustloom.md) |

Use both: the rule makes sure every agent knows the file exists, and the skill tells it
exactly how to edit it. Agents only follow them when they work in the repository, so also
[run `dustloom check` in CI](#ci).

## What agents are told to do

- Read `.loom` before changing code that calls other services, or uses Redis, a database,
  Kafka, or RabbitMQ.
- Update `.loom` in the same change when they add, remove, or change:
  - an HTTP call to another service: client, base URL, `*_URL` / `*_HOST` variable,
    endpoint method or path;
  - Redis use: client setup, database number, key prefix, reads or writes;
  - database use: the server, database, and tables or collections read or written;
  - Kafka topics produced or consumed and the consumer group; RabbitMQ exchanges,
    routing keys, and queues published to or consumed;
  - a service itself, or where it runs.
- Record only what the code shows, never invent or rename an `id`, and mark anything
  uncertain with `# assumption: id not confirmed`.
- Keep the file's formatting; merge into the existing link for the same target.
- Before changing or removing an endpoint the service serves, a message it publishes, or a
  table others read, find who uses it with the [MCP server](mcp.md) (`find_usage`) or
  `dustloom usage <name>`, and tell the user.
- Run `dustloom check` if it is installed, and report the `.loom` changes in the summary.

## Install

### Skill

The skill uses the [Agent Skills](https://agentskills.io) format: a folder with a
`SKILL.md`. Copy `agents/skills/dustloom` from a clone of the Dustloom repository
(`/path/to/dustloom` below) to where your agent looks for skills.

**Claude Code**, for one repository (commit it so the whole team gets it):

```sh
mkdir -p .claude/skills
cp -R /path/to/dustloom/agents/skills/dustloom .claude/skills/
```

or for all your repositories: copy it to `~/.claude/skills/dustloom` instead.

For other agents that support Agent Skills, see their documentation for the skills
directory.

### Rule

Append [`agents/rules/dustloom.md`](../agents/rules/dustloom.md) to the instructions file
your agents read in each repository with a `.loom` file, for example:

```sh
cat /path/to/dustloom/agents/rules/dustloom.md >> AGENTS.md
```

Use `CLAUDE.md` for Claude Code if the repository has no `AGENTS.md`. The rule links to
the format reference on GitHub, so an agent without the skill can still look it up.

### MCP server (optional)

With the [MCP server](mcp.md) connected, agents can look up the `id` of a service they
start calling (`search_architecture`), find who calls an endpoint or consumes a topic
before changing it (`find_usage`), and find everything that depends on a service
(`get_blast_radius`). Without it, the skill falls back to the target repository's `.loom`
file, the CLI, or asking you.

## CI

Skills only act when an agent does the work. Run `dustloom check` in CI as well, so that a
hand-written change that breaks `.loom` fails the pipeline:

- GitHub Actions: [`examples/ci/github-actions.yml`](../examples/ci/github-actions.yml)
  (problems appear as annotations on the pull request)
- GitLab CI: [`examples/ci/gitlab-ci.yml`](../examples/ci/gitlab-ci.yml)

Both check the repository together with the shared `infra.loom`. Links to services in
repositories that are not checked out are `dangling-link` warnings, which do not fail the
job. See [Validate in CI](recipes.md#validate-in-ci) for a strict, workspace-wide check.

`dustloom check` catches invalid files. It cannot tell that code started calling a service
that `.loom` does not mention; that is what the skill and rule are for.

## How they were tested

The skill and rule were tested on copies of a small shop workspace
([`agents/evals/workspace`](../agents/evals/workspace)) with small Node and Python services added, by giving an agent a plain coding task that
never mentions `.loom`. The scenarios and what a correct result looks like are in
[`agents/evals/README.md`](../agents/evals/README.md). Re-run them when you change the
skill or the rule.
