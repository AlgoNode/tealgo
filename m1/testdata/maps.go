// Package maps is the TealGo form of puya/maps.py. Both store the same bytes.
//
//tealgo:app global=5,4 local=1,2 extra=2
package maps

// Most functions call one method of the storage each. savings.go has the short
// forms.

type Spot struct {
	Row uint8
	Col uint16
}

type Row struct {
	Owner  address
	Amount uint64
	Open   bool
	Done   bool
}

type Config struct {
	Rate  uint64
	On    bool
	Off   bool
	Title string
	Best  Spot
	Steps [4]uint16
	Flags [10]bool
}

type Card struct {
	Who  address
	Tags []string
}

var total = Global[uint64]("total")

// Votes by proposal.
var votes = GlobalMap[uint64, uint64]("v:")
var owners = GlobalMap[address, bytes]("o:")
var names = GlobalMap[string, address]("n:")
var spots = GlobalMap[Spot, Row]("s")
var flags = GlobalMap[bytes, bool]("")

var scores = LocalMap[uint64, uint64]("v:")
var marks = LocalMap[Spot, Spot]("m")

var config = Box[Config]("config")

// Rows is longer than an AVM value.
var rows = Box[[300]Row]("rows")
var note = Box[string]("note")
var count = Box[uint64]("count")
var cards = BoxMap[uint64, Card]("c")
var pages = BoxMap[uint8, [200]Row]("p")

//tealgo:bare create NoOp
func Create() {}

//tealgo:bare call OptIn
func Join() {}

//tealgo:bare call NoOp
func Quota() {}

//tealgo:method
func Vote(id uint64) uint64 {
	n, _ := votes[id]
	votes[id] = n + 1
	total = total.GetOr(0) + 1
	return n + 1
}

//tealgo:method
func SetVotes(id, n uint64) { votes.Set(id, n) }

//tealgo:readonly
func VotesOf(id, other uint64) (bool, uint64, bool, uint64) {
	n, found := votes.Get(id)
	return votes.Exists(id), n, found, votes.GetOr(id, other)
}

//tealgo:readonly
func MustVotes(id uint64) uint64 { return votes.Must(id) }

//tealgo:method
func DropVotes(id uint64) { votes.Delete(id) }

//tealgo:method
func SetOwner(who address, data bytes) { owners.Set(who, data) }

//tealgo:readonly
func OwnerOf(who address, other bytes) (bool, bytes, bool, bytes) {
	data, found := owners.Get(who)
	return owners.Exists(who), data, found, owners.GetOr(who, other)
}

//tealgo:readonly
func MustOwner(who address) bytes { return owners.Must(who) }

//tealgo:method
func DropOwner(who address) { owners.Delete(who) }

//tealgo:method
func SetName(name string, who address) { names.Set(name, who) }

//tealgo:readonly
func NameOf(name string, other address) (bool, address) {
	return names.Exists(name), names.GetOr(name, other)
}

//tealgo:readonly
func MustName(name string) address { return names.Must(name) }

//tealgo:method
func DropName(name string) { names.Delete(name) }

//tealgo:method
func SetSpot(at Spot, row Row) { spots.Set(at, row) }

//tealgo:readonly
func SpotOf(at Spot, other Row) (bool, Row) { return spots.Exists(at), spots.GetOr(at, other) }

//tealgo:readonly
func MustSpot(at Spot) Row { return spots.Must(at) }

//tealgo:method
func DropSpot(at Spot) { spots.Delete(at) }

//tealgo:method
func SetFlag(key bytes, on bool) { flags.Set(key, on) }

//tealgo:readonly
func FlagOf(key bytes) (bool, bool) {
	on, found := flags.Get(key)
	return on, found
}

//tealgo:method
func DropFlag(key bytes) { flags.Delete(key) }

//tealgo:method
func Score(who address, id uint64) uint64 {
	n := scores.GetOr(who, id, 0) + 1
	scores[who][id] = n
	return n
}

//tealgo:readonly
func ScoreOf(who address, id uint64) (bool, uint64) {
	return scores.Exists(who, id), scores.GetOr(who, id, 0)
}

//tealgo:readonly
func MustScore(who address, id uint64) uint64 { return scores.Must(who, id) }

//tealgo:method
func DropScore(who address, id uint64) { scores.Delete(who, id) }

//tealgo:method
func SetMark(who address, at, to Spot) { marks.Set(who, at, to) }

//tealgo:readonly
func MarkOf(who address, at Spot) (Spot, bool) {
	to, found := marks.Get(who, at)
	return to, found
}

//tealgo:readonly
func MustMark(who address, at Spot) Spot { return marks.Must(who, at) }

//tealgo:method
func DropMark(who address, at Spot) { marks.Delete(who, at) }

//tealgo:method
func SetConfig(c Config) { config.Set(c) }

//tealgo:readonly
func GetConfig() Config { return config.Must() }

//tealgo:readonly
func ConfigOr(other Config) (bool, Config) { return config.Exists(), config.GetOr(other) }

//tealgo:method
func DropConfig() bool { return config.Delete() }

//tealgo:method
func Tune(rate uint64, on bool, best Spot, i uint64, step uint16, flag bool) {
	config.Part().Rate = rate
	config.Part().Off = on
	config.Part().Best.Col = best.Col
	config.Part().Steps[i] = step
	config.Part().Flags[i] = flag
}

//tealgo:readonly
func Tuned(i uint64) (uint64, bool, bool, Spot, uint16, bool) {
	return config.Part().Rate, config.Part().On, config.Part().Off, config.Part().Best, config.Part().Steps[i], config.Part().Flags[i]
}

//tealgo:method
func MakeRows() bool { return rows.Create() }

//tealgo:method
func DropRows() bool { return rows.Delete() }

//tealgo:readonly
func HasRows() bool { return rows.Exists() }

//tealgo:method
func SetRow(i uint64, row Row) { rows.Part()[i] = row }

//tealgo:readonly
func RowAt(i uint64) Row { return rows.Part()[i] }

//tealgo:method
func Add(i, amount uint64) uint64 {
	rows.Part()[i].Amount = rows.Part()[i].Amount + amount
	return rows.Part()[i].Amount
}

//tealgo:method
func Settle(i uint64, done bool) bool {
	rows.Part()[i].Done = done
	return rows.Part()[i].Open
}

//tealgo:method
func SetNote(text string) { note.Set(text) }

//tealgo:readonly
func NoteOr(other string) (string, bool, string) {
	text, found := note.Get()
	return text, found, note.GetOr(other)
}

//tealgo:readonly
func MustNote() string { return note.Must() }

//tealgo:method
func DropNote() bool { return note.Delete() }

//tealgo:method
func Bump() uint64 {
	made := count.Create()
	n := count + 1
	count = n
	if made {
		Assert(n == 1)
	}
	return n
}

//tealgo:readonly
func Counted() (uint64, bool) {
	n, found := count.Get()
	return n, found
}

//tealgo:method
func DropCount() bool { return count.Delete() }

//tealgo:method
func SetCard(id uint64, card Card) { cards.Set(id, card) }

//tealgo:method
func MoveCard(id uint64, who address) Card {
	cards.Part(id).Who = who
	return cards.Must(id)
}

//tealgo:method
func DropCard(id uint64) bool { return cards.Delete(id) }

//tealgo:method
func Fill(page uint8, i uint64, row Row) Row {
	_ = pages.Create(page)
	pages.Part(page)[i] = row
	return pages.Part(page)[i]
}

// Raw state writes put values in place that the descriptors never write.
//
//tealgo:method
func Forge(key, data bytes) { GPut(key, data) }

//tealgo:method
func ForgeWord(key bytes, n uint64) { GPut(key, n) }

//tealgo:method
func ForgeLocal(who address, key, data bytes) { LPut(who, key, data) }

//tealgo:method
func ForgeBox(name, data bytes) {
	_ = BoxDelete(name)
	BoxPut(name, data)
}

//tealgo:clear
func Clear() bool { return scores.GetOr(txn.Sender, 1, 0) < 100 }
