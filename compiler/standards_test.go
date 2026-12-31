package compiler

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
)

// token is an interface without the bookkeeping, only for these checks.
const token200 = `
type arc200_Transfer struct { from, to address; value uint256 }
type arc200_Approval struct { owner, spender address; value uint256 }
//tealgo:method call NoOp name=arc200_name readonly
func Name() (n [32]byte) { return }
//tealgo:method call NoOp name=arc200_symbol readonly
func Symbol() (n [8]byte) { return }
//tealgo:method call NoOp name=arc200_decimals readonly
func Decimals() uint8 { return 6 }
//tealgo:method call NoOp name=arc200_totalSupply readonly
func Supply() (n uint256) { return }
//tealgo:method call NoOp name=arc200_balanceOf readonly
func BalanceOf(owner address) (n uint256) { return }
//tealgo:method call NoOp name=arc200_transfer
func Transfer(to address, value uint256) bool { Emit(arc200_Transfer{from: txn.Sender, to: to, value: value}); return true }
//tealgo:method call NoOp name=arc200_transferFrom
func TransferFrom(from address, to address, value uint256) bool { Emit(arc200_Transfer{from: from, to: to, value: value}); return true }
//tealgo:method call NoOp name=arc200_approve
func Approve(spender address, value uint256) bool { Emit(arc200_Approval{owner: txn.Sender, spender: spender, value: value}); return true }
//tealgo:method call NoOp name=arc200_allowance readonly
func Allowance(owner, spender address) (n uint256) { return }
`

const detect = `
//tealgo:readonly
func SupportsInterface(id [4]byte) bool { return id[:] == InterfaceID("arc73") || id[:] == InterfaceID("arc200") }
`

func claims(list string) string {
	return "//tealgo:app\n//tealgo:implements " + list + "\npackage p\n"
}

func TestImplements(t *testing.T) {
	const plain = "//tealgo:app\npackage p\n"
	with, without := mustBuild(t, claims("arc73,arc200")+token200+detect+tail), mustBuild(t, plain+token200+detect+tail)
	for _, file := range []string{"approval.bin", "clear.bin"} {
		if string(with.Files[file]) != string(without.Files[file]) {
			t.Error("the directive changed", file)
		}
	}
	sameJSON(t, member(t, with.Files[arc56File], "arcs"), `[22,28,73,200]`)
	sameJSON(t, member(t, without.Files[arc56File], "arcs"), `[22,28]`)
	const router = "//tealgo:router\n//tealgo:wire call NoOp supportsInterface(byte[4])bool\nfunc Approve() bool { return true }\n"
	sameJSON(t, member(t, mustBuild(t, claims("arc73")+router+tail).Files[arc56File], "arcs"), `[73]`)

	cut := func(s, old, new string) string {
		t.Helper()
		if !strings.Contains(s, old) {
			t.Fatal("no", old)
		}
		return strings.Replace(s, old, new, 1)
	}
	for _, c := range []struct{ list, body, want string }{
		{"arc200", cut(token200, "name=arc200_symbol", "name=symbol"), "arc200 wants method arc200_symbol()byte[8], the contract has no such method"},
		{"arc200", cut(token200, "Decimals() uint8", "Decimals() uint64"), "arc200 wants method arc200_decimals()uint8, the contract has arc200_decimals()uint64"},
		{"arc200", cut(token200, "name=arc200_allowance readonly", "name=arc200_allowance"), "arc200 wants arc200_allowance(address,address)uint256 to be readonly"},
		{"arc200", cut(token200, "call NoOp name=arc200_approve", "create NoOp name=arc200_approve"), "to accept calls after the creation"},
		{"arc200", cut(token200, "Emit(arc200_Approval{owner: txn.Sender, spender: spender, value: value}); ", ""), "arc200 wants event arc200_Approval(address,address,uint256), no reachable code logs it"},
		{"arc200", strings.ReplaceAll(cut(token200, "owner, spender address; value uint256 }", "owner, spender address; value uint64 }"), "Emit(arc200_Approval{owner: txn.Sender, spender: spender, value: value})", "Emit(arc200_Approval{owner: txn.Sender, spender: spender, value: 1})"),
			"the contract logs arc200_Approval(address,address,uint64)"},
		{"arc73,arc200", token200, "arc73 wants method supportsInterface(byte[4])bool"},
		{"arc72", token200, "arc73 wants method"}, // what a standard needs is checked too
		{"arc72-metadata", detect, "arc72 wants method arc72_ownerOf(uint256)address"},
		{"arc999", token200, `"arc999" is not a standard`},
		{"arc200,", token200, `"" is not a standard`},
		{"arc200,arc200", token200, "arc200 is repeated"},
		{"arc200\n//tealgo:implements arc73", token200 + detect, "only one implements directive"},
	} {
		_, err := Build("x.go", []byte(claims(c.list)+c.body+tail))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %s", c.list, err, c.want)
		}
	}
	for source, want := range map[string]string{
		"//tealgo:implements arc73\n//tealgo:app\npackage p\n" + tail: "E_DIRECTIVE",
	} {
		if _, err := Build("x.go", []byte(source)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v, want %s", err, want)
		}
	}
}

func TestInterfaceID(t *testing.T) {
	const math = "type Math interface { Add(uint64, uint64) uint128; Add3(uint64, uint64, uint64) uint128 }\n"
	run := func(e string) string {
		return "//tealgo:app\npackage p\n" + math + "//tealgo:method\nfunc Run() { Log(" + e + ") }\n" + tail
	}
	for e, bytes := range map[string]string{
		`InterfaceID("arc73")`: "\x4e\x22\xa3\xba", `InterfaceID("arc72")`: "\x53\xf0\x2a\x40", "InterfaceID(Math)": "\x2c\x5e\xa2\x68", // 8aa3b61f xor a6fd1477
	} {
		if a := mustBuild(t, run(e)); !strings.Contains(string(a.Files["approval.bin"]), bytes) {
			t.Errorf("%s does not give %x", e, bytes)
		}
	}
	for e, want := range map[string]string{
		`InterfaceID("arc9")`: "E_ABI", "InterfaceID(run)": "E_TYPE", "InterfaceID(1)": "E_TYPE", "InterfaceID()": "E_TYPE",
	} {
		if _, err := Build("x.go", []byte(run(e))); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %s", e, err, want)
		}
	}
}

// The sizes and highest costs of the examples stand in docs/STDLIB.md.
func TestStandardFigures(t *testing.T) {
	page, err := os.ReadFile("../docs/STDLIB.md")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(strings.Fields(string(page)), " ")
	for _, c := range []struct{ file, route, want string }{
		{"token.go", "", "The example has %d bytes for AVM 13 and %d for AVM 14. No call costs more than %d or %d,"},
		{"smartvault.go", "", "The vault has %d bytes for AVM 13 and %d for AVM 14. No call costs more than %d or %d."},
		{"smartasa.go", "asset_transfer(", "The example has %d bytes for AVM 13 and %d for AVM 14. A transfer costs at most %d or %d."},
	} {
		source, err := os.ReadFile("../stdlib/testdata/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		var sizes, costs []any
		for _, version := range []int{13, 14} {
			a, err := BuildWith(c.file, source, Options{AVM: version})
			if err != nil {
				t.Fatal(err)
			}
			var m struct {
				Resources struct{ Approval struct{ Cost int } }
				Routes    []struct {
					Signature string
					Resources struct{ Cost int }
				}
			}
			if err := json.Unmarshal(a.Files["manifest.json"], &m); err != nil {
				t.Fatal(err)
			}
			cost := m.Resources.Approval.Cost
			for _, r := range m.Routes {
				if c.route != "" && strings.HasPrefix(r.Signature, c.route) {
					cost = r.Resources.Cost
				}
			}
			sizes, costs = append(sizes, a.Size["approval"]), append(costs, cost)
		}
		if want := fmt.Sprintf(c.want, append(sizes, costs...)...); !strings.Contains(text, want) {
			t.Error("docs/STDLIB.md does not say:", want)
		}
	}
}

// The methods in smartasaclient must be those of ARC-20.
func TestSmartASAController(t *testing.T) {
	source, err := os.ReadFile("../stdlib/_src/smartasaclient.go")
	if err != nil {
		t.Fatal(err)
	}
	r := &Remote{Package: "smartasaclient", Source: source, Methods: []string{
		"asset_transfer(asset,uint64,account,account)void",
		"get_asset_config(asset)(uint64,uint32,bool,string,string,string,byte[],address,address,address,address)",
		"get_asset_is_frozen(asset)bool", "get_account_is_frozen(asset,account)bool", "get_circulating_supply(asset)uint64"}}
	if _, err := wholeInterface(r); err != nil {
		t.Error(err)
	}
}
