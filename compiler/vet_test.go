package compiler

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler/front"
)

const vetTop = `//tealgo:app global=8,8 local=2,0
package p

import "tealgo/access"
import "tealgo/guard"
import "tealgo/math"
import "tealgo/send"

var admin = Global[address]("admin")
var pool = Global[address]("pool")
var coin = Global[uint64]("coin")
var price = Global[uint64]("price")
var credit = BoxMap[address, uint64]("c")
var notes = BoxMap[uint64, uint64]("n")
var score = Local[uint64]("s")
var rows = BoxMap[uint64, address]("r")

type Order struct { To address; Amount uint64 }

//tealgo:create
func Create() { access.Start(txn.Sender); admin = txn.Sender }

//tealgo:clear
func Clear() bool { return true }

func only() { Assert(txn.Sender == admin, "admin") }
func isAdmin() bool { return txn.Sender == admin }
func home(to address) bool { return to == app.Address }
func give(n uint64) { credit[txn.Sender] = credit.GetOr(txn.Sender, 0) + n }
func take(n uint64) { credit[txn.Sender] -= n }
func each(a, b uint64) uint64 { return a / b }
func use() { _, _, _, _ = access.Owner(), math.MulDivRound(3, 2, 1), coin.GetOr(0), pool.GetOr(Zero()) }
func pays(to address, n uint64) { itxn.Submit(itxn.Payment{Receiver: to, Amount: n, Fee: 0}) }
func gives(to address, n uint64) { send.Asset(coin, to, n, 0) }
func invokes(id uint64) { itxn.Submit(itxn.ApplicationCall{ApplicationID: id, Fee: 0}) }
func moves(i uint64) { guard.NoRekey(Group(i)) }

`

// A line that breaks a rule ends with the names of the rules, a hint with a
// question mark. The other lines must stay without a report.
var vetCases = map[string]string{
	"group-receiver": `
func F(deposit pay) { give(deposit.Amount) } // group-receiver
func G(deposit pay) { Assert(deposit.Receiver == app.Address); give(deposit.Amount) }
func Helper(deposit pay) { Assert(home(deposit.Receiver)); give(deposit.Amount) }
func After(deposit pay) { give(deposit.Amount); Assert(deposit.Receiver == app.Address) }
func Library(deposit pay, n uint64) { guard.Payment(deposit, txn.Sender, app.Address, n); give(n) }
func Placed(deposit pay, n uint64) { guard.Payment(Group(txn.GroupIndex-1), txn.Sender, app.Address, n); give(n) }
func WrongWay(deposit pay) { Assert(deposit.Receiver != Zero()); give(deposit.Amount) } // group-receiver
func Other(deposit pay, second pay) { Assert(second.Receiver == app.Address); give(deposit.Amount+second.Amount) } // group-receiver
func Sum() { n := 0; for i := range 3 { n += Group(i).Amount }; give(n) } // group-receiver
func Loop() { n := 0; for i := range 3 { Assert(Group(i).Receiver == app.Address); n += Group(i).Amount }; give(n) }
func Unused(deposit pay) { Log(Itob(deposit.Amount)) }
func Compared(deposit pay, n uint64) { Assert(deposit.Amount == n); give(n) } // group-receiver
func Some(deposit pay, x bool) { if x { Assert(deposit.Receiver == app.Address) }; give(deposit.Amount) } // group-receiver
func Kept(deposit pay) { Log(AddressBytes(deposit.Receiver)); give(deposit.Amount) } // group-receiver
func Stored(deposit pay) { credit[deposit.Receiver] = deposit.Amount }
`,
	"group-asset": `
func F(gift axfer) { Assert(gift.AssetReceiver == app.Address); give(gift.AssetAmount) } // group-asset
func G(gift axfer) { Assert(gift.AssetReceiver == app.Address && gift.XferAsset == coin); give(gift.AssetAmount) }
func Both(gift axfer) { give(gift.AssetAmount) } // group-asset group-receiver
func Sized(gift axfer) { Assert(gift.AssetReceiver == app.Address && gift.XferAsset > 5); give(gift.AssetAmount) } // group-asset
func Stored(gift axfer) { Assert(gift.AssetReceiver == app.Address); notes[gift.XferAsset] = gift.AssetAmount }
func Library(gift axfer, n uint64) { guard.AssetTransfer(gift, txn.Sender, app.Address, coin, n); give(n) }
func Either(gift axfer) { Assert(gift.AssetReceiver == app.Address); if gift.XferAsset == coin { give(gift.AssetAmount) } else { give(2*gift.AssetAmount) } } // group-asset
func Two(gift axfer) { Assert(gift.AssetReceiver == app.Address); if gift.XferAsset == coin { give(gift.AssetAmount) } else { Assert(gift.XferAsset == price); give(2*gift.AssetAmount) } }
`,
	"payout-address": `
func F(to address, n uint64) { itxn.Submit(itxn.Payment{Receiver: to, Amount: n, Fee: 0}) } // payout-address
func Helper(to address, n uint64) { if n > 5 { pays(to, n) } } // payout
func Library(to address, n uint64) { send.Asset(coin, to, n, 0) } // payout-address
func Record(o Order) { itxn.Submit(itxn.AssetTransfer{Asset: coin, Receiver: o.To, Amount: o.Amount, Fee: 0}) } // payout-address
func Call(n uint64) { itxn.Submit(itxn.Payment{Receiver: Group(txn.GroupIndex).Accounts[1], Amount: n, Fee: 0}) } // payout-address
func Admins(to address, n uint64) { only(); send.Payment(to, n, 0) }
func Asks(to address, n uint64) { Assert(isAdmin()); send.Payment(to, n, 0) }
func Owner(to address, n uint64) { access.OnlyOwner(); send.Payment(to, n, 0) }
func Balance(to address, n uint64) { take(n); send.Payment(to, n, 0) }
func Rest(to address, n uint64) { credit[txn.Sender] = credit.GetOr(txn.Sender, 0) - n; send.Payment(to, n, 0) }
func Own(who address, n uint64) { itxn.Submit(itxn.AssetTransfer{Asset: coin, AssetSender: who, Receiver: who, Amount: n, Fee: 0}) }
func Checked(to address, n uint64) { Assert(to == pool); send.Payment(to, n, 0) }
func Nothing(to address) { itxn.Submit(itxn.AssetTransfer{Asset: coin, Receiver: to, Amount: 0, Fee: 0}) }
func Paid(deposit pay, to address) { Assert(deposit.Receiver == app.Address && deposit.Amount >= 5); send.Payment(to, 5, 0) }
func One(x bool, to address, n uint64) { if x { only() }; send.Payment(to, n, 0) } // payout-address
func ToApp(id, n uint64) { itxn.Submit(itxn.Payment{Receiver: AsAddress(Hash(sha512_256, "appID"+Itob(id))), Amount: n, Fee: 0}) } // payout-address
func Looked(id, n uint64) { to, _ := AppParam(id, AppAddress); itxn.Submit(itxn.Payment{Receiver: to, Amount: n, Fee: 0}) } // payout-address
func Sized(o Order) { Assert(o.Amount < 100); send.Payment(o.To, o.Amount, 0) } // payout-address
func Many(who []address) { for i := range len(who) { send.Payment(who[i], 5, 0) } } // payout-address
func AdminLoop(who []address) { for i := range len(who) { only(); send.Payment(who[i], 5, 0) } }
`,
	"close-address": `
func F(to address) { itxn.Submit(itxn.Payment{Receiver: Zero(), Amount: 0, CloseRemainderTo: to, Fee: 0}) } // close-address
func G(to address) { itxn.Submit(itxn.AssetTransfer{Asset: coin, Receiver: Zero(), Amount: 0, AssetCloseTo: to, Fee: 0}) } // close-address
func H(to address) { itxn.Submit(itxn.Payment{Receiver: Zero(), Amount: 0, RekeyTo: to, Fee: 0}) } // close-address
func Own() { itxn.Submit(itxn.Payment{Receiver: Zero(), Amount: 0, CloseRemainderTo: txn.Sender, Fee: 0}) } // close-address
func Admins(to address) { only(); itxn.Submit(itxn.Payment{Receiver: Zero(), Amount: 0, CloseRemainderTo: to, Fee: 0}) }
func State() { itxn.Submit(itxn.Payment{Receiver: Zero(), Amount: 0, CloseRemainderTo: pool, Fee: 0}) } // open-change?
`,
	"fees": `
func F(fee uint64) { itxn.Submit(itxn.Payment{Receiver: pool, Amount: 0, Fee: fee}) } // fee-choice
func G() { itxn.Submit(itxn.Payment{Receiver: pool, Amount: 0, Fee: 1000}) } // inner-fee?
func H() { itxn.Submit(itxn.Payment{Receiver: pool, Amount: 0, Fee: 0}) }
func Admins(fee uint64) { only(); itxn.Submit(itxn.Payment{Receiver: pool, Amount: 0, Fee: fee}) }
`,
	"local-account": `
func F(who address, n uint64) { score[who] = n } // local-account
func G(n uint64) { score[txn.Sender] = n }
func H(who address, n uint64) { only(); score[who] = n }
func Drop(who address) { delete(score, who) } // local-account
func Same(who address, n uint64) { Assert(who == txn.Sender); score[who] = n }
`,
	"caller-constant": `
func F() { Assert(txn.Sender != Zero()); price = 5 } // caller-constant
func G(who address) { Assert(who != Zero()); only(); admin = who }
`,
	"open-write": `
func F(n uint64) { price = n } // open-write?
func G(n uint64) { only(); price = n }
func H(n uint64) { notes[n] = n } // open-change?
func Row(n uint64, who address) { rows[n] = who } // open-change?
func Counts(n uint64) { price = price.GetOr(0) + n }
func Owner(n uint64) { access.OnlyOwner(); price = n }
func Paid(deposit pay, n uint64) { Assert(deposit.Receiver == app.Address); price = n }
func Some(n uint64) { if n > 7 { only() }; price = n } // open-write?
`,
	"open-change": `
type Mode struct { Open bool; Rate uint64 }
var running = Box[bool]("running")
var mode = Box[Mode]("mode")
var halted = Global[uint64]("stopped")
var large = BoxMap[address, uint256]("u")
var records = BoxMap[uint64, Order]("o")
var mine = BoxMap[address, Order]("m")
var boss = Global[address]("boss")
var heir = Global[address]("heir")
var round = Global[uint64]("round")
func Pause() { halted = 1 } // open-change?
func Resume() { only(); halted = 0 }
func Opens() { running.Set(true) } // open-change?
func Records_both() { mode.Set(Mode{Open: true, Rate: 5}) } // open-change?
func Record_of(n uint64) { only(); mode.Set(Mode{Open: true, Rate: n}) }
func Record_now() { mode.Set(Mode{Open: true, Rate: global.Round}) }
func Step() { Assert(price.GetOr(0) == 0); price = 1 } // open-change?
func Claim() { boss = txn.Sender } // open-change?
func Accept() { boss = heir } // open-change?
func Accepts() { Assert(txn.Sender == heir); boss = heir; heir.Delete() }
func Clean() { heir.Delete() } // open-change?
func Forget(n uint64) { GDelete("x"+Itob(n)) } // open-change?
func Forgets() { GDelete("x"+AddressBytes(txn.Sender)[:8]) }
func Destroy() { itxn.Submit(itxn.AssetConfig{Asset: coin, Fee: 0}) } // open-change?
func Destroys() { access.OnlyOwner(); itxn.Submit(itxn.AssetConfig{Asset: coin, Fee: 0}) }
func Sweep() { itxn.Submit(itxn.Payment{Receiver: pool, Amount: Balance(app.Address) - MinBalance(app.Address), Fee: 0}) } // open-change?
func Move(n uint64) { itxn.Submit(itxn.Payment{Receiver: pool, Amount: n, Fee: 0}) } // open-change?
func Moves_back(n uint64) { itxn.Submit(itxn.Payment{Sender: pool, Receiver: pool, Amount: n, Fee: 0}) }
func End() { itxn.Submit(itxn.Payment{Receiver: pool, Amount: 0, CloseRemainderTo: pool, Fee: 0}) } // open-change?
func Salary() { itxn.Submit(itxn.Payment{Receiver: pool, Amount: 5, Fee: 0}) }
func Faucet() { itxn.Submit(itxn.Payment{Receiver: txn.Sender, Amount: 5, Fee: 0}) } // open-change?
func Once() { Assert(!credit.Exists(txn.Sender)); credit[txn.Sender] = 1; itxn.Submit(itxn.Payment{Receiver: txn.Sender, Amount: 5, Fee: 0}) }
func Quote(id, n uint64) { notes[id] = n } // open-change?
func Part(id, n uint64) { records.Part(id).Amount = n } // open-change?
func Own_part(n uint64) { mine.Part(txn.Sender).Amount = n }
func Quotes(id, n uint64) { only(); notes[id] = n }
func Grant(to address, n uint64) { credit[to] = credit.GetOr(to, 0) + n } // open-change?
func Mints(to address, n uint256) { large[to] = Narrow[uint256](Big(large.GetOr(to, Narrow[uint256](Big(0))))+Big(n)) } // open-change?
func Transfer(to address, n uint64) { take(n); credit[to] = credit.GetOr(to, 0) + n }
func Signed(who address, n uint64, h, r, s [32]byte) { x, y := RecoverECDSA(Secp256k1, h[:], 0, r[:], s[:]); Assert(Hash(sha256, x+y) == AddressBytes(who)); credit[who] = n }
func Refresh() { round = global.Round }
func Counts() { round = round.GetOr(0) + 1 }
func Follows() { round = price.GetOr(0) + 1 }
func Again() { if round.GetOr(0) > 5 { round = 0 } else { round = round.GetOr(0) + 1 } }
func Locked() { Assert(halted.GetOr(0) == 0); halted = 1; invokes(coin); halted = 0 }
func Paid(deposit pay) { Assert(deposit.Receiver == app.Address); halted = 1 }
func Own() { credit[txn.Sender] = 1 }
func Own_entry(id, n uint64) { GPut("z"+AddressBytes(txn.Sender)[:8]+Itob(id), n) }
func Many() { halted = 1; round = 5 } // open-change?
func Both(n uint64) { halted = 1; round = n } // open-write?
`,
	"open-payout": `
func F(n uint64) { itxn.Submit(itxn.Payment{Receiver: txn.Sender, Amount: n, Fee: 0}) } // open-payout
func All() { itxn.Submit(itxn.Payment{Receiver: txn.Sender, Amount: Balance(app.Address) - MinBalance(app.Address), Fee: 0}) } // open-payout
func Small(n uint64) { Assert(n < 100); send.Payment(txn.Sender, n, 0) } // open-payout
func Owed(n uint64) { take(n); send.Payment(txn.Sender, n, 0) }
func Admins(n uint64) { only(); send.Payment(txn.Sender, n, 0) }
func Agreed(n uint64) { Assert(n == price); send.Payment(txn.Sender, n, 0) } // open-change?
func Paid(deposit pay, n uint64) { Assert(deposit.Receiver == app.Address && deposit.Amount == n); send.Payment(txn.Sender, n, 0) }
`,
	"divide-first": `
func F(a, b, c uint64) uint64 { return a / b * c } // divide-first?
func G(a, b, c uint64) uint64 { return a * c / b }
func Down(a, b uint64) uint64 { return a / b * b }
func Helper(a, b, c uint64) uint64 { return c * each(a, b) } // divide-first?
func Half(a, c uint64) uint64 { return a / 2 * c }
func Large(a, b, c uint256) uint256 { return Narrow[uint256](Big(a) / Big(b) * Big(c)) } // divide-first?
func Product(a, b, c, d uint64) uint64 { return a * b / c * d }
func Scaled(a, b, c uint64) uint64 { return portion(a, b, c) + portion(b, a, c) }
 func portion(a, b, c uint64) uint64 { n := a / b; if c > 5 { n = n * c }; return n } // divide-first?
func Wide(a, b, c uint64) uint64 { return MulDiv(a/b, c, 100) } // divide-first?
func Branch(a, b, c uint64) uint64 { n := a / b; if c > 5 { n = n * c }; return n } // divide-first?
`,
	"cleared-local": `
func F() { Assert(score.GetOr(txn.Sender, 0) == 0); score[txn.Sender] = 1; send.Payment(txn.Sender, 5, 0) } // cleared-local?
func G() { Assert(!score.Exists(txn.Sender)); score[txn.Sender] = 1; send.Payment(txn.Sender, 5, 0) } // cleared-local?
func Few() { n := score.GetOr(txn.Sender, 0); Assert(n < 3); score[txn.Sender] = n + 1 } // cleared-local?
func Has() { Assert(score[txn.Sender] >= 5); send.Payment(txn.Sender, 5, 0) }
func Both() { if score.GetOr(txn.Sender, 0) == 0 { price = 5 } else { price = 6 } }
func State() { Assert(price.GetOr(0) == 0); price = 1 } // open-change?
`,
	"same-asset": `
func F(a, b asset, n uint64) { send.Asset(AssetID(a), txn.Sender, n, 0); send.Asset(AssetID(b), txn.Sender, n, 0) } // open-payout open-payout same-asset?
func G(a, b asset, n uint64) { Assert(AssetID(a) != AssetID(b)); send.Asset(AssetID(a), txn.Sender, n, 0); send.Asset(AssetID(b), txn.Sender, n, 0) } // open-payout open-payout
func Known(a, b asset, n uint64) { Assert(AssetID(a) == coin && AssetID(b) == price); send.Asset(AssetID(a), txn.Sender, n, 0); send.Asset(AssetID(b), txn.Sender, n, 0) } // open-payout open-payout
func Twice(a asset, n uint64) { send.Asset(AssetID(a), txn.Sender, n, 0); send.Asset(AssetID(a), txn.Sender, n, 0) } // open-payout open-payout
`,
	"stale-read": `
func F() { had := Balance(app.Address); invokes(coin); send.Payment(txn.Sender, had/100, 0) } // open-payout stale-read?
func G() { invokes(coin); had := Balance(app.Address); send.Payment(txn.Sender, had/100, 0) } // open-payout
func Gain() { had := Balance(app.Address); invokes(coin); send.Payment(txn.Sender, Balance(app.Address)-had, 0) } // open-change?
func Own() { had := price; invokes(coin); price = had + 1 }
func Own_first(target application) { had := price.GetOr(0); invokes(ApplicationID(target)); price = had + 1 }
func Paid() { had := Balance(app.Address); send.Payment(txn.Sender, 5, 0); send.Payment(txn.Sender, had/100, 0) } // open-payout
func Other(target application) { had, _ := OtherGlobalRaw(ApplicationID(target), "x"); invokes(ApplicationID(target)); send.Payment(txn.Sender, CellUint(had), 0) } // stale-read?
func Fixed() { had, _ := OtherGlobalRaw(coin, "x"); invokes(coin); send.Payment(txn.Sender, CellUint(had), 0) } // open-change?
`,
	"any-signature": `
func F(n uint64, sig, key bytes) { Assert(VerifyEd25519Bare(Itob(n), sig, key)); send.Payment(txn.Sender, n, 0) } // any-signature?
func G(n uint64, sig, key bytes) { Assert(VerifyEd25519Bare(Itob(app.ID)+Itob(n), sig, key)); send.Payment(txn.Sender, n, 0) }
func Own(n uint64, sig, key bytes) { Assert(VerifyEd25519Bare(AddressBytes(txn.Sender)+Itob(n), sig, key)); send.Payment(txn.Sender, n, 0) }
func Once(n uint64, sig, key bytes) { Assert(VerifyEd25519Bare(Itob(n), sig, key)); Assert(!notes.Exists(n)); notes[n] = 1; send.Payment(txn.Sender, 5, 0) }
`,
	"group-place": `
func F(i uint64) { Assert(Group(i).Receiver == app.Address); give(Group(i).Amount) } // group-place
func Asset(i uint64) { Assert(Group(i).AssetReceiver == app.Address && Group(i).XferAsset == coin); give(Group(i).AssetAmount) } // group-place
func Priced(i uint64) { Assert(Group(i).Receiver == app.Address && Group(i).Amount == price); give(1) } // group-place
func Library(i, n uint64) { guard.Payment(Group(i), txn.Sender, app.Address, n); give(n) } // group-place
func Coins(i, n uint64) { guard.AssetTransfer(Group(i), txn.Sender, app.Address, coin, n); give(n) } // group-place
func Back(n uint64) { Assert(Group(txn.GroupIndex-n).Receiver == app.Address); give(Group(txn.GroupIndex-n).Amount) } // group-place
func Before(i uint64) { Assert(i < txn.GroupIndex && Group(i).Receiver == app.Address); give(Group(i).Amount) } // group-place
func Not(i uint64) { Assert(i != txn.GroupIndex); Assert(Group(i).Receiver == app.Address); give(Group(i).Amount) } // group-place
func Sender(i uint64) { Assert(Group(i).Sender == txn.Sender && Group(i).Receiver == app.Address); give(Group(i).Amount) } // group-place
func Next(i uint64) { Assert(i == txn.GroupIndex-1); Assert(Group(i).Receiver == app.Address); give(Group(i).Amount) }
func Sum(i uint64) { Assert(i+1 == txn.GroupIndex && Group(i).Receiver == app.Address); give(Group(i).Amount) }
func Own(i uint64) { Assert(Group(i).GroupIndex == txn.GroupIndex-1 && Group(i).Receiver == app.Address); give(Group(i).Amount) }
func Two(i uint64) { Assert(global.GroupSize == 2); Assert(Group(i).Receiver == app.Address); give(Group(i).Amount) }
func Once(i uint64) { id := Btoi(Extract(Group(i).TxID, 0, 8)); Assert(!notes.Exists(id) && Group(i).Receiver == app.Address); notes[id] = 1; give(Group(i).Amount) }
func Fixed() { Assert(Group(txn.GroupIndex-1).Receiver == app.Address); give(Group(txn.GroupIndex-1).Amount) }
func Typed(deposit pay) { Assert(deposit.Receiver == app.Address); give(deposit.Amount) }
func Unused(i uint64) uint64 { return Group(i).Amount }
`,
	"small-id": `
func F(id uint64) { n, ok := AssetParam(id, AssetTotal); Assert(ok); notes[id] = n } // small-id?
func First(id uint64) { notes[id] = 1; _, ok := AssetParam(id, AssetTotal); Assert(ok) } // small-id?
func Program(id uint64) { a, ok := AppParam(id, AppAddress); Assert(ok); rows[id] = a } // small-id?
func Held(id uint64) { n, ok := Holding(app.Address, id, AssetBalance); Assert(ok && n > 0); notes[1] = id } // small-id?
func Ref(a asset) { n, ok := AssetParam(AssetID(a), AssetTotal); Assert(ok); notes[AssetID(a)] = n }
func Large(id uint64) { Assert(id > 255); n, ok := AssetParam(id, AssetTotal); Assert(ok); notes[id] = n }
func Later(id uint64) { n, ok := AssetParam(id, AssetTotal); Assert(ok); notes[id] = n; Assert(id > 255) }
func Known(id uint64) { Assert(id == price); n, ok := AssetParam(id, AssetTotal); Assert(ok); notes[id] = n }
func Sent(id uint64) { n, ok := AssetParam(id, AssetTotal); Assert(ok); notes[id] = n; send.Asset(id, app.Address, 0, 0) }
func Read(id uint64) uint64 { n, ok := AssetParam(id, AssetTotal); Assert(ok); return n }
func Total(id uint64) { n, ok := AssetParam(id, AssetTotal); Assert(ok); give(n) }
func Admin(id uint64) { only(); n, ok := AssetParam(id, AssetTotal); Assert(ok); notes[id] = n }
func Decimals() uint64 { n, ok := AssetParam(coin, AssetTotal); Assert(ok); return n }
func SetCoin(id uint64) { coin = id } // open-write? small-id?
func SetLarge(id uint64) { Assert(id > 255); coin = id } // open-write?
func SetPrice(n uint64) { price = n } // open-write?
func SetByAdmin(id uint64) { only(); coin = id }
`,
	"any-asset": `
func Own_coin() { itxn.Submit(itxn.AssetTransfer{Asset: coin, Receiver: app.Address, Amount: 0, Fee: 0}) }
func F(a asset) { itxn.Submit(itxn.AssetTransfer{Asset: AssetID(a), Receiver: app.Address, Amount: 0, Fee: 0}) } // any-asset?
func G(a asset) { only(); itxn.Submit(itxn.AssetTransfer{Asset: AssetID(a), Receiver: app.Address, Amount: 0, Fee: 0}) }
func Known(a asset) { Assert(AssetID(a) == coin); itxn.Submit(itxn.AssetTransfer{Asset: AssetID(a), Receiver: app.Address, Amount: 0, Fee: 0}) }
func Paid(fee pay, a asset) { Assert(fee.Receiver == app.Address && fee.Amount >= 100000); itxn.Submit(itxn.AssetTransfer{Asset: AssetID(a), Receiver: app.Address, Amount: 0, Fee: 0}) }
`,
	"open-box-delete": `
func F(n uint64) { delete(rows, n) } // open-box-delete?
func G(n uint64) { only(); delete(rows, n) }
func Own() { delete(credit, txn.Sender) }
func Holds(n uint64) { Assert(rows[n] == txn.Sender); delete(rows, n) }
`,
	"zero-setting": `
var rate = Global[uint64]("rate")
var fee = Global[uint64]("fee")
func F(n uint64) { only(); rate = n } // zero-setting?
func G(n uint64) { only(); Assert(n > 0); rate = n }
func H(n uint64) { only(); Assert(n != 0); rate = n }
func Other(n uint64) { only(); fee = n }
func Quote(n uint64) uint64 { return (n + fee) / rate }
`,
	"stored-loop": `
var count = Global[uint64]("count")
var list = Box[[]uint64]("l")
var fixed = Box[[]uint64]("f")
func Add() { rows[count.GetOr(0)] = txn.Sender; count = count.GetOr(0) + 1 }
func Push(n uint64) { list = append(list, n) }
func AdminPush(n uint64) { only(); fixed = append(fixed, n) }
func F() { only(); for i := uint64(0); i < count; i++ { send.Payment(rows[i], 5, 0) } } // stored-loop?
func Sum() uint64 { n := 0; for _, x := range list { n += x }; return n } // stored-loop?
func Safe() uint64 { n := 0; for _, x := range fixed { n += x }; return n }
func Own(xs []uint64) uint64 { n := 0; for _, x := range xs { n += x }; return n }
`,
}

// vetted returns what the checks say, by line.
func vetted(t *testing.T, src string, options Options) map[int]string {
	t.Helper()
	found, err := Vet("p.go", []byte(src), options)
	if err != nil {
		t.Fatal(err)
	}
	lines := map[int][]string{}
	for _, f := range found {
		if f.Style { // see TestVetStyle
			continue
		}
		id := f.ID
		if f.Hint {
			id += "?"
		}
		lines[f.Line] = append(lines[f.Line], id)
	}
	all := map[int]string{}
	for line, ids := range lines {
		slices.Sort(ids)
		all[line] = strings.Join(ids, " ")
	}
	return all
}

// expected compares a contract with the comments in it.
func expected(t *testing.T, src string, options Options) {
	t.Helper()
	got := vetted(t, src, options)
	for i, line := range strings.Split(src, "\n") {
		_, want, _ := strings.Cut(line, " // ")
		if !strings.HasPrefix(strings.TrimSpace(line), "func ") {
			want = ""
		}
		if got[i+1] != want {
			t.Errorf("got %q, want %q: %s", got[i+1], want, line)
		}
	}
}

func TestVetRules(t *testing.T) {
	for name, src := range vetCases {
		t.Run(name, func(t *testing.T) {
			src = strings.ReplaceAll(src, "// payout\n", "\n")                   // the line of the helper has it
			src = strings.ReplaceAll(src, "\nfunc ", "\n//tealgo:method\nfunc ") // a helper has a space before it
			top := vetTop
			if name == "payout-address" {
				top = strings.Replace(top, "Fee: 0}) }\nfunc gives", "Fee: 0}) } // payout-address\nfunc gives", 1)
			}
			expected(t, top+src, Options{})
		})
	}
}

// Updates and deletions are checked for each way in, also in a router by hand.
func TestVetActions(t *testing.T) {
	const top = "//tealgo:app global=1,1\npackage p\nvar admin = Global[address](\"a\")\n//tealgo:create\nfunc Create() { admin = txn.Sender }\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	for i, src := range []string{`
//tealgo:bare call UpdateApplication
func F() {} // open-update
`, `
//tealgo:bare call DeleteApplication
func F() {} // open-delete
`, `
//tealgo:bare call UpdateApplication,DeleteApplication
func F() {} // open-delete open-update
`, `
//tealgo:bare call UpdateApplication,DeleteApplication
func F() { Assert(txn.Sender == admin) }
`, `
//tealgo:bare call UpdateApplication,DeleteApplication
func F() { if txn.OnCompletion == 5 { Assert(txn.Sender == admin) } } // open-update
`, `
//tealgo:bare call UpdateApplication
func F() { Assert(txn.Sender == app.Creator) }
`, `
//tealgo:method call DeleteApplication
func F(x uint64) { Assert(x > 5) } // open-delete
`, `
//tealgo:bare call DeleteApplication
func F() { panic("never") }
`} {
		t.Run(fmt.Sprint(i), func(t *testing.T) { expected(t, top+src, Options{}) })
	}
	const router = "//tealgo:app global=1,1\npackage p\nvar n = Global[uint64](\"n\")\n" +
		"//tealgo:clear\nfunc Clear() bool { return true }\n//tealgo:router\n//tealgo:wire call NoOp set(uint64)void\n//tealgo:wire call NoOp send(address)void\n"
	const body = `
	if txn.ApplicationID == 0 { return true }
	CHECK
	switch txn.ApplicationArgs[0] {
	case Selector("set(uint64)void"):
		n = Btoi(txn.ApplicationArgs[1])
	case Selector("send(address)void"):
		TEST
		itxn.Submit(itxn.Payment{Receiver: AsAddress(txn.ApplicationArgs[1]), Amount: 5, Fee: 0})
	default:
		return false
	}
	return true
}
`
	for _, c := range []struct{ check, test, line, send, set string }{
		{`Assert(txn.OnCompletion == 0, "action")`, `Assert(txn.Sender == app.Creator)`, "", "", "open-write?"},
		{`Assert(txn.OnCompletion == 0, "action")`, ``, "", "payout-address", "open-write?"},
		{`Assert(txn.OnCompletion != 5, "action")`, ``, "open-update", "payout-address", "open-write?"},
		{`Assert(txn.Sender == app.Creator)`, ``, "", "", ""},
	} {
		src := router + "func Approve() bool { // LINE" + strings.NewReplacer("CHECK", c.check, "TEST", c.test).Replace(body)
		got := vetted(t, src, Options{})
		for i, line := range strings.Split(src, "\n") {
			want := ""
			switch {
			case strings.HasPrefix(line, "func Approve"):
				want = c.line
			case strings.Contains(line, "Receiver"):
				want = c.send
			case strings.Contains(line, "n = Btoi"):
				want = c.set
			}
			if got[i+1] != want {
				t.Errorf("%+v: got %q, want %q: %s", c, got[i+1], want, line)
			}
		}
	}
	found, err := Vet("p.go", []byte(router+"func Approve() bool {"+strings.NewReplacer("CHECK", "", "TEST", "").Replace(body)), Options{})
	i := slices.IndexFunc(found, func(f front.Finding) bool { return f.ID == "payout-address" })
	if err != nil || i < 0 || !slices.Equal(found[i].Methods, []string{"send(address)void"}) {
		t.Error("the method of a router has no name", err, found)
	}
}

// An exception stands before a function or a statement and needs a reason.
func TestVetExceptions(t *testing.T) {
	const top = "//tealgo:app global=2,0\npackage p\nvar n = Global[uint64](\"n\")\nvar m = Global[uint64](\"m\")\n//tealgo:create\nfunc Create() {}\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	const why = ` "everybody may vote"`
	for _, c := range []struct{ name, src, want string }{
		{"function", "//tealgo:allow open-write" + why + "\n//tealgo:method\nfunc F(x uint64) { n = x; m = x }\n", ""},
		{"statement", "//tealgo:method\nfunc F(x uint64) {\n\t//tealgo:allow open-write" + why + "\n\tn = x\n\tm = x\n}\n", "open-write 13"},
		{"deeper", "//tealgo:method\nfunc F(x uint64) {\n\tif x > 5 {\n\t\t//tealgo:allow open-write" + why + "\n\t\tn = x\n\t}\n\tm = x\n}\n", "open-write 15"},
		{"block", "//tealgo:method\nfunc F(x uint64) {\n\t//tealgo:allow open-write" + why + "\n\tif x > 5 {\n\t\tn = x\n\t}\n\tm = x\n}\n", "open-write 15"},
		{"case", "//tealgo:method\nfunc F(x uint64) {\n\tswitch x {\n\tcase 5:\n\t\t//tealgo:allow open-write" + why + "\n\t\tn = x\n\t}\n}\n", ""},
		{"helper", "//tealgo:allow open-write" + why + "\nfunc set(x uint64) { n = x }\n//tealgo:method\nfunc F(x uint64) { set(x) }\n", ""},
		{"other rule", "//tealgo:method\nfunc F(x uint64) {\n\t//tealgo:allow fee-choice" + why + "\n\tn = x\n}\n", "unused-allow 11,open-write 12"},
		{"before", "//tealgo:method\nfunc G(x uint64) { m = x }\n//tealgo:allow open-write" + why + "\n//tealgo:method\nfunc F(x uint64) { n = x }\n", "open-write 10"},
		{"unused", "//tealgo:allow open-write" + why + "\n//tealgo:method\nfunc F(x uint64) { Assert(txn.Sender == app.Creator); n = x }\n", "unused-allow 9"},
	} {
		found, err := Vet("p.go", []byte(top+c.src), Options{})
		if err != nil {
			t.Error(c.name, err)
			continue
		}
		var got []string
		for _, f := range found {
			got = append(got, fmt.Sprint(f.ID, " ", f.Line))
		}
		slices.Sort(got)
		want := strings.Split(c.want, ",")
		slices.Sort(want)
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: got %q, want %q", c.name, got, want)
		}
	}
	for _, c := range []struct{ line, want string }{
		{"//tealgo:allow open-write", "has the form"},
		{"//tealgo:allow", "has the form"},
		{`//tealgo:allow open-write ""`, "has the form"},
		{`//tealgo:allow open-write "  "`, "has the form"},
		{"//tealgo:allow open-write everybody", "has the form"},
		{`//tealgo:allow open-door "everybody"`, "unknown rule open-door"},
	} {
		for _, src := range []string{
			top + "//tealgo:method\nfunc F(x uint64) {\n\t" + c.line + "\n\tn = x\n}\n",
			top + c.line + "\n//tealgo:method\nfunc F(x uint64) { n = x }\n",
		} {
			if _, err := Build("p.go", []byte(src)); err == nil || !strings.Contains(err.Error(), "E_DIRECTIVE") || !strings.Contains(err.Error(), c.want) {
				t.Errorf("%s: %v", c.line, err)
			}
		}
	}
	for _, src := range []string{
		top + "//tealgo:allow open-write" + why + "\nvar x = Global[uint64](\"x\")\n//tealgo:method\nfunc F() { x = 5 }\n",
		top + "//tealgo:method\nfunc F(x uint64) {\n\tn = x\n\t//tealgo:allow open-write" + why + "\n}\n",
	} {
		if _, err := Build("p.go", []byte(src)); err == nil {
			t.Errorf("an exception has nothing to stand before:\n%s", src)
		}
	}
}

// The checks change no output, and a build has them only if it is asked.
func TestVetChangesNothing(t *testing.T) {
	src := []byte(vetTop + strings.ReplaceAll(strings.ReplaceAll(vetCases["payout-address"], "\nfunc ", "\n//tealgo:method\nfunc "), " // payout\n", "\n"))
	plain, err := BuildWith("p.go", src, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if plain.Vet != nil {
		t.Fatal(plain.Vet)
	}
	with, err := BuildWith("p.go", src, Options{Vet: true})
	if err != nil {
		t.Fatal(err)
	}
	alone, err := Vet("p.go", src, Options{})
	if err != nil || len(alone) == 0 || fmt.Sprint(alone) != fmt.Sprint(append(slices.Clone(with.Vet), with.Style...)) {
		t.Error("a build finds something else", err)
	}
	for name, text := range plain.Files {
		if string(with.Files[name]) != string(text) {
			t.Error("changed", name)
		}
	}
	if len(plain.Files) != len(with.Files) {
		t.Error("other files")
	}
}

// The place is in the package that has the statement, and an exception in a
// package holds for all contracts, also for those that do not need it.
func TestVetPackages(t *testing.T) {
	const pay = "itxn.Submit(itxn.Payment{Receiver: to, Amount: 5, Fee: 0})"
	const main = "//tealgo:app\npackage c\nimport \"example.com/m/bank\"\n//tealgo:method\nfunc Run(to address) { bank.CALL }\n" +
		"//tealgo:create\nfunc Create() {}\n//tealgo:clear\nfunc Clear() bool { return true }\n"
	bank := lib + "bank\nfunc Send(to address) {\nALLOW\t" + pay + "\n}\nfunc Back() { to := txn.Sender; " + pay + " }\n"
	for _, c := range []struct{ call, allow, want string }{
		{"Send(to)", "", "bank/bank.go:4 payout-address"},
		{"Send(txn.Sender)", "", "bank/bank.go:4 open-change"},
		{"Back()", "", "bank/bank.go:6 open-change"},
		{"Send(to)", "\t//tealgo:allow payout-address \"a tap for tests\"\n", ""},
		{"Back()", "\t//tealgo:allow payout-address \"a tap for tests\"\n", "bank/bank.go:7 open-change"},
	} {
		m := module("bank/bank.go", strings.Replace(bank, "ALLOW", c.allow, 1))
		found, err := Vet("c.go", []byte(strings.Replace(main, "CALL", c.call, 1)), Options{Module: m})
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for _, f := range found {
			got += fmt.Sprintf("%s:%d %s", f.File, f.Line, f.ID)
		}
		if got != c.want {
			t.Errorf("%+v: got %q", c, got)
		}
	}
}

// A signature program has no caller, so only the rules for groups and numbers
// apply to it.
func TestVetSignature(t *testing.T) {
	for body, want := range map[string]string{
		"return Group(0).Amount >= 5":                                           "group-receiver",
		"return Group(0).Receiver == txn.Sender && Group(0).Amount >= 5":        "",
		"return Group(0).AssetReceiver == who && Group(0).AssetAmount >= 5":     "group-asset",
		"Assert(txn.Fee == 0 && txn.RekeyTo == Zero()); return txn.Amount <= x": "",
	} {
		got := ""
		for _, id := range vetted(t, signs(body), Options{}) {
			got += id
		}
		if got != want {
			t.Errorf("got %q, want %q: %s", got, want, body)
		}
	}
}

// Where one entry has too many paths for exact work, states stand for many of
// them. What is found then is only a hint, and a much larger entry says so.
func TestVetLarge(t *testing.T) {
	src := func(steps int) string {
		body := "\tsum := 0\n"
		for i := range steps {
			body += fmt.Sprintf("\tif GetBit(raw, %d) == 1 { sum += Btoi(raw[%d:%d]); price = sum }\n", i, i%50, i%50+2)
		}
		return vetTop + "//tealgo:method\nfunc F(raw bytes, to address) {\n" + body + "\titxn.Submit(itxn.Payment{Receiver: to, Amount: sum, Fee: 0})\n}\n"
	}
	// A value that doubles a hundred times has more parts than anybody can visit.
	double := vetTop + "//tealgo:method\nfunc F(n uint64) uint64 {\n\tfor i := range 100 { n = n%7 + n%7 + i }\n\tAssert(score.GetOr(txn.Sender, n) == n)\n\treturn n / coin * n\n}\n"
	if got := vetted(t, double, Options{}); len(got) != 1 {
		t.Error(got)
	}
	for steps, want := range map[int]string{5: "payout-address", 150: "payout-address?"} {
		got := []string{}
		for _, ids := range vetted(t, src(steps), Options{}) {
			got = append(got, ids)
		}
		if !slices.Contains(got, want) {
			t.Errorf("%d steps: got %q, want %s", steps, got, want)
		}
	}
}
