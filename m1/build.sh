# shellcheck shell=bash disable=SC2059,SC2034,SC2154,SC2030,SC2031
# m1/run.sh and m1/ledger.sh read this file. It builds the contracts that are
# not translated from others, three times each: build/ for AVM 14, plain/ without
# the optimizer and v13/ for AVM 13. It needs root, vm and out, and the current
# directory is the root.
#
# Builds run beside each other: after `parallel f` each call of f is a job. A job
# has a directory of its own, $work, for sources that it writes and for its lines
# of the lists. settle waits for all of them and adds these lines in the order
# of the calls, so the lists are the same as one after another. Call it before
# anything that uses or removes what a job reads or writes.

# The instruction tables are those of the pinned node.
for v in 13 14; do
  go run ./compiler/avm/gen "$vm/data/transactions/logic/langspec_v$v.json" | cmp - "compiler/avm/v$v.tsv"
done
go build -o "$out/tealgo" ./cmd/tealgo

jobs=0 mutants=()
mkdir "$out/jobs"
job() { # command
  if [[ -n "${work:-}" ]]; then "$@"; return; fi # a part of another job
  while (($(jobs -rp | wc -l) >= GOMAXPROCS)); do
    wait -n || [[ $? == 127 ]] || settle # 127: all have ended by now
  done
  jobs=$((jobs + 1))
  mkdir "$out/jobs/$jobs"
  (
    work=$out/jobs/$jobs mutants=()
    GOMAXPROCS=1 "$@"
    ((${#mutants[@]} == 0)) || printf '%s\n' "${mutants[@]}" >"$work.mutants"
    rm -r "$work"
    : >"$work.done"
  ) &
}
settle() {
  wait
  local n lines
  for ((n = 1; n <= jobs; n++)); do # a job that stopped has given its reason
    [[ -e "$out/jobs/$n.done" ]] || { echo "a build failed, so the run stops" >&2; exit 1; }
    [[ ! -e "$out/jobs/$n.refused" ]] || cat "$out/jobs/$n.refused" >>"$out/logs/refused"
    [[ ! -e "$out/jobs/$n.mutants" ]] || { mapfile -t lines <"$out/jobs/$n.mutants"; mutants+=("${lines[@]}"); }
  done
  jobs=0
  rm -r "$out/jobs"
  mkdir "$out/jobs"
}
parallel() { # names of functions
  local name
  for name; do eval "_$(declare -f "$name")"; eval "$name() { job _$name \"\$@\"; }"; done
}

unoptimized() { echo "$1"; } # the source for a build without the optimizer, or nothing
build() {                    # name, source, -D options
  "$out/tealgo" build -o "$out/build/$1" "${@:3}" "$2"
  cp "$2" "$out/build/$1/source.go"
  local plain
  plain=$(unoptimized "$2")
  [[ -n "$plain" ]] || return 0
  "$out/tealgo" build -o "$out/plain/$1" -O 0 "${@:3}" "$plain"
  cp "$plain" "$out/plain/$1/source.go"
  [[ "$plain" != */plain.go ]] || rm "$plain" # made for this build
}
older() { # the same for AVM 13. A refusal goes to the summary
  if "$out/tealgo" build -o "$out/v13/$1" -avm 13 "${@:3}" "$2" 2>"$out/v13/$1.refused"; then
    rm "$out/v13/$1.refused"
    cp "$2" "$out/v13/$1/source.go"
  else
    head -n 1 "$out/v13/$1.refused" >>"$work.refused"
  fi
}
parallel build older
each() { # sources, each with the name of its file
  local file
  for file; do
    build "$(basename "$file" .go)" "$file"
    older "$(basename "$file" .go)" "$file"
  done
}
templates() { # sources that need values. One of them makes two contracts
  local tariff=m1/testdata/templates/tariff.go
  local each
  for each in build older; do
    $each tariff-low "$tariff" -D FEE=5 -D ROUNDS=3 -D OPEN=true -D KEY=0x6c6f77 -D CAP=1 -D TIER=0
    $each tariff-high "$tariff" -D FEE=1_000_000 -D ROUNDS=0 -D OPEN=false -D 'KEY="high"' \
      -D CAP=0xffffffffffffffffffffffffffffffff -D TIER=255
    # The programs inside factory.go, each by its own build.
    $each embedded-single m1/testdata/embedded/counter.go -D STEP=1 -D 'LABEL="single"'
    $each embedded-double m1/testdata/embedded/counter.go -D STEP=2 -D 'LABEL="double"'
    $each embedded-better m1/testdata/embedded/better.go
    $each embedded-digits m1/testdata/embedded/digits.go
    $each embedded-escrow m1/testdata/embedded/escrow.go -D MOST=50_000
  done
}
generated() {
  # More methods or cases than one match instruction can hold.
  local name i clear='\n//tealgo:clear\nfunc Clear() bool { return true }\n'
  {
    printf '//tealgo:app extra=3\npackage methods\n\n//tealgo:bare create NoOp\nfunc Start() {}\n'
    for i in {0..259}; do printf '\n//tealgo:method\nfunc M%d() { Log(Itob(%d)) }\n' "$i" "$i"; done
    printf "$clear"
  } >"$out/methods.go"
  {
    printf '//tealgo:app extra=3\npackage cases\n\n//tealgo:bare create NoOp\nfunc Start() {}\n'
    printf '\n//tealgo:method\nfunc Pick(x uint64) {\n\tswitch x {\n'
    for i in {0..519}; do printf '\tcase %d:\n\t\tLog(Itob(%d))\n' "$i" "$((i * 7 + 1))"; done
    printf '\tdefault:\n\t\tLog(Itob(0))\n\t}\n}\n'
    printf "$clear"
  } >"$out/cases.go"
  awk -f m1/fields.awk compiler/avm/v14.tsv >"$out/fields.go"   # every readable field
  awk -f m1/setters.awk compiler/avm/v14.tsv >"$out/setters.go" # every inner field
  for name in methods cases fields setters; do
    build "$name" "$out/$name.go"
    older "$name" "$out/$name.go"
  done
  settle
  rm "$out"/{methods,cases,fields,setters}.go
  # Every integer width and a fixed-point type of each size.
  mkdir "$out/widths"
  go run ./m1/widths "$out/widths"
  each "$out"/widths/*.go
}
given() { # a generated contract and its calls
  local name; name=$(basename "$1" .go)
  build "$name" "$1"
  older "$name" "$1"
  tee "$out/plain/$name/calls.json" "$out/v13/$name/calls.json" <"${1%.go}.json" >"$out/build/$name/calls.json"
}
parallel given
random() { # contracts and calls from a fixed seed, and one program for each instruction
  mkdir "$out/random"
  go run ./m1/random "$out/random" "${M1_RANDOM:-300}"
  go run ./m1/random "$out/random" "${M1_OPEN:-150}" open # loops that end at run time
  go run ./m1/random "$out/random" "${M1_FORMS:-150}" forms # all types and statements, and functions that only fail
  go run ./m1/shapes "$out/random" "${M1_SHAPES:-120}" "${M1_CALLS:-150}"
  go run ./m1/routers "$out/random" "${M1_ROUTERS:-60}" # route tables, compared with their model
  local file
  for file in "$out"/random/*.go; do given "$file"; done
  settle
  rm -r "$out/random"
  for v in 13 14; do
    go run ./m1/corpus $v >"$out/corpus$v.json"
    go run ./m1/corpus $v costs >"$out/costs$v.json"
  done
}
one() { ./m1.test -test.v -test.run "^$2\$" >"$1/$2" 2>&1; } # log directory, test
export -f one
# suite runs the tests named on its input and logs to the directory. The large
# ones take up to 3 GB each, so they run after the others and by themselves.
suite() {
  local names; names=$(cat)
  # shellcheck disable=SC2016
  local one=(-I{} env GOMAXPROCS=4 bash -c 'one "$@"' _ "$1" {})
  { grep -v "$large" <<<"$names" || true; } | xargs -P "$GOMAXPROCS" "${one[@]}" || status=1
  { grep "$large" <<<"$names" || true; } | xargs -P 3 "${one[@]}" || status=1
}
# How close the runs of each route came to its proven cost and stack depth.
near() { # record directory, writes its table to a file of that name
  sort "$1"/*.usage | awk -F '\t' -v OFS='\t' '
    { at = $1 OFS $2 OFS $3; runs[at] += $4; most[at] = $6; deep[at] = $8
      if ($5 > cost[at]) cost[at] = $5; if ($7 > stack[at]) stack[at] = $7 }
    END { for (at in runs) print at, runs[at], cost[at], most[at], stack[at], deep[at] }' | sort >all.tsv
  # Generated programs can have the same bytes, so only their runs are counted.
  grep -v '^\(random\|shape\|call\|route[0-9]\|widths\|misses\)' all.tsv >"$1.tsv"
  awk -F '\t' 'NR == FNR { n += $4; next } { full += $5 == $6; near += $5 * 10 >= $6 * 9; routes++ }
    END { print n " runs within their bounds, " full " of " routes " named routes and programs reach them, " near " by 90 percent" }' all.tsv "$1.tsv"
  rm all.tsv
}
# alone lists for each port how many calls were measured with only the budget
# that they bring, see contracts/tests/within_test.go.
alone() { # record directory
  awk -F '\t' '{ n = split(FILENAME, path, "/"); test = path[n]; sub(/\.alone$/, "", test)
    printf "%s, %s: %d calls measured alone, %d within one call in the original, %d of these not in the port, %d groups refused before a program\n", test, $1, $2, $3, $5, $4 }' "$1"/*.alone | sort
}
