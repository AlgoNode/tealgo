package compiler

import (
	"encoding/json"
	"strings"
	"testing"
)

// Code of the dispatcher belongs to no route, so its failures all point at the
// package clause.
func TestDispatchPosition(t *testing.T) {
	src := head + "//tealgo:bare call OptIn\nfunc Join() {}\n//tealgo:method\nfunc A() {}\n//tealgo:method\nfunc B(n uint64) { Log(Itob(n)) }\n//tealgo:method\nfunc C() {}\n" + tail
	for _, a := range []*Artifact{mustBuild(t, src), mustPlain(t, src)} {
		var m struct {
			Instructions []struct {
				Start, End int
				Synthetic  string
			}
		}
		if err := json.Unmarshal(a.Files["approval.map.json"], &m); err != nil {
			t.Fatal(err)
		}
		for _, r := range m.Instructions {
			if at := src[r.Start:r.End]; r.Synthetic == "dispatch" && !strings.HasPrefix(at, "package ") {
				t.Fatalf("a dispatch instruction points at %q", at)
			}
		}
	}
}

func TestLeadingUnderscore(t *testing.T) {
	const src = `//tealgo:app
package constructor
//tealgo:method call NoOp name=__postInit
func Start() bytes {return Selector("__postInit()byte[]")}
//tealgo:clear
func Clear() bool{return true}
`
	if _, err := Build("c.go", []byte(src)); err != nil {
		t.Fatal(err)
	}
	// A typed remote method must accept the same names as a local one.
	mustBuild(t, head+`type Peer interface { 
//tealgo:method name=_run
Run() }
//tealgo:method call NoOp name=_call
func Call(id uint64) { Peer{ApplicationID: id, Fee: 0}.Run() }
`+tail)
	for _, bad := range []string{
		strings.Replace(src, "__postInit", "__", 1),
		strings.Replace(src, "__postInit", "_1", 1),
		strings.Replace(src, "__postInit()", "_1()", 1),
	} {
		if _, err := Build("c.go", []byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
