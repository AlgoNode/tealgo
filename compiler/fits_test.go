package compiler

import (
	"bytes"
	"encoding/base32"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

// The hint names the type of a constant whose bytes are a number or an address
// at every use, and what it says to write gives a program that does the same.
func TestVetConstantType(t *testing.T) {
	const (
		coin  = "0x0000000000000005"
		payee = "0xc7fccdb258f0d418bbf50becd5dce86a5a0c4d58d2e0d3b0fcd6e1c4ddcf4d6c"
		sig   = "//tealgo:lsig\npackage s\nCONST\n//tealgo:sign any\nfunc Approve(x bytes) bool {\nAssert(txn.RekeyTo == Zero() && txn.Fee == 0 && txn.CloseRemainderTo == Zero() && txn.AssetCloseTo == Zero(), \"safe\")\nBODY\n}\n"
	)
	source := func(top, body string) []byte {
		return []byte(strings.NewReplacer("CONST", top, "BODY", body).Replace(sig))
	}
	values := map[string]string{"COIN": coin, "PAYEE": payee}
	two := `const coin = Template[bytes]("COIN")` + "\n" + `const payee = Template[bytes]("PAYEE")`
	const (
		usesCoin  = "Itob(uint64(txn.XferAsset)) == coin"
		usesPayee = "AddressBytes(txn.AssetReceiver) == payee"
		number    = `every use of coin takes its bytes as a number, so it can have the type uint64. Repair: write const coin = Template[uint64]("COIN"), and use it without Itob`
		address   = `every use of payee takes its bytes as an address, so it can have the type address. Repair: write const payee = Template[address]("PAYEE"), and use it without AddressBytes or AsAddress`
	)
	for name, c := range map[string]struct {
		top, body string
		want      []string // of the hints, in the order of the source
	}{
		"both":          {two, "return " + usesCoin + " && " + usesPayee, []string{number, address}},
		"other side":    {two, "return coin != (Itob(txn.Amount)) && (payee) == avm.AddressBytes(txn.Receiver)", []string{number, address}},
		"switch":        {two, "switch Itob(txn.Amount) {\ncase coin, \"12345678\":\nreturn true\n}\nswitch AddressBytes(txn.Sender) {\ncase payee:\nreturn true\n}\nreturn false", []string{number, address}},
		"AsAddress":     {two, "return " + usesCoin + " && txn.Receiver == AsAddress(payee) || " + usesPayee, []string{number, address}},
		"group":         {"const (\nn = 5\ncoin = avm.Template[bytes](\"COIN\")\npayee = Template[bytes](\"PAYEE\") // who\n)", "return n < 7 && " + usesCoin + " && " + usesPayee, []string{number, address}},
		"another use":   {two, "return " + usesCoin + " && " + usesPayee + " && Len(coin) == 8 && x != payee", nil},
		"two types":     {`const coin = Template[bytes]("COIN")`, "return " + usesCoin + " || AddressBytes(txn.Sender) == coin", nil},
		"no use":        {two, "return x == \"a\"", nil},
		"hashed":        {two, "return Hash(sha256, payee) == x && " + usesCoin, []string{number}},
		"constant":      {two + "\nconst more = coin + \"x\"", "return " + usesCoin + " && x == more && " + usesPayee, []string{address}},
		"slice":         {two, "return Itob(txn.Amount) == coin[:] && " + usesPayee, []string{address}},
		"field":         {two + "\ntype Row struct{ coin uint64 }", "r := Row{coin: 5}\nreturn r.coin > 2 && " + usesCoin + " && " + usesPayee, []string{address}},
		"own function":  {two + "\nfunc itobs(n uint64) bytes { return Itob(n+1) }", "return itobs(txn.Amount) == coin && " + usesPayee, []string{address}},
		"right already": {`const coin = Template[uint64]("COIN")` + "\n" + `const payee = Template[address]("PAYEE")`, "return uint64(txn.XferAsset) == coin && txn.AssetReceiver == payee", nil},
		"no template": {"const coin = \"\\x00\\x00\\x00\\x00\\x00\\x00\\x01\\x00\"\nconst payee bytes = \"receiver of the escrowed payment\"", "return " + usesCoin + " && " + usesPayee, []string{
			`every use of coin takes its bytes as a number, so it can have the type uint64. Repair: write const coin uint64 = 256, and use it without Itob`,
			`every use of payee takes its bytes as an address, so it can have the type address. Repair: write const payee = Address("OJSWGZLJOZSXEIDPMYQHI2DFEBSXGY3SN53WKZBAOBQXS3LFNZ2DY4HED4"), and use it without AddressBytes or AsAddress`}},
		"other length": {"const coin = \"abc\"\nconst payee = \"abc\"", "return " + usesCoin + " || " + usesPayee, nil},
	} {
		t.Run(name, func(t *testing.T) {
			src := source(c.top, c.body)
			given := maps.Clone(values)
			for name := range given {
				if !strings.Contains(c.top, `"`+name+`"`) {
					delete(given, name)
				}
			}
			if name == "right already" {
				given = map[string]string{"COIN": "5", "PAYEE": known}
			}
			found, err := Vet("s.go", src, Options{Templates: given})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range found {
				if f.ID == "constant-type" {
					got = append(got, f.Reason+". Repair: "+f.Repair)
					if line := strings.Split(string(src), "\n")[f.Line-1]; !f.Hint || !strings.HasPrefix(line[f.Col-1:], strings.Fields(f.Reason)[3]) {
						t.Error("the place is", f, "in", line)
					}
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
	// The address costs the same with the better type, the number less.
	raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(known)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []Options{{}, {AVM: 13}} {
		was, now := o, o
		size := func(o Options, top, body string) []byte {
			a, err := BuildWith("s.go", source(top, body), o)
			if err != nil {
				t.Fatal(err)
			}
			return a.Files["program.bin"]
		}
		was.Templates = map[string]string{"PAYEE": "0x" + fmt.Sprintf("%x", raw[:32])}
		now.Templates = map[string]string{"PAYEE": known}
		a, b := size(was, `const payee = Template[bytes]("PAYEE")`, "return "+usesPayee), size(now, `const payee = Template[address]("PAYEE")`, "return txn.AssetReceiver == payee")
		if !bytes.Equal(a, b) {
			t.Errorf("%x and %x", a, b)
		}
		was.Templates, now.Templates = map[string]string{"COIN": coin}, map[string]string{"COIN": "5"}
		a, b = size(was, `const coin = Template[bytes]("COIN")`, "return "+usesCoin), size(now, `const coin = Template[uint64]("COIN")`, "return uint64(txn.XferAsset) == coin")
		if len(b) >= len(a) {
			t.Errorf("%x and %x", a, b)
		}
	}
	// An exception above the constant or its group accepts the hint.
	const allow = "//tealgo:allow constant-type \"the wallet gives hex\"\n"
	for top, want := range map[string]string{
		allow + `const payee = Template[bytes]("PAYEE")`:                        "",
		"const (\n" + allow + `payee = Template[bytes]("PAYEE")` + "\n)":        "",
		allow + "const (\nn = 5\n" + `payee = Template[bytes]("PAYEE")` + "\n)": "",
		allow + "const n = 5\n" + `const payee = Template[bytes]("PAYEE")`:      "constant-type 5 unused-allow 3 ",
	} {
		found, err := Vet("s.go", source(top, "return "+usesPayee), Options{Templates: map[string]string{"PAYEE": payee}})
		got := ""
		for _, f := range found {
			if !f.Style {
				got += fmt.Sprint(f.ID, " ", f.Line, " ")
			}
		}
		if err != nil || got != want {
			t.Errorf("%s: got %q, %v", top, got, err)
		}
	}
}
