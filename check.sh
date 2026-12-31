#!/usr/bin/env bash
# Usage: ./check.sh [compiler] [server] [kit] [contracts] [ledger] [scripts] [archive]
# Runs the named checks, or all of them. .github/workflows/ci.yml calls the same
# commands. contracts and ledger need the reference node, which m1/fetch.sh gets
# and builds in out/node. See CONTRIBUTING.md.
set -euo pipefail
export TEALGO_FALLBACK=refuse # see docs/BUILD.md, Optimizer
cd "$(dirname "$0")"
export GOWORK=off GOFLAGS=-mod=readonly
node=$PWD/out/node
mkdir -p out

compiler() { # the root module
  local unformatted
  # The sources of the promise never change, some of them have another format.
  unformatted=$(gofmt -l ./*.go cmd compiler docs examples internal m0 m1 stdlib tealtest | grep -v '^compiler/testdata/promise/' || true)
  [[ -z "$unformatted" ]] || { echo "run gofmt -w on: $unformatted" >&2; return 1; }
  go vet ./...
  go test -timeout 60m ./...
  go run ./docs/playground
}
server() { # the language server
  go -C cmd/tealgo-lsp vet ./...
  go -C cmd/tealgo-lsp test ./...
}
kit() { # tealgokit, with the front end for Algorand Python
  local unformatted
  unformatted=$(gofmt -l algopy kit)
  [[ -z "$unformatted" ]] || { echo "run gofmt -w on: $unformatted" >&2; return 1; }
  go -C algopy vet ./...
  go -C algopy test ./...
  go -C kit vet ./...
  go -C kit test ./...
}
contracts() { # the package for contract tests, with the examples
  m1/fetch.sh "$node"
  go -C tealtest vet ./...
  TEALGO_ALGOD=$node/algod go -C tealtest test -count=1 -v ./...
  TEALGO_ALGOD=$node/algod go -C starter test ./...
}
ledger() { # our contracts on the ledger of the node
  m1/ledger.sh "$node" "out/ledger-$(date -u +%Y%m%dT%H%M%S)"
}
scripts() { # the scripts and the workflow
  shellcheck -x check.sh m1/*.sh release/*.sh
  go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12
}
archive() { # the archives of a release, which are thrown away
  local dir
  dir=$(mktemp -d "$PWD/out/archive.XXXXXX")
  release/archive.sh "v$(sed -n 's/^const Version = "\(.*\)"$/\1/p' compiler/front/version.go)-check" "$dir/new"
  rm -r "$dir"
}

[[ $# -gt 0 ]] || set -- compiler server kit contracts ledger scripts archive
for name; do
  case $name in
  compiler | server | kit | contracts | ledger | scripts | archive) ;;
  *) sed -n '2s/^# //p' "$0" >&2 && exit 2 ;;
  esac
done
for name; do
  echo "== $name"
  "$name"
done
