# Install

Dustloom is a single binary with no dependencies: no runtime, no database server, no
Node.js. It runs on macOS, Linux, and Windows, on both amd64 (Intel, AMD) and arm64
(Apple silicon, Graviton, Ampere) processors.

## macOS and Linux: install script

```sh
curl -fsSL https://raw.githubusercontent.com/blackfish9663/dustloom/main/install.sh | sh
```

The script picks the binary for your system and processor from the
[latest release](https://github.com/blackfish9663/dustloom/releases/latest), checks it against
the release's `checksums.txt`, and installs it to `~/.local/bin`. It uses `curl` or
`wget`, and needs no root access. [Read it first](../install.sh) if you prefer.

| Variable | Default | Use it to |
|----------|---------|-----------|
| `DUSTLOOM_VERSION` | the latest release | Install a specific version, such as `v0.1.0` |
| `DUSTLOOM_INSTALL_DIR` | `~/.local/bin` | Install somewhere else, such as `/usr/local/bin` (may need `sudo`) |
| `DUSTLOOM_DOWNLOAD_URL` | GitHub Releases | Download from a mirror that has the same file names |

```sh
curl -fsSL https://raw.githubusercontent.com/blackfish9663/dustloom/main/install.sh \
  | DUSTLOOM_VERSION=v0.1.0 DUSTLOOM_INSTALL_DIR="$HOME/bin" sh
```

## Download a binary

Every [release](https://github.com/blackfish9663/dustloom/releases) has an archive per
platform. Each contains the `dustloom` binary, the README, the license, and the notice.

| System | Processor | File |
|--------|-----------|------|
| macOS | Apple silicon (M1 and later) | `dustloom_darwin_arm64.tar.gz` |
| macOS | Intel | `dustloom_darwin_amd64.tar.gz` |
| Linux | x86-64 | `dustloom_linux_amd64.tar.gz` |
| Linux | arm64 | `dustloom_linux_arm64.tar.gz` |
| Windows | x64 | `dustloom_windows_amd64.zip` |
| Windows | arm64 | `dustloom_windows_arm64.zip` |

macOS and Linux:

```sh
tar -xzf dustloom_*.tar.gz dustloom
mv dustloom ~/.local/bin/        # or any directory on your PATH
```

Windows (PowerShell): extract the `.zip`, then move `dustloom.exe` to a directory on your
`PATH`:

```powershell
Expand-Archive dustloom_windows_amd64.zip -DestinationPath $env:LOCALAPPDATA\dustloom
# then add %LOCALAPPDATA%\dustloom to your PATH (Settings > System > About > Advanced system settings)
```

To check a download, compare its SHA-256 with `checksums.txt` from the same release:
`shasum -a 256 <file>` on macOS, `sha256sum <file>` on Linux, `Get-FileHash <file>` in
PowerShell.

## With Go

If you have Go 1.26 or later:

```sh
go install github.com/blackfish9663/dustloom/cmd/dustloom@latest
```

The binary goes to `$(go env GOPATH)/bin` (usually `~/go/bin`), or to `$GOBIN` if it is
set. Make sure that directory is on your `PATH`. Pin a version with `@v0.1.0` instead of
`@latest`. No C compiler is needed.

## From source

```sh
git clone https://github.com/blackfish9663/dustloom
cd dustloom
go build -o bin/dustloom ./cmd/dustloom
```

Run it as `./bin/dustloom`, or copy `bin/dustloom` to a directory on your `PATH`. The
graph explorer is built in advance and committed in `web/dist`, so this needs Go only;
see [CONTRIBUTING.md](../CONTRIBUTING.md) to change the UI.

To build release archives for every platform from any machine:
`scripts/build-release.sh v0.0.0-dev dist`.

## Check the installation

```console
$ dustloom version
dustloom v0.1.0
format: loom 1
index schema: 5
go: go1.27.4
```

Then try it on the example workspace, from a clone of the repository:

```sh
dustloom index examples/Projects
dustloom trace examples/Projects redis-geo --up
dustloom ui examples/Projects            # http://127.0.0.1:7749/
```

## Upgrade

Run the install script or `go install` again, or download the new archive. When a new
version changes the index format, commands that read the index stop with
`index at <path> was built by a different Dustloom version`; run `dustloom index` again.
`.loom` files need no changes within format v1 (see
[Compatibility](loom-format.md#compatibility)).

In CI, install the same version as on developers' machines, so that a field one of them
uses is not rejected by an older binary.

## Uninstall

Delete the binary, and the `.dustloom/` directory in each root you indexed. Dustloom
writes nothing else.

## Troubleshooting

**`dustloom: command not found`:** the install directory is not on your `PATH`. Add it,
for example `export PATH="$HOME/.local/bin:$PATH"` in `~/.zshrc` or `~/.bashrc`. For
`go install`, add `$(go env GOPATH)/bin`.

**macOS: "dustloom" cannot be opened because Apple cannot check it for malicious
software:** release binaries are not notarized yet, and macOS blocks files downloaded with
a browser. Remove the quarantine flag once: `xattr -d com.apple.quarantine
~/.local/bin/dustloom`. The install script and `go install` are not affected.

**Windows: SmartScreen warns about an unrecognized app:** choose *More info*, then *Run
anyway*. Release binaries are not signed yet.

## Next steps

- [Set up Dustloom for your repositories](recipes.md#set-up-dustloom-for-your-repositories)
- [Connect a coding agent over MCP](mcp.md)
- [Make agents keep `.loom` files current](agents.md)
