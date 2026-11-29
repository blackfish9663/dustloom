#!/bin/sh
# Build an evaluation workspace in <dir>: the .loom files in workspace/, small service code
# for app2 (Python) and app3 (Node), and the Dustloom rule and skill installed in both.
set -eu
if [ $# -ne 1 ]; then
  echo "usage: $0 <empty-or-new-dir>" >&2
  exit 1
fi
here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
mkdir -p "$1"
cp -R "$here/workspace/." "$1/"
cp -R "$here/fixtures/." "$1/"
for service in app2 app3; do
  cp "$repo/agents/rules/dustloom.md" "$1/$service/AGENTS.md"
  mkdir -p "$1/$service/.claude/skills"
  cp -R "$repo/agents/skills/dustloom" "$1/$service/.claude/skills/"
done
echo "Workspace ready in $1"
