package compiler

import (
	"strings"
	"testing"
)

const maps2 = "//tealgo:app global=4,4 local=4,4\npackage p\n"

// keyedHead declares one descriptor of each new kind for the rules below.
const keyedHead = maps2 + `type Row struct { Who address; N uint64; On bool; Off bool }
type Mixed struct { N uint8; Text string; Bits [9]bool; Rows [3]Row }
var g = GlobalMap[uint64, uint64]("g")
var h = GlobalMap[uint64, uint64]("h")
var l = LocalMap[address, Row]("l")
var one = Box[Mixed]("one")
var long = Box[[300]Row]("long")
var pages = BoxMap[uint8, [200]Row]("p")
var small = BoxMap[uint8, bool]("g")
var texts = Box[[]string]("texts")
func peek(k uint64) uint64 { return g.GetOr(k, 0) }
`

func keyedBody(directive, body string) string {
	return keyedHead + directive + "\nfunc Run(who address, x uint64, row Row, on bool) {\n" + body + "\n}\n" + tail
}

func TestKeyedStorage(t *testing.T) {
	for _, body := range []string{
		"g.Set(x, g.Must(x) + 1)\ng.Delete(x)\n_ = g.Exists(x)",
		"l.Set(who, who, row)\n_, _ = l.Get(who, who)\n_ = l.GetOr(who, who, row).On",
		"one.Part().Rows[x].On = on\n_ = one.Part().Bits[x]\n_ = one.Part().Rows\n_ = one.Exists()",
		"_ = long.Create()\nlong.Part()[x] = row\nlong.Part()[x].N = 1\n_ = long.Delete()\n_ = long.Exists()",
		"_ = pages.Create(1)\npages.Part(1)[0].Who = who\n_ = pages.Part(1)[199]",
		"texts.Set(texts.Must())",
	} {
		mustBuild(t, keyedBody("//tealgo:method", body))
	}
	// A map that no code uses still has its place in the schema.
	a := mustBuild(t, keyedBody("//tealgo:method", ""))
	if !strings.Contains(string(a.Files["manifest.json"]), `"minimum":{"bytes":1,"uint":0}`) || !strings.Contains(string(a.Files["manifest.json"]), `"minimum":{"bytes":0,"uint":2}`) {
		t.Errorf("%s", a.Files["manifest.json"])
	}
}

func TestKeyedRules(t *testing.T) {
	const method, readonly = "//tealgo:method", "//tealgo:readonly"
	for _, tc := range []struct{ id, at, kind, body string }{
		{"E_TYPE", "who)", method, "_ = g.Must(who)"},
		{"E_TYPE", "who)", method, "g.Set(x, who)"},
		{"E_TYPE", "g.Must()", method, "_ = g.Must()"},
		{"E_TYPE", "l.Must(who)", method, "_ = l.Must(who)"},
		{"E_TYPE", "one.Must(x)", method, "_ = one.Must(x)"},
		{"E_TYPE", "Create", method, "_ = g.Create(x)"},
		{"E_TYPE", "Part", method, "_ = l.Part(who, who).N"},
		{"E_TYPE", "Len", method, "_ = one.Len()"},
		{"E_TYPE", "one.Part()", method, "_ = one.Part()"},
		{"E_TYPE", "one.Part(x)", method, "_ = one.Part(x).N"},
		{"E_TYPE", "pages.Part()", method, "_ = pages.Part()[1]"},
		{"E_TYPE", "one.Part().Text", method, "_ = one.Part().Text"},
		{"E_TYPE", "texts.Part()[x]", method, "_ = texts.Part()[x]"},
		{"E_TYPE", "Create", method, "_ = one.Create()"},
		{"E_TYPE", "Must", method, "_ = long.Must()"},
		{"E_TYPE", "Get()", method, "_, _ = long.Get()"},
		{"E_TYPE", "GetOr", method, "_ = pages.GetOr(1, 1)"},
		{"E_TYPE", "Set", method, "pages.Set(1, 1)"},
		{"E_TYPE", "on\n", method, "one.Part().N = on"},
		{"E_SYNTAX", "Box[", method, "_ = Box[uint64](\"x\")"},
		{"E_READONLY", "g.Set", readonly, "g.Set(x, x)"},
		{"E_READONLY", "l.Delete", readonly, "l.Delete(who, who)"},
		{"E_READONLY", "long.Create", readonly, "_ = long.Create()"},
		{"E_READONLY", "one.Part().N", readonly, "one.Part().N = 1"},
	} {
		src := keyedBody(tc.kind, tc.body)
		want(t, tc.id, tc.at, src, strings.Index(src, "{\n"+tc.body))
	}
	mustBuild(t, keyedBody(readonly, "_ = peek(x)\n_ = l.Must(who, who)\n_ = one.Part().N\n_ = long.Part()[x].Off"))
	mustBuild(t, keyedHead+route+"\n//tealgo:clear\nfunc Clear() bool { g.Set(1, 2)\nreturn l.Exists(txn.Sender, txn.Sender) }\n")
	clear := keyedHead + route + "\n//tealgo:clear\nfunc Clear() bool { return one.Part().N == 1 }\n"
	want(t, "E_CLEAR", "one.Part().N ==", clear, 0)
}

func TestKeyedDeclarations(t *testing.T) {
	const box = "//tealgo:app\npackage p\n"
	key := func(n int) string { return "\"" + strings.Repeat("k", n) + "\")" }
	for _, tc := range []struct{ id, at, src string }{
		// A declaration of the source keeps the name.
		{"E_SYNTAX", "Box[", box + "func Box(n uint64) uint64 { return n }\nvar m = Box[uint64](\"m\")\n"},
		{"E_TYPE", "GlobalMap[", maps2 + "var m = GlobalMap[uint64](\"m\")\n"},
		{"E_TYPE", "Box[", box + "var m = Box[uint64, uint64](\"m\")\n"},
		{"E_NAME", "x)", box + "var m = Box[uint64](x)\n"},
		{"E_TYPE", "x)", box + "const x uint64 = 1\nvar m = Box[uint64](x)\n"},
		{"E_ABI", "biguint", maps2 + "var m = GlobalMap[biguint, uint64](\"m\")\n"},
		{"E_ABI", "account", maps2 + "var m = LocalMap[uint64, account](\"m\")\n"},
		// The author states how many entries there can be.
		{"E_SCHEMA", "GlobalMap[", box + "var m = GlobalMap[uint64, uint64](\"m\")\n"},
		{"E_SCHEMA", "LocalMap[", "//tealgo:app global=4,4\npackage p\nvar m = LocalMap[uint64, uint64](\"m\")\n"},
		{"E_SCHEMA", "//tealgo:app", "//tealgo:app global=0,4\npackage p\nvar m = GlobalMap[uint64, uint64](\"m\")\n"},
		// Limits of the ledger for the smallest entry.
		{"E_SCHEMA", key(57), maps2 + "var m = GlobalMap[uint64, uint64](" + key(57)},
		{"E_SCHEMA", key(63), box + "var m = BoxMap[bytes, uint64](" + key(63)},
		{"E_SCHEMA", key(1), maps2 + "var m = GlobalMap[uint64, [120]byte](" + key(1)},
		{"E_SCHEMA", key(9), maps2 + "var m = LocalMap[address, [11]uint64](" + key(9)},
		{"E_SCHEMA", key(0), box + "var m = Box[uint64](" + key(0)},
		{"E_SCHEMA", key(65), box + "var m = Box[uint64](" + key(65)},
		// Two descriptors for one entry.
		{"E_SCHEMA", key(1) + "\nvar n", maps2 + "var a = LocalMap[uint64, uint64](\"k\")\nvar b = GlobalMap[uint64, uint64](\"k\")\nvar m = GlobalMap[bool, bool](\"k\")\nvar n = Box[bool](\"k\")\n"},
		{"E_SCHEMA", "Box[bool]", box + "var a = BoxMap[uint8, bool](\"k\")\nvar b = Box[bool](\"kk\")\n"},
		{"E_SCHEMA", "BoxMap[", box + "var b = Box[bool](\"kk\")\nvar a = BoxMap[uint8, bool](\"k\")\n"},
		{"E_SCHEMA", "Global[", maps2 + "var a = GlobalMap[bytes, bool](\"k\")\nvar b = Global[bytes](\"k\\x00\\x01k\")\n"},
		{"E_SCHEMA", "Local[", maps2 + "var a = LocalMap[[]uint16, bool](\"\")\nvar b = Local[bytes](\"longer\")\n"},
		{"E_ABI", "[1000]", box + "var m = Box[[1000]Row](\"m\")\ntype Row struct { A [40]byte }\n"},
		{"E_ABI", "[5000]", box + "var m = Box[[2][5000]byte](\"m\")\n"},
	} {
		src := tc.src
		if strings.HasSuffix(src, ")") {
			src += "\n"
		}
		want(t, tc.id, tc.at, src+route+tail, 0)
	}
	for _, src := range []string{
		maps2 + "var m = GlobalMap[uint64, uint64](" + key(56),
		maps2 + "var m = GlobalMap[uint64, [119]byte](" + key(1),
		maps2 + "var m = GlobalMap[uint64, uint64](\"\")\n",
		box + "var m = BoxMap[bytes, uint64](" + key(62),
		box + "var m = Box[[1024]Row](\"m\")\ntype Row struct { A address }\n",
		// Neither can be an entry of the other.
		box + "var a = BoxMap[uint8, bool](\"k\")\nvar c = Box[bool](\"kkk\")\n",
		maps2 + "var a = GlobalMap[bytes, bool](\"k\")\nvar b = Global[bytes](\"k\\x00\\x02k\")\n",
		// A declaration of the source keeps these names.
		head + "type Box struct { N uint64 }\nfunc globalMap(LocalMap uint64) uint64 { return Box{N: LocalMap}.N }\n",
	} {
		mustBuild(t, src+"\n"+route+tail)
	}
}

func TestKeyedInterface(t *testing.T) {
	src := maps2 + "type K struct { A uint8; B bool }\n// Votes by proposal.\nvar votes = GlobalMap[uint64, uint64](\"v:\")\nvar vast = GlobalMap[uint64, K](\"v\")\n" +
		"var marks = LocalMap[K, address](\"m\")\nvar raws = LocalMap[string, bytes](\"r\")\n// The settings.\nvar conf = Box[K](\"c\")\nvar rows = Box[[300]K](\"\\xff\")\n" +
		"//tealgo:method\nfunc F(k K) { votes.Set(1, 2)\nmarks.Delete(txn.Sender, k)\nconf.Part().A = 1%s }\n" + tail
	for raw, partial := range map[string]string{"": `[]`, "\nGPut(\"v:other\", 1)": `["global"]`, "\nLPut(txn.Sender, Itob(1), 1)": `["local"]`} {
		a := mustBuild(t, strings.Replace(src, "%s", raw, 1))
		state := member(t, a.Files[arc56File], "state")
		sameJSON(t, member(t, state, "maps"), `{"global":{"votes":{"desc":"Votes by proposal.","keyType":"uint64","prefix":"djo=","valueType":"AVMUint64"},"vast":{"keyType":"uint64","prefix":"dg==","valueType":"K"}},
			"local":{"marks":{"keyType":"K","prefix":"bQ==","valueType":"address"},"raws":{"keyType":"string","prefix":"cg==","valueType":"AVMBytes"}},"box":{}}`)
		sameJSON(t, member(t, state, "keys"), `{"global":{},"local":{},"box":{"conf":{"desc":"The settings.","key":"Yw==","keyType":"AVMString","valueType":"K"},"rows":{"key":"/w==","keyType":"AVMBytes","valueType":"(uint8,bool)[300]"}}}`)
		manifest := string(a.Files["manifest.json"])
		if !strings.Contains(manifest, `"partial":`+partial) || strings.Contains(manifest, "overlapping") ||
			!strings.Contains(manifest, `{"keyHex":"63","name":"conf","scope":"box","type":"K"}`) {
			t.Errorf("%s", manifest)
		}
	}
}

// One name serves several operations on the same entry, but not when its key
// may have changed or when the first use is only on another path.
func TestNameSharing(t *testing.T) {
	for body, names := range map[string]int{
		"g.Set(x, g.GetOr(x, 0) + 1)\n_ = g.Exists(x)":                   1,
		"g.Set(global.Round, 1)\ng.Delete(global.Round)":                 1,
		"if on { g.Set(x, 1) } else { g.Delete(x) }":                     2,
		"g.Set(x, 1)\nif on { g.Delete(x) }\ng.Set(x, 2)":                1,
		"g.Set(x, 1)\nx = x + 1\ng.Set(x, 1)":                            2,
		"g.Set(x, 1)\nif on { x = 5 }\ng.Set(x, 1)":                      2,
		"g.Set(x, 1)\nfor i := range 3 { g.Set(x, 1)\nx = x + i }":       2,
		"if on && g.Exists(x) { g.Set(x, 1) }":                           2,
		"if on && x > 1 { g.Set(x, 1) }\ng.Set(x, 2)":                    2,
		"g.Set(x, 1)\nh.Set(x, 1)":                                       2,
		"g.Set(1, 1)\n_ = small.Exists(1)":                               2,
		"g.Set(x + 1, 1)\ng.Set(x + 1, 2)":                               2,
		"g.Set(x, 1)\nfor i := range 3 { g.Set(i, 1)\n_ = g.Exists(i) }": 2,
	} {
		// The plain form keeps each step that the source asks for.
		a, err := BuildWith("contract.go", []byte(keyedBody("//tealgo:method", body)), Options{Plain: true})
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(a.Files["approval.teal"]), "\nconcat\n"); n != names {
			t.Errorf("%d names instead of %d:\n%s", n, names, body)
		}
	}
}
