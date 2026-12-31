package call

import (
	"encoding/json"
	"testing"

	"github.com/algorand/go-algorand-sdk/v2/abi"
	"github.com/algorand/go-algorand-sdk/v2/client/v2/common/models"
)

func shop(t *testing.T) *Spec {
	s := &Spec{}
	if err := json.Unmarshal([]byte(`{"structs": {
		"Item": [{"name": "Name", "type": "string"}, {"name": "Codes", "type": "byte[2][]"}],
		"Pair": [{"name": "Left", "type": "Item"}, {"name": "Rest", "type": "(uint8,Item[1])"}],
		"Odd": [{"name": "Inside", "type": [{"name": "A", "type": "uint8"}]}]}}`), s); err != nil {
		t.Fatal(err)
	}
	return s
}

// TestValues sends values of the command line through the encoding and back.
func TestValues(t *testing.T) {
	s := shop(t)
	const pair = `((string,byte[2][]),(uint8,(string,byte[2][])[1]))`
	const inside = `{"Name":"x","Codes":["0x0102","0x4142"]}`
	for _, c := range []struct {
		of         Value
		text, want string // want is empty for an error
	}{
		{Value{Type: pair, Struct: "Pair"}, `{"Rest": [7, [["y", []]]], "Left": {"Codes": ["b64:AQI=", "str:AB"], "Name": "x"}}`, `{"Left":` + inside + `,"Rest":[7,[{"Name":"y","Codes":[]}]]}`},
		{Value{Type: "uint512"}, `340282366920938463463374607431768211456000`, `340282366920938463463374607431768211456000`},
		{Value{Type: "uint8[][2]"}, `[[1,2],[]]`, `[[1,2],[]]`},
		{Value{Type: "ufixed64x2"}, `1.25`, `1.25`},
		{Value{Type: "bool"}, `true`, `true`},
		{Value{Type: "string"}, `{"a": 1`, `"{\"a\": 1"`}, // a text is taken as it is
		{Value{Type: "byte[]"}, `0x`, `"0x"`},
		{Value{Type: "address"}, `me`, `"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ"`},
		{Value{Type: "uint8"}, `256`, ""},
		{Value{Type: "uint8"}, `1 2`, ""},
		{Value{Type: "uint8"}, `"1"`, ""},
		{Value{Type: "uint8[2]"}, `[1]`, ""},
		{Value{Type: "byte[2]"}, `0x010203`, ""},
		{Value{Type: "byte[]"}, `0xzz`, ""},
		{Value{Type: "(uint8)", Struct: "Odd"}, `[1]`, ""},
		{Value{Type: pair, Struct: "Pair"}, `7`, ""},
	} {
		v, err := s.Argument(c.of, c.text, func(string) (string, error) {
			return "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAY5HFKQ", nil
		})
		if (err != nil) != (c.want == "") {
			t.Errorf("%s of %s: %v", c.text, c.of.Type, err)
		}
		if err != nil {
			continue
		}
		of, err := abi.TypeOf(c.of.Type)
		if err != nil {
			t.Fatal(err)
		}
		data, err := of.Encode(v)
		if err != nil {
			t.Errorf("%s of %s: %v", c.text, c.of.Type, err)
			continue
		}
		if got, err := s.decode(c.of, data); err != nil || string(got) != c.want {
			t.Errorf("%s of %s: %s %v, want %s", c.text, c.of.Type, got, err, c.want)
		}
	}
}

// TestExplain has a program in another one that writes to the terminal.
func TestExplain(t *testing.T) {
	c := &Call{App: 7, Same: true, Spec: shop(t)}
	if err := json.Unmarshal([]byte(`{"approval": {"sourceInfo": [{"pc": [12], "errorMessage": "too late"}]}}`), &c.Spec.SourceInfo); err != nil {
		t.Fatal(err)
	}
	inner := models.PendingTransactionResponse{Logs: [][]byte{[]byte("ERR:a\x1b[2Jb")}}
	all := []models.SimulateTransactionResult{{TxnResult: models.PendingTransactionResponse{InnerTxns: []models.PendingTransactionResponse{inner}}}}
	for text, want := range map[string]string{
		"err. Details: app=7, pc=12, x":                                    "the call fails: too late",
		"err. Details: app=8, pc=12, x":                                    "the call fails: err. Details: app=8, pc=12, x",
		"err. Details: app=8, pc=3, y. Details: app=7, pc=11, itxn_submit": "the call fails: err. Details: app=8, pc=3, y. Details: app=7, pc=11, itxn_submit",
		"\x1b[2J": `the call fails: "\x1b[2J"`,
	} {
		if got := c.explain(text, nil).Error(); got != want {
			t.Errorf("%q, want %q", got, want)
		}
		if got := c.explain(text, all).Error(); got != want+` ("ERR:a\x1b[2Jb")` {
			t.Errorf("%q, want %q and the code", got, want)
		}
	}
	c.Same = false
	if got := c.explain("app=7, pc=12", nil).Error(); got != "the call fails: app=7, pc=12" {
		t.Error("the text of another program:", got)
	}
}
