#!/usr/bin/env bash
# Usage: m1/ledger.sh <directory for the node> <new report directory>
# Gets the reference node with m1/fetch.sh, builds the contracts of this
# repository and runs them on its ledger. Three things are compared: the
# programs with those of the node's assembler, the calls with models in Go, and
# the same calls without the optimizer and for AVM 13. The result has to be that
# of m1/ledger.txt. See docs/LEDGER.md.
set -euo pipefail
export TEALGO_FALLBACK=refuse # see docs/BUILD.md, Optimizer
umask 077
export LC_ALL=C GOWORK=off
export GOMAXPROCS="${GOMAXPROCS:-$(nproc)}"
unset M1_AVM M1_MUTANT M1_PUYA BENCH_ARM # they select other runs of the same tests
root=$(cd "$(dirname "$0")/.." && pwd)
mkdir -p -- "$(dirname -- "${2:?pass a new directory for the report}")"
mkdir -- "$2"
out=$(cd "$2" && pwd)
"$root/m1/fetch.sh" "${1:?pass a directory for the node}"
vm=$(cd "$1/go-algorand" && pwd)
mkdir "$out"/{build,runs,logs,tests,plain,v13,tmp,specs,broken,runs-plain,logs-plain,runs-v13,logs-v13}
export TMPDIR="$out/tmp" GOAVM_ROOT="$root" M1_BUILD="$out/build" M0_OUT="$out/runs" M1_SPECS="$out/specs"
large='^none$' status=0

cd "$root"
# shellcheck source=m1/build.sh
source m1/build.sh
# Examples with templates need values. tealtest/signatures_test.go builds and runs them.
mapfile -t examples < <(grep -L '= Template' examples/testdata/*.go)
each m1/testdata/*.go docs/examples/testdata/oracle.go "${examples[@]}"
templates
generated
random
settle

# Broken copies, to see that the comparison notices a fault.
broken() { # contract, exact old text, new text
  local source changed
  source=$(<"m1/testdata/$1.go")
  changed=${source/"$2"/"$3"}
  [[ "$changed" != "$source" ]] || { echo "nothing to break in $1" >&2; exit 1; }
  printf '%s\n' "$changed" >"$out/broken.go"
  "$out/tealgo" build -o "$out/broken/$1" "$out/broken.go"
  mv "$out/broken.go" "$out/broken/$1/source.go"
}
# A program embeds another by its path in the module, so the copies need one.
cp go.mod "$out/"
mkdir "$out/m1"
cp -r m1/testdata "$out/m1/"
broken forms '6 | ^m&^low' '6 | m&^low'
broken literals 'Name: name, UnitName: unit' 'Name: unit, UnitName: name'
broken parts 'Point{at(x), at(y)}' 'Point{at(y), at(x)}'
rm -r "$out/go.mod" "$out/m1"

# The tests extend a package of the node.
cp m0/*_test.go m1/*_test.go "$out/tests/"
(cd "$vm" && go test -mod=readonly -p "$GOMAXPROCS" -tags goavm_m0 -c -o "$out/m1.test" "$out"/tests/*_test.go)
cd "$out"
# Not here: the comparisons with PuyaPy, and TestM1Proofs, which needs points
# from the collections of other projects.
./m1.test -test.list '^(TestM1|TestExamples)' | grep -vE '^TestM1(Puya|Proofs$)' >logs/tests
suite logs <logs/tests
# A timestamp signature without the optimizer is too long for the fee of its test.
M1_BUILD="$out/plain" M0_OUT="$out/runs-plain" suite logs-plain < <(grep -vE 'TestM1(Corpus|Timestamp)' logs/tests)
M1_AVM=13 M1_BUILD="$out/v13" M0_OUT="$out/runs-v13" suite logs-v13 <logs/tests
for other in plain v13; do
  M1_OTHER=$other ./m1.test -test.v -test.run '^TestOtherRecords$' >"logs/$other" 2>&1 || status=1
done
for contract in build/*/contract.arc56.json; do
  name=$(basename "$(dirname "$contract")")
  ./tealgo clientspec "build/$name" >"specs/$name.json"
done
go -C "$root/m1/arc56" test -mod=readonly -count=1 -v . >logs/TestM1Interfaces 2>&1 || status=1
for log in $(grep -alE '^(--- FAIL|FAIL|panic:)' logs/* logs-plain/* logs-v13/* || true); do
  echo "== $log" >&2
  grep -av level=warning "$log" | tail -n 40 >&2
done
for name in forms literals parts; do
  test=TestM1${name^}
  if M1_BUILD="$out/broken" M0_OUT="$out/tmp" ./m1.test -test.v -test.run "^$test\$" >"logs/broken-$name" 2>&1 ||
    grep -aq 'panic:' "logs/broken-$name" || ! grep -aq "^--- FAIL: $test" "logs/broken-$name"; then
    echo "the fault in $name was not noticed" >&2
    status=1
  fi
done

{
  grep -ahoE '[a-zA-Z0-9-]+: [0-9]+ groups, .*|[0-9]+ programs, .*|[0-9]+ groups behave .*' logs/Test* logs/plain
  near runs
  {
    sort logs/refused
    grep -ahoE '[0-9]+ (programs, .*pinned assembler|prices .*)' logs-v13/*
    grep -ahoE '[0-9]+ groups behave .*' logs/v13
    near runs-v13
  } | sed 's/^/AVM 13: /'
  echo "3 faults noticed"
} >summary.txt
rm -rf m1.test tmp tests specs plain v13 broken widths jobs corpus1?.json costs1?.json
diff -u "$root/m1/ledger.txt" summary.txt || status=1
[[ "$status" == 0 ]] || { echo "the results in $out differ" >&2; exit 1; }
echo "$(wc -l <logs/tests) tests of $(find build -mindepth 1 -maxdepth 1 -type d | wc -l) contracts gave the results of m1/ledger.txt, see $out"
