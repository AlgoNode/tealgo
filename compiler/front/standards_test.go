package front

import (
	"fmt"
	"testing"
)

// The IDs that the texts of ARC-72 and ARC-73 publish check the whole table of
// these standards, and the example of ARC-73 checks the rule.
func TestInterfaceIDs(t *testing.T) {
	for name, want := range map[string]string{
		"arc73": "4e22a3ba", "arc72": "53f02a40", "arc72-metadata": "c3c1fc00",
		"arc72-transfers": "b9c6f696", "arc72-enumeration": "a57d4679",
	} {
		if got := fmt.Sprintf("%x", standards[name].id()); got != want {
			t.Errorf("%s is %s, the ARC says %s", name, got, want)
		}
	}
	example := exclusive([]string{selector("add(uint64,uint64)uint128"), selector("add3(uint64,uint64,uint64)uint128"), selector("alert(uint64)")})
	if got := fmt.Sprintf("%x", example); got != "e4574d81" {
		t.Error("the example of ARC-73 is", got)
	}
	counts := map[string]int{"arc20": 10, "arc62": 1, "arc72": 3, "arc72-metadata": 1, "arc72-transfers": 6, "arc72-enumeration": 3, "arc73": 1, "arc200": 11}
	if len(standards) != len(counts) {
		t.Error(knownStandards())
	}
	for name, want := range counts {
		if got := len(standards[name].members); got != want {
			t.Errorf("%s has %d members, not %d", name, got, want)
		}
	}
	if _, err := checkSignature(standards["arc20"].members[0].signature); err != nil {
		t.Error(err)
	}
}
