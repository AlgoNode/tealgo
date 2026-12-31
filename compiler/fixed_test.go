package compiler

import (
	"bytes"
	"testing"
)

// A helper that selects a case by an argument costs nothing extra where the
// argument is a constant in every call.
func TestFixedCase(t *testing.T) {
	const imports = head + "import \"tealgo/scratch\"\n"
	const method = "//tealgo:method\nfunc Run(x uint64) {\n"
	for _, c := range [][2]string{
		{"scratch.Store(11, x)", "ScratchPut(11, x)"},
		{"scratch.Store(20, x)\nscratch.Store(12, x+1)\nAssert(scratch.LoadSelf(20) + scratch.LoadSelf(12) > x)", "ScratchPut(20, x)\nScratchPut(12, x+1)\nAssert(ScratchGet[uint64](20) + ScratchGet[uint64](12) > x)"},
		{"scratch.StoreBytes(15, Itob(x))\nLog(scratch.LoadBytesSelf(15))\nLog(scratch.LoadBytes(0, 16))\nLog(scratch.LoadBytes(1, 17))", "ScratchPut(15, Itob(x))\nLog(ScratchGet[bytes](15))\nLog(GroupScratch[bytes](0, 16))\nLog(GroupScratch[bytes](1, 17))"},
		{"scratch.Store(21, x)", "Trap()"},
	} {
		for _, avm := range []int{14, 13} {
			var got [2]*Artifact
			for i, body := range c {
				a, err := BuildWith("p.go", []byte([]string{imports, head}[i]+method+body+"\n}\n"+tail), Options{AVM: avm})
				if err != nil {
					t.Fatal(body, err)
				}
				got[i] = a
			}
			if !bytes.Equal(got[0].Files["approval.bin"], got[1].Files["approval.bin"]) {
				t.Errorf("AVM %d:\n%s\n--- with the built-in\n%s", avm, got[0].Files["approval.teal"], got[1].Files["approval.teal"])
			}
		}
	}
	// Several values of one case.
	const by = "func by(kind, x uint64) uint64 {\nswitch kind {\ncase 1, 5, 9:\nreturn x + 1\ncase 2, 6:\nreturn x * 2\n}\nreturn x\n}\n"
	short, long := mustBuild(t, head+by+method+"Log(Itob(by(9, x)))\nLog(Itob(by(2, x)))\nLog(Itob(by(3, x)))\n}\n"+tail), mustBuild(t, head+method+"Log(Itob(x + 1))\nLog(Itob(x * 2))\nLog(Itob(x))\n}\n"+tail)
	if !bytes.Equal(short.Files["approval.bin"], long.Files["approval.bin"]) {
		t.Errorf("%s\n---\n%s", short.Files["approval.teal"], long.Files["approval.teal"])
	}
	// One slot is not known before the call, so the selection stays.
	a, err := Build("p.go", []byte(imports+method+"scratch.Store(11, x)\nscratch.Store(x, 5)\n}\n"+tail))
	if err != nil || !bytes.Contains(a.Files["approval.teal"], []byte("match")) {
		t.Fatal(err)
	}
}
