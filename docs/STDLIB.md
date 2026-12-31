# TealGo standard library

The TealGo standard library has **21 packages**. They are part of TealGo 0.9 and [can change before 1.0](TealGo.md#what-stays), but never without an entry in the changelog. Import them directly with `tealgo/` paths. The compiler resolves them offline.

## Package index

- **Accounts and permissions** · [access](#access) · [accounts](#accounts) · [guard](#guard) · [ledger](#ledger) · [lsig](#lsig)
- **Transactions and state** · [closing](#closing) · [globals](#globals) · [group](#group) · [scratch](#scratch) · [send](#send) · [tx](#tx)
- **Assets and tokens** · [arc200](#arc200) · [arcs](#arcs) · [asa](#asa) · [smartasa](#smartasa) · [smartasaclient](#smartasaclient)
- **Numbers and bytes** · [bin](#bin) · [bits](#bits) · [crypto](#crypto) · [fixed](#fixed) · [math](#math)

[First import](#first-import) · [Measured costs](#prices-and-priorities) · [Verification](#verification)

Each entry pairs a signature with its purpose and an example. Call `math.DivCeil(7, 3)` to get `3`. A name with three parts, such as `arc200.Token.Arc200_balanceOf`, describes a method on a typed interface. Call it on a bound application instance.

## First import

Imports can stand alone or in one group. The compiler bundles the package sources and can resolve them offline, even
without a go.mod. Imports and their SHA-256 digests appear in the manifest and maps.
Each program pays for the code it calls. No helper automatically buys opcode budget.

```go
//tealgo:app
package quote

import "tealgo/math"

//tealgo:readonly
func Due(amount, rateBPS uint64) uint64 {
    Assert(rateBPS <= 10_000)
    return math.MulDivCeil(amount, rateBPS, 10_000)
}

//tealgo:clear
func Clear() bool { return true }
```

Use [avm](INTRINSICS.md) for individual instructions, typed values and compiler
operations. Standard packages use the same language and checks as ordinary shared
packages. A two-component import under `tealgo/` is reserved for the compiler.
Keep the meaning of roles, key layouts, opt-in policy and fee choices in the
application.

For hashes and signature checks, start with [crypto](#crypto). The [CryptoLab experiments](https://github.com/AlgoNode/tealgo-cryptolab/blob/main/docs/CRYPTOLAB.md#package-index), including the lottery and wallet tools, are unaudited and outside the TealGo 0.9 compatibility guarantee. [Get a package](https://github.com/AlgoNode/tealgo-cryptolab#use-a-package) to try them.

## Accounts and permissions

### access

Control ownership, roles and pauses.

Initialize once during creation. Holding ownership alone does not grant a role.

`import "tealgo/access"` · [Example till.go](../stdlib/testdata/till.go) · [Details](#owner-roles-and-pause)

| TealGo signature | Purpose |
|---|---|
| `access.Accept()` | Accept ownership as the nominee. [Example](../stdlib/testdata/till.go#L31) |
| `access.GiveUp(role Role)` | Drop the caller’s own role. [Example](../stdlib/testdata/till.go#L40) |
| `access.Grant(role Role, who address)` | Grant a role above zero as owner. [Example](../stdlib/testdata/till.go#L34) |
| `access.Has(role Role, who address) bool` | Check an account for a role. [Example](../stdlib/testdata/till.go#L49) |
| `access.Next() address` | Read the nominee, or zero if none. [Example](../stdlib/testdata/till.go#L46) |
| `access.Offer(to address)` | Nominate a successor or cancel with the zero address. [Example](../stdlib/testdata/till.go#L28) |
| `access.Only(role Role)` | Require the caller to hold a role. [Example](../stdlib/testdata/till.go#L17) |
| `access.OnlyOwner()` | Reject anyone except the owner. [Example](../stdlib/testdata/till.go#L23) |
| `access.Owner() address` | Read the current owner. [Example](../stdlib/testdata/till.go#L24) |
| `access.Paused() bool` | Read the pause flag. [Example](../stdlib/testdata/till.go#L46) |
| `access.Revoke(role Role, who address)` | Remove a role as owner. [Example](../stdlib/testdata/till.go#L37) |
| `access.Running()` | Reject a call during a pause. [Example](../stdlib/testdata/till.go#L16) |
| `access.SetPaused(on bool)` | Pause or resume as owner or pauser. [Example](../stdlib/testdata/till.go#L43) |
| `access.Start(first address)` | Set the first owner once, during creation. [Example](../stdlib/testdata/till.go#L12) |

[↑ Package index](#package-index)

### accounts

Read balances for addresses or encoded application IDs.

An encoded, nonzero application ID must resolve to an existing application.

`import "tealgo/accounts"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-byte-helpers-and-solidity-port)

| TealGo signature | Purpose |
|---|---|
| `accounts.Balance(who address) uint64` | Read the resolved balance in microAlgos. [Example](../stdlib/testdata/exercise.go#L61) |
| `accounts.MinBalance(who address) uint64` | Read the resolved minimum balance. [Example](../stdlib/testdata/exercise.go#L64) |
| `accounts.Resolve(who address) address` | Resolve a nonzero application ID encoded as an address to the application account. [Example](../stdlib/testdata/exercise.go#L58) |

[↑ Package index](#package-index)

### guard

Check a group member against an expected transaction. Choose its index in the calling contract.

Tie the index to the current call. Check fees and notes separately if they matter.

`import "tealgo/guard"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-guards-sends-and-scales)

| TealGo signature | Purpose |
|---|---|
| `guard.AssetTransfer(member txn, from, to address, id, amount uint64)` | Check the parties, asset ID, units and safety fields. [Example](../stdlib/testdata/exercise.go#L241) |
| `guard.NoRekey(member txn)` | Reject a rekey operation. [Example](../stdlib/testdata/exercise.go#L237) |
| `guard.Payment(member txn, from, to address, amount uint64)` | Check a payment’s parties, amount and safety fields. [Example](../stdlib/testdata/exercise.go#L239) |

[↑ Package index](#package-index)

### ledger

Look up accounts, assets and block headers.

Provide the referenced accounts and assets. The sender chooses the first valid round, which determines the header.

`import "tealgo/ledger"` · [Example known.go](../tealtest/testdata/known.go) · [Details](#accounts-blocks-and-names)

| TealGo signature | Purpose |
|---|---|
| `ledger.AccountOf(id uint64) address` | Resolve an existing application ID to its account. [Example](../tealtest/testdata/known.go#L29) |
| `ledger.BlockTime() uint64` | Read the selected header’s timestamp. [Example](../tealtest/testdata/known.go#L22) |
| `ledger.Bonus() uint64` | Read the block bonus excluding fees. [Example](../tealtest/testdata/known.go#L22) |
| `ledger.FeeSink() address` | Read the network fee account. [Example](../tealtest/testdata/known.go#L22) |
| `ledger.HeaderRound() uint64` | Return the round before the first valid round. [Example](../tealtest/testdata/known.go#L22) |
| `ledger.HoldsAsset(who address, id uint64) bool` | Check for an asset holding, including a zero balance. [Example](../tealtest/testdata/known.go#L32) |
| `ledger.Proposer() address` | Read the proposer or the zero address. [Example](../tealtest/testdata/known.go#L22) |
| `ledger.Spendable(who address) uint64` | Return the balance above the minimum, floored at zero. [Example](../tealtest/testdata/known.go#L26) |

[↑ Package index](#package-index)

### lsig

Check the transaction that a [signature program](TealGo.md#checks-from-the-library) signs.

Check the kind, receiver, amount, asset and clawback separately. With `sign any` both closes need a check.

`import "tealgo/lsig"` · [Example depositaddress.go](../examples/testdata/depositaddress.go) · [Details](#shipped-guards-sends-and-scales)

| TealGo signature | Purpose |
|---|---|
| `lsig.AssetCloseOnlyTo(to address)` | Allow no asset close, or one to this account. [Example](../examples/testdata/depositaddress.go#L30) |
| `lsig.CloseOnlyTo(to address)` | Allow no close of the account, or one to this account. [Example](../examples/testdata/depositaddress.go#L29) |
| `lsig.MaxFee(most uint64)` | Limit the fee of one transaction in microAlgos. [Example](../examples/testdata/subscription.go#L33) |
| `lsig.NoAssetClose()` | Reject the close of an asset holding, not that of the account. [Example](../stdlib/testdata/signer.go#L21) |
| `lsig.NoClose()` | Reject the close of the account, not that of a holding. [Example](../examples/testdata/subscription.go#L32) |
| `lsig.NoRekey()` | Reject a rekey operation. [Example](../examples/testdata/subscription.go#L31) |
| `lsig.SponsoredNoRekey()` | Reject a rekey, any fee and the first place of the group. [Example](../examples/testdata/depositaddress.go#L28) |

[↑ Package index](#package-index)

## Transactions and state

### closing

Give away everything of one kind that the application still has.

Check who calls and where it goes, because the functions do not. Use them when the contract ends.

`import "tealgo/closing"` · [Example closing.go](../tealtest/testdata/closing.go) · [Details](#shipped-guards-sends-and-scales)

| TealGo signature | Purpose |
|---|---|
| `closing.Account(to address, fee uint64)` | Send all Algos away, also the minimum balance. [Example](../tealtest/testdata/closing.go#L37) |
| `closing.Asset(id uint64, to address, fee uint64)` | Send all units of an asset away and opt out. [Example](../tealtest/testdata/closing.go#L29) |

[↑ Package index](#package-index)

### globals

Read the current application, group and network context.

Read the opcode budget at the point where it matters. It changes as the program runs.

`import "tealgo/globals"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-byte-helpers-and-solidity-port)

| TealGo signature | Purpose |
|---|---|
| `globals.CallerApplicationID() uint64` | Read the ID of the calling application. [Example](../stdlib/testdata/exercise.go#L86) |
| `globals.CreatorAddress() address` | Read the creator’s address. [Example](../stdlib/testdata/exercise.go#L85) |
| `globals.CurrentApplicationAddress() address` | Read its account address. [Example](../stdlib/testdata/exercise.go#L85) |
| `globals.CurrentApplicationID() uint64` | Read the running application ID. [Example](../stdlib/testdata/exercise.go#L85) |
| `globals.GroupID() bytes` | Read the transaction group digest. [Example](../stdlib/testdata/exercise.go#L86) |
| `globals.LatestTimestamp() uint64` | Read the latest block timestamp. [Example](../stdlib/testdata/exercise.go#L86) |
| `globals.OpcodeBudget() uint64` | Read the remaining opcode budget. [Example](../stdlib/testdata/exercise.go#L90) |
| `globals.Round() uint64` | Read the current round. [Example](../stdlib/testdata/exercise.go#L86) |

[↑ Package index](#package-index)

### group

Inspect another transaction by its zero-based group index.

Use an index below group.Size(). Check the transaction kind before interpreting a field.

`import "tealgo/group"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-byte-helpers-and-solidity-port)

| TealGo signature | Purpose |
|---|---|
| `group.Size() uint64` | Count the transactions in the group. [Example](../stdlib/testdata/exercise.go#L71) |
| `group.TxnAmount(i uint64) uint64` | Read the payment in microAlgos. [Example](../stdlib/testdata/exercise.go#L68) |
| `group.TxnApplicationID(i uint64) uint64` | Read the application called. [Example](../stdlib/testdata/exercise.go#L70) |
| `group.TxnAssetAmount(i uint64) uint64` | Read the number of asset units. [Example](../stdlib/testdata/exercise.go#L69) |
| `group.TxnAssetCloseTo(i uint64) address` | Read the asset close address. [Example](../stdlib/testdata/exercise.go#L71) |
| `group.TxnAssetID(i uint64) uint64` | Read the transferred asset ID. [Example](../stdlib/testdata/exercise.go#L69) |
| `group.TxnAssetReceiver(i uint64) address` | Read the asset recipient. [Example](../stdlib/testdata/exercise.go#L69) |
| `group.TxnCloseRemainderTo(i uint64) address` | Read the payment close address. [Example](../stdlib/testdata/exercise.go#L71) |
| `group.TxnFee(i uint64) uint64` | Read the transaction fee. [Example](../stdlib/testdata/exercise.go#L70) |
| `group.TxnReceiver(i uint64) address` | Read the payment recipient. [Example](../stdlib/testdata/exercise.go#L68) |
| `group.TxnRekeyTo(i uint64) address` | Read the new rekey address. [Example](../stdlib/testdata/exercise.go#L71) |
| `group.TxnSender(i uint64) address` | Read the sender. [Example](../stdlib/testdata/exercise.go#L68) |
| `group.TxnTypeEnum(i uint64) uint64` | Read the transaction kind. [Example](../stdlib/testdata/exercise.go#L70) |

[↑ Package index](#package-index)

### scratch

Exchange unsigned integers and bytes in scratch slots 11 through 20.

Read a slot only after writing the same type. Group reads must point to an earlier transaction. Check which application it calls.

`import "tealgo/scratch"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-byte-helpers-and-solidity-port)

| TealGo signature | Purpose |
|---|---|
| `scratch.Load(i, slot uint64) uint64` | Read an integer from an earlier group member. [Example](../stdlib/testdata/exercise.go#L136) |
| `scratch.LoadBytes(i, slot uint64) bytes` | Read bytes from an earlier group member. [Example](../stdlib/testdata/exercise.go#L145) |
| `scratch.LoadBytesSelf(slot uint64) bytes` | Read bytes from this call. [Example](../stdlib/testdata/exercise.go#L127) |
| `scratch.LoadSelf(slot uint64) uint64` | Read an integer from this call. [Example](../stdlib/testdata/exercise.go#L115) |
| `scratch.Store(slot uint64, value uint64)` | Write an integer. [Example](../stdlib/testdata/exercise.go#L111) |
| `scratch.StoreBytes(slot uint64, value bytes)` | Write bytes. [Example](../stdlib/testdata/exercise.go#L123) |

[↑ Package index](#package-index)

### send

Submit a single inner transaction from the application account.

Check caller permissions and the receiver, and cover the inner fee explicitly or through fee pooling. Nothing is checked, and the amount comes before the fee.

`import "tealgo/send"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-guards-sends-and-scales)

| TealGo signature | Purpose |
|---|---|
| `send.Asset(id uint64, to address, amount, fee uint64)` | Send asset units with an explicit fee. [Example](../stdlib/testdata/exercise.go#L249) |
| `send.Payment(to address, amount, fee uint64)` | Pay microAlgos with an explicit fee. [Example](../stdlib/testdata/exercise.go#L246) |

[↑ Package index](#package-index)

### tx

Inspect the transaction that invoked this program.

Check NumAppArgs before indexing. A method selector occupies slot zero.

`import "tealgo/tx"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#accounts-blocks-and-names)

| TealGo signature | Purpose |
|---|---|
| `tx.AppArg(i uint64) bytes` | Read a raw argument by index. [Example](../stdlib/testdata/exercise.go#L81) |
| `tx.ApplicationID() uint64` | Read the called application ID. [Example](../stdlib/testdata/exercise.go#L77) |
| `tx.AssetCloseTo() address` | Read the asset close target. [Example](../stdlib/testdata/exercise.go#L77) |
| `tx.CloseRemainderTo() address` | Read the payment close target. [Example](../stdlib/testdata/exercise.go#L77) |
| `tx.Fee() uint64` | Read the fee in microAlgos. [Example](../stdlib/testdata/exercise.go#L76) |
| `tx.FirstValid() uint64` | Read the first valid round. [Example](../stdlib/testdata/exercise.go#L76) |
| `tx.GroupIndex() uint64` | Read the position within the group. [Example](../stdlib/testdata/exercise.go#L76) |
| `tx.ID() bytes` | Read the transaction ID. [Example](../stdlib/testdata/exercise.go#L76) |
| `tx.LastValid() uint64` | Read the last valid round. [Example](../stdlib/testdata/exercise.go#L76) |
| `tx.Lease() bytes` | Read the lease bytes. [Example](../stdlib/testdata/exercise.go#L76) |
| `tx.Note() bytes` | Read the note bytes. [Example](../stdlib/testdata/exercise.go#L76) |
| `tx.NumAppArgs() uint64` | Count application arguments. [Example](../stdlib/testdata/exercise.go#L77) |
| `tx.OnCompletion() uint64` | Read the completion action. [Example](../stdlib/testdata/exercise.go#L77) |
| `tx.RekeyTo() address` | Read the rekey target. [Example](../stdlib/testdata/exercise.go#L77) |
| `tx.Sender() address` | Read the sender’s address. [Example](../stdlib/testdata/exercise.go#L76) |
| `tx.TypeEnum() uint64` | Read the transaction kind. [Example](../stdlib/testdata/exercise.go#L76) |

[↑ Package index](#package-index)

## Assets and tokens

### arc200

Implement token balances, allowances and supply. Authorize privileged changes in your contract.

Bind Token to the target application. Protect Move, Mint and Burn with the issuer’s own policy.

`import "tealgo/arc200"` · [Example token.go](../stdlib/testdata/token.go) · [Details](#arc-200-tokens)

| TealGo signature | Purpose |
|---|---|
| `arc200.Allowance(owner, spender address) uint256` | Read what a spender may still use. [Example](../stdlib/testdata/token.go#L60) |
| `arc200.Approve(spender address, value uint256) bool` | Replace the spender’s allowance. Decide who pays for the box. [Example](../stdlib/testdata/token.go#L44) |
| `arc200.BalanceOf(owner address) uint256` | Read a holder’s balance. [Example](../stdlib/testdata/token.go#L29) |
| `arc200.Burn(from address, value uint256)` | Remove units and reduce supply. The only way to destroy them. [Example](../stdlib/testdata/token.go#L74) |
| `arc200.Mint(to address, value uint256)` | Issue new units and increase supply. Fails for the zero address. [Example](../stdlib/testdata/token.go#L70) |
| `arc200.Move(from, to address, value uint256)` | Move units between accounts after your own authorization checks. Fails if `to` is the zero address. `arc200.Move(from, to, value)` |
| `arc200.Token.Arc200_allowance(owner address, spender address) uint256` | Read a spending allowance. `token.Arc200_allowance(owner, spender)` |
| `arc200.Token.Arc200_approve(spender address, value uint256) bool` | Set a spending allowance. `token.Arc200_approve(spender, value)` |
| `arc200.Token.Arc200_balanceOf(owner address) uint256` | Read an account balance. `token.Arc200_balanceOf(owner)` |
| `arc200.Token.Arc200_decimals() uint8` | Read the decimal precision. `token.Arc200_decimals()` |
| `arc200.Token.Arc200_name() [32]byte` | Read the token name. `token.Arc200_name()` |
| `arc200.Token.Arc200_symbol() [8]byte` | Read the ticker symbol. `token.Arc200_symbol()` |
| `arc200.Token.Arc200_totalSupply() uint256` | Read the supply. `token.Arc200_totalSupply()` |
| `arc200.Token.Arc200_transfer(to address, value uint256) bool` | Transfer tokens as the caller. [Example](../stdlib/testdata/token.go#L81) |
| `arc200.Token.Arc200_transferFrom(from address, to address, value uint256) bool` | Spend from an approved balance. `token.Arc200_transferFrom(from, to, value)` |
| `arc200.TotalSupply() uint256` | Read the supply in local token storage. [Example](../stdlib/testdata/token.go#L26) |
| `arc200.Transfer(to address, value uint256) bool` | Send units from the caller. Fails if `to` is the zero address. [Example](../stdlib/testdata/token.go#L32) |
| `arc200.TransferFrom(from, to address, value uint256) bool` | Move units and reduce the caller’s allowance. Fails if `to` is the zero address. [Example](../stdlib/testdata/token.go#L35) |

[↑ Package index](#package-index)

### arcs

Call shared ARC applications and work with asset metadata.

Use a trusted application ID for the selected network. Include the resources and fees of any inner calls.

`import "tealgo/arcs"` · [Example shared.go](../stdlib/testdata/shared.go) · [Details](#shared-applications-and-asset-metadata)

| TealGo signature | Purpose |
|---|---|
| `arcs.Beacon.Get(round uint64, user_data bytes) bytes` | Request beacon data for a round. `beacon.Get(round, user_data)` |
| `arcs.Beacon.Must_get(round uint64, user_data bytes) bytes` | Require a beacon result for a round. `beacon.Must_get(round, user_data)` |
| `arcs.Burn(burner, id, amount uint64)` | Send units to the ARC-54 burn application. [Example](../stdlib/testdata/shared.go#L34) |
| `arcs.Burner.Arc54_optIntoASA(asa asset)` | Ask the burn application to opt in. `burner.Arc54_optIntoASA(asa)` |
| `arcs.CirculatingSupply(supply, id uint64) uint64` | Query the nominated ARC-62 supply source. [Example](../stdlib/testdata/shared.go#L44) |
| `arcs.ExtraMetadataHash(json, extra bytes) bytes` | Hash ARC-3 metadata with extra metadata. [Example](../stdlib/testdata/shared.go#L48) |
| `arcs.Inbox.Arc59_claim(asa uint64)` | Claim an asset from the inbox. `inbox.Arc59_claim(asa)` |
| `arcs.Inbox.Arc59_claimAlgo()` | Claim Algos from the inbox. `inbox.Arc59_claimAlgo()` |
| `arcs.Inbox.Arc59_getInbox(receiver address) address` | Look up the recipient’s inbox. `inbox.Arc59_getInbox(receiver)` |
| `arcs.Inbox.Arc59_getOrCreateInbox(receiver address) address` | Find or create the recipient’s inbox. `inbox.Arc59_getOrCreateInbox(receiver)` |
| `arcs.Inbox.Arc59_getSendAssetInfo(receiver address, asset uint64) SendAssetInfo` | Read the costs and transactions needed for delivery. `inbox.Arc59_getSendAssetInfo(receiver, asset)` |
| `arcs.Inbox.Arc59_optRouterIn(asa uint64)` | Ask the router to opt in to an asset. `inbox.Arc59_optRouterIn(asa)` |
| `arcs.Inbox.Arc59_reject(asa uint64)` | Reject an asset delivery. `inbox.Arc59_reject(asa)` |
| `arcs.Inbox.Arc59_sendAsset(transfer axfer, receiver address, additionalReceiverFunds uint64) address` | Route an asset transfer to the recipient. `inbox.Arc59_sendAsset(transfer, receiver, additionalReceiverFunds)` |
| `arcs.MetadataHash(json bytes) bytes` | Hash ARC-3 metadata without extra metadata. [Example](../stdlib/testdata/shared.go#L48) |
| `arcs.Random(beacon, round uint64, data bytes) bytes` | Mix user data with the ARC-21 beacon value. [Example](../stdlib/testdata/shared.go#L52) |
| `arcs.Repoint(id uint64, digest [32]byte)` | Update an ARC-19 asset’s content digest. [Example](../stdlib/testdata/shared.go#L28) |
| `arcs.SendOrInbox(router, id, amount uint64, to address, extra uint64) address` | Send directly or via an ARC-59 inbox. [Example](../stdlib/testdata/shared.go#L40) |
| `arcs.Supply.Arc62_get_circulating_supply(asset_id uint64) uint64` | Query the supply application. `supply.Arc62_get_circulating_supply(asset_id)` |

[↑ Package index](#package-index)

### asa

Create, manage and inspect Algorand Standard Assets. Authorize writes and pool inner transaction fees.

Supply available asset and account references. Transfers from other accounts require clawback authority.

`import "tealgo/asa"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-byte-helpers-and-solidity-port)

| TealGo signature | Purpose |
|---|---|
| `asa.Balance(holder address, id uint64) uint64` | Read a holding in base units. [Example](../stdlib/testdata/exercise.go#L55) |
| `asa.Create(total uint64, decimals uint8, name, symbol string) uint64` | Create an asset and return its ID. [Example](../stdlib/testdata/exercise.go#L29) |
| `asa.CreateWithDefaultFrozen(total uint64, decimals uint8, name, symbol string, frozen bool) uint64` | Create an asset with an explicit default freeze flag. [Example](../stdlib/testdata/exercise.go#L34) |
| `asa.Decimals(id uint64) uint8` | Read the decimal precision. [Example](../stdlib/testdata/exercise.go#L51) |
| `asa.Destroy(id uint64)` | Destroy an asset. [Example](../stdlib/testdata/exercise.go#L38) |
| `asa.Freeze(id uint64, holder address, frozen bool)` | Freeze or unfreeze a holding. [Example](../stdlib/testdata/exercise.go#L44) |
| `asa.Name(id uint64) string` | Read the asset name. [Example](../stdlib/testdata/exercise.go#L51) |
| `asa.OptIn(id uint64)` | Opt the application into an asset. [Example](../stdlib/testdata/exercise.go#L41) |
| `asa.TotalSupply(id uint64) uint64` | Read the total number of units. [Example](../stdlib/testdata/exercise.go#L51) |
| `asa.Transfer(id uint64, from, to address, amount uint64)` | Transfer units between accounts. [Example](../stdlib/testdata/exercise.go#L47) |
| `asa.UnitName(id uint64) string` | Read the asset unit name. [Example](../stdlib/testdata/exercise.go#L51) |

[↑ Package index](#package-index)

### smartasa

Control an ARC-20 asset from its issuing application.

Bind the controller to its asset ID and check the role required for each change.

`import "tealgo/smartasa"` · [Example smartasa.go](../stdlib/testdata/smartasa.go) · [Details](#smart-asas)

| TealGo signature | Purpose |
|---|---|
| `smartasa.Binding() string` | Build the controller URL for this app. [Example](../stdlib/testdata/smartasa.go#L29) |
| `smartasa.Configure(id uint64, c Config)` | Update the asset configuration. [Example](../stdlib/testdata/smartasa.go#L35) |
| `smartasa.Create(c Config, binding string) uint64` | Create the managed asset and return its ID. [Example](../stdlib/testdata/smartasa.go#L27) |
| `smartasa.Current(id uint64) Config` | Read the current configuration. [Example](../stdlib/testdata/smartasa.go#L41) |
| `smartasa.Destroy(id uint64)` | Destroy the managed asset. [Example](../stdlib/testdata/smartasa.go#L73) |
| `smartasa.IsAccountFrozen(id uint64, who address) bool` | Read a holder’s freeze state. [Example](../stdlib/testdata/smartasa.go#L67) |
| `smartasa.IsFrozen(id uint64) bool` | Read the global freeze flag. [Example](../stdlib/testdata/smartasa.go#L63) |
| `smartasa.IsReserve(who address) bool` | Check the reserve address. [Example](../stdlib/testdata/smartasa.go#L46) |
| `smartasa.Issued() uint64` | Count units held outside the application. [Example](../stdlib/testdata/smartasa.go#L79) |
| `smartasa.Only(id uint64)` | Require the managed asset ID. [Example](../stdlib/testdata/smartasa.go#L78) |
| `smartasa.SetAccountFrozen(id uint64, who address, on bool)` | Set one account’s freeze state. [Example](../stdlib/testdata/smartasa.go#L59) |
| `smartasa.SetFrozen(id uint64, on bool)` | Freeze or unfreeze the asset. [Example](../stdlib/testdata/smartasa.go#L54) |
| `smartasa.Transfer(id, amount uint64, from, to address)` | Move units under the controller’s rules. [Example](../stdlib/testdata/smartasa.go#L49) |

[↑ Package index](#package-index)

### smartasaclient

Hold or send a Smart ASA controlled by another application.

Verify the controller before use. An asset configuration check cannot attest to the controller’s program.

`import "tealgo/smartasaclient"` · [Example smartvault.go](../stdlib/testdata/smartvault.go) · [Details](#smart-asas-of-other-applications)

| TealGo signature | Purpose |
|---|---|
| `smartasaclient.Controller.Asset_transfer(xfer_asset asset, asset_amount uint64, asset_sender, asset_receiver account)` | Request a transfer through the controller. `controller.Asset_transfer(xfer_asset, asset_amount, asset_sender, asset_receiver)` |
| `smartasaclient.Controller.Get_account_is_frozen(freeze_asset asset, freeze_account account) bool` | Query an account freeze flag. `controller.Get_account_is_frozen(freeze_asset, freeze_account)` |
| `smartasaclient.Controller.Get_asset_config(asset asset) ReportedConfig` | Read the controller’s asset configuration. `controller.Get_asset_config(asset)` |
| `smartasaclient.Controller.Get_asset_is_frozen(freeze_asset asset) bool` | Query the global freeze flag. `controller.Get_asset_is_frozen(freeze_asset)` |
| `smartasaclient.Controller.Get_circulating_supply(asset asset) uint64` | Query circulating units. `controller.Get_circulating_supply(asset)` |
| `smartasaclient.Held(id uint64) uint64` | Read this application’s holding, or zero. [Example](../stdlib/testdata/smartvault.go#L34) |
| `smartasaclient.OptIn(id uint64)` | Opt this application into the asset. [Example](../stdlib/testdata/smartvault.go#L24) |
| `smartasaclient.Send(id, controller, amount uint64, to address)` | Ask the controller to send units. [Example](../stdlib/testdata/smartvault.go#L53) |
| `smartasaclient.Verify(id, controller uint64)` | Check the asset’s controller configuration. [Example](../stdlib/testdata/smartvault.go#L23) |

[↑ Package index](#package-index)

## Numbers and bytes

### bin

Decode numbers and pad byte strings.

Reads must fit the input. Padding can only grow to at most 4,096 bytes.

`import "tealgo/bin"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-byte-helpers-and-solidity-port)

| TealGo signature | Purpose |
|---|---|
| `bin.ExtractUint16(data bytes, at uint64) uint64` | Read two bytes as a big-endian integer. [Example](../stdlib/testdata/exercise.go#L301) |
| `bin.ExtractUint32(data bytes, at uint64) uint64` | Read four bytes as a big-endian integer. [Example](../stdlib/testdata/exercise.go#L303) |
| `bin.ExtractUint64(data bytes, at uint64) uint64` | Read eight bytes as a big-endian integer. [Example](../stdlib/testdata/exercise.go#L305) |
| `bin.PadLeft(data bytes, width uint64) bytes` | Prepend zeros to reach the given width. [Example](../stdlib/testdata/exercise.go#L312) |
| `bin.PadRight(data bytes, width uint64) bytes` | Append zeros to reach the given width. [Example](../stdlib/testdata/exercise.go#L314) |

[↑ Package index](#package-index)

### bits

Measure the width of an unsigned integer.

Zero needs zero bits. The input type is uint256.

`import "tealgo/bits"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-byte-helpers-and-solidity-port)

| TealGo signature | Purpose |
|---|---|
| `bits.BitLength(x uint256) uint64` | Count the bits needed to represent the value. [Example](../stdlib/testdata/exercise.go#L178) |

[↑ Package index](#package-index)

### crypto

Hash data and verify native signatures and VRF proofs.

Use the key and proof widths of the selected algorithm. Check the verification result before using any output.

`import "tealgo/crypto"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-byte-helpers-and-solidity-port)

| TealGo signature | Purpose |
|---|---|
| `crypto.Ed25519VerifyBare(data, signature, key bytes) bool` | Check an Ed25519 signature on the supplied bytes. [Example](../stdlib/testdata/exercise.go#L98) |
| `crypto.FalconVerify(data, signature, key bytes) bool` | Verify a FalconDet1024 signature. [Example](../stdlib/testdata/exercise.go#L100) |
| `crypto.SHA3_256(data bytes) bytes` | Hash with SHA3-256. [Example](../stdlib/testdata/exercise.go#L93) |
| `crypto.SHA512_256(data bytes) bytes` | Hash with SHA-512/256. [Example](../stdlib/testdata/exercise.go#L93) |
| `crypto.VRFVerify(message, proof, key bytes) (bytes, bool)` | Return the Algorand VRF output and verification flag. [Example](../stdlib/testdata/exercise.go#L104) |

[↑ Package index](#package-index)

### fixed

Calculate with scaled integers, such as cents or basis points.

Use positive scales and divisors. The result must fit in uint64.

`import "tealgo/fixed"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-guards-sends-and-scales)

| TealGo signature | Purpose |
|---|---|
| `fixed.DivCeil(a, b, scale uint64) uint64` | Scale the numerator and divide, rounding up. [Example](../stdlib/testdata/exercise.go#L261) |
| `fixed.DivFloor(a, b, scale uint64) uint64` | Scale the numerator and divide, rounding down. [Example](../stdlib/testdata/exercise.go#L259) |
| `fixed.MulCeil(a, b, scale uint64) uint64` | Multiply and divide by the scale, rounding up. [Example](../stdlib/testdata/exercise.go#L257) |
| `fixed.MulFloor(a, b, scale uint64) uint64` | Multiply and divide by the scale, rounding down. [Example](../stdlib/testdata/exercise.go#L255) |
| `fixed.Rescale(x, from, to uint64, round Rounding) uint64` | Convert between scales with the chosen rounding rule. [Example](../stdlib/testdata/exercise.go#L263) |

[↑ Package index](#package-index)

### math

Compare integers and round ratios without losing precision early.

Keep divisors nonzero, use ordered clamp bounds and keep results in range.

`import "tealgo/math"` · [Example exercise.go](../stdlib/testdata/exercise.go) · [Details](#shipped-math)

| TealGo signature | Purpose |
|---|---|
| `math.AbsDiff[T ~uint64](a, b T) T` | Return the unsigned distance between two values. [Example](../stdlib/testdata/exercise.go#L277) |
| `math.Average(a, b uint64) uint64` | Round the average down without overflowing the sum. [Example](../stdlib/testdata/exercise.go#L279) |
| `math.Clamp[T number](x, low, high T) T` | Keep a value within the specified interval. [Example](../stdlib/testdata/exercise.go#L275) |
| `math.DivCeil(a, d uint64) uint64` | Divide and round up. [Example](../stdlib/testdata/exercise.go#L281) |
| `math.GCD(a, b uint64) uint64` | Compute the greatest common divisor. [Example](../stdlib/testdata/exercise.go#L293) |
| `math.Log2(n uint64) uint64` | Round the base-two logarithm down for a positive input. [Example](../stdlib/testdata/exercise.go#L289) |
| `math.Max[T number](a, b T) T` | Choose the larger value. [Example](../stdlib/testdata/exercise.go#L273) |
| `math.Min[T number](a, b T) T` | Choose the smaller value. [Example](../stdlib/testdata/exercise.go#L271) |
| `math.MulDivCeil(a, b, d uint64) uint64` | Divide the full product by the denominator and round up. [Example](../stdlib/testdata/exercise.go#L283) |
| `math.MulDivRound(a, b, d uint64) uint64` | Round the product ratio to the nearest integer, with ties up. [Example](../stdlib/testdata/exercise.go#L285) |
| `math.Pow10(n uint64) uint64` | Raise ten to an integer power. [Example](../stdlib/testdata/exercise.go#L287) |
| `math.SqrtCeil(n uint64) uint64` | Round the square root up. [Example](../stdlib/testdata/exercise.go#L291) |

[↑ Package index](#package-index)

## Where the other frontends help

[PuyaPy](https://github.com/algorandfoundation/puya/tree/9ce76e6c4e46872600dfa83bf151ced23df4c620/stubs/algopy-stubs)
compiles Algorand Python. Its `algopy` stubs describe the contract API.
[Algorand TypeScript](https://github.com/algorandfoundation/puya-ts/tree/2e681c6c3a0a71440a42b09e7d89f40b22da0581/packages/algo-ts/src)
declares the corresponding operations in `op.ts`, `util.ts`, `primitives.ts` and
`arc4/`. This comparison covers on-chain helpers, excluding client and testing packages.

| Python | TypeScript | TealGo decision |
|---|---|---|
| `op.addw`, `mulw`, `divw`, `divmodw` | Same names in `op` | Already have `AddWide`, `MulWide`, `DivWide`, `DivModWide` and combined `MulDiv`. Add rounding in math |
| `op.bitlen`, `sqrt`, `bsqrt` | `op.bitLength`, `sqrt`, `bsqrt` | Already have `BitLen`, `Sqrt`, `BigSqrt`. Add floor log and ceiling root in math |
| `op.extract_uint16/32/64` | `op.extractUint16/32/64` | Built in as `ExtractUint16/32/64`, also in bin |
| `ensure_budget` | `ensureBudget` | Existing `EnsureBudget` takes an explicit fee source |
| `size_of`, `arc4_signature` | `sizeOf`, `methodSelector` | `SizeOf[T]()` and `Selector`, which takes a signature or a method |
| ARC-4 `from_log` | `decodeArc4` with prefix handling | `DecodeLog[T]`, the checked result decoding of typed calls |
| `Bytes.from_hex/from_base32/from_base64` | `Bytes.fromHex/fromBase32/fromBase64` | The same names, for literals and constants only |
| `logged_assert`, `logged_err`, `log` | `loggedAssert`, `loggedErr`, `log` | `errors.Logged` with `Assert` and `panic`: [errors that log their code](TealGo.md#errors-that-log-their-code). `Log`, with several values joined by `+` |
| `op.select_bytes/select_uint64` | `op.select` | `min`, `max` or an `if`, see [below](#not-in-the-library) |
| Explicit field predicates | `match`, `assertMatch` | Exact transaction guards in guard, `Assert` with `&&` for other values |

## Prices and priorities

P0 covers existing repeated arithmetic and the Solidity surface. P1 covers
repeated field checks and high-value convenience operations. Both are shipped. Small means one source routine or existing
lowering. Medium requires several validation paths or a new type rule. Large
requires work across resolution, lowering and resource checks or a wire-format
decision.

### Shipped math

[math](../stdlib/_src/math.go) takes and returns uint64. `Min`, `Max` and `Clamp` also take
uint8, uint16, uint32, uint128, uint256 and uint512, and with `AbsDiff` the number types
that a contract declares: `math.Min(s, 5)` for `type Shares uint64` is a `Shares`.
AbsDiff stays with types over uint64, because the other widths have no subtraction.
Operations trap on invalid inputs and overflow. `MulDiv` still means floor of the full 128-bit product divided
by d. For rounding, q is the floor and r is the difference of the low words of
a×b and q×d modulo 2⁶⁴. This recovers r exactly because 0 ≤ r < d ≤ 2⁶⁴−1.
Adding one to q remains checked. A rate discount rounded down differs from
subtracting a fee rounded down.

The numbers are **whole-route upper bounds in AVM cost units** from the manifest
of an optimized one-method contract with three uint64 parameters. The targets
agree for these probes. Bytes are assembled approval lengths. Run
`go test ./compiler -run '^TestLibraryPrices$' -v -count=1` to reproduce.
Subtract the control only to compare these exact probes. Inlining, constants and
dispatch change the result in other callers.

| Helper | v13 / v14 | Bytes | Size | Contract |
|---|---:|---:|---|---|
| Return a | 42 / 42 | 72 | — | Control |
| Min(a,b), Max(a,b) | 44 / 44 | 74 | Small | Smaller or larger value |
| Clamp(x,low,high) | 53 / 53 | 86 | Small | Inclusive, rejects inverted interval |
| AbsDiff(a,b) | 51 / 51 | 94 | Small | Larger minus smaller |
| Average(a,b) | 51 / 51 | 82 | Small | Floor without overflowing the sum |
| DivCeil(a,d) | 53 / 53 | 92 | Small | Ceiling, rejects zero divisor |
| MulDivCeil(a,b,d) | 59 / 59 | 102 | Medium | Exact product, round up |
| MulDivRound(a,b,d) | 69 / 69 | 116 | Medium | Nearest, ties up, compare r to d−r |
| Pow10(n) | 45 / 45 | 76 | Small | n ≤ 19 |
| Log2(n) | 46 / 46 | 75 | Small | Floor, rejects zero |
| SqrtCeil(n) | 57 / 57 | 92 | Small | Can return 2³² |
| GCD(a,b) | 2,229 / 2,229 | 117 | Medium | Euclidean remainders, GCD(0,0)=0. Conservative 128-step bound. Pool budget for long inputs |

### Shipped guards, sends and scales

[guard](../stdlib/_src/guard.go) checks one member of the group, [send](../stdlib/_src/send.go)
makes one plain inner transaction,
[closing](../stdlib/_src/closing.go) gives everything away, [lsig](../stdlib/_src/lsig.go) checks what a
signature program signs, and [fixed](../stdlib/_src/fixed.go) calculates with
numbers that count parts of a whole. All five are our own code.

* **guard.** `Payment` checks the kind, sender, receiver, amount, close field and rekey
  field. `AssetTransfer` checks the kind, clawback field, sender, receiver, asset, amount,
  close field and rekey field. They check in this order, and each failure has its own
  text in the source map. Amounts are exact. The fee, note and lease are not checked. Give
  a guard the parameter of the method, `guard.Payment(payment, ...)`. Without one use a fixed
  distance to the own place, `Group(txn.GroupIndex - 1)`, so that one payment does not count for
  two calls. With `txn` the guards also serve
  [signature programs](TealGo.md#checks-from-the-library). There add
  `lsig.MaxFee` or `lsig.SponsoredNoRekey`.
* **lsig.** Each function tests the transaction that the program signs and counts as the
  [decision](TealGo.md#decisions-about-the-account) about its field, unless its argument comes from the
  signature or another field. `NoClose` and `CloseOnlyTo` are about the Algos, the two with `Asset` in their names
  about a holding. The zero address as `to` allows no close. `SponsoredNoRekey` has the three checks
  of an account whose fees another member pays: no rekey, a fee of zero, and not the first in the
  group. It does not check a close, the amount, the receiver or who the first member is, and
  two members of a group can still rely on the same other member. The functions add no bytes to
  the same lines written out.
* **send.** The sender is the application. Nothing is closed, rekeyed or clawed back. The
  fee is an argument: 0 leaves it to the group. Members of one inner group still need the
  literals in one `itxn.Submit`. **Nothing else is checked.** Amount and fee are both a uint64,
  amount first: if they are swapped, the application pays the amount as a fee. The zero address is a
  receiver like any other, and what goes there is lost. Do not take the fee from the caller.
* **closing.** `Asset` ends a holding: all units go to an account that has opted in, and the
  application gets 0.1 Algo of its minimum balance free. `Account` sends all Algos. Both fail with
  `closes to the zero address` if the receiver is zero. The ledger reads zero as "do not close", so
  the same literal in `itxn.Submit` succeeds and nothing leaves. The ledger refuses `Account`
  while the application has a holding, a box, an own asset or an own application. Afterwards the
  application still answers, without Algos for boxes and fees. The functions do not check the
  caller, `tealgo vet` asks for that. They are not in send, so that send never closes.
* **fixed.** Products are exact before the one rounding. `round` is `fixed.Floor`,
  `fixed.Ceil` or `fixed.Nearest`, where a tie goes up. Another value traps. A scale of
  zero, a division by zero and a result above 64 bits trap. Numbers of a type such as
  `ufixed64x6` cross with `Scaled` and `FromScaled`.

The last rows are [built in](TealGo.md#sizes-selectors-and-literals). The probes are those of the
first table. Places, amounts, assets, fees and scales are parameters of the probe. The
sender of a member and the receiver of send and closing are `txn.Sender`, and the receiver of a
member is `Zero()`. The bytes include the conversions that a probe needs.

| Helper | v13 / v14 | Bytes | Contract |
|---|---:|---:|---|
| guard.NoRekey(Group(i)) | 47 / 47 | 79 | Rekey field is zero |
| guard.Payment(Group(i),from,to,n) | 71 / 71 | 114 | 6 fields |
| guard.AssetTransfer(Group(i),from,to,id,n) | 80 / 80 | 129 | 8 fields |
| closing.Asset(id,to,fee) | 59 / 59 | 100 | All units and the holding |
| closing.Account(to,fee) | 57 / 57 | 96 | All Algos |
| send.Payment(to,n,fee) | 50 / 50 | 84 | One inner payment |
| send.Asset(id,to,n,fee) | 52 / 52 | 88 | One inner asset transfer |
| fixed.MulFloor(a,b,scale) | 47 / 47 | 79 | a×b/scale, rounded down |
| fixed.MulCeil(a,b,scale) | 61 / 61 | 104 | The same, rounded up |
| fixed.DivFloor(a,b,scale) | 46 / 46 | 78 | a×scale/b, rounded down |
| fixed.DivCeil(a,b,scale) | 62 / 62 | 104 | The same, rounded up |
| fixed.Rescale(x,from,to,round) | 62 / 62 | 104 | x×to/from, here with a constant `fixed.Ceil` |
| ExtractUint64(Itob(a),i) | 45 / 45 | 75 | Word read in one instruction |
| Btoi(Extract(Itob(a),i,8)) | 48 / 48 | 77 | The same read in the long form |
| SizeOf[T]() | 40 / 40 | 72 | Size of `[9]address`, a constant |
| Selector(method) | 43 / 43 | 73 | Own method, with btoi |
| FromHex(text) | 42 / 42 | 81 | Eight bytes, with btoi |
| FromBase32(text) | 42 / 42 | 81 | The same bytes |
| FromBase64(text) | 42 / 42 | 81 | The same bytes |
| `DecodeLog[T](log)` | 60 / 60 | 94 | A uint64 behind a prefix that the probe adds |

### ARC-200 tokens

[arc200](../stdlib/_src/arc200.go) keeps balances, allowances and the supply of a token
that lives in a contract, and logs the events of
[ARC-200](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0200.md). It is our
own code. A package has no entry points, so the contract declares the nine methods and calls
the package. Copy them from the [example](../stdlib/testdata/token.go).
[`//tealgo:implements arc200`](TealGo.md#standards) checks that they are complete.

```go
//tealgo:method name=arc200_transfer
func Transfer(to address, value uint256) bool { return arc200.Transfer(to, value) }

//tealgo:method
func Mint(to address, value uint256) {
    Assert(txn.Sender == app.Creator, "only the creator")
    arc200.Mint(to, value)
}
```

| Function | Meaning |
|---|---|
| `TotalSupply()`, `BalanceOf(owner)`, `Allowance(owner, spender)` | Zero if nothing is stored |
| `Transfer(to, value)`, `TransferFrom(from, to, value)`, `Approve(spender, value)` | For the sender of the call. They return true or fail |
| `Mint(to, value)`, `Burn(from, value)`, `Move(from, to, value)` | **Without any check of the caller.** That is for the contract |
| `Token{ApplicationID: id, Fee: 0}.arc200_transfer(to, value)` | [Typed calls](TealGo.md#typed-calls) to a token of another application |

**Who pays for the boxes.** The package does not ask. `Approve` needs no balance, so without a
payment anybody could lock 31,300 microAlgos of the application for the fee of one call, again and
again. They are free again only when the approver sets the allowance to zero or it is spent. When
the Algos are used up, no holder can pay a new account. So let the caller pay, as the example does:

```go
//tealgo:method name=arc200_approve
func Approve(spender address, value uint256) bool {
    before := MinBalance(app.Address)
    done := arc200.Approve(spender, value)
    paid(before)
    return done
}

func paid(before uint64) {
    now := MinBalance(app.Address)
    if now > before {
        Assert(txn.GroupIndex > 0, "no payment for the new box")
        guard.Payment(Group(txn.GroupIndex-1), txn.Sender, app.Address, now-before)
    }
}
```

- The method keeps the form of the standard, and the payment stands directly before the call, so it
  counts for one call only. A wallet that sends `arc200_approve` alone is refused for a new box and
  accepted for one that is there.
- The payment stays in the application when the box goes. If you want to give it back,
  [do not measure it](../skills/tealgo/references/storage.md#price-of-a-new-box).
- A transfer to a new holder makes a box too. The example lets the application pay for that. A
  holder with many units can open many boxes that way, so call `paid` there as well if your
  application should not pay for them.

**The zero address gets nothing.** `Transfer`, `TransferFrom`, `Move` and `Mint` fail with
`arc200.ErrReceiver` if the receiver is the zero address, also for an amount of zero. The error
logs the [code](TealGo.md#errors-that-log-their-code) `ERR:Receiver`. Such a transfer would log
the event of a burn and leave the supply as it is, so wallets and indexers would count wrong. `Burn`
is the only way to destroy tokens, and its event names the zero address as the receiver.

- The zero address never has a balance. So `Move` and `Burn` from it fail with `balance too low`
  for any amount above zero. An amount of zero passes, as from every account without tokens. `Move`
  then logs the event of a mint of zero units, which changes no sum.
- `Approve` accepts the zero address as the spender. Nobody can sign for it, so nobody can use this
  allowance. It keeps a box until the owner sets it to zero.

What else to know:

- Reserve one more byte slot, such as `global=0,1`, for the supply in `arc200_s`.
- Each balance and each allowance above zero is one box, and costs 31,300 microAlgos of minimum
  balance. The application account must hold these amounts. An entry that reaches zero is
  deleted and frees them.
- The box of a balance is named `arc200_b` and the owner. The box of an allowance is named
  `arc200_a` and the SHA-512/256 hash of the 64 bytes of owner and spender, because two
  addresses and a prefix are longer than a name can be. Other maps of the contract need other
  prefixes.
- **Clients read an allowance with `arc200_allowance`.** The ARC-56 file lists the map
  `allowances` with a key `byte[32]`, and does not say that this is a hash. A call that names
  its boxes itself needs the hash. Owner and spender cannot be read from a name, they are in the
  events `arc200_Approval`.
- An allowance always goes down by what is spent, also the largest one. `Approve` replaces
  the old allowance, and a quick spender can use both. Set it to zero first if that matters.
- The example has 1031 bytes for AVM 13 and 1075 for AVM 14. No call costs more than 434 or 432,
  so one call needs no extra budget.

### Smart ASAs

[smartasa](../stdlib/_src/smartasa.go) controls an Algorand asset by the rules of
[ARC-20](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0020.md). Wallets show
the balance like that of any asset, but only the application moves it. So the contract can
add rules to each transfer. The package is our own code, written from the text of the ARC. One
application has one asset, once.

The [example](../stdlib/testdata/smartasa.go) has all ten methods, passes
[`//tealgo:implements arc20,arc62`](TealGo.md#standards), and adds a limit for each transfer:

```go
//tealgo:method
func Asset_transfer(xfer_asset asset, asset_amount uint64, asset_sender, asset_receiver account) {
    from, to := Account(asset_sender), Account(asset_receiver)
    if txn.Sender == from && !smartasa.IsReserve(from) {
        Assert(asset_amount <= limit, errLimit)
    }
    smartasa.Transfer(AssetID(xfer_asset), asset_amount, from, to)
}
```

| Function | Who may call | Meaning |
|---|---|---|
| `Create(config, binding)` | **The contract must check** | Makes the asset with the largest total, always frozen, with the application in all four roles |
| `Configure(id, config)` | Manager | Replaces everything but `DefaultFrozen`. A role that was given up stays empty. `Total` cannot go below the issued units |
| `Transfer(id, amount, from, to)` | See below | Moves units by an inner clawback |
| `SetFrozen(id, on)`, `SetAccountFrozen(id, who, on)` | Freeze address | Stops all transfers by `Transfer`, or those of one account. The clawback address still moves units, and a holder can still close to the application |
| `Destroy(id)` | **The contract must check** | Only without issued units |
| `Current(id)`, `IsFrozen(id)`, `IsAccountFrozen(id, who)`, `Issued()`, `IsReserve(who)`, `Only(id)` | Everyone | Read, or refuse another asset |
| `Binding()` | | The URL `smart-asa-app-id:` and the ID, as in the first implementation of ARC-20 |

| Caller of `Transfer` | May move |
|---|---|
| Reserve, if it is not frozen | From the application account to anyone, up to the total. This **issues**. Its own units to that account. This **redeems** |
| Clawback address | Units of all others, also of frozen accounts |
| Everyone else | Own units, if neither the asset nor one of the two accounts is frozen |

- Reserve five integers and eight byte slots for the package, such as `global=5,8`. Holders do
  not opt in to the application.
- An account whose state differs from the default has a box named `frozen` and the address. The
  application account holds its 18,100 microAlgos. The box goes when the state is the default
  again.
- **Keep the application fixed.** The rules hold only while it cannot be updated, deleted or
  rekeyed. The example has no such method.
- A holder can always close the asset to its creator, which is the application, also when the asset or
  the account is frozen. That redeems the units without a call, without a check and without an
  event. The supply counts it, because it is read from the
  balance.
- The asset itself never changes. After `Configure` a wallet that does not know ARC-20 still
  shows the first name and decimals.
- ARC-20 has no events. The package logs `AssetTransferred`, `AssetConfigured`, `AssetFrozen` and
  `AccountFrozen`. Its errors log a [code](TealGo.md#errors-that-log-their-code), such as `ERR:GivenUp`
  if `Configure` would fill a role that was given up.
- The example has 2852 bytes for AVM 13 and 2852 for AVM 14. A transfer costs at most 233 or 255.
  Creating the asset can cost more than the budget of one call, because the ID becomes text. The
  example takes one more inner call for that, and the caller has to pay its fee.

- Boxes that are left after `Destroy` stay for good, with their minimum balance. Set those
  accounts back to the default first.

**Compared with the implementation of the Algorand Foundation.** The
[test](../tealtest/arc20_reference_test.go) makes 1,400 random calls on the example, without a
limit, and on the compiled `SmartAsa` of
[version 3.0.1](https://github.com/algorandfoundation/arc20/tree/74781d8e0844c613d4e863c4aa9bb6c0c5009a6d),
in its mode 0. Both accept and refuse the same transfers and freezes, and all balances, states and
supplies agree. They differ in this:

| Measurement | Our package | Foundation |
|---|---|---|
| Program | 2,852 bytes with the rule of the example | 3,037 bytes |
| Highest cost of a transfer by a holder, issuing, redeeming, clawback in the test | 212, 213, 172, 143 | 178, 202, 172, 140 |
| `asset_create`, `asset_config` | 647, 545 | 393, 403 |
| Empty `metadata_hash` | Accepted | Refused, always 32 bytes |
| Another `default_frozen` in `asset_config` | Refused | Ignored |
| Unit name, name or URL longer than an asset allows, in `asset_config` | Refused | Accepted |
| Minimum balance of a freeze box | 18,100 from the application account | 15,700, paid in the same group and refunded |
| URL of the asset | `Binding()` | The URL of the configuration |
| Modes that lock fields, withdrawal of surplus Algos, deletion with the asset | For the contract to add | Included |

Their program is under the GPL-3.0 and is not part of this repository. The test needs its ARC-56 file:

```sh
curl -fLO https://raw.githubusercontent.com/algorandfoundation/arc20/74781d8e0844c613d4e863c4aa9bb6c0c5009a6d/smart_contracts/artifacts/smart_asa/SmartAsa.arc56.json
TEALGO_ARC20=$PWD/SmartAsa.arc56.json go -C tealtest test -run TestReferenceSmartASA -v .
```

### Smart ASAs of other applications

[smartasaclient](../stdlib/_src/smartasaclient.go) is for vaults, exchanges and other contracts
that hold a Smart ASA. It is our own code and keeps no state. A plain asset transfer of a Smart
ASA always fails, so the contract has to ask the controlling application.

| Function | Meaning |
|---|---|
| `Verify(id, controller)` | Fails unless the application controls the asset: created by it, frozen by default, clawback by the application, and nobody else as freeze or manager address. A holder can always close a holding to the creator, so another creator could take units without the application |
| `OptIn(id)` | The application account can hold the asset |
| `Held(id)` | Balance of the application account |
| `Send(id, controller, amount, to)` | Moves own units with `asset_transfer`. **The contract must check who calls** |
| `Controller{ApplicationID: controller, Fee: 0}.get_asset_config(id)` | [Typed calls](TealGo.md#typed-calls) to that method, `get_asset_is_frozen`, `get_account_is_frozen` and `get_circulating_supply`. The configuration is a `ReportedConfig`, with the fields of `smartasa.Config` |

The [example](../stdlib/testdata/smartvault.go) is a vault. Holders cannot allow a contract to
take units, since ARC-20 has no approvals. So a deposit is a group: the holder calls
`asset_transfer` to the vault, then `deposit`, which credits what arrived.

```go
//tealgo:method
func Deposit() uint64 {
    held, before := smartasaclient.Held(assetID), counted
    Assert(held > before, "nothing arrived")
    who := txn.Sender
    shares.Set(who, shares.GetOr(who, 0)+held-before)
    counted = held
    return held - before
}
```

- Units that arrive without a call of `deposit` in the same group go to whoever calls it next.
- **`Verify` says nothing about the program of the application.** An issuer that can update it,
  or whose program does not follow ARC-20, can do anything with the asset. Accept only
  applications that you have read.
- The issuer can freeze the vault or take its units by clawback. The example then refuses
  withdrawals. After a clawback the last holders get nothing, and new deposits fill the gap
  first. Decide whether your users accept that.
- An asset with accounts frozen by default needs the issuer to unfreeze the vault first.
- A withdrawal needs three fees and, as references, the asset, the controlling application and the
  boxes that it reads. For our own package these are `frozen` with the address of the vault and
  of the receiver.
- The vault has 553 bytes for AVM 13 and 553 for AVM 14. No call costs more than 123 or 129.

### Owner, roles and pause

[access](../stdlib/_src/access.go) knows who may do what. It is our own code. The
[example](../stdlib/testdata/till.go) is a till with cashiers.

```go
import "tealgo/access"

const cashier access.Role = 1

//tealgo:bare create NoOp
func Create() { access.Start(txn.Sender) }

//tealgo:method
func Pay_out(to address, amount uint64) {
    access.Running()
    access.Only(cashier)
    itxn.Submit(itxn.Payment{Receiver: to, Amount: amount, Fee: 0})
}
```

| Function | Who | Meaning |
|---|---|---|
| `Start(first)` | **Call it at the creation** | Names the first owner. Works once |
| `OnlyOwner()`, `Only(role)`, `Running()` | | Fail for another caller, without the role, or during a pause |
| `Offer(to)`, then `Accept()` | Owner, then the new one | Hands the contract over in two steps, so a wrong address cannot take it. The zero address takes an offer back |
| `Grant(role, who)`, `Revoke(role, who)` | Owner | Changes a role. Any number of accounts can have it. `Grant` refuses role 0 and the zero address |
| `GiveUp(role)` | Everybody | Drops an own role |
| `SetPaused(on)` | Owner, or the role `Pauser` | Pauses or resumes. A method feels it only if it calls `Running` |
| `Owner()`, `Next()`, `Has(role, who)`, `Paused()` | | Reads |

- Reserve the slots of the package, `global=1,2`, on top of your own. All methods are yours to
  write, so a contract without `accept` can never change its owner.
- A role is a number from 1 on, so count with `iota + 1`. Nobody can get role 0. The largest
  number is `Pauser`. The owner has no role by itself, except that it can pause, and can grant one
  to itself. Roles stay when the owner changes.
- **Whoever can pause can also resume.** So a stolen key of a `Pauser` undoes the pause of the
  owner. The owner takes the role away first, then pauses.
- Each role of an account is a box, `role_`, eight bytes of the role and the address. The
  application pays 0.0209 Algos for it and gets them back with `Revoke`. A call needs the box in
  its references. An account cannot be closed while it has boxes, so take the roles back before
  the application is deleted.
- Changes are logged as `OwnerOffered`, `OwnerChanged`, `RoleGranted`, `RoleRevoked` and
  `PauseChanged`. Whoever has a role is not listed in the contract, only in these events.

### Accounts, blocks and names

[ledger](../stdlib/_src/ledger.go) reads accounts and block headers. It is our own code.

| Function | Meaning |
|---|---|
| `Spendable(who)` | Algos of an account above its minimum balance, or zero |
| `AccountOf(id)` | The account of an application. Fails if there is no such application |
| `HoldsAsset(who, id)` | Whether the account has opted in to the asset, also with a balance of zero. For applications there is the built-in `OptedIn` |
| `FeeSink()` | The account that gets the fees of this network. Nothing to configure for MainNet or TestNet |
| `HeaderRound()` | The latest round whose header every transaction can read, one before `FirstValid` |
| `BlockTime()`, `Proposer()`, `Bonus()` | Of the block `HeaderRound()`. `Bonus` is the payment of the network without the fees |
| `Minute`, `Hour`, `Day`, `Week`, `Year` | Seconds, for sums with `global.LatestTimestamp`. A year has 365 days |

**The sender chooses `FirstValid`**, so it can pick the block of `BlockTime`, `Proposer` and
`Bonus` among about 1,000 rounds. Take the time from
`global.LatestTimestamp`. The fee sink is the same in all of them. Never take a random number from a block, use [the beacon](#random-numbers).

[tx](../stdlib/_src/tx.go) names the numbers of `TypeEnum` and `OnCompletion`. The program has the
same bytes as with the numbers.

```go
Assert(Group(i).TypeEnum == tx.KindPayment && txn.OnCompletion == tx.ActionNoOp)
```

- `KindPayment`, `KindKeyRegistration`, `KindAssetConfig`, `KindAssetTransfer`, `KindAssetFreeze`,
  `KindApplicationCall`.
- `ActionNoOp`, `ActionOptIn`, `ActionCloseOut`, `ActionClearState`, `ActionUpdateApplication`,
  `ActionDeleteApplication`.

### Shared applications and asset metadata

[arcs](../stdlib/_src/arcs.go) calls applications that everybody shares and helps with the
metadata of assets. It is our own code. The [example](../stdlib/testdata/shared.go) uses all of it.

| Function | ARC | Meaning |
|---|---|---|
| `Random(beacon, round, data)` | [21](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0021.md) | The [random value](#random-numbers) of a round, 32 bytes, mixed with the data |
| `Burn(burner, id, amount)` | [54](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0054.md) | Sends own units to the burning application for good. It lets that one opt in and pays what its minimum balance lacks. Refuses an asset with a clawback address, which could take them back |
| `SendOrInbox(router, id, amount, to, extra)` | [59](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0059.md) | Sends own units to an account, or to its inbox if it has not opted in. Pays the deposits, which do not come back, and `extra` Algos for the receiver. Returns the account that got the units. An account that has opted in gets them directly, without the router |
| `CirculatingSupply(supply, id)` | [62](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0062.md) | The answer of the application that the issuer named for this asset |
| `Repoint(id, digest)` | [19](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0019.md) | Makes the reserve address the digest of the new content and keeps the other addresses. Refuses a digest of zeros, which would remove the reserve address for good, and an asset without one. For assets with the URL `URLRaw`, `URLDirectory` or `URLDirectoryV0`, whose manager is the application |
| `MetadataHash(json)`, `ExtraMetadataHash(json, extra)` | [3](https://github.com/algorandfoundation/ARCs/blob/main/ARCs/arc-0003.md) | The metadata hash of a JSON file without and with `extra_metadata` |

The interfaces `Beacon`, `Burner`, `Inbox` and `Supply` have the other methods of these applications, for
[typed calls](TealGo.md#typed-calls).

| Constant | MainNet | TestNet |
|---|---|---|
| `BeaconMainNet`, `BeaconTestNet` | 1615566206 | 600011887 |
| `BurnMainNet`, `BurnTestNet` | 1257620981 | 497806551 |
| `InboxMainNet`, `InboxTestNet` | 2449590623 | 643020148 |
| `SupplyMainNet`, `SupplyTestNet` | 3749374065 | 774666409 |

- The IDs are those in the texts of the ARCs. ARC-21 names none, so the beacon is that of the
  Algorand Foundation from its developer documentation. **Never take the ID from the caller**: the
  application gets units and Algos of yours, and a false router can ask for any deposit.
- The contract must check who calls, because everything is paid from its account.
- These numbers are part of the library and stay as they are, because contracts are built with them.
  If somebody deploys such an application again, give the function its new number.
- `SupplyMainNet` is one application for many assets. An issuer can name another one.
- Sending to a holder makes one inner transaction, or two with extra Algos. Sending to a new inbox
  makes up to twelve. The group pays their fees.
  References are the router, the asset, the receiver, its inbox and the box of the router that is
  named by the address of the receiver.
- An asset of ARC-3 has a name `arc3` or one that ends with `@arc3`, or a URL that ends with
  `#arc3`. Nothing checks this.

#### Random numbers

A value of the beacon is random only for somebody who cannot know it yet. The seed of a block is
public with the block, and whoever proposes blocks has some influence on it.

1. **Fix the round first.** When the last bet is placed, store a round that is still to come, such
   as `Round() + 10`. More money at stake needs more distance.
2. **Draw later** with `arcs.Random(beacon, stored, data)`. Never let the caller choose the round
   or the data at that time.
3. **Have a way out.** On 28 December 2026 both beacons kept about 1,500 rounds, a little more than
   an hour, and a round between two multiples of eight got its value with the next multiple.
   `Random` fails before and after. If nobody draws in time or the beacon stops, the contract needs
   a rule, such as a refund or a new round that is also still to come.

Different draws from one round need different data, such as a number of the draw.

### Shipped byte helpers and Solidity port

[bin](../stdlib/_src/bin.go) provides `ExtractUint16/32/64(data, at)` returning a
big-endian uint64 with the [built-in reads](INTRINSICS.md) of these names, and `PadLeft/PadRight(data,width)` with zero fill. Reads trap
on a short range. `Btoi(Extract(data, at, 8))` stays two instructions. Padding traps on shrinking or exceeding 4,096 bytes. Core costs
are 1 for a word read and 4 for len, subtraction, bzero and concat on either
target. These small routines do not promise a single instruction.

The source is the MIT-licensed [AVM.sol](https://github.com/algorandfoundation/puya-sol/blob/8285292d4197c786ec7d5c4c5635bb8f69b29cbc/src/libs/AVM.sol),
SHA-256 `a85aee93760a1163ed3d3aa31837d8a885a57b7b4c902fb348230a51a0874c9c`.
Its bodies revert. The port implements the [documented ARC-4 operations](https://github.com/algorandfoundation/puya-sol/blob/8285292d4197c786ec7d5c4c5635bb8f69b29cbc/docs/src/content/docs/reference/avm-library.md)
in TealGo. See [license](../stdlib/LICENSE). The EVM ABI, 160-bit identities,
delegate calls and EVM memory are outside this interface.

The following covers all 64 declarations. In each row use the linked package
under `tealgo/`. Costs here count the core instructions only, excluding operands,
guards, branch selection, subroutine calls and router code. Source prices are in
[v13](../compiler/avm/v13.tsv) and [v14](../compiler/avm/v14.tsv).

| Solidity library | TealGo calls | Cost and complexity |
|---|---|---|
| ARC4 (2) | Existing `Encode(value)`, `Decode[T](data)`. Use a record for a tuple. The decoder enforces canonical form | Type dependent. uint64 uses itob or a size check and btoi. Medium |
| Asset (11) | [asa](../stdlib/_src/asa.go) Create, CreateWithDefaultFrozen, Destroy, OptIn, Freeze, Transfer, Balance, TotalSupply, Decimals, UnitName, Name | Medium. A read costs 1 plus result handling. Each write emits one inner transaction, 1 per begin, field, submit and result read. Transfer also reads AssetClawback |
| Crypto (5) | [crypto](../stdlib/_src/crypto.go) SHA512_256, SHA3_256, Ed25519VerifyBare, FalconVerify, VRFVerify | Small. Prices below. FalconDet1024, VrfAlgorand with both output and validity |
| Group (13) | [group](../stdlib/_src/group.go) Size and Txn{Sender,Receiver,Amount,AssetReceiver,AssetAmount,AssetID,ApplicationID,Fee,TypeEnum,RekeyTo,CloseRemainderTo,AssetCloseTo} | Small. 1 field read. Index is absolute |
| Txn (16) | [tx](../stdlib/_src/tx.go) Sender, Fee, FirstValid, LastValid, Note, Lease, TypeEnum, GroupIndex, ID, RekeyTo, CloseRemainderTo, AssetCloseTo, ApplicationID, OnCompletion, NumAppArgs, AppArg. Our own [names of kinds and actions](#accounts-blocks-and-names) | Small. 1 direct read or GroupIndex plus gtxns for 2 |
| Global (8) | [globals](../stdlib/_src/globals.go) CurrentApplicationID, CurrentApplicationAddress, CreatorAddress, GroupID, LatestTimestamp, Round, OpcodeBudget, CallerApplicationID | Small. 1 per field |
| Account (2) | [accounts](../stdlib/_src/accounts.go) Balance, MinBalance | Medium. 1 plus address resolution, including 1 app_params_get on an app ID |
| Bits (1) | [bits](../stdlib/_src/bits.go) BitLength(uint256) | Small. Fixed encoding, bitlen costs 1 / 2, zero maps to zero |
| Scratch (6) | [scratch](../stdlib/_src/scratch.go) Store, LoadSelf, Load, StoreBytes, LoadBytesSelf, LoadBytes | Medium. One slot operation and typed read checks. A constant slot adds nothing to the built-in, a slot known at run time adds dispatch. See bounds below |

The separate LogicSig marker maps to [signature programs](TealGo.md#signature-programs).
Keep their explicit signing decisions. No special Solidity inheritance or modifier is needed.

* **Accounts.** Asset and account arguments use `accounts.Resolve`. Twenty-four leading
  zero bytes and a nonzero uint64 suffix name an app. Its escrow must exist and
  be available. Zero remains zero. For literal Algorand addresses without this
  interpretation, use the direct built-ins.
* **Assets.** Creation assigns manager, reserve, freeze and clawback to this application.
  The four-argument form uses false for default frozen. A missing available holding
  returns zero. Absent parameters return zero or empty text. Every write explicitly
  sets fee 0 and relies on outer fee pooling. Transfer claws back whenever this
  application is the clawback authority, even from its own escrow. Otherwise only
  the escrow may send. The contract must authorize callers before using these functions.
  `asa.Destroy(0)` fails with [the error of the literal](TealGo.md#transaction-literals).
  The function of AVM.sol has no such check: if the call lists the asset 0, it makes an
  asset with a supply of zero instead.
* **Scratch.** The Solidity library documents 11–20 for interchange but leaves
  other numbers unchecked. The port traps outside 11–20 so runtime selection cannot
  overwrite compiler temporaries. Within this range each case uses a literal slot.
  For other known slots use the existing constant-index primitives (0–255). A
  bytes read of an unwritten slot traps. Group reads require an earlier app call.
  They read what any application left there, so check `Group(i).ApplicationID` first. Read only
  slots that the other program writes on purpose: one that does not name the slots 11–20 can
  have variables of its compiler there, and they move with every build.

For n message bytes write C(k) = ceil(n/k). Costs exclude input preparation.

| Operation | v13 | v14 |
|---|---:|---:|
| SHA512_256 | 45 | 10 + 5 C(128) |
| SHA3_256 | 130 | 14 + 5 C(64) |
| Ed25519VerifyBare | 1,900 | 1,710 + 3 C(64) |
| FalconVerify | 1,700 | 1,410 + 5 C(64) |
| VRFVerify | 5,700 | 6,190 + 3 C(64) |

## Not in the library

Some forms of other languages are left out, because a source can say the same with what
there is.

| Form | In TealGo |
|---|---|
| `select` of two values | `min`, `max` or `if`. A `select` calculates both values, so it fails for `x / d` with a d of zero even if the other value is wanted. It would save 5 to 8 bytes if both values are at hand |
| `log` of several values | `Log(a + Itob(b))` is the same program. For typed values use [Emit](TealGo.md#events) |
| `match` of several fields | `Assert` with `&&` is the same program. One `Assert` for each field gives each its own text. For transactions see [guard](#shipped-guards-sends-and-scales) |
| Bit operators on `biguint` | `BytesAnd`, `BytesOr` and `BytesXor`. The [fixed widths](TealGo.md#bit-operators-on-wide-integers) have the operators |
| A range that counts down | `for i := range n` with `n - 1 - i`. It has a bound and cannot fall below zero |

## Verification

The ARC-200 token runs on a private node for both targets. Its
[test](../tealtest/arc200_test.go) makes 160 random calls by four accounts and compares every
result, event and refusal, and regularly all balances and allowances, with a model in Go. Then
it tries the zero address in each place. It fails for each broken copy of the package in
[node_mutants.sh](../stdlib/node_mutants.sh).

The [test of the Smart ASA](../tealtest/smartasa_test.go) does the same with 300 random calls
by seven accounts, with accounts frozen and not frozen by default. The same script breaks this
package.

`go test ./compiler` builds every package for both targets and compares the prices on
this page with the compiler. `go -C cmd/tealgo-lsp test ./...` covers the editor.

The [test of the other packages](../tealtest/stdlib_test.go) also runs on a private node for AVM 13
and one for AVM 14. The [exercise](../stdlib/testdata/exercise.go) deliberately allows arbitrary
asset operations and is only a test fixture. It invokes all 64 functions or their native
equivalents and returns what they answer. The test compares each answer with transactions
and ledger state that it made itself or with Go arithmetic. Refusals must happen at
the expected source operation. A [signature program](../stdlib/testdata/signature.go) reads
the two close fields of its own transaction, which are always zero in an application call.
[mutants.sh](../stdlib/mutants.sh) breaks these packages in one place at a time, and the test must
name the function.
