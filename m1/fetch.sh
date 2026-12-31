#!/usr/bin/env bash
# Usage: m1/fetch.sh <directory>
# Gets the reference node at the commit in node.tsv from its own repository,
# checks the digest of its files and builds what the tests need of it:
# <directory>/go-algorand with its C library and <directory>/algod. A second run
# checks the same files again and builds only what is missing.
#
# The node is under the AGPL. Nothing of it belongs into this repository.
set -euo pipefail
export LC_ALL=C GOWORK=off
IFS=$'\t' read -r url commit digest < <(grep -v '^#' "$(dirname "$0")/node.tsv")
mkdir -p -- "${1:?pass a directory for the node}"
cd -- "$1"
for tool in git go cc make autoconf automake libtoolize sha256sum; do
  command -v "$tool" >/dev/null || { echo "$tool is missing, see docs/LEDGER.md" >&2; exit 1; }
done
mkdir -p go-algorand
cd go-algorand
[[ -e .git ]] || git init -q
if [[ "$(git rev-parse -q --verify HEAD || true)" != "$commit" ]]; then
  git fetch -q --depth 1 "$url" "$commit"
  git -c core.autocrlf=false -c advice.detachedHead=false checkout -q FETCH_HEAD
fi
actual=$(find . -type f ! -path './crypto/copies/*' ! -path './crypto/libs/*' ! -path './.git/*' -print0 |
  sort -z | xargs -0 sha256sum | sha256sum | cut -d ' ' -f 1)
if [[ "$actual" != "$digest" ]]; then
  echo "$PWD has the digest $actual, want $digest" >&2
  exit 1
fi
log=$PWD/../libsodium.log
make -j "${GOMAXPROCS:-$(nproc)}" libsodium >"$log" 2>&1 || { tail -n 40 "$log" >&2; exit 1; }
go build -mod=readonly -o ../algod ./cmd/algod
echo "the node is ready: $PWD and $(cd .. && pwd)/algod"
