package prove

import (
	"encoding/binary"
	"fmt"
	"slices"
	"strings"

	"github.com/AlgoNode/tealgo/compiler/avm"
	"github.com/AlgoNode/tealgo/compiler/ir"
)

// Routes checks that the dispatchers of two forms of an entry send every call
// to the same body, or let it fail at the same position. It runs both on every
// input that they can tell apart:
//
//   - Every number of arguments and every action that the node lets through. No
//     other value exists.
//   - The application ID as zero, for a creation, and as a value of which only
//     that it is not zero is known. A dispatcher can only ask whether it is
//     zero, see sample.run. Anything else is refused, because one number cannot
//     stand for the others there.
//   - The first argument is only ever compared with constants, or followed by
//     constants and then compared. So it is enough to try each value that a
//     comparison on the way asks for, and one that equals none.
//
// Nothing else about the call can be read, and no block takes values, so it does
// not matter which way led to a body.
func Routes(entry, form *ir.Func) error {
	if entry == form {
		return nil
	}
	body := map[*ir.Block]bool{}
	for _, r := range entry.Router.Routes {
		body[r.Body] = true
	}
	for args := range uint64(17) { // the node allows 16
		for action := range uint64(6) {
			for _, id := range []uint64{0, 1} {
				s := &sample{fields: map[string]uint64{"NumAppArgs": args, "OnCompletion": action, "ApplicationID": id}, body: body, asked: []string{""}}
				for i := 0; i < len(s.asked); i++ {
					s.first, s.none = s.asked[i], i == 0
					want, err := s.run(entry)
					if err != nil {
						return err
					}
					got, err := s.run(form)
					if err != nil {
						return err
					}
					if want != got {
						return fmt.Errorf("the dispatcher sends %v with selector %x to %v instead of %v", s.fields, s.first, got, want)
					}
				}
			}
		}
	}
	return nil
}

// sample is one kind of call.
type sample struct {
	fields map[string]uint64
	first  string   // argument
	none   bool     // the first argument equals nothing
	asked  []string // values that a comparison would accept, behind the first entry
	body   map[*ir.Block]bool
}

// known is a word, or a byte string that can begin with the first argument.
type known struct {
	word  uint64
	some  bool // any word but zero, the application ID of a call
	first bool
	data  string
}

// end is where a dispatcher leaves a call.
type end struct {
	body    *ir.Block // or nil with the other fields
	exit    ir.Exit
	word    uint64
	at      avm.Span // of a failure
	message string
	log     string
}

// equal compares a value with a constant.
func (s *sample) equal(v, constant known) (bool, error) {
	if constant.first {
		v, constant = constant, v
	}
	if constant.first {
		return false, fmt.Errorf("the first argument is compared with itself")
	}
	if v.some {
		return false, fmt.Errorf("the application ID is compared with a number")
	}
	if !v.first {
		return v == constant, nil
	}
	want, ok := strings.CutSuffix(constant.data, v.data)
	if ok && !slices.Contains(s.asked[1:], want) {
		s.asked = append(s.asked, want)
	}
	return ok && !s.none && want == s.first, nil
}

func (s *sample) run(f *ir.Func) (end, error) {
	values := map[*ir.Value]known{}
	b := f.Blocks[0]
	for range len(f.Blocks) + 1 {
		if len(b.Params) > 0 {
			return end{}, fmt.Errorf("the dispatcher passes values to b%d", b.ID)
		}
		if s.body[b] {
			return end{body: b}, nil
		}
		for _, in := range b.Code {
			var args []known
			var words []uint64
			for _, v := range in.Args {
				args, words = append(args, values[v]), append(words, values[v].word)
			}
			for i, a := range args {
				if a.some && !slices.Contains([]string{"!", "&&", "||", "assert"}, in.Op) && (in.Op != "select" || i != 2) {
					return end{}, fmt.Errorf("the dispatcher uses the application ID in %s", in.Op)
				}
			}
			var out known
			switch op := strings.Join(append([]string{in.Op}, in.Imm...), " "); op {
			case ir.OpConst:
				out = known{word: in.Const.Word, data: in.Const.Data}
			case "txn NumAppArgs", "txn OnCompletion", "txn ApplicationID":
				out.word = s.fields[in.Imm[0]]
				out.some = in.Imm[0] == "ApplicationID" && out.word != 0
			case "txna ApplicationArgs 0":
				if s.fields["NumAppArgs"] == 0 {
					return end{exit: ir.Trap, at: in.Span}, nil
				}
				out.first = true
			case "assert":
				if words[0] == 0 {
					return end{exit: ir.Trap, at: in.Span, message: in.Message, log: in.Log}, nil
				}
				continue
			case "itob":
				out.data = string(binary.BigEndian.AppendUint64(nil, words[0]))
			case "extract 7 1":
				if args[0].first || len(args[0].data) != 8 {
					return end{}, fmt.Errorf("the dispatcher cuts something else than a number")
				}
				out.data = args[0].data[7:]
			case "concat":
				if args[1].first {
					return end{}, fmt.Errorf("the first argument ends a value")
				}
				out = known{first: args[0].first, data: args[0].data + args[1].data}
			case "getbit":
				if in.Args[0].Type.Kind() != avm.Word || words[1] > 63 {
					return end{}, fmt.Errorf("the dispatcher reads a bit of something else than a number")
				}
				out.word = words[0] >> words[1] & 1
			case "select":
				if out = args[0]; words[2] != 0 {
					out = args[1]
				}
			default:
				n, ok := ir.Fold(op, words)
				if !ok || in.Args[0].Type.Kind() != avm.Word {
					return end{}, fmt.Errorf("the dispatcher uses %s", op)
				}
				out.word = n
			}
			values[in.Res[0]] = out
		}
		switch b.Exit {
		case ir.Jump:
			b = b.To[0]
		case ir.Branch:
			if values[b.Args[0]].word != 0 {
				b = b.To[0]
			} else {
				b = b.To[1]
			}
		case ir.Match:
			to := b.To[len(b.Cases)]
			for i, k := range b.Cases {
				same, err := s.equal(values[b.Args[0]], known{word: k.Word, data: k.Data})
				if err != nil {
					return end{}, err
				}
				if same {
					to = b.To[i]
					break
				}
			}
			b = to
		case ir.Finish:
			return end{exit: ir.Finish, word: values[b.Args[0]].word}, nil
		case ir.Trap:
			return end{exit: ir.Trap, at: b.Span, message: b.Text, log: b.Log}, nil
		default:
			return end{}, fmt.Errorf("the dispatcher has an unexpected end")
		}
	}
	return end{}, fmt.Errorf("the dispatcher runs in a circle")
}
