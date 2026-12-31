// Command routers writes contracts with random routes and a list of what each
// route allows. The list is the model of their dispatch.
package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var names = []string{"NoOp", "OptIn", "CloseOut", "ClearState", "UpdateApplication", "DeleteApplication"}

// Route is one function. Its body logs the name.
type Route struct {
	Name, Signature string
	Args            int // application arguments with the selector
	Trailing        bool
	Allowed         [2]uint // actions of a call and of a creation
}

type Contract struct {
	Miss, Action string
	Routes       []Route
}

// allowed picks actions. Most routes only take a plain call.
func allowed(r *rand.Rand) [2]uint {
	switch r.Intn(10) {
	case 0:
		return [2]uint{0, 1}
	case 1:
		return [2]uint{1, 1}
	case 2:
		return [2]uint{[]uint{2, 4, 16, 32}[r.Intn(4)], 0}
	case 3:
		mask := [2]uint{uint(r.Intn(64)) &^ 8, uint(r.Intn(64)) & 35}
		if mask != [2]uint{} {
			return mask
		}
	}
	return [2]uint{1, 0}
}

func directives(kind, suffix string, mask [2]uint) string {
	out := ""
	for i, phase := range []string{"call", "create"} {
		var list []string
		for a, name := range names {
			if mask[i]>>a&1 != 0 {
				list = append(list, name)
			}
		}
		if len(list) > 0 {
			out += fmt.Sprintf("//tealgo:%s %s %s%s\n", kind, phase, strings.Join(list, ","), suffix)
		}
	}
	return out
}

func main() {
	dir := os.Args[1]
	count, err := strconv.Atoi(os.Args[2])
	if err != nil {
		panic(err)
	}
	r := rand.New(rand.NewSource(83))
	for i := range count {
		c := Contract{Miss: "trap", Action: "trap"}
		switch r.Intn(8) {
		case 0, 1:
			c.Miss, c.Action = "reject", "reject"
		case 2:
			c.Miss = "reject"
		case 3:
			c.Action = "reject"
		}
		name := fmt.Sprintf("route%03d", i)
		src := fmt.Sprintf("//tealgo:app miss=%s action=%s\npackage %s\n\n", c.Miss, c.Action, name)
		add := func(route Route, params, text string) {
			src += fmt.Sprintf("%sfunc %s(%s) { Log(%q) }\n\n", text, strings.ToUpper(route.Name), params, route.Name)
			c.Routes = append(c.Routes, route)
		}
		var used [2]uint // actions that have a bare route
		for n := range r.Intn(4) {
			mask := allowed(r)
			for phase := range mask {
				mask[phase] &^= used[phase]
				used[phase] |= mask[phase]
			}
			if mask != [2]uint{} {
				add(Route{Name: fmt.Sprint("b", n), Allowed: mask}, "", directives("bare", "", mask))
			}
		}
		methods := r.Intn(10)
		if len(c.Routes) == 0 {
			methods++
		}
		same := r.Intn(2) == 0 // actions, for the checks that all methods share
		for n := range methods {
			args := r.Intn(4)
			if r.Intn(12) == 0 {
				args = 15
			}
			route := Route{Name: fmt.Sprint("m", n), Args: args + 1, Trailing: r.Intn(12) == 0, Allowed: allowed(r)}
			if same {
				route.Allowed = [2]uint{1, 0}
			}
			var params, types []string
			for k := range args {
				params, types = append(params, fmt.Sprintf("a%d uint8", k)), append(types, "uint8")
			}
			route.Signature = route.Name + "(" + strings.Join(types, ",") + ")void"
			suffix := ""
			if route.Trailing {
				suffix = " trailing=ignore"
			}
			add(route, strings.Join(params, ", "), directives("method", suffix, route.Allowed))
		}
		src += "//tealgo:clear\nfunc Clear() bool { return true }\n"
		model, err := json.Marshal(c)
		if err != nil {
			panic(err)
		}
		for ext, data := range map[string][]byte{".go": []byte(src), ".json": model} {
			if err := os.WriteFile(filepath.Join(dir, name+ext), data, 0o600); err != nil {
				panic(err)
			}
		}
	}
}
