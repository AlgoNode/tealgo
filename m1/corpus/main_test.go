package main

import (
	"crypto/sha256"
	"fmt"
	"testing"
)

// The pinned assembler produced the same bytes when this digest was recorded.
const golden = "0a551ab8d26575d137253738f4e87c9c11caf48d6944d3e970982561e268dc9a"

func TestCorpus(t *testing.T) {
	list, err := corpus()
	if err != nil {
		t.Fatal(err)
	}
	all := sha256.New()
	for _, p := range list {
		if err := target.Verify(p.Bin, p.code, p.at); err != nil {
			t.Errorf("%s: %v", p.Name, err)
		}
		again, _, err := target.Decode(p.Bin)
		if err != nil {
			t.Fatal(p.Name, err)
		}
		if bin, _, err := target.Encode(again); err != nil || string(bin) != string(p.Bin) {
			t.Errorf("%s changes after decoding: %v", p.Name, err)
		}
		fmt.Fprintf(all, "%s %x\n", p.Name, p.Bin)
	}
	if got := fmt.Sprintf("%x", all.Sum(nil)); got != golden {
		t.Errorf("%d programs have digest %s", len(list), got)
	}
}
