#!/usr/bin/env bash
# Usage: release/archive.sh <version> <new directory>
# Builds tealgo, tealgo-py and tealgo-lsp for each system below and packs them
# with the licenses of everything that they contain. The version has to start with that of
# the compiler, for example v0.9.0 or v0.9.0-rc.1. It publishes nothing. The
# same sources and the same Go give the same archives.
set -euo pipefail
export TEALGO_FALLBACK=refuse # see docs/BUILD.md, Optimizer
export LC_ALL=C GOWORK=off CGO_ENABLED=0
version=${1:?pass a version}
root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -- "${2:?pass a new directory}"
out=$(cd "$2" && pwd)
cd "$root"
own=v$(sed -n 's/^const Version = "\(.*\)"$/\1/p' compiler/front/version.go)
[[ $version == "$own" || $version =~ ^"$own"-[0-9A-Za-z.-]+$ ]] || { echo "the version has to be $own or $own-NAME" >&2; exit 1; }
work=$(mktemp -d "$out/work.XXXXXX")
trap 'chmod -R u+w "$work" && rm -r "$work"' EXIT

# go-licenses by Google finds the license of each linked module and refuses
# those that it does not know or that are not in the list.
GOBIN="$work/bin" go install github.com/google/go-licenses/v2@v2.0.1
collect() { # module directory, package, new directory
  local tool=$work/bin/go-licenses log=$work/licenses.log own=github.com/AlgoNode/tealgo
  (cd "$1" &&
    "$tool" check "$2" --ignore "$own" --allowed_licenses MIT,BSD-2-Clause,BSD-3-Clause &&
    "$tool" save "$2" --ignore "$own" --save_path "$3") 2>"$log" || { cat "$log" >&2; exit 1; }
}

for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  export GOOS=${target%/*} GOARCH=${target#*/}
  name=tealgo-$version-$GOOS-$GOARCH
  dir=$work/$name
  mkdir -p "$dir/licenses"
  go build -trimpath -buildvcs=false -o "$dir/" ./cmd/tealgo
  go -C algopy build -trimpath -buildvcs=false -o "$dir/" ./tealgo-py
  go -C cmd/tealgo-lsp build -trimpath -buildvcs=false -o "$dir/" .
  collect . ./cmd/tealgo "$work/$name-tealgo"
  collect algopy ./tealgo-py "$work/$name-py"
  collect cmd/tealgo-lsp . "$work/$name-lsp"
  cp -Rf "$work/$name-tealgo/." "$work/$name-py/." "$work/$name-lsp/." "$dir/licenses/"
  # What go-licenses cannot see: Go itself and the library inside the compiler.
  mkdir -p "$dir/licenses/go" "$dir/licenses/stdlib"
  cp "$(go env GOROOT)/LICENSE" "$dir/licenses/go/"
  cp stdlib/LICENSE "$dir/licenses/stdlib/"
  cp LICENSE CHANGELOG.md "$dir/"
  chmod -R u=rwX,go=rX "$dir"
  tar -C "$work" --sort=name --mtime=@0 --owner=0 --group=0 --numeric-owner -cf - "$name" | gzip -n -9 >"$out/$name.tar.gz"
done
cd "$out"
sha256sum ./*.tar.gz | sed 's|\./||' >SHA256SUMS
cat SHA256SUMS
