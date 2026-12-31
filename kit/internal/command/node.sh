#!/usr/bin/env bash
# Usage: tealtest/node.sh [DIRECTORY]
# Gets the program algod of the reference node for contract tests, checks its
# digest and prints the line that names it for them. The directory is
# ~/.cache/tealgo without an argument. A second run downloads nothing.
#
# The program comes from the project go-algorand itself: for Linux from its
# container image of the commit in m1/node.tsv, which needs no Docker, for macOS
# from its nightly build of the same code. It is under the AGPL.
set -euo pipefail
commit=ea4fb39a870de590de6a06064944d6fdb0a04f05
nightly=https://algorand-releases.s3.amazonaws.com/channel/nightly/node_nightly_darwin-universal_5.2.2941.tar.gz
crane=github.com/google/go-containerregistry/cmd/crane@v0.20.6

dir=${1:-$HOME/.cache/tealgo}
mkdir -p -- "$dir"
dir=$(cd -- "$dir" && pwd)
image() { GOFLAGS='' GOWORK=off go run "$crane" export --platform "linux/$1" "algorand/algod:$commit" - | tar -xO node/bin/algod; }
case $(uname -sm) in
'Linux x86_64') get=(image amd64) digest=3de10a0267b3c709fbd84dd9014be5420401cf6022655cf31e52f6b9e38d6896 ;;
'Linux aarch64') get=(image arm64) digest=2929bff7d91d39ecf9e4213151d1039de06daf6d4743f043ae524b03e802f4ff ;;
Darwin*) get=(darwin) digest=22f573da86e2912da9e411aa2a96c1919487746c207799ee44d43a9bcdbee79a ;;
*) echo "no node is built for $(uname -sm). See docs/CLIENTS.md for a build from source" >&2; exit 1 ;;
esac
darwin() { curl -sSf "$nightly" | tar -xzO bin/algod; }
sum() { { sha256sum "$1" 2>/dev/null || shasum -a 256 "$1"; } | cut -d ' ' -f 1; }

if [[ ! -x $dir/algod || $(sum "$dir/algod") != "$digest" ]]; then
  echo "getting algod, about 200 MB" >&2
  "${get[@]}" >"$dir/algod.new"
  if [[ $(sum "$dir/algod.new") != "$digest" ]]; then
    echo "$dir/algod.new has the wrong digest $(sum "$dir/algod.new")" >&2
    exit 1
  fi
  chmod +x "$dir/algod.new"
  mv -- "$dir/algod.new" "$dir/algod"
fi
echo "export TEALGO_ALGOD='$dir/algod'"
