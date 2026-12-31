// Package formats reads and writes bytes in every way that has a name.
//
//tealgo:app extra=2
package formats

type order struct {
	Owner address
	Price uint64
	Open  bool
	Shut  bool
}

type note struct {
	N    uint64
	Text string
	Tag  uint16
}

type Shop interface {
	Buy(item uint64, payment pay, who account) bool
}

const (
	magic = FromHex("151F7c75")
	row   = SizeOf[order]()
)

//tealgo:bare create NoOp
func Create() {}

//tealgo:readonly
func Text(standard bool, data bytes) bytes {
	if standard {
		return Base64Decode(StdEncoding, data)
	}
	return Base64Decode(URLEncoding, data)
}

//tealgo:readonly
func Claims(source bytes) (string, uint64, bytes) {
	inner := JSONObject(source, "act")
	return JSONString(source, "sub"), JSONUint64(inner, "exp"), inner
}

//tealgo:readonly
func Sizes() (uint64, uint64, uint64, uint64) {
	return row, SizeOf[bool](), SizeOf[[9]bool](), SizeOf[[700]order]()
}

//tealgo:readonly
func Constants() (bytes, bytes, bytes, bytes, bytes) {
	return magic + Selector(Text) + Selector(Shop.Buy) + Selector("add(uint64)uint64"), FromBase32("AD7X7AA="), FromBase64("AP9/gA"),
		InterfaceID("arc73") + InterfaceID("arc200") + InterfaceID(Shop), AddressBytes(Address("Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA"))
}

//tealgo:readonly
func Record(x bytes) (uint64, string, uint16, bytes) {
	n := Decode[note](x)
	return n.N, n.Text, n.Tag, Encode(note{N: n.N, Text: n.Text, Tag: n.Tag})
}

//tealgo:readonly
func Answer(log bytes) (uint64, uint64) { return DecodeLog[note](log).N, len(DecodeLog[note](log).Text) }

//tealgo:readonly
func Words(x bytes, at uint64) (uint64, uint64, uint64, uint64, uint8) {
	return ExtractUint16(x, at), ExtractUint32(x, at), ExtractUint64(x, at), ByteAt(x, at), x[at]
}

//tealgo:readonly
func Change(x bytes, at uint64) (bytes, bytes, bytes, uint64, uint64) {
	y := SetByte(Replace(x, at, "XY"), at+2, 'Z')
	return y, SetBit(Extract(x, at, 2), 0, 1), BytesNot(BytesXor(BytesAnd(x, y), BytesOr(x, y))), GetBit(y, 9), GetBit(at, 0)
}

//tealgo:readonly
func Strings(a, b string, raw bytes) (bool, bool, bool, string, uint64, bool) {
	return HasPrefix(a, b), HasSuffix(a, b), Contains(a, b), Join([]string{a, b, a}, ", "), Len(a), ValidUTF8(raw)
}

//tealgo:readonly
func Kinds(raw bytes, n uint64) (string, bytes, uint64, address) {
	return AsString(raw) + "é", StringBytes(string(raw)) + Itob(n), Btoi(raw), AsAddress(ZeroBytes(24) + Itob(n))
}

//tealgo:readonly
func Bare(name string) (bytes, bytes) {
	return ZeroBytes(3) + "\x00\u00e9'" + `raw\n`, bytes(name + "!")
}

// Say writes a log for each kind of value.
//
//tealgo:method
func Say(n uint64) {
	Log("text")
	Log(Encode(note{N: n, Text: "é"}))
	Log(Itob(n)[7:])
}

//tealgo:clear
func Clear() bool { return JSONUint64(Base64Decode(StdEncoding, "eyJhIjo3fQ=="), "a") == 7 }
