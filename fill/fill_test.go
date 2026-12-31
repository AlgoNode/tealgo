package fill_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/fill"
	"github.com/AlgoNode/tealgo/internal/account"
	_ "github.com/AlgoNode/tealgo/internal/nofallback"
)

const payee = "Y76M3MSY6DKBRHBL7C3NNDXGS5IIMQVQVUAB6MP4XEMMGVF2QWNPL226CA"

// every has a value of each kind of type. Some are read more than once, and
// constants of the program have the bytes that a value has before it is filled
// in: a build that shares them with it gives a wrong program.
const every = `//tealgo:lsig
package p

type Plan uint16

const nobody = "\x00\x00\x00\x00\x00\x00\x00\x00"

var (
	customer = Later[uint64]("CUSTOMER")
	plan     = Later[Plan]("PLAN")
	small    = Later[byte]("SMALL")
	price    = Later[ufixed64x2]("PRICE")
	most     = Later[uint256]("MOST")
	open     = Later[bool]("OPEN")
	buyer    = Later[address]("BUYER")
	lock     = Later[[32]byte]("LOCK")
	tag      = Later[[3]byte]("TAG")
	unread   = Later[uint32]("UNREAD")
)

//tealgo:sign pay
func Approve(secret bytes, who address) bool {
	Assert(txn.RekeyTo == Zero() && txn.Fee == 0 && txn.CloseRemainderTo == Zero(), "account")
	Assert(open || customer > 5, "open")
	Assert(secret != Itob(customer) && secret != nobody && secret != tag[:], "secret")
	Assert(Narrow[uint256](txn.Amount) <= most && txn.Amount > uint64(plan) + uint64(small), "amount")
	Assert(price != 1.5, "price")
	if txn.Receiver == buyer || who == buyer {
		return txn.FirstValid > customer
	}
	return Hash(sha256, secret) == Encode(lock) && who != Zero()
}
`

type unfilled struct {
	*fill.Unfilled
	files map[string][]byte
	later []struct {
		Name, Type string
		Bytes      int
		At         []int
	}
}

func build(t testing.TB, src string, options compiler.Options) unfilled {
	t.Helper()
	a, err := compiler.BuildWith("p.go", []byte(src), options)
	if err != nil {
		t.Fatal(err)
	}
	u := unfilled{files: a.Files}
	if err := json.Unmarshal(a.Files["manifest.json"], &u); err != nil {
		t.Fatal(err)
	}
	if u.Unfilled, err = fill.Open(a.Files["manifest.json"], a.Files["program.unfilled"]); err != nil {
		t.Fatal(err)
	}
	return u
}

func (u *unfilled) UnmarshalJSON(data []byte) error {
	var m struct {
		Later json.RawMessage
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}
	return json.Unmarshal(m.Later, &u.later)
}

// random returns bytes for a type and the text of them.
func random(r *rand.Rand, of string, size int) ([]byte, string) {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(r.Uint32())
	}
	if r.IntN(8) == 0 {
		clear(data)
	}
	n := new(big.Int).SetBytes(data)
	switch {
	case of == "bool":
		data[0] &= 1
		return data, fmt.Sprint(data[0] == 1)
	case of == "address":
		return data, account.Text([32]byte(data))
	case strings.HasSuffix(of, "]byte"):
		return data, "0x" + hex.EncodeToString(data)
	case of == "ufixed64x2":
		whole, part := new(big.Int).DivMod(n, big.NewInt(100), new(big.Int))
		return data, fmt.Sprintf("%d.%02d", whole, part)
	}
	return data, n.String()
}

// A filled program is the one that the listing gives with the bytes of the
// values in it. The assembler knows nothing of places.
func TestFill(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for _, options := range []compiler.Options{{AVM: 13}, {AVM: 14}, {AVM: 13, Plain: true}, {AVM: 14, Plain: true}} {
		u := build(t, every, options)
		moved := map[bool]int{}
		for range 60 {
			values, listing := map[string]string{}, string(u.files["program.teal"])
			for _, v := range u.later {
				data, text := random(r, v.Type, v.Bytes)
				values[v.Name] = text
				listing = regexp.MustCompile(`\bTMPL_`+v.Name+`\b`).ReplaceAllString(listing, "0x"+hex.EncodeToString(data))
			}
			f, err := u.Fill(values)
			if err != nil {
				t.Fatal(err)
			}
			salt := f.Program[len(f.Program)-1]
			moved[salt > 0]++
			at := strings.LastIndex(listing, "intcblock 0")
			listing = strings.Replace(listing[:at], "\n", "\n#pragma autosalt false\n", 1) + fmt.Sprintf("intcblock %d\n", salt)
			want, _, err := compiler.Assemble("p.teal", []byte(listing))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(f.Program, want) {
				t.Fatalf("AVM %d, plain %v, %v:\n%x\n%x", options.AVM, options.Plain, values, f.Program, want)
			}
			if of := account.Of(f.Program); f.Address != account.Text(of) || !account.Keyless(of) || f.Program[0] != byte(options.AVM) {
				t.Fatalf("%s %x", f.Address, f.Program)
			}
			for lower := range salt {
				f.Program[len(f.Program)-1] = lower
				if account.Keyless(account.Of(f.Program)) {
					t.Fatalf("salt %d, but %d does", salt, lower)
				}
			}
			f.Program[len(f.Program)-1] = salt
			if (f.Salted != nil) != (options.AVM == 14) {
				t.Fatal(f.Salted)
			} else if f.Salted != nil {
				if of, salt, err := account.Salted(f.Program); err != nil || *f.Salted != (fill.Salted{Address: account.Text(of), Salt: salt}) {
					t.Fatal(f.Salted, err)
				}
			}
			if got, err := u.Values(f.Program); err != nil || !maps.Equal(got, values) {
				t.Fatalf("%v\n%v %v", got, values, err)
			}
		}
		if moved[true] < 15 || moved[false] < 15 {
			t.Error("salts", moved)
		}
	}
}

// Each value changes the address, also one that no instruction reads.
func TestAddress(t *testing.T) {
	u := build(t, every, compiler.Options{AVM: 13})
	values := map[string]string{"CUSTOMER": "7", "PLAN": "1", "SMALL": "2", "PRICE": "0.50", "MOST": "9", "OPEN": "true", "BUYER": payee,
		"LOCK": "0x" + strings.Repeat("ab", 32), "TAG": `"abc"`, "UNREAD": "4"}
	seen := map[string]string{}
	add := func(what string) {
		f, err := u.Fill(values)
		if err != nil {
			t.Fatal(err)
		}
		if other, ok := seen[f.Address]; ok {
			t.Errorf("%s has the address of %s", what, other)
		}
		seen[f.Address] = what
	}
	add("the first")
	for name, other := range map[string]string{"CUSTOMER": "8", "PLAN": "0", "SMALL": "3", "PRICE": "0.51", "MOST": "8", "OPEN": "false",
		"BUYER": account.Text([32]byte{}), "LOCK": "0x" + strings.Repeat("ac", 32), "TAG": `"abd"`, "UNREAD": "5"} {
		old := values[name]
		values[name] = other
		add(name)
		values[name] = old
	}
}

// The texts of values are those of templates: what a build takes, Fill takes,
// and both write the same back.
func TestFillAsBuild(t *testing.T) {
	texts := []string{"", "0", "1", "00", "01", "007", "4_711", "4__711", "_1", "1_", "0x", "0x1f", "0X1F", "0x_1", "0x1_f", "0b101", "0b2", "0o17", "0o8", "0B1", "0O7", "0_1", "0x00ff",
		"255", "256", "65535", "65536", "18446744073709551615", "18446744073709551616", "-1", "+1", " 1", "1 ", "1e3", "1.5", "1.50", "1.500", "0.01", ".5", "1.", "00.5", "0_0.5", "1_0.2_5", "1.2_", "0x1.8p1", "1.0e1",
		"184467440737095516.15", "184467440737095516.16", "true", "false", "True", "'a'", "1//x", "(1)", "nil", "\n1", "1\n", "٣",
		payee, strings.ToLower(payee), payee[:57], payee[:57] + "B", "Z" + payee[1:], payee + "=", `"` + payee + `"`}
	r := rand.New(rand.NewPCG(3, 4))
	for _, of := range []string{"byte", "uint8", "uint16", "uint32", "uint64", "uint128", "uint256", "uint512", "ufixed64x2", "ufixed128x20", "bool", "address"} {
		var size int
		u := build(t, "//tealgo:lsig\npackage p\nvar x = Later["+of+"](\"X\")\n//tealgo:sign pay allow=rekey,close,fee\nfunc A() bool { return true }\n", compiler.Options{AVM: 13})
		size = u.later[0].Bytes
		texts := slices.Clone(texts)
		if of != "ufixed128x20" {
			for range 5 {
				_, text := random(r, of, size)
				texts = append(texts, text)
			}
		}
		taken := 0
		for _, text := range texts {
			a, err := compiler.BuildWith("p.go", []byte("//tealgo:lsig\npackage p\nconst x = Template["+of+"](\"X\")\n//tealgo:sign pay allow=rekey,close,fee\nfunc A() bool { return true }\n"),
				compiler.Options{AVM: 13, Templates: map[string]string{"X": text}})
			f, failed := u.Fill(map[string]string{"X": text})
			if (err == nil) != (failed == nil) {
				t.Errorf("%s %q: a build says %v and Fill says %v", of, text, err, failed)
			}
			if err != nil || failed != nil {
				if failed != nil && text != "" && len(text) > 5 && strings.Contains(failed.Error(), text) {
					t.Errorf("the error shows the value: %v", failed)
				}
				continue
			}
			taken++
			var m struct{ Templates []struct{ Value string } }
			if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
				t.Fatal(err)
			}
			got, err := u.Values(f.Program)
			if err != nil || got["X"] != m.Templates[0].Value {
				t.Errorf("%s %q: a build writes %s and Values %s %v", of, text, m.Templates[0].Value, got["X"], err)
			}
		}
		if taken < 2 && of != "address" || taken == 0 {
			t.Errorf("%s: %d texts taken", of, taken)
		}
	}
}

// Each mistake is an error that names the value.
func TestFillRefuses(t *testing.T) {
	u := build(t, every, compiler.Options{AVM: 13})
	good := map[string]string{"CUSTOMER": "7", "PLAN": "1", "SMALL": "2", "PRICE": "0.50", "MOST": "9", "OPEN": "true", "BUYER": payee,
		"LOCK": "0x" + strings.Repeat("ab", 32), "TAG": "0x616263", "UNREAD": "4"}
	for _, c := range []struct{ name, value, want string }{
		{"CUSTOMER", "", "no value for CUSTOMER"},
		{"OTHER", "1", "no value named OTHER"},
		{"CUSTOMER", "x", "the value of CUSTOMER"},
		{"TAG", "0x61", "the value of TAG: [3]byte takes 0x and 6 hex digits, or a quoted text of 3 bytes"},
		{"TAG", "0x61626364", "TAG"},
		{"TAG", "0x61626", "TAG"},
		{"TAG", "abc", "TAG"},
		{"TAG", `"ab"`, "TAG"},
		{"TAG", "'a'", "TAG"},
		{"LOCK", "0x" + strings.Repeat("ab", 31), "LOCK"},
	} {
		values := maps.Clone(good)
		if values[c.name] = c.value; c.value == "" {
			delete(values, c.name)
		}
		if f, err := u.Fill(values); f != nil || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s=%s: %v", c.name, c.value, err)
		}
	}
	if _, err := u.Fill(nil); err == nil || !strings.Contains(err.Error(), "BUYER, CUSTOMER, LOCK") {
		t.Error(err)
	}
	f, err := u.Fill(good)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fill.Open(u.files["manifest.json"], f.Program); err == nil || !strings.Contains(err.Error(), "it has its values already") {
		t.Error(err)
	}
	other := build(t, strings.Replace(every, "customer > 5", "customer > 6", 1), compiler.Options{AVM: 13})
	if _, err := fill.Open(other.files["manifest.json"], u.files["program.unfilled"]); err == nil || !strings.Contains(err.Error(), "not of one build") {
		t.Error(err)
	}
	if _, err := other.Values(f.Program); err == nil || !strings.Contains(err.Error(), "another program") {
		t.Error(err)
	}
	a, err := compiler.Build("p.go", []byte("//tealgo:lsig\npackage p\n//tealgo:sign pay allow=rekey,close,fee\nfunc A() bool { return true }\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fill.Open(a.Files["manifest.json"], a.Files["program.bin"]); err == nil || !strings.Contains(err.Error(), "no values to fill in") {
		t.Error(err)
	}
	// No other byte of a filled program can change, whatever it is.
	for i := range f.Program {
		for _, bit := range []byte{1, 128} {
			changed := bytes.Clone(f.Program)
			changed[i] ^= bit
			values, err := u.Values(changed)
			if err != nil {
				continue
			}
			if again, err := u.Fill(values); err != nil || !bytes.Equal(again.Program, changed) {
				t.Errorf("byte %d can change", i)
			}
		}
	}
}

// Open takes a damaged manifest or program only if nothing that counts changed.
func FuzzOpen(f *testing.F) {
	u := build(f, every, compiler.Options{AVM: 14})
	manifest, program := u.files["manifest.json"], u.files["program.unfilled"]
	f.Add(manifest, program)
	at := bytes.Index(manifest, []byte(`"later"`))
	for i := at; i < min(at+900, len(manifest)); i += 7 {
		changed := bytes.Clone(manifest)
		changed[i] ^= 1
		f.Add(changed, program)
	}
	f.Add([]byte(`{"later":[{"name":"A","type":"[9999]byte","bytes":-1,"at":[-1]}],"check":"0"}`), []byte{127})
	f.Add([]byte(`null`), []byte{})
	values := map[string]string{"CUSTOMER": "7", "PLAN": "1", "SMALL": "2", "PRICE": "0.50", "MOST": "9", "OPEN": "true", "BUYER": payee,
		"LOCK": "0x" + strings.Repeat("ab", 32), "TAG": "0x616263", "UNREAD": "4"}
	want, err := u.Fill(values)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, manifest, program []byte) {
		p, err := fill.Open(manifest, program)
		if (p == nil) == (err == nil) {
			t.Fatal(p, err)
		}
		if err != nil {
			return
		}
		got, err := p.Fill(values)
		if err != nil || !bytes.Equal(got.Program, want.Program) || got.Address != want.Address {
			t.Fatalf("a damaged manifest gives another program: %v", err)
		}
	})
}

// written makes a manifest with two values and the right digest.
func written(t testing.TB, program []byte, avm, salt int, one string, bytesOne, atOne int, two string, bytesTwo, atTwo int) []byte {
	text := fmt.Sprintf("avm %d salt %d\nA %s %d %d\nB %s %d %d\n", avm, salt, one, bytesOne, atOne, two, bytesTwo, atTwo)
	row := func(name, of string, n, at int) map[string]any {
		return map[string]any{"name": name, "type": of, "bytes": n, "at": []int{at}}
	}
	manifest, err := json.Marshal(map[string]any{"avm": avm, "salt": salt, "later": []any{row("A", one, bytesOne, atOne), row("B", two, bytesTwo, atTwo)},
		"check": fmt.Sprintf("%x", sha256.Sum256(append(bytes.Clone(program), text...)))})
	if err != nil {
		t.Fatal(err)
	}
	return manifest
}

// Such a manifest is refused if a value has no place of its own.
func TestPlaces(t *testing.T) {
	program := append(append([]byte{127}, make([]byte, 20)...), 9, 0, 0x20, 1, 0)
	n := len(program)
	for _, c := range []struct {
		avm, salt, atOne, atTwo, bytesTwo int
		two, want                         string
	}{
		{14, n - 1, 1, 3, 3, "[3]byte", ""},
		{13, n - 1, 18, 1, 3, "[3]byte", ""},
		{14, n - 1, 1, 2, 3, "[3]byte", "the place of B is not empty"},
		{14, n - 1, 3, 1, 3, "[3]byte", "the place of B is not empty"},
		{14, n - 1, 1, 20, 3, "[3]byte", "the place of B is not empty"},
		{14, n - 1, 1, 21, 3, "[3]byte", "the place of B is outside of the program"},
		{14, n - 1, 0, 3, 3, "[3]byte", "the place of A is outside of the program"},
		{14, n - 1, 3, -1, 3, "[3]byte", "the place of B is outside of the program"},
		{14, n - 1, 3, 1 << 62, 3, "[3]byte", "the place of B is outside of the program"},
		{14, n - 1, 1, 3, 4, "[3]byte", "B has a type that this version of package fill does not know"},
		{14, n - 1, 1, 3, 3, "[03]byte", "B has a type"},
		{14, n - 1, 1, 3, 3, "string", "B has a type"},
		{14, n - 2, 1, 3, 3, "[3]byte", "another format"},
		{127, n - 1, 1, 3, 3, "[3]byte", "another format"},
		{269, n - 1, 1, 3, 3, "[3]byte", "another format"}, // 13 as a byte
		{0, n - 1, 1, 3, 3, "[3]byte", "another format"},
	} {
		_, err := fill.Open(written(t, program, c.avm, c.salt, "uint16", 2, c.atOne, c.two, c.bytesTwo, c.atTwo), program)
		if (err == nil) != (c.want == "") || err != nil && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

// A manifest with a right digest can still be wrong, if somebody writes it by
// hand. Whatever it says, only its places and the last byte change.
func FuzzPlaces(f *testing.F) {
	u := build(f, "//tealgo:lsig\npackage p\nvar a = Later[uint16](\"A\")\nvar b = Later[[3]byte](\"B\")\n//tealgo:sign pay allow=rekey,close,fee\nfunc P() bool { return txn.FirstValid > uint64(a) && b[1] > 2 }\n", compiler.Options{AVM: 14})
	program := u.files["program.unfilled"]
	f.Add(program, 14, len(program)-1, "uint16", 2, u.later[0].At[0], "[3]byte", 3, u.later[1].At[0])
	f.Add(program, 14, len(program)-1, "uint16", 2, u.later[0].At[0], "[3]byte", 3, u.later[0].At[0]+1)
	f.Add(program, 14, len(program)-1, "uint16", 2, len(program)-4, "[3]byte", 3, -1)
	f.Add(program, 14, 1<<40, "uint16", -2, 0, "[9999]byte", 9999, 1<<62)
	f.Add([]byte{127, 0, 0, 0, 0, 0, 0x20, 1, 0}, 14, 8, "uint16", 2, 1, "[3]byte", 3, 3)
	f.Fuzz(func(t *testing.T, program []byte, avm, salt int, one string, bytesOne, atOne int, two string, bytesTwo, atTwo int) {
		manifest := written(t, program, avm, salt, one, bytesOne, atOne, two, bytesTwo, atTwo)
		p, err := fill.Open(manifest, program)
		if err != nil {
			return
		}
		r := rand.New(rand.NewPCG(7, 8))
		a, textA := random(r, one, bytesOne)
		b, textB := random(r, two, bytesTwo)
		if strings.HasPrefix(one, "ufixed") || strings.HasPrefix(two, "ufixed") {
			return // random knows the texts of one of them
		}
		got, err := p.Fill(map[string]string{"A": textA, "B": textB})
		if err != nil {
			t.Fatal(err)
		}
		want := bytes.Clone(program)
		want[0] = byte(avm)
		copy(want[atOne:], a)
		copy(want[atTwo:], b)
		want[len(want)-1] = got.Program[len(want)-1]
		if !bytes.Equal(got.Program, want) {
			t.Fatalf("%x\n%x", got.Program, want)
		}
	})
}
