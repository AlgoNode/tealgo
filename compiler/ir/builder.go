package ir

import "github.com/AlgoNode/tealgo/compiler/avm"

// Builder writes a function block by block. A front end that lowers a tree
// goes on only while Cur is set, and gets a function that Verify accepts.
type Builder struct {
	Fn   *Func
	Cur  *Block   // or nil behind a jump that leaves nothing to reach
	At   avm.Span // source of the following operations
	Note string   // why they exist, if the source does not have them

	Values, Blocks int // used so far
	reached        map[*Block]bool
}

// NewBuilder starts with the first block of f.
func NewBuilder(f *Func) *Builder {
	first := &Block{}
	b := &Builder{Fn: f, reached: map[*Block]bool{first: true}}
	b.Start(first)
	return b
}

// Start goes on in a block, or nowhere if no way leads there.
func (b *Builder) Start(block *Block) {
	if b.Cur = nil; !b.reached[block] {
		return
	}
	block.ID = b.Blocks
	b.Blocks++
	b.Fn.Blocks = append(b.Fn.Blocks, block)
	b.Cur = block
}

// Leave ends the current block.
func (b *Builder) Leave(exit Exit, args []*Value, to ...*Block) {
	b.Cur.Exit, b.Cur.Args, b.Cur.To, b.Cur.Span, b.Cur.Note = exit, args, to, b.At, b.Note
	b.Cur = nil
	for _, t := range to {
		b.reached[t] = true
	}
}

// Join returns a block that takes one value.
func (b *Builder) Join(t Type) (*Block, *Value) {
	v := b.value(t)
	return &Block{Params: []*Value{v}}, v
}

// NewLocal adds a variable, or a parameter while there is no other variable.
func (b *Builder) NewLocal(name string, t Type) *Local {
	b.Fn.Slots++
	return &Local{Name: name, Type: t, Slot: b.Fn.Slots - 1}
}

func (b *Builder) value(t Type) *Value {
	b.Values++
	return &Value{ID: b.Values, Type: t}
}

// Add appends one instruction with new results of these types.
func (b *Builder) Add(in *Instr, results ...Type) []*Value {
	for _, t := range results {
		in.Res = append(in.Res, b.value(t))
	}
	in.Span, in.Note = b.At, b.Note
	b.Cur.Code = append(b.Cur.Code, in)
	return in.Res
}

// Op appends an operation with one result.
func (b *Builder) Op(name string, t Type, args ...*Value) *Value {
	return b.Add(&Instr{Op: name, Args: args}, t)[0]
}

// Imm appends an operation with immediate arguments and one result.
func (b *Builder) Imm(name string, t Type, imm []string, args ...*Value) *Value {
	return b.Add(&Instr{Op: name, Imm: imm, Args: args}, t)[0]
}

// Do appends an operation without a result.
func (b *Builder) Do(name string, args ...*Value) *Instr {
	in := &Instr{Op: name, Args: args}
	b.Add(in)
	return in
}

// Word returns a constant of a type that the AVM keeps as a number.
func (b *Builder) Word(t Type, n uint64) *Value {
	return b.Add(&Instr{Op: OpConst, Const: Const{Type: t, Word: n}}, t)[0]
}

// Text returns a constant of a type that the AVM keeps as a byte string.
func (b *Builder) Text(t Type, s string) *Value {
	return b.Add(&Instr{Op: OpConst, Const: Const{Type: t, Data: s}}, t)[0]
}

func (b *Builder) Get(l *Local) *Value { return b.Add(&Instr{Op: OpGet, Local: l}, l.Type)[0] }

func (b *Builder) Set(l *Local, v *Value) { b.Add(&Instr{Op: OpSet, Local: l, Args: []*Value{v}}) }
