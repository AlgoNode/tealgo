//go:build goavm_m0

package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	tx "github.com/algorand/go-algorand/data/transactions"
)

// alphabet64 is table 1 or 2 of RFC 4648.
func alphabet64(standard bool) string {
	letters := "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	letters += strings.ToLower(letters) + "0123456789"
	if standard {
		return letters + "+/"
	}
	return letters + "-_"
}

func encode64(standard, padded bool, data []byte) string {
	out, all := "", alphabet64(standard)
	for i := 0; i < len(data); i += 3 {
		n, part := 0, data[i:min(i+3, len(data))]
		for j := range 3 {
			if n <<= 8; j < len(part) {
				n |= int(part[j])
			}
		}
		for j := range 4 {
			if j <= len(part) {
				out += string(all[n>>(18-6*j)&63])
			} else if padded {
				out += "="
			}
		}
	}
	return out
}

// decode64 is what the specification says about Base64Decode.
func decode64(standard bool, text string) ([]byte, bool) {
	text = strings.NewReplacer("\r", "", "\n", "").Replace(text)
	bare := strings.TrimRight(text, "=")
	var out []byte
	n := 0
	for i := range len(bare) {
		at := strings.IndexByte(alphabet64(standard), bare[i])
		if at < 0 {
			return nil, false
		}
		if n = n<<6 | at; i%4 > 0 {
			shift := 6 - 2*(i%4)
			out, n = append(out, byte(n>>shift)), n&(1<<shift-1)
		}
	}
	// Only the one text of these bytes counts, with all padding or none.
	return out, text == encode64(standard, true, out) || text == encode64(standard, false, out)
}

// scanner follows the specification of the JSON functions.
type scanner struct {
	text  []byte
	at    int
	depth int // open objects and lists, the outer object included
	bad   bool
}

// deepest is the number of levels that the specification allows inside the
// outer object.
const deepest = 1022

func (r *scanner) peek() byte {
	for r.at < len(r.text) && strings.IndexByte(" \t\r\n", r.text[r.at]) >= 0 {
		r.at++
	}
	if r.at == len(r.text) {
		return 0
	}
	return r.text[r.at]
}

func (r *scanner) take(c byte) bool {
	if r.bad || r.peek() != c || r.at == len(r.text) {
		return false
	}
	r.at++
	return true
}

var loose = regexp.MustCompile(`^([+-]|[+-]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?)$`)

// plainNumber accepts what fits a 64-bit float, however it is written.
func plainNumber(raw string) bool {
	_, e := strconv.ParseFloat(raw, 64)
	return loose.MatchString(raw) && (len(raw) == 1 || e == nil)
}

// value passes one value and returns its bytes. Inside a string only the
// letter after a backslash is checked.
func (r *scanner) value(entry func(key, value []byte)) []byte {
	c := r.peek()
	from := r.at
	switch {
	case r.bad || r.at == len(r.text):
		r.bad = true
	case c == '"':
		for r.at++; ; r.at++ {
			if r.at >= len(r.text) {
				r.bad = true
				return nil
			}
			if r.text[r.at] == '"' {
				r.at++
				break
			}
			if r.text[r.at] != '\\' {
				continue
			}
			if r.at++; r.at >= len(r.text) || strings.IndexByte(`"\/'bfnrtu`, r.text[r.at]) < 0 {
				r.bad = true
				return nil
			}
			if r.text[r.at] == 'u' {
				if r.at += 4; r.at >= len(r.text) || bytes.IndexByte(r.text[r.at-3:r.at+1], '"') >= 0 {
					r.bad = true
					return nil
				}
			}
		}
	case c == '{' || c == '[':
		r.at++
		r.depth++
		defer func() { r.depth-- }()
		if r.depth > deepest+1 {
			r.bad = true
			return nil
		}
		if r.take(c + 2) {
			break
		}
		for {
			key := []byte(nil)
			if c == '{' {
				if key = r.value(nil); !r.take(':') {
					r.bad = true
				}
			}
			v := r.value(nil)
			if entry != nil && !r.bad {
				entry(key, v)
			}
			if r.take(c + 2) {
				break
			}
			if !r.take(',') {
				r.bad = true
				return nil
			}
		}
	case c == 't' || c == 'f' || c == 'n':
		word := map[byte]string{'t': "true", 'f': "false", 'n': "null"}[c]
		if r.bad = !bytes.HasPrefix(r.text[r.at:], []byte(word)); !r.bad {
			r.at += len(word)
		}
	default:
		for r.at < len(r.text) && strings.IndexByte("0123456789+-.eE", r.text[r.at]) >= 0 {
			r.at++
		}
		r.bad = !plainNumber(string(r.text[from:r.at]))
	}
	if r.bad {
		return nil
	}
	return r.text[from:r.at]
}

// unescape gives the bytes of a string, or false if it breaks the strict rules.
func unescape(raw []byte) (string, bool) {
	if len(raw) < 2 || raw[0] != '"' {
		return "", false
	}
	raw = raw[1 : len(raw)-1]
	var out []rune
	unit := func() (rune, bool) {
		n, e := strconv.ParseUint(string(raw[min(2, len(raw)):min(6, len(raw))]), 16, 16)
		ok := e == nil && len(raw) >= 6 && raw[0] == '\\' && raw[1] == 'u'
		return rune(n), ok
	}
	for len(raw) > 0 {
		if raw[0] < 0x20 {
			return "", false
		}
		if raw[0] != '\\' {
			c, n := utf8.DecodeRune(raw) // an invalid byte alone is U+FFFD
			out, raw = append(out, c), raw[n:]
			continue
		}
		if raw[1] == '\'' {
			return "", false
		}
		if raw[1] != 'u' {
			out, raw = append(out, rune("\"\\/\b\f\n\r\t"[strings.IndexByte(`"\/bfnrt`, raw[1])])), raw[2:]
			continue
		}
		c, ok := unit()
		if !ok {
			return "", false
		}
		raw = raw[6:]
		if low, ok := unit(); c>>10 == 0xd800>>10 && ok && low>>10 == 0xdc00>>10 {
			c, raw = 0x10000+(c-0xd800)<<10+(low-0xdc00), raw[6:]
		} else if c>>11 == 0xd800>>11 {
			c = utf8.RuneError
		}
		out = append(out, c)
	}
	return string(out), true
}

// keyName is what the node makes of a key: bytes stay, a \u without four hex
// digits and every escaped surrogate give U+FFFD, also a proper pair of them.
func keyName(raw []byte) (string, bool) {
	if len(raw) < 2 || raw[0] != '"' {
		return "", false
	}
	out := ""
	for raw = raw[1 : len(raw)-1]; len(raw) > 0; {
		if raw[0] != '\\' {
			out, raw = out+string(raw[:1]), raw[1:]
			continue
		}
		if raw[1] != 'u' {
			out, raw = out+string("\"\\/'\b\f\n\r\t"[strings.IndexByte(`"\/'bfnrt`, raw[1])]), raw[2:]
			continue
		}
		n, e := strconv.ParseUint(string(raw[2:6]), 16, 16)
		if raw = raw[6:]; e != nil {
			n = utf8.RuneError
		} else if n>>11 == 0xd800>>11 {
			if n = utf8.RuneError; bytes.HasPrefix(raw, []byte(`\u`)) {
				raw = raw[6:]
			}
		}
		out += string(rune(n))
	}
	return out, true
}

// readJSON returns the logged result of one of the three reads, or nothing.
func readJSON(t *testing.T, kind string, text []byte, key string) string {
	r, found, seen := &scanner{text: text}, []byte(nil), map[string]bool{}
	if r.peek() != '{' {
		return ""
	}
	r.value(func(k, v []byte) {
		name, ok := keyName(k)
		if r.bad = r.bad || !ok || seen[name]; name == key {
			found = v
		}
		seen[name] = true
	})
	if r.bad || !seen[key] {
		return ""
	}
	switch kind {
	case "text":
		if s, ok := unescape(found); ok {
			return ret(t, "string", s)
		}
	case "number":
		if n, e := strconv.ParseUint(string(found), 10, 64); e == nil && strconv.FormatUint(n, 10) == string(found) {
			return ret(t, "uint64", n)
		}
	case "object":
		if found[0] == '{' && json.Valid(found) {
			return ret(t, "string", string(found))
		}
	}
	return ""
}

func codecCases(t *testing.T) (list []proof) {
	r := rand.New(rand.NewSource(78))
	decode := func(standard bool, text string) {
		p := proof{sig: "decode(bool,byte[])byte[]", args: [][]byte{encode(t, "bool", standard), blob([]byte(text))}, site: "Base64Decode(URLEncoding, data)"}
		if standard {
			p.site = "Base64Decode(StdEncoding, data)"
		}
		if out, ok := decode64(standard, text); ok {
			p.want = ret(t, "string", string(out))
		}
		list = append(list, p)
	}
	good := func(standard bool, text string, want []byte) {
		if got, ok := decode64(standard, text); !ok || !bytes.Equal(got, want) {
			t.Fatalf("the model decodes %q to %q", text, got)
		}
		decode(standard, text)
	}
	for _, standard := range []bool{false, true} {
		// RFC 4648, section 10.
		for _, v := range [][2]string{{"", ""}, {"Zg==", "f"}, {"Zm8=", "fo"}, {"Zm9v", "foo"}, {"Zm9vYg==", "foob"}, {"Zm9vYmE=", "fooba"}, {"Zm9vYmFy", "foobar"}} {
			good(standard, v[0], []byte(v[1]))
			good(standard, strings.TrimRight(v[0], "="), []byte(v[1]))
		}
		for _, text := range []string{"=", "==", "Z", "Z===", "Zg=", "Zm8==", "Zm9v=", "Zm9v====", "Zh==", "Zh", "Zm9", "Zm8=Zm8=", "Zg==Zg==", "Zm9v Zm9v", " Zm9v", "Zm9v\t",
			"Z\ng==", "Zg\r\n==", "Zg=\n=", "Zg==\n", "\n", "\r\n\r\n", "Zm\n9v\r\n", "Zm9v\x00", "Zm9vé", "+/+/", "-_-_", "+/-_", "Zm9v\\n"} {
			decode(standard, text)
		}
		for i := range 60 {
			data := make([]byte, r.Intn(40)*(1+i/50*23))
			r.Read(data)
			for _, padded := range []bool{true, false} {
				text := encode64(standard, padded, data)
				good(standard, text, data)
				b := []byte(text)
				if len(b) > 0 {
					any := alphabet64(true) + "-_=\n\r ="
					b[r.Intn(len(b))] = any[r.Intn(len(any))]
					decode(standard, string(b))
				}
			}
		}
	}

	read := func(kind string, text []byte, key string) proof {
		p := proof{args: [][]byte{blob(text), blob([]byte(key))}, want: readJSON(t, kind, text, key)}
		switch kind {
		case "text":
			p.sig, p.site = "text(byte[],byte[])string", "JSONString(source, key)"
		case "number":
			p.sig, p.site = "number(byte[],byte[])uint64", "JSONUint64(source, key)"
		case "object":
			p.sig, p.site = "object(byte[],byte[])byte[]", "JSONObject(source, key)"
		}
		return p
	}
	// Every statement of the specification. The three answers are in the order
	// string, number and object, "-" for a trap.
	kinds := []string{"text", "number", "object"}
	for _, c := range [][4]string{
		{`{"k":"v"}`, "v", "-", "-"}, {`{"k":7}`, "-", "7", "-"}, {`{"k":{"a":1}}`, "-", "-", `{"a":1}`}, {`{"k":[1]}`, "-", "-", "-"}, {`{"k":""}`, "", "-", "-"},
		{`{"k":null}`, "-", "-", "-"}, {`{"k":true}`, "-", "-", "-"}, {`{"k":false}`, "-", "-", "-"}, {`{"k":{}}`, "-", "-", "{}"}, {`{"k":"7"}`, "7", "-", "-"},
		// The text.
		{` { "k" : 7 } `, "-", "7", "-"}, {"\t{\r\n\"k\":7}", "-", "7", "-"}, {"{\"k\"\f:7}", "-", "-", "-"}, {"\ufeff{\"k\":7}", "-", "-", "-"},
		{``, "-", "-", "-"}, {`null`, "-", "-", "-"}, {`[{"k":7}]`, "-", "-", "-"}, {`"k"`, "-", "-", "-"}, {`{}`, "-", "-", "-"}, {`{"K":7}`, "-", "-", "-"},
		{`{"k":7`, "-", "-", "-"}, {`{"k":7,}`, "-", "-", "-"}, {`{,"k":7}`, "-", "-", "-"}, {`{"k":7,,"a":1}`, "-", "-", "-"}, {`{"k":7;"a":1}`, "-", "-", "-"},
		{`{k:7}`, "-", "-", "-"}, {`{'k':7}`, "-", "-", "-"}, {`{"k":/**/7}`, "-", "-", "-"}, {`{"a":0x1,"k":7}`, "-", "-", "-"}, {`{"a":NaN,"k":7}`, "-", "-", "-"},
		{`{1:1,"k":7}`, "-", "-", "-"}, {`{"a":"\x","k":7}`, "-", "-", "-"},
		// What follows the object does not matter.
		{`{"k":7}{"k":8}`, "-", "7", "-"}, {`{"k":7}}`, "-", "7", "-"}, {`{"k":7} text`, "-", "7", "-"},
		// Repeated keys.
		{`{"k":7,"k":7}`, "-", "-", "-"}, {`{"a":1,"a":2,"k":7}`, "-", "-", "-"}, {`{"k":7,"\u006b":8}`, "-", "-", "-"}, {`{"\u006b":7}`, "-", "7", "-"},
		{`{"k":{"a":1,"a":2}}`, "-", "-", `{"a":1,"a":2}`}, {`{"a":{"b":1,"b":2},"k":7}`, "-", "7", "-"},
		// Numbers.
		{`{"k":0}`, "-", "0", "-"}, {`{"k":18446744073709551615}`, "-", "18446744073709551615", "-"}, {`{"k":18446744073709551616}`, "-", "-", "-"},
		{`{"k":-1}`, "-", "-", "-"}, {`{"k":-0}`, "-", "-", "-"}, {`{"k":1.0}`, "-", "-", "-"}, {`{"k":1e2}`, "-", "-", "-"}, {`{"k":07}`, "-", "-", "-"}, {`{"k":+7}`, "-", "-", "-"},
		{`{"a":07,"b":+7,"c":.5,"d":5.,"k":7}`, "-", "7", "-"}, {`{"a":99999999999999999999999,"k":7}`, "-", "7", "-"}, {`{"a":1.2.3,"k":7}`, "-", "-", "-"}, {`{"a":1e,"k":7}`, "-", "-", "-"},
		// Strings.
		{`{"k":"\"\\\/\b\f\n\r\t"}`, "\"\\/\b\f\n\r\t", "-", "-"}, {`{"k":"za\u017c\u00f3\u0142\u0107"}`, "zażółć", "-", "-"}, {`{"k":"\u0000"}`, "\x00", "-", "-"},
		{`{"k":"\ud801\udc37"}`, "𐐷", "-", "-"}, {`{"k":"\ud800n"}`, "\ufffdn", "-", "-"}, {`{"k":"\udc37\ud801"}`, "\ufffd\ufffd", "-", "-"},
		{"{\"k\":\"a\xffb\xe2\x82\"}", "a\ufffdb\ufffd\ufffd", "-", "-"}, {"{\"k\":\"a\nb\"}", "-", "-", "-"}, {`{"k":"\u00zz"}`, "-", "-", "-"},
		{"{\"a\":\"\n\\u00zz\",\"k\":7}", "-", "7", "-"}, {`{"k":"\u00`, "-", "-", "-"}, {`{"k":"\'"}`, "-", "-", "-"}, {`{"a":"\'","k":7}`, "-", "7", "-"},
		{`{"a":"\u12","k":7}`, "-", "-", "-"}, {`{"a":"\ud800\u12","k":7}`, "-", "-", "-"}, {`{"a":1e999,"k":7}`, "-", "-", "-"}, {`{"a":-,"k":7}`, "-", "7", "-"},
		// Objects come back as they are, but must be strict JSON.
		{`{"k": {"a" : [1 , "\u0061"] } }`, "-", "-", `{"a" : [1 , "\u0061"] }`}, {`{"k":{"a":07}}`, "-", "-", "-"}, {`{"k":{1:2}}`, "-", "-", "-"},
	} {
		for i, kind := range kinds {
			p := read(kind, []byte(c[0]), "k")
			want := ""
			if c[i+1] != "-" {
				if want = ret(t, "string", c[i+1]); i == 1 {
					n, e := strconv.ParseUint(c[2], 10, 64)
					check(t, e)
					want = ret(t, "uint64", n)
				}
			}
			if p.want != want {
				t.Fatalf("the model reads the %s of %q as %q, want %q", kind, c[0], p.want, want)
			}
			list = append(list, p)
		}
	}
	// Keys. The node does not combine two surrogates here, unlike in a value.
	for _, c := range []struct{ text, key, want string }{
		{`{"":7}`, "", "7"}, {`{"𐐷":7}`, "𐐷", "7"}, {`{"\ud801\udc37":7}`, "𐐷", ""}, {`{"\ud801\udc37":7}`, "\ufffd", "7"}, {`{"\ud801\udc37":7,"\ufffd":8}`, "k", ""},
		{`{"\ud800n":7}`, "\ufffdn", "7"}, {`{"\uzzzz":7}`, "\ufffd", "7"}, {"{\"a\nb\":7}", "a\nb", "7"}, {"{\"\xff\":7}", "\xff", "7"}, {"{\"\xff\":7}", "\ufffd", ""},
		{`{"a\/\'":7}`, "a/'", "7"}, {`{"a.b":7}`, "a.b", "7"}, {`{"a":{"b":7}}`, "a.b", ""}, {`{"a":7}`, "A", ""}, {`{"a":7}`, "a ", ""},
	} {
		p, want := read("number", []byte(c.text), c.key), ""
		if c.want != "" {
			want = ret(t, "uint64", uint64(c.want[0]-'0'))
		}
		if p.want != want {
			t.Fatalf("the model reads %q of %q as %q, want %q", c.key, c.text, p.want, want)
		}
		list = append(list, p)
	}
	list = append(list, read("text", []byte(`{"k":"`+strings.Repeat("\xff", 338)+`"}`), "k"))
	// Objects written from known values, then damaged.
	runes := []rune("ab\"\\/\b\n\t\x00\x1f {}[]:,é漢𐐷\u2028")
	word := func() string {
		s := make([]rune, r.Intn(6))
		for i := range s {
			s[i] = runes[r.Intn(len(runes))]
		}
		return string(s)
	}
	blank := func() string { return []string{"", "", " ", "\n\t", "\r"}[r.Intn(5)] }
	quote := func(s string) string {
		out := `"`
		for _, c := range s {
			short := strings.IndexRune("\"\\\b\n\t", c)
			switch {
			case c == '/' && r.Intn(2) == 0:
				out += `\/`
			case short >= 0 && r.Intn(2) == 0:
				out += `\` + string(`"\bnt`[short])
			case c < 0x20 || short >= 0 || c < 0x10000 && r.Intn(4) == 0:
				out += fmt.Sprintf([]string{`\u%04x`, `\u%04X`}[r.Intn(2)], c)
			case c >= 0x10000 && r.Intn(2) == 0:
				out += fmt.Sprintf(`\u%04x\u%04x`, 0xd800+(c-0x10000)>>10, 0xdc00+(c-0x10000)&0x3ff)
			default:
				out += string(c)
			}
		}
		return out + `"`
	}
	var write func(depth int) (text string, want [3]string)
	write = func(depth int) (text string, want [3]string) {
		switch k := r.Intn(8); {
		case k < 3:
			s := word()
			return quote(s), [3]string{ret(t, "string", s)}
		case k < 5:
			n := r.Uint64() >> r.Intn(64)
			return strconv.FormatUint(n, 10), [3]string{1: ret(t, "uint64", n)}
		case k == 5 && depth < 3, k == 6 && depth < 3:
			var parts []string
			for range r.Intn(3) {
				v, _ := write(depth + 1)
				if k == 5 {
					v = quote(word()) + blank() + ":" + blank() + v
				}
				parts = append(parts, blank()+v+blank())
			}
			if k == 6 {
				return "[" + strings.Join(parts, ",") + "]", want
			}
			text = "{" + strings.Join(parts, ",") + "}"
			return text, [3]string{2: ret(t, "string", text)}
		}
		return []string{"true", "false", "null", "-3", "1.5", "2E9"}[r.Intn(6)], want
	}
	for range 250 {
		var keys, parts []string
		wants := map[string][3]string{}
		for range 1 + r.Intn(5) {
			key := word()
			if slices.Contains(keys, key) {
				continue
			}
			v, want := write(0)
			keys, wants[key] = append(keys, key), want
			name := quote(key)
			for strings.Contains(name, `\ud801\udc37`) { // see the specification
				name = quote(key)
			}
			parts = append(parts, blank()+name+blank()+":"+blank()+v+blank())
		}
		text := []byte(blank() + "{" + strings.Join(parts, ",") + "}" + blank())
		if !json.Valid(text) {
			t.Fatalf("not JSON: %q", text)
		}
		for _, key := range keys {
			i := r.Intn(3)
			for j, w := range wants[key] {
				if w != "" && r.Intn(4) > 0 {
					i = j
				}
			}
			p := read(kinds[i], text, key)
			if p.want != wants[key][i] {
				t.Fatalf("the model reads the %s %q of %q as %q, want %q", kinds[i], key, text, p.want, wants[key][i])
			}
			list = append(list, p)
			b := bytes.Clone(text)
			switch at := r.Intn(len(b)); r.Intn(3) {
			case 0:
				b = slices.Delete(b, at, at+1)
			case 1:
				b[at] = " \"\\{}[]:,0-.eu\x01\xff"[r.Intn(16)]
			default:
				b = slices.Insert(b, at, " \"\\{}[]:,0-.eu\x01\xff"[r.Intn(16)])
			}
			list = append(list, read(kinds[i], b, key))
		}
	}
	// Both together.
	claim := func(payload string, want string, site string) {
		list = append(list, proof{sig: "claim(byte[])(string,uint64)", args: [][]byte{blob([]byte(payload))}, want: want, site: site})
	}
	body := func(s string) string { return encode64(false, false, []byte(s)) }
	claim(body(`{"iss":"x","sub":"zażółć","act":{"exp":1798761600}}`), ret(t, "(string,uint64)", []any{"zażółć", uint64(1798761600)}), "")
	claim(body(`{"sub":"a","act":{"exp":"1"}}`), "", `JSONUint64(JSONObject(claims, "act"), "exp")`)
	claim(body(`{"sub":"a","act":1}`), "", `JSONObject(claims, "act")`)
	claim(body(`{"sub":1,"act":{"exp":1}}`), "", `JSONString(claims, "sub")`)
	claim(body(`{"sub":"a"}`)+"!", "", "Base64Decode(URLEncoding, payload)")
	return list
}

func TestM1Codec(t *testing.T) {
	fixture(t, "codec", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		traps := 0
		list := codecCases(t)
		for i, p := range list {
			outcome, site := "approve", ""
			if p.want == "" {
				outcome, site = "trap", p.site
				traps++
			}
			r := w.runAt(w.id, fmt.Sprintf("%d.%s", i, outcome), w.proving(p)...)
			last := &w.records[len(w.records)-1]
			if last.Result.Outcome != outcome {
				t.Errorf("case %d %s %q: %s %s", i, p.site, p.args, last.Result.Outcome, r.FailureMessage)
				continue
			}
			if site != "" {
				if last.Result.Site = c.site(t, failurePC(*last)); last.Result.Site != site {
					t.Errorf("case %d failed at %q, want %q", i, last.Result.Site, site)
				}
			} else if got := logs(r)[0]; got != p.want {
				t.Errorf("case %d %s %q: %q, want %q", i, p.site, p.args, got, p.want)
			}
		}
		for _, action := range []tx.OnCompletion{tx.OptInOC, tx.ClearStateOC} {
			a := w.app(1, "")
			a.OnCompletion = action
			w.ends(c, "approve", "", a)
		}
		if _, still := w.account(w.addrs[1]).AppLocalStates[w.id]; still {
			t.Fatal("not cleared")
		}
		t.Logf("codec: %d cases, %d of them traps", len(list), traps)
	})
}

func TestM1PuyaCodec(t *testing.T) { againstPuya(t, "codec", "Codec", codecCases(t)) }

// The limit of nested levels. The texts are too long for one call, so the
// second one carries their end.
func TestM1Nesting(t *testing.T) {
	lists := func(n int, inner string) string { return strings.Repeat("[", n) + inner + strings.Repeat("]", n) }
	// The first levels are objects. More of them would not fit into a value.
	mixed := func(n int) string { return strings.Repeat(`{"b":`, 100) + lists(n-100, "") + strings.Repeat("}", 100) }
	yes := ret(t, "uint64", uint64(7))
	fixture(t, "nesting", func(w *world, c *compiled) {
		w.ends(c, "approve", "", w.create(0, 0, 0, 0, ""))
		for i, x := range []struct{ kind, text, key, want string }{
			{"number", `{"k":7,"a":` + lists(1022, "0") + `}`, "k", yes},
			{"number", `{"k":7,"a":` + lists(1023, "0") + `}`, "k", ""},
			{"number", `{"k":7,"a":` + lists(1022, "") + `}`, "k", yes},
			{"number", `{"k":7,"a":` + lists(1023, "") + `}`, "k", ""},
			{"number", `{"a":` + lists(1022, "0") + `,"k":7}`, "k", yes},
			{"number", `{"a":` + lists(1023, "0") + `,"k":7}`, "k", ""},
			{"number", `{"k":7,"a":` + mixed(1022) + `}`, "k", yes},
			{"number", `{"k":7,"a":` + mixed(1023) + `}`, "k", ""},
			// Only what is open at the same time counts.
			{"number", `{"k":7,"a":[` + lists(600, "") + `,` + lists(600, "") + `]}`, "k", yes},
			{"number", `{"k":7,"a":"` + strings.Repeat("[", 1500) + `"}`, "k", yes},
			{"number", `{"k":7}` + strings.Repeat("[", 1500), "k", yes},
			// The entry itself.
			{"object", `{"k":{"a":` + lists(1021, "") + `}}`, "k", ret(t, "string", `{"a":`+lists(1021, "")+`}`)},
			{"object", `{"k":{"a":` + lists(1022, "") + `}}`, "k", ""},
			{"object", `{"k":{},"a":` + lists(1023, "") + `}`, "k", ""},
		} {
			if got := readJSON(t, x.kind, []byte(x.text), x.key); got != x.want {
				t.Fatalf("case %d: the model reads %.40x, want %.40x", i, got, x.want)
			}
			if x.want != "" && x.kind == "object" { // the contract returns its size
				x.want = ret(t, "uint64", uint64(len(x.want)-len(ret(t, "string", ""))))
			}
			half := len(x.text) / 2
			p := proof{sig: "number(byte[],byte[])uint64", site: "JSONUint64(first+rest(), key)", args: [][]byte{blob([]byte(x.key)), blob([]byte(x.text[:half]))}, key: []byte(x.text[half:])}
			if x.kind == "object" {
				p.sig, p.site = "object(byte[],byte[])uint64", "JSONObject(first+rest(), key)"
			}
			if x.want == "" {
				w.ends(c, "trap", p.site, w.proving(p)...)
			} else if got := logs(w.ends(c, "approve", "", w.proving(p)...))[0]; got != x.want {
				t.Fatalf("case %d: %.40x, want %.40x", i, got, x.want)
			}
		}
	})
}
