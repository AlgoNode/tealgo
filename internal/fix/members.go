package fix

import (
	"go/token"
	"slices"
	"strings"
)

// Before 0.9 the functions of tealgo/guard took the place of a transaction in
// the group, as in guard.Payment(txn.GroupIndex-1, from, to, amount). Now they
// take the transaction. This file rewrites the first argument.

var guards = []string{"NoRekey", "Payment", "AssetTransfer"}
var transactions = []string{"txn", "pay", "axfer", "appl", "acfg", "afrz", "keyreg"}

// guarded returns the name that tealgo/guard has in the text. A part of a source
// can lack the import.
func (r *rewriter) guarded() string {
	for i, t := range r.all {
		if t.tok == token.STRING && strings.Trim(t.text, "\"`") == "tealgo/guard" {
			if name := r.at(i - 1); name.tok == token.IDENT {
				return name.text
			}
			return "guard"
		}
	}
	if r.kind != "" || strings.Contains(string(r.text), "/guard\"") {
		return "" // another package
	}
	return "guard"
}

// members rewrites one call of guard.
func (r *rewriter) members(i int, guard string) {
	if guard == "" || r.all[i].text != guard || r.at(i-1).tok == token.PERIOD || r.at(i+1).tok != token.PERIOD ||
		!slices.Contains(guards, r.at(i+2).text) || r.at(i+3).tok != token.LPAREN {
		return
	}
	from, to := i+4, i+4 // the first argument
	for end := r.closing(i + 3); to < end && r.all[to].tok != token.COMMA; to++ {
		switch r.all[to].tok {
		case token.LPAREN, token.LBRACK, token.LBRACE:
			to = r.closing(to)
		}
	}
	first, last := r.at(from), r.at(to-1)
	switch {
	case to <= from || r.at(to).tok != token.COMMA && r.at(to).tok != token.RPAREN:
		return
	case to == from+1 && first.tok == token.IDENT && (first.text == "txn" || r.member(first.text, i)):
		return
	case first.text == "Group" || first.text == "avm" && r.at(from+2).text == "Group":
		if open := slices.IndexFunc(r.all[from:to], func(t lexeme) bool { return t.tok == token.LPAREN }); open > 0 && r.closing(from+open) == to-1 {
			return
		}
	case first.text == "_": // what goStrings does not know
		return
	}
	r.old = true
	if to == from+3 && first.tok == token.IDENT && r.at(from+1).tok == token.PERIOD && last.text == "GroupIndex" && (first.text == "txn" || r.member(first.text, i)) {
		r.change(r.all[from+1].from, last.to, "")
		return
	}
	r.change(first.from, first.from, "Group(")
	r.change(last.to, last.to, ")")
}

// member tells whether a name stands for a transaction at the place i: a
// parameter of the function around it, or a name for Group(i) in it.
func (r *rewriter) member(name string, i int) bool {
	start := i
	for start > 0 && (r.all[start].tok != token.FUNC || r.at(start-1).tok != token.SEMICOLON) {
		start--
	}
	for k := start; k < i; k++ {
		if r.all[k].text != name || r.at(k-1).tok == token.PERIOD {
			continue
		}
		if r.at(k+1).tok == token.DEFINE && (r.at(k+2).text == "Group" || r.at(k+2).text == "avm" && r.at(k+4).text == "Group") {
			return true
		}
		if before := r.at(k - 1).tok; before != token.LPAREN && before != token.COMMA {
			continue
		}
		of := k + 1 // the type behind a, b pay
		for r.at(of).tok == token.COMMA && r.at(of+1).tok == token.IDENT {
			of += 2
		}
		if slices.Contains(transactions, r.at(of).text) && (r.at(of+1).tok == token.COMMA || r.at(of+1).tok == token.RPAREN) {
			return true
		}
	}
	return false
}
