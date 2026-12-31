package compiler

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func sliceBody(body string) string {
	return head + "type Row struct { N uint64; Text string }\nfunc void(n uint64) {}\n//tealgo:method\n" +
		"func Run(x uint64, on bool, who address, data bytes, text string, rows [2]Row, xs []uint64, flags []bool, words []string) {\n" + body + "\n}\n" + tail
}

// Each element that a value can hold adds the same to the bound of Join. A
// fixed array holds 1,024, one more than a slice with its count.
func TestJoinBound(t *testing.T) {
	bound := func(n int) (sum int) {
		var m struct {
			Routes []struct{ Resources struct{ Cost int } }
		}
		src := head + fmt.Sprintf("var texts = Box[[%d]bytes](\"t\")\n//tealgo:method\nfunc Run() bytes { return Join(texts.Must(), \"\") }\n", n) + tail
		if err := json.Unmarshal(mustBuild(t, src).Files["manifest.json"], &m); err != nil {
			t.Fatal(err)
		}
		return m.Routes[0].Resources.Cost
	}
	one := bound(11) - bound(10)
	for _, n := range []int{1022, 1023, 1024} {
		if got := bound(n) - bound(n-1); one < 50 || got != one {
			t.Errorf("element %d adds %d units, element 11 adds %d", n, got, one)
		}
	}
	want(t, "E_ABI", "[1025]bytes", head+"//tealgo:method\nfunc Run(xs [1025]bytes) {}\n"+tail, 0)
}

func TestAcceptedSlices(t *testing.T) {
	for _, body := range []string{
		"data = data[x:] + data[:x] + data[x : x+1] + data[:] + AddressBytes(who)[2:4]",
		"text = text + AsString(\"a\") + text\ntext = AsString(StringBytes(text)[x:])",
		"on = data[x] == 65 && data[0] < data[1]\nx = Narrow[uint64](data[x]) + ByteAt(data, x)",
		"xs = xs[x:]\nxs = [3]uint64{x, x, x}[1:]\nxs = xs[1:3][:1]\ndata = [4]byte{1, 2, 3, 4}[x:]\nLog(Encode([2][2]uint8{[2]uint8{1, 2}, [2]uint8{3, 4}}[:1]))",
		"text = Join(words, text)\ntext = Join([2]string{text, rows[0].Text}, AsString(\", \"))\ndata = Join([]bytes{data}, \"\")",
		"on = HasPrefix(data, \"a\") && avm.HasSuffix(text, text) || Contains(data, data[:1])",
		"Contains := x\n_ = Contains",
		"Log(Group(0).ApplicationArgs[0][x:4][0:1])",
	} {
		mustBuild(t, sliceBody(body))
	}
	// A declaration of a package wins over the name of a built-in.
	const own = "func Join(n uint64) uint64 { return n }\nfunc Contains() {}\n"
	const use = "uint64 {\nContains()\nreturn Join(1)\n}\n"
	if _, err := BuildWith("c.go", []byte(app+"import \"example.com/m/a\"\n//tealgo:method\nfunc Run() uint64 { return a.Both() }\n"+tail),
		Options{Module: module("a/a.go", lib+"a\n"+own+"func Both() "+use)}); err != nil {
		t.Error(err)
	}
	// They have no effect, so readonly, clear and signature programs may use them.
	mustBuild(t, head+"//tealgo:readonly\nfunc Run(b bytes) bytes { return Join([]bytes{b[1:]}, b) }\n//tealgo:clear\nfunc Clear() bool { return Contains(txn.ApplicationArgs[0], \"x\") }\n")
	mustBuild(t, "//tealgo:lsig\npackage p\n//tealgo:sign pay allow=rekey,close,fee\nfunc Run(b bytes) bool { return HasPrefix(b, \"ab\") && b[1:2] == \"b\" }\n")
}

func TestRejectSlices(t *testing.T) {
	for _, tc := range []struct{ id, at, body string }{
		{"E_SYNTAX", "data[0:1:2]", "_ = data[0:1:2]"},
		{"E_SYNTAX", "-1", "_ = data[-1:]"},
		{"E_TYPE", "text[1:]", "_ = text[1:]"},
		{"E_TYPE", "text[0]", "_ = text[0]"},
		{"E_TYPE", "x[1:]", "_ = x[1:]"},
		{"E_TYPE", "who[1:]", "_ = who[1:]"},
		{"E_TYPE", "rows[1:]", "_ = rows[1:]"},   // elements of no fixed size
		{"E_TYPE", "words[:1]", "_ = words[:1]"}, // the same
		{"E_TYPE", "flags[:1]", "_ = flags[:1]"}, // eight to a byte
		{"E_TYPE", "on:]", "_ = data[on:]"},
		{"E_TYPE", "data]", "_ = data[:data]"},
		{"E_TYPE", "data]", "_ = data[data]"},
		{"E_TYPE", "data[0] =", "data[0] = 1"},
		{"E_TYPE", "data[0:1] =", "data[0:1] = data"},
		{"E_TYPE", "+ x", "_ = data[0] + x"},
		{"E_TYPE", "+ text", "_ = data + text"},
		{"E_TYPE", "+ data", "_ = text + data"},
		{"E_TYPE", "void(1)", "_ = void(1)[1:]"},
		{"E_TYPE", "Contains(", "_ = Contains(data)"},
		{"E_TYPE", "text)", "_ = Contains(data, text)"},
		{"E_TYPE", "data)", "_ = Contains(text, data)"},
		{"E_TYPE", "x, data)", "_ = HasPrefix(x, data)"},
		{"E_TYPE", "words, text)", "_ = Contains(words, text)"},
		{"E_TYPE", "x)", "_ = HasSuffix(data, x)"},
		{"E_TYPE", "text, text)", "_ = Join(text, text)"},
		{"E_TYPE", "xs, data)", "_ = Join(xs, data)"},
		{"E_TYPE", "data)", "_ = Join(words, data)"},
		{"E_TYPE", "uint64]", "_ = Join[uint64](words, text)"},
		{"E_TYPE", "HasPrefix(", "HasPrefix(data, data)"},
	} {
		src := sliceBody(tc.body)
		want(t, tc.id, tc.at, src, strings.Index(src, "{\n"+tc.body))
	}
}

// Constant bounds take the shortest instruction, never more than Extract.
func TestShortSlices(t *testing.T) {
	code := func(expr string) (string, int) {
		a := mustBuild(t, head+"//tealgo:method\nfunc Run(data bytes) { Log("+expr+") }\n"+tail)
		text := string(a.Files["approval.teal"])
		return regexp.MustCompile(`(?s)extract 2 0\n(.*)log\n`).FindStringSubmatch(text)[1], a.Size["approval"]
	}
	for expr, want := range map[string]string{
		"data[2:7]": "substring 2 7\n", "data[:7]": "substring 0 7\n", "data[5:5]": "substring 5 5\n", "data[255:255]": "substring 255 255\n",
		"data[2:]": "extract 2 0\n", "data[255:]": "extract 255 0\n", "data[0:]": "extract 0 0\n", "data[:]": "", "data[3:Len(data)]": "extract 3 0\n",
		"data[1:256]": "extract 1 255\n", "data[255:510]": "extract 255 255\n", "data[255:511]": "pushint 255\npushint 256\nextract3\n",
		"data[0:256]": "pushint 0\npushint 256\nsubstring3\n", "data[3:2]": "pushint 3\npushint 2\nsubstring3\n",
	} {
		if got, _ := code(expr); got != want {
			t.Errorf("%s: %q, want %q", expr, got, want)
		}
	}
	if got, _ := code("data[3:Len(data[1:])]"); !strings.HasSuffix(got, "substring3\n") {
		t.Error("the length of another value: ", got) // not the end of data
	}
	bounds := []int{0, 1, 2, 254, 255, 256, 257, 510, 511, 4095, 4096}
	for i, from := range bounds {
		for _, to := range bounds[i:] {
			_, slice := code(fmt.Sprintf("data[%d:%d]", from, to))
			_, extract := code(fmt.Sprintf("Extract(data, %d, %d)", from, to-from))
			if slice > extract {
				t.Errorf("[%d:%d] takes %d bytes, Extract %d", from, to, slice, extract)
			}
		}
	}
}

// The bound follows the known length of the longer value. An argument
// can be as long as any other value, 4,096 bytes. A place takes 13 units in the shared routine, up to 14
// where it is copied into its caller, and 15 without the optimizer.
func TestSearchBounds(t *testing.T) {
	for expr, turns := range map[string]int{"Contains(txn.ApplicationArgs[0]+txn.ApplicationArgs[0], txn.ApplicationArgs[1])": 4097, "Contains(txn.ApplicationArgs[0], txn.ApplicationArgs[1])": 4097, "Contains(txn.ApplicationArgs[0][:100], txn.ApplicationArgs[1])": 101, "Contains(txn.ApplicationArgs[0][1:100], \"ab\")": 98} {
		for _, plain := range []bool{false, true} {
			a, err := BuildWith("p.go", []byte(head+"//tealgo:bare call NoOp\nfunc Run() { Assert("+expr+") }\n"+tail), Options{Plain: plain})
			if err != nil {
				t.Fatal(err)
			}
			m := regexp.MustCompile(`"cost":(\d+)`).FindStringSubmatch(string(a.Files["manifest.json"]))
			if m == nil {
				t.Fatal("no proven cost")
			}
			var cost int
			if fmt.Sscan(m[1], &cost); cost < 13*turns || cost > 15*turns+60 {
				t.Error(expr, plain, "cost", cost)
			}
		}
	}
}
