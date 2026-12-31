#!/usr/bin/env bash
# Usage: TEALGO_ALGOD=/some/dir/algod stdlib/node_mutants.sh
# Break one function of the packages access, arc200, arcs, closing, ledger, smartasa and smartasaclient at a time.
# Their test in tealtest must fail for each copy. STDLIB_JOBS copies run at a time, 3 by default.
# Then cryptolab/mutants.sh does the same with the packages of CryptoLab, if they are here.
set -euo pipefail
export TEALGO_FALLBACK=refuse # see docs/BUILD.md, Optimizer
cd "$(dirname "$0")/.."
: "${TEALGO_ALGOD:?name an algod program}"
export GOWORK=off root=$PWD
out=$(mktemp -d "${TMPDIR:?use a private scratch directory}/node.XXXXXXXX")
export out
trap 'rm -rf -- "$out"' EXIT

# function|old text|new text
mutants=(
  'access.none||'
  'arc200.none||'
  'arcs.none||'
  'closing.none||'
  'ledger.none||'
  'smartasa.none||'
  'smartasaclient.none||'
  'arc200.TotalSupply|supply.GetOr(ZeroBytes(32))|ZeroBytes(32)'
  'arc200.BalanceOf|return balances.GetOr(owner, none())|return none()'
  'arc200.BalanceOf|_ = balances.Delete(owner)|balances.Set(owner, none())'
  'arc200.Allowance|allowances.GetOr(pair(owner, spender), none())|allowances.GetOr(pair(spender, owner), none())'
  'arc200.Allowance|_ = allowances.Delete(key)|allowances.Set(key, none())'
  'arc200.Allowance|"arc200_a"|"arc200_c"'
  'arc200.Allowance|Hash(sha512_256, |Hash(sha256, '
  'arc200.Allowance|AddressBytes(owner)+AddressBytes(spender)|AddressBytes(spender)+AddressBytes(owner)'
  'arc200.Allowance|AddressBytes(owner)+AddressBytes(spender)|AddressBytes(owner)'
  'arc200.Move|held >= Big(value)|held > Big(value)'
  'arc200.Move|store(owner, held-Big(value))|store(owner, held)'
  'arc200.Move|	credit(to, value)|	credit(from, value)'
  'arc200.Move|Emit(arc200_Transfer{from: from, to: to, value: value})|Emit(arc200_Transfer{from: to, to: from, value: value})'
  'arc200.Move|	credit(to, value)|	store(to, Big(BalanceOf(to))+Big(value))'
  'arc200.Transfer|Move(txn.Sender, to, value)|Move(to, txn.Sender, value)'
  'arc200.TransferFrom|left >= Big(value)|left > Big(value)'
  'arc200.TransferFrom|left-Big(value)|left'
  'arc200.TransferFrom|	Move(from, to, value)|	Move(from, txn.Sender, value)'
  'arc200.Approve|allow(txn.Sender, spender, Big(value))|allow(spender, txn.Sender, Big(value))'
  'arc200.Approve|Emit(arc200_Approval{owner: txn.Sender, spender: spender, value: value})|Emit(arc200_Approval{owner: spender, spender: txn.Sender, value: value})'
  'arc200.Mint|total <= |total < '
  'arc200.Mint|Assert(total <= BigBytes(BytesNot(ZeroBytes(32))), ErrSupply)|'
  'arc200.Mint|	credit(to, value)
	Emit(arc200_Transfer{from: Zero()|	store(to, Big(BalanceOf(to))+Big(value))
	Emit(arc200_Transfer{from: Zero()'
  'arc200.Mint|supply.Set(Encode(Narrow[uint256](total)))|'
  'arc200.Mint|Emit(arc200_Transfer{from: Zero(), to: to, value: value})|'
  'arc200.Burn|	debit(from, value)
	supply|	supply'
  'arc200.Burn|Big(TotalSupply()) - Big(value)|Big(TotalSupply())'
  'arc200.Burn|Emit(arc200_Transfer{from: from, to: Zero(), value: value})|'
  'access.Start|owner.Set(first)|owner.Set(app.Creator)
	next.Set(first)'
  'access.Owner|return owner.Must()|return Next()'
  'access.OnlyOwner|txn.Sender == owner.Must(), ErrOwner|true, ErrOwner'
  'access.Offer|	OnlyOwner()
	next|	next'
  'access.Offer|next.Set(to)|owner.Set(to)'
  'access.Next|next.GetOr(Zero())|next.GetOr(txn.Sender)'
  'access.Accept|to != Zero() && txn.Sender == to|to != Zero()'
  'access.Accept|	next.Delete()|'
  'access.Accept|	owner.Set(to)
	next|	next'
  'access.Has|return holders.Exists(holder{Role: role,|return holders.Exists(holder{Role: 1,'
  'access.Only|Has(role, txn.Sender)|Has(Pauser, txn.Sender)'
  'access.Grant|	OnlyOwner()
	Assert(role|	Assert(role'
  'access.Grant|	Assert(role != 0, ErrNoRole)|'
  'access.Grant|	Assert(who != Zero(), ErrZero)
	if|	if'
  'access.Grant|if !Has(role, who)|if true'
  'access.Revoke|	OnlyOwner()
	remove|	remove'
  'access.Revoke|remove(role, who)
}

// GiveUp|remove(role, txn.Sender)
}

// GiveUp'
  'access.GiveUp|remove(role, txn.Sender)|remove(role, owner.Must())'
  'access.SetPaused|Has(Pauser, txn.Sender), ErrRole|Has(1, txn.Sender), ErrRole'
  'access.SetPaused|Role = 18_446_744_073_709_551_615|Role = 0'
  'access.SetPaused|Role = 18_446_744_073_709_551_615|Role = 1'
  'access.SetPaused|if on != Paused()|if true'
  'access.SetPaused|paused.Set(1)|paused.Set(0)'
  'access.Paused|!= 0 }|== 0 }'
  'access.Running|!Paused()|true'
  'arcs.Burn|Assert(clawback == Zero(), ErrClawback)|_ = clawback'
  'arcs.Burn|	Assert(exists, ErrAsset)
	Assert(claw|	_ = exists
	Assert(claw'
  'arcs.Burn|!ledger.HoldsAsset(to, id)|true'
  'arcs.Burn|!ledger.HoldsAsset(to, id)|false'
  'arcs.Burn|has < need|has > need'
  'arcs.Burn|need - has|need'
  'arcs.CirculatingSupply|Arc62_get_circulating_supply(id)|Arc62_get_circulating_supply(id) + 1'
  'arcs.SendOrInbox|info.MBR + extra, Fee|info.MBR, Fee'
  'arcs.SendOrInbox|info.MBR+extra != 0|info.MBR != 0'
  'arcs.SendOrInbox|!info.RouterOptedIn|false'
  'arcs.SendOrInbox|to, extra)
}|to, 0)
}'
  'arcs.SendOrInbox|if ledger.HoldsAsset(to, id) {|if false {'
  'arcs.SendOrInbox|if extra != 0 {|if false {'
  'arcs.SendOrInbox|Receiver: to, Amount: extra|Receiver: to, Amount: extra + 1'
  'arcs.SendOrInbox|Amount: amount, Fee: 0})
		return to|Amount: amount + 1, Fee: 0})
		return to'
  'arcs.MetadataHash|Hash(sha256, json)|Hash(sha512_256, json)'
  'arcs.ExtraMetadataHash|"+json)+extra|"+json)'
  'arcs.ExtraMetadataHash|arc0003/amj|arc0003/am'
  'arcs.Repoint|itxn.Submit(itxn.AssetConfig{Asset: id, Manager: manager,|_ = manager; itxn.Submit(itxn.AssetConfig{Asset: id, Manager: app.Creator,'
  'arcs.Repoint|	Assert(AsAddress(digest[:]) != Zero(), ErrDigest)|'
  'arcs.Repoint|	Assert(reserve != Zero(), ErrReserve)|	_ = reserve'
  'arcs.Repoint|freeze, _ := AssetParam(id, AssetFreeze)|freeze := Zero()'
  'arcs.Repoint|clawback, _ := AssetParam(id, AssetClawback)|clawback := Zero()'
  'arcs.Random|Must_get(round, data)|Get(round, data)'
  'arcs.Random|Must_get(round, data)|Must_get(round, "")'
  'arcs.Random|Must_get(round, data)|Must_get(round+1, data)'
  'closing.Asset|	Assert(to != Zero(), ErrReceiver)|'
  'closing.Asset|AssetCloseTo: to|AssetCloseTo: app.Creator'
  'closing.Asset|, AssetCloseTo: to|'
  'closing.Asset|Receiver: to, Amount: 0|Receiver: to, Amount: 1'
  'closing.Asset|Fee: fee|Fee: 0'
  'closing.Asset|Fee: fee|Fee: itxn.DefaultFee()'
  'closing.Account|	Assert(to != Zero(), ErrReceiver)
	itxn.Submit(itxn.Payment|	itxn.Submit(itxn.Payment'
  'closing.Account|CloseRemainderTo: to|CloseRemainderTo: app.Creator'
  'closing.Account|, CloseRemainderTo: to|'
  'closing.Account|CloseRemainderTo: to, Fee: fee|CloseRemainderTo: to, Fee: 0'
  'closing.Account|CloseRemainderTo: to, Fee: fee|CloseRemainderTo: to, Fee: itxn.DefaultFee()'
  'ledger.Spendable|max(has, least)|has'
  'ledger.Spendable|max(has, least)|min(has, least)'
  'ledger.Spendable|max(has, least) - least|max(has, least)'
  'ledger.AccountOf|Assert(exists, ErrApp)|_ = exists'
  'ledger.AccountOf|AppAddress|AppCreator'
  'ledger.HoldsAsset|return joined|return !joined'
  'ledger.HoldsAsset|_, joined := Holding(who, id, AssetBalance)
	return joined|n, _ := Holding(who, id, AssetBalance)
	return n != 10'
  'ledger.HeaderRound|FirstValid - 1|LastValid - 1'
  'ledger.HeaderRound|FirstValid - 1|FirstValid'
  'ledger.FeeSink|BlkFeeSink|BlkProposer'
  'ledger.BlockTime|BlkTimestamp|BlkBonus'
  'ledger.Proposer|BlkProposer|BlkFeeSink'
  'ledger.Bonus|BlkBonus|BlkTimestamp'
  'smartasa.IsReserve|who == reserve.Must()|false'
  'smartasa.Only|id != 0 && id == assetID.GetOr(0)|id != 0'
  'smartasa.Binding|digits(app.ID)|digits(app.ID + 1)'
  'smartasa.Binding|range 19|range 2'
  'smartasa.Create|Assert(!assetID.Exists(), ErrExists)|'
  'smartasa.Create|DefaultFrozen: true|DefaultFrozen: false'
  'smartasa.Create|defaultFrozen.Set(flag(c.DefaultFrozen))|defaultFrozen.Set(0)'
  'smartasa.Configure|Assert(txn.Sender == manager.Must(), ErrManager)|'
  'smartasa.Configure|Assert(flag(c.DefaultFrozen) == defaultFrozen.Must(), ErrDefault)|'
  'smartasa.Configure|Assert(c.Total >= Issued(), ErrTotal)|'
  'smartasa.Configure|c.Total >= Issued()|c.Total > Issued()'
  'smartasa.Configure|	keeps(reserve.Must(), c.Reserve)|'
  'smartasa.Configure|	keeps(freezer.Must(), c.Freeze)|'
  'smartasa.Configure|	keeps(clawback.Must(), c.Clawback)|'
  'smartasa.Configure|c.Decimals <= 19 && |'
  'smartasa.Configure|len(c.UnitName) <= 8|true'
  'smartasa.Configure|len(c.Name) <= 32|true'
  'smartasa.Configure|len(c.URL) <= 96|true'
  'smartasa.Configure|len(c.MetadataHash) == 32|true'
  'smartasa.Current|Freeze: freezer.Must(), Clawback: clawback.Must()|Freeze: clawback.Must(), Clawback: freezer.Must()'
  'smartasa.Issued|1<<64 - 1 - held|1<<64 - 2 - held'
  'smartasa.IsFrozen|return frozen.Must() == 1|return false'
  'smartasa.IsAccountFrozen|return marked.GetOr(who, defaultFrozen.Must() == 1)|return marked.GetOr(who, false)'
  'smartasa.IsAccountFrozen|return marked.GetOr(who, defaultFrozen.Must() == 1)|return marked.GetOr(who, true)'
  'smartasa.SetFrozen|	Assert(txn.Sender == freezer.Must(), ErrFreezer)
	frozen|	frozen'
  'smartasa.SetFrozen|frozen.Set(flag(on))|frozen.Set(1)'
  'smartasa.SetAccountFrozen|	Assert(txn.Sender == freezer.Must(), ErrFreezer)
	if|	if'
  'smartasa.SetAccountFrozen|_ = marked.Delete(who)|marked.Set(who, on)'
  'smartasa.Transfer|caller == reserve.Must() && to != self|to != self'
  'smartasa.Transfer|caller == reserve.Must() && to != self|caller == reserve.Must()'
  'smartasa.Transfer|amount <= total.Must()-Issued()|amount < total.Must()-Issued()'
  'smartasa.Transfer|		Assert(amount <= total.Must()-Issued(), ErrTotal)|'
  'smartasa.Transfer|ErrTotal)
		Assert(frozen.Must() == 0, ErrFrozen)|ErrTotal)'
  'smartasa.Transfer|		moves(to)
	} else if to|	} else if to'
  'smartasa.Transfer|		moves(caller)|'
  'smartasa.Transfer|		Assert(from != Zero(), ErrSender)|		Assert(true, ErrSender)'
  'smartasa.Transfer|caller == reserve.Must() && from == caller|caller == reserve.Must()'
  'smartasa.Transfer|caller == reserve.Must() && from == caller|from == caller'
  'smartasa.Transfer|from == caller, ErrReserve)
		Assert(frozen.Must() == 0, ErrFrozen)|from == caller, ErrReserve)'
  'smartasa.Transfer|		moves(from)
	} else if caller|	} else if caller'
  'smartasa.Transfer|caller != clawback.Must()|true'
  'smartasa.Transfer|		Assert(from == caller, ErrSender)|'
  'smartasa.Transfer|ErrSender)
		Assert(frozen.Must() == 0, ErrFrozen)|ErrSender)'
  'smartasa.Transfer|		moves(from)
		moves(to)|		moves(to)'
  'smartasa.Transfer|		moves(from)
		moves(to)|		moves(from)'
  'smartasa.Destroy|	Assert(Issued() == 0, ErrIssued)|'
  'smartasa.Destroy|	assetID.Set(0)|'
  'smartasaclient.Verify|exists && found|(exists || true) && found'
  'smartasaclient.Verify| && frozen | && (frozen || true) '
  'smartasaclient.Verify| && clawback == self| && clawback != Zero()'
  'smartasaclient.Verify|freeze == self|true'
  'smartasaclient.Verify|manager == self|true'
  'smartasaclient.Verify|freeze == Zero()|false'
  'smartasaclient.Verify|manager == Zero()|false'
  'smartasaclient.Verify|Assert(creator == self, ErrBypass)|_ = creator'
  'smartasaclient.Verify|creator == self|creator != Zero()'
  'smartasaclient.OptIn|Receiver: app.Address|Receiver: txn.Sender'
  'smartasaclient.Held|return amount|return amount + 1'
  'smartasaclient.Send|app.Address, to)|to, app.Address)'
)

for package in access arc200 arcs closing ledger smartasa smartasaclient; do
  for function in $(sed -nE 's/^func ([A-Z][A-Za-z0-9_]*)\(.*/\1/p' "stdlib/_src/$package.go"); do
    grep -q "^$package\.$function|" <<<"$(printf '%s\n' "${mutants[@]}")" || { echo "no broken copy of $package.$function" >&2; exit 1; }
  done
done

# The test of arcs needs a contract that a public copy of this repository lacks.
if [[ ! -f tealtest/arcs_test.go ]]; then
  echo "no test of arcs here"
  for i in "${!mutants[@]}"; do [[ "${mutants[i]}" != arcs.* ]] || unset "mutants[i]"; done
fi

try() { # number, mutant
  local dir="$out/$1" name old new text file test also
  name=${2%%|*} old=${2#*|} new=${old#*|} old=${old%%|*}
  file=stdlib/_src/${name%%.*}.go test='(TestARC200|TestAllowanceIsAVoucher)'
  [[ "$name" != access.* ]] || test=TestAccess
  [[ "$name" != arcs.* ]] || test=TestArcs
  [[ "$name" != closing.* ]] || test=TestClosing
  [[ "$name" != ledger.* ]] || test=TestKnown
  [[ "$name" != smartasa.* ]] || test=TestSmartASA
  [[ "$name" != smartasaclient.* ]] || test=TestSmartASAClient
  mkdir "$dir"
  cp -r "$root"/{go.mod,go.sum,compiler,docs,internal,stdlib,tealtest} "$dir/"
  mkdir "$dir/m1"
  cp -r "$root/m1/testdata" "$dir/m1/"
  for also in contracts cryptolab; do [[ ! -d "$root/$also" ]] || cp -r "$root/$also" "$dir/"; done
  text=$(<"$dir/$file")
  if [[ -n "$old" ]]; then
    [[ "$text" == *"$old"* ]] || { echo "WRONG $1 $name: the text is not there"; return; }
    printf '%s\n' "${text/"$old"/"$new"}" >"$dir/$file"
  fi
  if (cd "$dir/tealtest" && GOMAXPROCS=2 go test -count=1 -run "^$test\$" .) >"$dir.log" 2>&1; then
    [[ "$name" == *.none ]] && echo "unchanged copy passes" || echo "WRONG $1 $name survives: $new"
  elif [[ "$name" == *.none ]] || ! grep -qE '(access|arc200|arcs|closing|known|smartasa|smartasaclient)_test.go' "$dir.log" || grep -q ' E_[A-Z]*: ' "$dir.log"; then
    echo "WRONG $1 $name fails for another reason: $(grep -m1 -E 'E_[A-Z]*:|FAIL' "$dir.log")"
  else
    echo "$name caught"
  fi
  rm -rf -- "$dir"
}
export -f try
for i in "${!mutants[@]}"; do printf '%s\0%s\0' "$i" "${mutants[i]}"; done |
  xargs -0 -n 2 -P "${STDLIB_JOBS:-3}" bash -c 'try "$@"' _ | tee "$out/result"
if grep -q WRONG "$out/result"; then exit 1; fi
[[ $(wc -l <"$out/result") == "${#mutants[@]}" ]]
echo "${#mutants[@]} copies"
[[ ! -d cryptolab ]] || cryptolab/mutants.sh
