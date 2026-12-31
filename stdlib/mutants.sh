#!/usr/bin/env bash
# Usage: TEALGO_ALGOD=/some/dir/algod stdlib/mutants.sh [package ...]
# Break one function of the library at a time, of all packages that this file
# names without an argument. The test of the package in tealtest/stdlib_test.go
# must then complain about that function by name, for AVM 13 and for AVM 14.
# STDLIB_JOBS copies run at a time, 3 by default. node_mutants.sh has the other
# packages.
set -euo pipefail
export TEALGO_FALLBACK=refuse # see docs/BUILD.md, Optimizer
cd "$(dirname "$0")/.."
: "${TEALGO_ALGOD:?name an algod program}"
export GOWORK=off
out=$(mktemp -d "${TMPDIR:?use a private scratch directory}/library.XXXXXXXX")
export out
trap 'rm -rf -- "$out"' EXIT

# The compiler reads the packages from its executable. For the copies an
# overlay replaces only that reader, so one executable serves them all.
cat >"$out/embed.go" <<'GO'
package stdlib

import "os"

func Read(name string) ([]byte, error) {
	return os.ReadFile(os.Getenv("STDLIB_BROKEN") + "/stdlib/_src/" + name + ".go")
}
GO
printf '{"Replace":{"%s/stdlib/embed.go":"%s/embed.go"}}\n' "$PWD" "$out" >"$out/overlay.json"
go -C tealtest test -overlay "$out/overlay.json" -c -o "$out/check" .

tree=(stdlib/_src)
place() { echo "stdlib/_src/$1.go"; }
# shellcheck source=stdlib/broken.sh
source stdlib/broken.sh

label=none
add math "$(<stdlib/_src/math.go)" # control, the unchanged library

# Accounts
broken accounts.Resolve 'raw[:24] == ZeroBytes(24)' 'raw[:23] == ZeroBytes(23)'
broken accounts.Resolve 'who != Zero() && ' ''
broken accounts.Resolve 'AppAddress' 'AppCreator'
broken accounts.Resolve 'Assert(ok, "account application does not exist")' '_ = ok'
broken accounts.Resolve 'return escrow' $'_ = escrow\n\t\treturn who'
broken accounts.Balance 'avm.Balance' 'avm.MinBalance'
broken accounts.Balance 'Resolve(who)' 'who'
broken accounts.MinBalance 'avm.MinBalance' 'avm.Balance'
broken accounts.MinBalance 'Resolve(who)' 'who'

# Assets
broken asa.Create 'name, symbol' 'symbol, name'
broken asa.Create 'false' 'true'
broken asa.CreateWithDefaultFrozen 'Total: total' 'Total: total+1'
broken asa.CreateWithDefaultFrozen 'Decimals: uint64(decimals)' 'Decimals: 0'
broken asa.CreateWithDefaultFrozen 'bytes(name)' 'bytes(symbol)'
broken asa.CreateWithDefaultFrozen 'bytes(symbol)' 'bytes(name)'
broken asa.CreateWithDefaultFrozen 'Frozen: frozen' 'Frozen: !frozen'
for role in Manager Reserve Freeze Clawback; do
  broken asa.CreateWithDefaultFrozen "$role: self, " ''
done
broken asa.CreateWithDefaultFrozen 'Fee: 0' 'Fee: 1000'
broken asa.CreateWithDefaultFrozen 'return InnerField(0, CreatedAssetID)' 'return InnerField(0, CreatedAssetID) + 1'
broken asa.Destroy 'Asset: id' 'Asset: id+1'
broken asa.Destroy 'Fee: 0' 'Manager: app.Address, Reserve: Zero(), Freeze: Zero(), Clawback: Zero(), Fee: 0'
broken asa.Destroy 'Fee: 0' 'Fee: 1000'
broken asa.OptIn 'app.Address' 'txn.Sender'
broken asa.OptIn 'Fee: 0' 'Fee: 1000'
broken asa.OptIn 'itxn.AssetTransfer{Asset: id, ' 'itxn.AssetTransfer{Asset: id, AssetCloseTo: app.Creator, '
broken asa.Freeze 'accounts.Resolve(holder)' 'holder'
broken asa.Freeze 'InnerSet(FreezeAssetAccount, who)' $'_ = who\n\tInnerSet(FreezeAssetAccount, app.Address)'
broken asa.Freeze 'Frozen, frozen' 'Frozen, !frozen'
broken asa.Freeze 'Frozen, frozen' 'Frozen, true'
broken asa.Freeze 'InnerFee(0)' 'InnerDefaultFee()'
broken asa.Transfer 'accounts.Resolve(from)' 'from'
broken asa.Transfer 'accounts.Resolve(to)' 'to'
broken asa.Transfer 'InnerSet(AssetReceiver, receiver)' $'_ = receiver\n\tInnerSet(AssetReceiver, sender)'
broken asa.Transfer 'AssetSender, sender' 'AssetSender, receiver'
broken asa.Transfer 'AssetAmount, amount' 'AssetAmount, amount+1'
broken asa.Transfer 'AssetClawback' 'AssetManager'
broken asa.Transfer 'Assert(ok, "missing asset")' '_ = ok'
broken asa.Transfer 'Assert(sender == self, "transfer requires application sender")' ''
broken asa.Transfer 'if clawback == self {' 'if clawback == self && sender != self {'
broken asa.Transfer 'if clawback == self {' 'if true {'
broken asa.Transfer 'InnerFee(0)' 'InnerDefaultFee()'
broken asa.Balance 'accounts.Resolve(holder)' 'holder'
broken asa.Balance 'return value' 'return value + 1'
broken asa.Balance 'value, _ := Holding(accounts.Resolve(holder), id, AssetBalance)' \
  $'value, ok := Holding(accounts.Resolve(holder), id, AssetBalance)\n\tAssert(ok, "no holding")'
broken asa.TotalSupply 'AssetTotal' 'AssetDecimals'
broken asa.TotalSupply 'value, _ := AssetParam(id, AssetTotal);' 'value, ok := AssetParam(id, AssetTotal); Assert(ok, "no asset");'
broken asa.Decimals 'Narrow[uint8](value)' 'Narrow[uint8](value + 1)'
broken asa.Decimals 'AssetDecimals' 'AssetTotal'
broken asa.UnitName 'AssetUnitName' 'AssetName'
broken asa.Name 'AssetName' 'AssetUnitName'
broken asa.Name 'AssetName' 'AssetURL'

# Bytes and bits
for n in 16:32 32:16 64:32; do
  broken "bin.ExtractUint${n%:*}" 'data, at)' 'data, at+1)'
  broken "bin.ExtractUint${n%:*}" "avm.ExtractUint${n%:*}" "avm.ExtractUint${n#*:}"
done
broken bin.PadLeft 'ZeroBytes(width-len(data)) + data' 'data + ZeroBytes(width-len(data))'
broken bin.PadLeft 'width-len(data)' 'width-len(data)+1'
broken bin.PadLeft 'return ' $'if width < len(data) {\n\t\treturn data\n\t}\n\treturn '
broken bin.PadRight 'data + ZeroBytes(width-len(data))' 'ZeroBytes(width-len(data)) + data'
broken bin.PadRight 'width-len(data)' 'width-len(data)+1'
broken bin.PadRight 'return ' $'if width < len(data) {\n\t\treturn data\n\t}\n\treturn '
broken bits.BitLength 'BitLen(Encode(x))' 'BitLen(Encode(x)) + 1'
broken bits.BitLength 'Encode(x)' 'Extract(Encode(x), 1, 31)'
broken bits.BitLength 'BitLen(Encode(x))' 'Len(Encode(x)) * 8'

# Hashes and signatures
broken crypto.SHA512_256 'Hash(sha512_256' 'Hash(sha256'
broken crypto.SHA3_256 'Hash(sha3_256' 'Hash(keccak256'
broken crypto.Ed25519VerifyBare 'Bare(data, signature, key)' 'Bare(signature, data, key)'
broken crypto.Ed25519VerifyBare 'return VerifyEd25519Bare(data, signature, key)' 'return VerifyEd25519Bare(data, signature, key) || Len(data) > 0'
broken crypto.FalconVerify 'data, signature, key)' 'signature, data, key)'
broken crypto.FalconVerify 'return VerifyFalcon(' 'return !VerifyFalcon('
readonly vrf='return VerifyVRF(VrfAlgorand, message, proof, key)'
broken crypto.VRFVerify "$vrf" $'_, ok := VerifyVRF(VrfAlgorand, message, proof, key)\n\treturn Extract(proof, 0, 64), ok'
broken crypto.VRFVerify "$vrf" $'out, ok := VerifyVRF(VrfAlgorand, message, proof, key)\n\treturn Extract(out, 32, 32) + Extract(out, 0, 32), ok'
broken crypto.VRFVerify "$vrf" $'out, _ := VerifyVRF(VrfAlgorand, message, proof, key)\n\treturn out, true'

# Globals
broken globals.CurrentApplicationID 'app.ID' 'app.CallerID'
broken globals.CurrentApplicationAddress 'app.Address' 'app.Creator'
broken globals.CreatorAddress 'app.Creator' 'txn.Sender'
broken globals.CreatorAddress 'app.Creator' 'app.Address'
broken globals.GroupID 'global.GroupID' 'global.GenesisHash'
broken globals.GroupID 'global.GroupID' 'ZeroBytes(32)'
broken globals.LatestTimestamp 'global.LatestTimestamp' 'global.Round'
broken globals.LatestTimestamp 'global.LatestTimestamp' 'global.LatestTimestamp + 1'
broken globals.Round 'global.Round' 'global.LatestTimestamp'
broken globals.Round 'global.Round' 'global.Round - 1'
broken globals.Round 'global.Round' 'Group(txn.GroupIndex).FirstValid'
broken globals.OpcodeBudget 'return global.OpcodeBudget' 'return global.OpcodeBudget + 1'
broken globals.OpcodeBudget 'return global.OpcodeBudget' 'return 700'
broken globals.CallerApplicationID 'app.CallerID' 'app.ID'
broken globals.CallerApplicationID 'app.CallerID' '0'

# Group members: the neighbour fields, then the calling member for the asked one.
broken group.Size 'global.GroupSize' 'global.GroupSize - 1'
broken group.Size 'global.GroupSize' 'txn.GroupIndex'
fields=(
  Sender:Sender:Receiver Receiver:Receiver:CloseRemainderTo Receiver:Receiver:AssetReceiver Amount:Amount:Fee
  Amount:Amount:AssetAmount AssetReceiver:AssetReceiver:AssetCloseTo AssetReceiver:AssetReceiver:AssetSender
  AssetAmount:AssetAmount:Amount AssetAmount:AssetAmount:XferAsset AssetID:XferAsset:AssetAmount
  AssetID:XferAsset:ConfigAsset AssetID:XferAsset:FreezeAsset ApplicationID:ApplicationID:XferAsset Fee:Fee:Amount
  TypeEnum:TypeEnum:OnCompletion RekeyTo:RekeyTo:CloseRemainderTo RekeyTo:RekeyTo:AssetCloseTo
  CloseRemainderTo:CloseRemainderTo:Receiver CloseRemainderTo:CloseRemainderTo:AssetCloseTo
  AssetCloseTo:AssetCloseTo:AssetReceiver AssetCloseTo:AssetCloseTo:CloseRemainderTo
)
for each in "${fields[@]}"; do
  IFS=: read -r function field other <<<"$each"
  broken "group.Txn$function" ".$field" ".$other"
done
for function in Sender Receiver Amount AssetReceiver AssetAmount AssetID ApplicationID Fee TypeEnum RekeyTo CloseRemainderTo AssetCloseTo; do
  broken "group.Txn$function" 'Group(i)' 'Group(txn.GroupIndex)'
done

# The current transaction: neighbour fields, then the first member for this one.
fields=(
  Fee:Fee:Amount FirstValid:FirstValid:LastValid LastValid:LastValid:FirstValid Note:Note:Lease Lease:Lease:Note Lease:Lease:TxID
  TypeEnum:TypeEnum:OnCompletion ID:TxID:Lease RekeyTo:RekeyTo:CloseRemainderTo RekeyTo:RekeyTo:Sender
  CloseRemainderTo:CloseRemainderTo:AssetCloseTo CloseRemainderTo:CloseRemainderTo:RekeyTo
  AssetCloseTo:AssetCloseTo:CloseRemainderTo AssetCloseTo:AssetCloseTo:RekeyTo
)
for each in "${fields[@]}"; do
  IFS=: read -r function field other <<<"$each"
  broken "tx.$function" ".$field" ".$other"
done
for function in Fee FirstValid LastValid Note Lease TypeEnum ID RekeyTo CloseRemainderTo AssetCloseTo; do
  broken "tx.$function" 'txn.' 'Group(0).'
done
broken tx.Sender 'txn.Sender' 'Group(0).Sender'
broken tx.Sender 'txn.Sender' 'Group(txn.GroupIndex).RekeyTo'
broken tx.GroupIndex 'txn.GroupIndex' 'global.GroupSize - 1'
broken tx.ApplicationID 'txn.ApplicationID' 'txn.OnCompletion'
broken tx.OnCompletion 'txn.OnCompletion' '0'
broken tx.NumAppArgs 'txn.NumAppArgs' 'txn.NumAppArgs - 1'
broken tx.AppArg 'txn.ApplicationArgs[i]' 'txn.ApplicationArgs[i + 1]'
broken tx.AppArg 'txn.ApplicationArgs[i]' 'txn.ApplicationArgs[0]'

# Every slot of every function, then the bounds.
put='put[T uint64 | bytes]' get='get[T uint64 | bytes]' from='from[T uint64 | bytes]'
for slot in {11..20}; do
  next=$((slot == 20 ? 11 : slot + 1))
  for function in Store StoreBytes; do broken "scratch.$function" "($slot, value)" "($next, value)" "$put"; done
  for function in LoadSelf LoadBytesSelf; do broken "scratch.$function" "($slot)" "($next)" "$get"; done
  for function in Load LoadBytes; do broken "scratch.$function" "(i, $slot)" "(i, $next)" "$from"; done
done
for function in Store StoreBytes; do broken "scratch.$function" 'Trap()' '' "$put"; done
for function in LoadSelf LoadBytesSelf; do broken "scratch.$function" 'Trap()' $'var none T\n\t\treturn none' "$get"; done
for function in Load LoadBytes; do
  broken "scratch.$function" 'Trap()' $'var none T\n\t\treturn none' "$from"
  broken "scratch.$function" '(i, 15)' '(0, 15)' "$from"
  broken "scratch.$function" '(i, slot)' '(0, slot)'
done
broken scratch.Store 'value) }' 'value+1) }'
broken scratch.StoreBytes 'value) }' 'value + value) }'
broken scratch.LoadSelf '(slot) }' '(slot) + 1 }'
broken scratch.LoadBytesSelf '(slot) }' '(slot + 1) }'

# Arithmetic
broken math.Min 'min(a, b)' 'max(a, b)'
broken math.Min 'min(a, b)' 'a'
broken math.Max 'max(a, b)' 'min(a, b)'
broken math.Max 'max(a, b)' 'a'
broken math.Clamp 'Assert(low <= high, "inverted interval")' ''
broken math.Clamp 'Assert(low <= high' 'Assert(low < high'
broken math.Clamp 'min(max(x, low), high)' 'max(x, low)'
broken math.Clamp 'min(max(x, low), high)' 'min(x, high)'
broken math.AbsDiff 'return b - a' 'return T(SubWrap(uint64(a), uint64(b)))'
broken math.AbsDiff 'return a - b' 'return T(SubWrap(uint64(b), uint64(a)))'
broken math.AbsDiff 'return a - b' 'return a - b + 1'
broken math.Average '(a & b) +' '(a | b) -'
broken math.Average '(a & b) + ((a ^ b) >> 1)' '(a + b) / 2'
broken math.DivCeil 'return q + 1' 'return q'
broken math.DivCeil 'return q
}' 'return q + 1
}'
broken math.DivCeil 'q := a / d' $'if d == 0 {\n\t\treturn 0\n\t}\n\tq := a / d'
broken math.MulDivCeil 'return q + 1' 'return q'
broken math.MulDivCeil 'if MulWrap(q, d) != MulWrap(a, b) {' 'if true {'
broken math.MulDivCeil 'return q + 1' 'return AddWrap(q, 1)'
broken math.MulDivRound 'r >= d-r' 'r > d-r'
broken math.MulDivRound 'r >= d-r' 'r >= d/2'
broken math.MulDivRound 'r >= d-r' 'r != 0'
broken math.MulDivRound 'return q + 1' 'return AddWrap(q, 1)'
broken math.Pow10 'Pow(10, n)' 'Pow(n, 10)'
broken math.Pow10 'Pow(10, n)' 'Pow(10, n+1)'
broken math.Log2 'BitLen(n) - 1' 'BitLen(n)'
broken math.Log2 'BitLen(n) - 1' 'SubWrap(BitLen(n), 1)'
broken math.SqrtCeil 'r*r < n' 'r*r <= n'
broken math.SqrtCeil 'return r + 1' 'return r'
broken math.GCD 'a%b' 'a/b'
broken math.GCD 'range 128' 'range 64'
broken math.GCD $'\t\t\treturn a' $'\t\t\treturn b'

# Guards: every check left out, then the neighbour fields and another member.
broken guard.NoRekey 'Assert(member.RekeyTo == Zero(), ErrRekey)' '_ = member.RekeyTo'
broken guard.NoRekey 'member.' 'txn.'
broken guard.NoRekey 'member.' 'Group(0).'
broken guard.NoRekey 'RekeyTo' 'CloseRemainderTo'
broken guard.NoRekey '== Zero()' '!= Zero()'
broken guard.NoRekey '== Zero()' '== member.Sender'
for check in 'TypeEnum == tx.KindPayment, ErrKind' 'Sender == from, ErrSender' 'Receiver == to, ErrReceiver' 'Amount == amount, ErrAmount' 'CloseRemainderTo == Zero(), ErrClose'; do
  broken guard.Payment "Assert(member.$check)" ''
done
broken guard.Payment 'NoRekey(member)' ''
broken guard.Payment 'NoRekey(member)' 'NoRekey(txn)'
broken guard.Payment 'tx.KindPayment' 'tx.KindAssetTransfer'
broken guard.Payment 'Amount == amount' 'Amount >= amount'
broken guard.Payment 'Amount == amount' 'Amount <= amount'
broken guard.Payment 'member.Receiver' 'member.CloseRemainderTo'
broken guard.Payment 'member.CloseRemainderTo' 'member.AssetCloseTo'
broken guard.Payment 'member txn, from, to address, amount uint64) {' $'_ txn, from, to address, amount uint64) {\n\tmember := Group(txn.GroupIndex)'
broken guard.Payment 'member txn, from, to address, amount uint64) {' $'_ txn, from, to address, amount uint64) {\n\tmember := Group(0)'
for check in 'TypeEnum == tx.KindAssetTransfer, ErrKind' 'AssetSender == Zero(), ErrClawback' 'Sender == from, ErrSender' 'AssetReceiver == to, ErrReceiver' \
  'XferAsset == id, ErrAsset' 'AssetAmount == amount, ErrAmount' 'AssetCloseTo == Zero(), ErrClose'; do
  broken guard.AssetTransfer "Assert(member.$check)" ''
done
broken guard.AssetTransfer 'NoRekey(member)' ''
broken guard.AssetTransfer 'tx.KindAssetTransfer' 'tx.KindPayment'
broken guard.AssetTransfer 'AssetAmount == amount' 'AssetAmount >= amount'
broken guard.AssetTransfer 'AssetAmount == amount' 'AssetAmount <= amount'
broken guard.AssetTransfer 'member.AssetReceiver' 'member.Receiver'
broken guard.AssetTransfer 'member.AssetCloseTo' 'member.CloseRemainderTo'
broken guard.AssetTransfer 'member txn, from, to address, id, amount uint64) {' $'_ txn, from, to address, id, amount uint64) {\n\tmember := Group(txn.GroupIndex)'
broken guard.AssetTransfer 'member txn, from, to address, id, amount uint64) {' $'_ txn, from, to address, id, amount uint64) {\n\tmember := Group(0)'

# Checks of a signature program: each one left out, then the neighbour fields.
broken lsig.NoRekey 'txn.RekeyTo == Zero()' 'txn.RekeyTo == Zero() || true'
broken lsig.NoRekey 'RekeyTo' 'CloseRemainderTo'
broken lsig.NoRekey '== Zero()' '!= Zero()'
broken lsig.MaxFee 'txn.Fee <= most' 'txn.Fee <= most || true'
broken lsig.MaxFee '<= most' '< most'
broken lsig.MaxFee '<= most' '<= most+1'
broken lsig.MaxFee 'txn.Fee' 'txn.Amount'
broken lsig.NoClose 'txn.CloseRemainderTo == Zero()' 'txn.CloseRemainderTo == Zero() || true'
broken lsig.NoClose 'CloseRemainderTo' 'AssetCloseTo'
broken lsig.NoClose 'CloseRemainderTo' 'RekeyTo'
broken lsig.NoAssetClose 'txn.AssetCloseTo == Zero()' 'txn.AssetCloseTo == Zero() || true'
broken lsig.NoAssetClose 'AssetCloseTo' 'CloseRemainderTo'
broken lsig.CloseOnlyTo 'txn.CloseRemainderTo == to' 'txn.CloseRemainderTo != to'
broken lsig.CloseOnlyTo ' || txn.CloseRemainderTo == to' ''
broken lsig.CloseOnlyTo 'txn.CloseRemainderTo == Zero() || ' ''
broken lsig.CloseOnlyTo 'txn.CloseRemainderTo == Zero()' 'txn.AssetCloseTo == Zero()'
broken lsig.CloseOnlyTo '== to' '== txn.Receiver'
broken lsig.AssetCloseOnlyTo ' || txn.AssetCloseTo == to' ''
broken lsig.AssetCloseOnlyTo 'txn.AssetCloseTo == Zero() || ' ''
broken lsig.AssetCloseOnlyTo 'txn.AssetCloseTo == Zero()' 'txn.CloseRemainderTo == Zero()'
broken lsig.AssetCloseOnlyTo '== to' '== txn.AssetReceiver'
broken lsig.SponsoredNoRekey $'\tNoRekey()' ''
broken lsig.SponsoredNoRekey 'Assert(txn.Fee == 0, ErrFee)' ''
broken lsig.SponsoredNoRekey 'txn.Fee == 0' 'txn.Fee <= 1000'
broken lsig.SponsoredNoRekey 'Assert(txn.GroupIndex > 0, ErrFirst)' ''
broken lsig.SponsoredNoRekey 'txn.GroupIndex > 0' 'txn.GroupIndex > 1'
broken lsig.SponsoredNoRekey 'txn.GroupIndex > 0' 'txn.GroupIndex == 0'

# Plain sends
broken send.Payment 'Amount: amount' 'Amount: amount + 1'
broken send.Payment 'Amount: amount' 'Amount: fee'
broken send.Payment 'Receiver: to' 'Receiver: app.Address'
broken send.Payment 'Fee: fee' 'Fee: 0'
broken send.Payment 'Fee: fee' 'Fee: itxn.DefaultFee()'
broken send.Payment 'Amount: amount' 'Amount: amount, CloseRemainderTo: to'
broken send.Payment 'Amount: amount' 'Amount: amount, RekeyTo: to'
broken send.Asset 'Amount: amount' 'Amount: amount + 1'
broken send.Asset 'Asset: id' 'Asset: id + 1'
broken send.Asset 'Receiver: to' 'Receiver: app.Address'
broken send.Asset 'Fee: fee' 'Fee: 0'
broken send.Asset 'Fee: fee' 'Fee: itxn.DefaultFee()'
broken send.Asset 'Amount: amount' 'Amount: amount, AssetCloseTo: to'
broken send.Asset 'Amount: amount' 'Amount: amount, AssetSender: to'
broken send.Asset 'Amount: amount' 'Amount: amount, RekeyTo: to'

# Scales
broken fixed.MulFloor 'MulDiv(a, b, scale)' 'math.MulDivCeil(a, b, scale)'
broken fixed.MulFloor 'MulDiv(a, b, scale)' 'MulDiv(a, scale, b)'
broken fixed.MulFloor 'MulDiv(a, b, scale)' 'a * b / scale'
broken fixed.MulCeil 'math.MulDivCeil' 'MulDiv'
broken fixed.MulCeil 'math.MulDivCeil' 'math.MulDivRound'
for function in MulFloor MulCeil DivFloor DivCeil; do broken "fixed.$function" 'Assert(scale > 0, ErrScale)' ''; done
for function in DivFloor DivCeil; do
  broken "fixed.$function" '(a, scale, b)' '(a, b, scale)'
done
broken fixed.DivFloor 'MulDiv(a, scale, b)' 'math.MulDivCeil(a, scale, b)'
broken fixed.DivFloor 'MulDiv(a, scale, b)' 'a * scale / b'
broken fixed.DivCeil 'math.MulDivCeil' 'MulDiv'
broken fixed.DivCeil 'math.MulDivCeil' 'math.MulDivRound'
broken fixed.Rescale 'Assert(to > 0, ErrScale)' ''
broken fixed.Rescale 'return MulDiv(x, to, from)' 'return MulDiv(x, from, to)'
broken fixed.Rescale 'return MulDiv(x, to, from)' 'return math.MulDivRound(x, to, from)'
broken fixed.Rescale 'math.MulDivCeil(x, to, from)' 'MulDiv(x, to, from)'
broken fixed.Rescale 'math.MulDivCeil' 'math.MulDivRound'
broken fixed.Rescale 'math.MulDivRound' 'math.MulDivCeil'
broken fixed.Rescale 'math.MulDivRound(x, to, from)' 'MulDiv(x, to, from)'
broken fixed.Rescale 'panic(ErrRounding)' 'return MulDiv(x, to, from)'

# No exported function may be without a broken copy, here or in one of the two
# lists of node_mutants.sh. No package is left out.
listed=$(printf '%s\n' "${mutants[@]}" | cut -d . -f 2-)
listed+=$'\n'$(sed -nE "s/^  '([a-z0-9]+\.[A-Za-z0-9_]+)\|.*/\1/p" stdlib/node_mutants.sh)
for file in stdlib/_src/*.go; do
  package=$(basename "$file" .go)
  for function in $(sed -nE 's/^func ([A-Z][A-Za-z0-9_]*)[[(].*/\1/p' "$file"); do
    grep -qxF "$package.$function" <<<"$listed" || { echo "no broken copy of $package.$function" >&2; exit 1; }
  done
done

try() { # name of a copy
  local label=${1#*.} log="$out/broken/$1.log" test code=0
  test=${label%%.*}
  test="TestStdlib${test^}"
  [[ "$label" != none ]] || test=TestStdlib
  (cd tealtest && STDLIB_BROKEN="$out/broken/$1" "$out/check" -test.v -test.run "^$test") >"$log" 2>&1 || code=$?
  if [[ "$label" == none ]]; then
    if [[ "$code" == 0 ]] && grep -q '^PASS$' "$log"; then echo "$1 passes"; else echo "WRONG $1 fails"; fi
  elif [[ "$code" == 0 ]]; then
    echo "WRONG $1 survives: $(<"$out/broken/$1/change")"
  # The complaint must name the function. A crash or a refused build does not count.
  elif [[ $(grep -cE "^    --- FAIL: $test/AVM1[34] " "$log") != 2 ]] || grep -q 'panic:' "$log" ||
    ! grep -qE "WRONG ([A-Za-z0-9_.]+ )*${label//./\\.}[: ]" "$log"; then
    echo "WRONG $1 fails for another reason: $(<"$out/broken/$1/change"): $(grep -m 1 '_test.go:' "$log" | cut -c 1-240)"
  else
    echo "$1 caught: $(<"$out/broken/$1/change")"
  fi
  rm -r -- "$out/broken/$1" "$log"
}
export -f try
began=$SECONDS
wanted=$(printf '%s|' "${@:-[a-z0-9]*}")
printf '%s\n' "${mutants[@]}" | grep -E "^[0-9]*\.((${wanted%|})\.|none$)" >"$out/list"
[[ $(wc -l <"$out/list") -gt 1 ]] || { echo "no such package: $*" >&2; exit 1; }
xargs -P "${STDLIB_JOBS:-3}" -I{} bash -c 'try "$1"' _ {} <"$out/list" | tee "$out/result"
if grep '^WRONG' "$out/result" >&2; then exit 1; fi
[[ $(wc -l <"$out/result") == $(wc -l <"$out/list") ]]
echo "$(grep -c ' caught: ' "$out/result") broken copies caught on AVM 13 and on AVM 14 in $((SECONDS - began)) seconds"
