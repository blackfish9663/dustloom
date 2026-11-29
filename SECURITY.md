# Security policy

## Supported versions

Dustloom is in early development. Security fixes go into the latest release only; upgrade
with the [install script](docs/install.md#macos-and-linux-install-script) or by
downloading the new archive.

## Reporting a vulnerability

Please **do not open a public issue.** Report it privately through GitHub: open the
[Security tab](https://github.com/blackfish9663/dustloom/security) of this repository and choose
**Report a vulnerability**.

Include the Dustloom version (`dustloom version`), your operating system, what an attacker
can do, and the steps or files that show it. We aim to reply within 7 days and to publish a
fix and an advisory as soon as one is ready, crediting you unless you prefer otherwise.

## What is in scope

Dustloom runs locally and makes no network calls of its own, so the interesting surfaces are:

- **Untrusted `.loom` files.** Indexing a workspace you did not write must not run code,
  read files outside the root, or exhaust memory or disk.
- **`dustloom ui`.** The explorer listens on `127.0.0.1` only. A web page you visit must
  not be able to read the graph or change anything through it.
- **`dustloom mcp`.** The tools are read-only. A tool call must not write files or reach
  outside the indexed root.
- **Install and release.** `install.sh` must refuse a download whose SHA-256 does not
  match the release's `checksums.txt`.

Problems in a dependency (such as `modernc.org/sqlite` or the MCP SDK) are welcome too if
they affect Dustloom; we will forward them upstream.
