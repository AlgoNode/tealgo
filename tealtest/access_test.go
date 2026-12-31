package tealtest_test

import (
	"crypto/sha512"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/AlgoNode/tealgo/compiler"
	"github.com/AlgoNode/tealgo/tealtest"
	"github.com/algorand/go-algorand-sdk/v2/crypto"
	"github.com/algorand/go-algorand-sdk/v2/transaction"
	"github.com/algorand/go-algorand-sdk/v2/types"
)

const (
	notOwner = "only the owner"
	notNext  = "only the next owner"
	noRole   = "the caller does not have the role"
	roleZero = "a role is a number from 1 on"
	closed   = "the application is paused"
)

// pauser is access.Pauser.
const pauser = math.MaxUint64

// rights is the package access written again: owner, offer, roles and pause.
type rights struct {
	owner, next types.Address
	paused      bool
	roles       map[string]bool
}

func (r *rights) has(role uint64, who types.Address) bool { return r.roles[fmt.Sprint(role, who)] }

// call returns the refusal, or "" after the change.
func (r *rights) call(from types.Address, method string, role uint64, who types.Address, on bool) string {
	isOwner := from == r.owner
	switch method {
	case "offer":
		if !isOwner {
			return notOwner
		}
		r.next = who
	case "accept":
		if r.next.IsZero() || from != r.next {
			return notNext
		}
		r.owner, r.next = from, types.Address{}
	case "grant":
		if !isOwner {
			return notOwner
		}
		if role == 0 {
			return roleZero
		}
		if who.IsZero() {
			return "the zero address"
		}
		r.roles[fmt.Sprint(role, who)] = true
	case "revoke":
		if !isOwner {
			return notOwner
		}
		delete(r.roles, fmt.Sprint(role, who))
	case "give_up":
		delete(r.roles, fmt.Sprint(role, from))
	case "pause":
		if !isOwner && !r.has(pauser, from) {
			return noRole
		}
		r.paused = on
	case "pay_out":
		if r.paused {
			return closed
		}
		if !r.has(1, from) {
			return noRole
		}
	}
	return ""
}

func TestAccess(t *testing.T) {
	for _, version := range []int{13, 14} {
		t.Run(fmt.Sprint("AVM", version), func(t *testing.T) {
			t.Parallel()
			node := tealtest.StartAVM(t, version)
			users := make([]crypto.Account, 4)
			for i := range users {
				users[i] = node.Account(t, 100_000_000)
			}
			app := must[*tealtest.App](t)(node.Create(tealtest.BuildWith(t, "../stdlib/testdata/till.go", compiler.Options{AVM: version}), users[0], ""))
			node.Pay(t, app.Address(), 1_000_000)
			box := func(role uint64, who types.Address) types.AppBoxReference {
				return types.AppBoxReference{Name: append(binary.BigEndian.AppendUint64([]byte("role_"), role), who[:]...)}
			}
			call := func(from crypto.Account, method string, action types.OnCompletion, boxes []types.AppBoxReference, args ...any) (*tealtest.Failure, any, [][]byte) {
				t.Helper()
				p := must[transaction.AddMethodCallParams](t)(app.Params(from, method, args...))
				p.SuggestedParams.Fee, p.BoxReferences, p.OnComplete = 2_000, boxes, action
				r, err := app.Send(p)
				if err == nil {
					return nil, r.ReturnValue, r.TransactionInfo.Logs
				}
				var f *tealtest.Failure
				if !errors.As(err, &f) {
					t.Fatal(method, err)
				}
				return f, nil, nil
			}
			model := &rights{owner: users[0].Address, roles: map[string]bool{}}
			check := func(what string) {
				t.Helper()
				_, got, _ := call(users[3], "state", types.NoOpOC, nil)
				if want := []any{model.owner[:], model.next[:], model.paused}; flat(got) != flat(want) {
					t.Fatalf("after %s: got %v, want %v", what, got, want)
				}
			}
			check("the creation")
			methods := []string{"offer", "offer", "accept", "accept", "grant", "grant", "revoke", "give_up", "pause", "pause", "pay_out", "pay_out"}
			random := rand.New(rand.NewPCG(uint64(version), 7))
			refused := map[string]int{}
			for i := range 180 {
				from, method := users[random.IntN(3)], methods[random.IntN(len(methods))]
				if random.IntN(2) == 0 { // mostly the owner succeeds
					from = users[slices.IndexFunc(users, func(u crypto.Account) bool { return u.Address == model.owner })]
				}
				role, on, who := []uint64{1, pauser, 1, pauser, 0}[random.IntN(5)], random.IntN(2) == 0, users[random.IntN(3)].Address
				if random.IntN(5) == 0 {
					who = types.Address{}
				}
				args := map[string][]any{"offer": {who}, "accept": nil, "grant": {role, who}, "revoke": {role, who}, "give_up": {role}, "pause": {on}, "pay_out": {users[3].Address, 0}}[method]
				boxes := []types.AppBoxReference{box(role, who), box(role, from.Address), box(pauser, from.Address), box(1, from.Address)}
				before := *model
				want := model.call(from.Address, method, role, who, on)
				f, _, logs := call(from, method, types.NoOpOC, boxes, args...)
				got := ""
				if f != nil {
					got = f.Message
				}
				what := fmt.Sprint(i, " ", method, args)
				if got != want {
					t.Fatalf("%s: got %q, want %q", what, got, want)
				}
				refused[want]++
				check(what)
				if _, got, _ := call(users[3], "has", types.NoOpOC, []types.AppBoxReference{box(role, who)}, role, who); got != model.has(role, who) {
					t.Fatalf("%s: role %d of %s is %v", what, role, who, got)
				}
				// A change logs one event, and only a change does.
				changed := want == "" && (method == "offer" || method == "accept" || method == "pause" && before.paused != on)
				if quiet := method == "pay_out" || method == "pause" && !changed; want == "" && (changed && len(logs) != 1 || quiet && len(logs) != 0) {
					t.Errorf("%s logs %x", what, logs)
				}
			}
			for _, message := range []string{"", notOwner, notNext, noRole, roleZero, closed} {
				if refused[message] < 2 {
					t.Errorf("%q came %d times", message, refused[message])
				}
			}

			// The events and what happens with a second grant.
			owner := users[slices.IndexFunc(users, func(u crypto.Account) bool { return u.Address == model.owner })]
			last := users[3].Address
			boxes := []types.AppBoxReference{box(9, last), box(pauser, owner.Address)}
			if f, _, _ := call(owner, "grant", types.NoOpOC, []types.AppBoxReference{box(9, types.Address{})}, 9, types.Address{}); f == nil || f.Message != "the zero address" {
				t.Error("a role for the zero address:", f)
			}
			event := func(signature string, parts ...[]byte) string {
				id := sha512.Sum512_256([]byte(signature))
				return string(append(id[:4], slices.Concat(parts...)...))
			}
			nine := binary.BigEndian.AppendUint64(nil, 9)
			for _, step := range []struct {
				method string
				args   []any
				want   []string
			}{
				{"grant", []any{9, last}, []string{event("RoleGranted(uint64,address)", nine, last[:])}},
				{"grant", []any{9, last}, nil},
				{"revoke", []any{9, last}, []string{event("RoleRevoked(uint64,address,address)", nine, last[:], owner.Address[:])}},
				{"revoke", []any{9, last}, nil},
				{"pause", []any{!model.paused}, []string{event("PauseChanged(bool,address)", []byte{map[bool]byte{true: 0x80}[!model.paused]}, owner.Address[:])}},
				{"offer", []any{last}, []string{event("OwnerOffered(address,address)", owner.Address[:], last[:])}},
				{"accept", nil, []string{event("OwnerChanged(address,address)", owner.Address[:], last[:])}},
			} {
				from := owner
				if step.method == "accept" {
					from = users[3]
				}
				f, _, logs := call(from, step.method, types.NoOpOC, boxes, step.args...)
				if f != nil || len(logs) != len(step.want) || len(logs) == 1 && string(logs[0]) != step.want[0] {
					t.Errorf("%s%v: %v, logs %x, want %x", step.method, step.args, f, logs, step.want)
				}
			}
			// Only the owner closes the till, and only without boxes of roles.
			if f, _, _ := call(owner, "close_till", types.DeleteApplicationOC, nil); f == nil || f.Message != notOwner {
				t.Error("the old owner closes the till:", f)
			}
			if f, _, _ := call(users[3], "grant", types.NoOpOC, []types.AppBoxReference{box(1, users[0].Address)}, 1, users[0].Address); f != nil {
				t.Error(f)
			}
			if f, _, _ := call(users[3], "close_till", types.DeleteApplicationOC, nil); f == nil {
				t.Error("the till closes with the box of a role")
			}
			for _, role := range []uint64{1, pauser} {
				for _, u := range users[:3] {
					if f, _, _ := call(users[3], "revoke", types.NoOpOC, []types.AppBoxReference{box(role, u.Address)}, role, u.Address); f != nil {
						t.Error(f)
					}
				}
			}
			if f, _, _ := call(users[3], "close_till", types.DeleteApplicationOC, nil); f != nil {
				t.Error("close:", f)
			}
		})
	}
}
