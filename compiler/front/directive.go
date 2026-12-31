package front

import (
	"bytes"
	"go/ast"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// actions lists OnCompletion values. Index 3 is ClearState, never routable.
var actions = []string{"NoOp", "OptIn", "CloseOut", "", "UpdateApplication", "DeleteApplication"}

// Binding is one phase and action pair of a route.
type Binding struct {
	Create bool
	Action int
}

type directive struct {
	at       *ast.Comment
	kind     string // app method bare router wire clear sign
	bind     []Binding
	name     string // of the method or the signed transaction type
	sig      string // wire signature or "bare"
	trailing bool
	readonly bool
	empty    bool     // version-only clear
	allow    []string // see risks
}

type options struct {
	schema       map[string]*[2]int // explicit reservations by scope
	extra        int
	miss, action string // empty means unset, which traps
}

const prefix = "//tealgo:"

const preview = "this file has the form of the preview, and tealgo fix FILE rewrites it to that of today"

// versionForm finds the version that a directive names. The first language has none.
var versionForm = regexp.MustCompile(`^//tealgo:(?:app|lsig|package)(?: .*)? version=([^ ]*)`)

var number = `(0|[1-9][0-9]{0,8})`
var appForm = regexp.MustCompile(`^app(?: global=` + number + `,` + number + `)?(?: local=` + number + `,` + number +
	`)?(?: extra=` + number + `)?(?: miss=(trap|reject))?(?: action=(trap|reject))?$`)
var routeForm = regexp.MustCompile(`^(method|bare|wire) (create|call) ([A-Za-z,]+)(?: (.*))?$`)
var methodForm = regexp.MustCompile(`^(?:name=([^ ]*))?(?:(?:^| )(trailing=ignore))?(?:(?:^| )(readonly))?$`)

// directives reads every directive and reports the detached ones.
func (u *unit) directives(s *source) {
	attached := map[*ast.CommentGroup]bool{s.file.Doc: true}
	imported := s.Package != ""
	if imported {
		u.shared(s)
	} else {
		u.guard(func() { u.app(s.file.Doc) })
	}
	for _, d := range s.file.Decls {
		if f, ok := d.(*ast.FuncDecl); ok && f.Doc != nil {
			attached[f.Doc] = true
			for _, c := range f.Doc.List {
				if isAllow(c) {
					u.guard(func() { u.allowed(c, f) })
				} else if strings.HasPrefix(c.Text, prefix) && imported {
					u.report(c.Pos(), "E_DIRECTIVE", "a package has no entry points, call this function from one of the contract")
				} else if strings.HasPrefix(c.Text, prefix) {
					u.guard(func() { u.marks[f] = append(u.marks[f], u.directive(c)) })
				}
			}
			u.guard(func() { u.combine(f) })
		}
	}
	for _, d := range s.file.Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.TYPE {
			for _, spec := range g.Specs {
				if t, ok := spec.(*ast.TypeSpec).Type.(*ast.InterfaceType); ok {
					for _, m := range t.Methods.List {
						attached[m.Doc] = m.Doc != nil // see remoteName
					}
				}
			}
		}
	}
	for _, d := range s.file.Decls {
		if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
			u.excepted(g.Doc, g, attached)
			for _, spec := range g.Specs {
				u.excepted(spec.(*ast.ValueSpec).Doc, spec, attached)
			}
		}
	}
	for _, g := range s.file.Comments {
		for _, c := range g.List {
			at := u.files.PositionFor(c.Pos(), false).Offset
			before := bytes.TrimPrefix(s.Text[:at], []byte("\ufeff")) // the scanner skips the mark
			before = before[bytes.LastIndexByte(before, '\n')+1:]
			switch {
			case strings.HasPrefix(c.Text, prefix) && len(bytes.TrimSpace(before)) > 0:
				u.report(c.Pos(), "E_DIRECTIVE", "a directive needs its own line")
			case isAllow(c) && inside(s.file, c.Pos()) != nil:
				u.guard(func() {
					next := statement(inside(s.file, c.Pos()), c)
					if next == nil {
						u.fail(c.Pos(), "E_DIRECTIVE", "an exception stands before a statement, a function or a constant")
					}
					u.allowed(c, next)
				})
			case strings.HasPrefix(c.Text, prefix) && !attached[g]:
				u.report(c.Pos(), "E_DIRECTIVE", "directive is not attached to a function")
			}
		}
	}
}

func (u *unit) app(doc *ast.CommentGroup) {
	found := false
	if doc != nil {
		for _, c := range doc.List {
			if !strings.HasPrefix(c.Text, prefix) {
				continue
			}
			if c.Text == prefix+"lsig" && !found {
				found, u.signs, u.appAt = true, true, c.Pos()
				continue
			}
			if strings.HasPrefix(c.Text, prefix+"implements ") && found && !u.signs {
				u.implements(c)
				continue
			}
			if strings.HasPrefix(c.Text, prefix+"package") {
				u.fail(c.Pos(), "E_DIRECTIVE", "a package is built with a contract that imports it")
			}
			if reason := versioned(c); reason != "" {
				u.versionError(c.Pos(), reason)
				panic(bail{})
			}
			m := appForm.FindStringSubmatch(c.Text[len(prefix):])
			if m == nil || found {
				u.fail(c.Pos(), "E_DIRECTIVE", "expected one app directive with options in their documented order, or one lsig directive")
			}
			found = true
			u.appAt = c.Pos()
			atoi := func(s string) int { n, _ := strconv.Atoi(s); return n }
			for i, scope := range []string{"global", "local"} {
				if m[1+2*i] != "" {
					u.opts.schema[scope] = &[2]int{atoi(m[1+2*i]), atoi(m[2+2*i])}
				}
			}
			u.opts.extra, u.opts.miss, u.opts.action = atoi(m[5]), m[6], m[7]
		}
	}
	if !found {
		u.fail(u.start(), "E_DIRECTIVE", "missing //tealgo:app before the package clause")
	}
}

// versionError reports a file of another version. Then no other errors are shown.
func (u *unit) versionError(p token.Pos, reason string) {
	u.others = append(u.others, reason)
	u.report(p, "E_DIRECTIVE", "%s", reason)
}

// versioned tells why this compiler does not build a file whose directive names a
// version of the language, or returns "". TealGo has no number there yet.
func versioned(c *ast.Comment) string {
	m := versionForm.FindStringSubmatch(c.Text)
	if m == nil {
		return ""
	}
	switch m[1] {
	case "2":
		return preview
	case "1":
		return "this file is of a language before TealGo " + Language + " that is no longer built, write it in the forms of today"
	case Language:
		return "leave version=" + Language + " out, a file of TealGo " + Language + " names no version"
	}
	return "this compiler builds TealGo " + Language + ", which names no version, and not version " + m[1]
}

func (u *unit) directive(c *ast.Comment) directive {
	d := directive{at: c}
	text := c.Text[len(prefix):]
	bad := func(reason string) { u.fail(c.Pos(), "E_DIRECTIVE", "%s", reason) }
	if u.signs {
		return u.sign(d, text)
	}
	switch text {
	case "create":
		text = "method create NoOp"
	case "method":
		text = "method call NoOp"
	case "readonly":
		text = "method call NoOp readonly"
	case "router":
		d.kind = "router"
		return d
	case "clear", "clear version-only":
		d.kind, d.empty = "clear", text != "clear"
		return d
	}
	// The short forms take the options of the long one.
	if word, options, _ := strings.Cut(text, " "); options != "" && !strings.HasPrefix(options, "call ") && !strings.HasPrefix(options, "create ") {
		switch word {
		case "method":
			text = "method call NoOp " + options
		case "readonly":
			text = "method call NoOp " + options + " readonly"
		case "create":
			if name, more, _ := strings.Cut(options, " "); strings.HasPrefix(name, "name=") {
				if more != "" {
					bad("//tealgo:create takes no option besides name=NAME, any other needs //tealgo:method create NoOp " + options)
				}
				text = "method create NoOp " + options
			}
		}
	}
	m := routeForm.FindStringSubmatch(text)
	if m == nil {
		bad("unknown or malformed directive")
	}
	d.kind = m[1]
	create := m[2] == "create"
	for _, name := range strings.Split(m[3], ",") {
		n := slices.Index(actions, name)
		if name == "" || n < 0 {
			bad("unknown action " + strconv.Quote(name))
		}
		if create && n != 0 && n != 1 && n != 5 {
			bad(name + " cannot run on creation")
		}
		b := Binding{create, n}
		if slices.Contains(d.bind, b) {
			bad("repeated action " + name)
		}
		d.bind = append(d.bind, b)
	}
	rest := strings.HasSuffix(text, " ") || strings.Contains(text, "  ")
	switch d.kind {
	case "method":
		o := methodForm.FindStringSubmatch(m[4])
		if o == nil || rest {
			bad("unknown or misordered method option")
		}
		d.name, d.trailing, d.readonly = o[1], o[2] != "", o[3] != ""
		if strings.HasPrefix(m[4], "name=") && !methodName(d.name) {
			bad("invalid wire name")
		}
		if d.readonly && (create || len(d.bind) != 1 || d.bind[0].Action != 0) {
			bad("readonly is restricted to call NoOp")
		}
	case "bare":
		if m[4] != "" || rest {
			bad("bare routes take no options")
		}
	case "wire":
		if d.sig = m[4]; d.sig == "" || rest {
			bad("wire needs a signature or bare")
		}
	}
	return d
}

// combine checks the directives that share one function.
func (u *unit) combine(f *ast.FuncDecl) {
	marks := u.marks[f]
	if len(marks) < 2 {
		if len(marks) == 1 && marks[0].kind == "wire" {
			u.fail(marks[0].at.Pos(), "E_DIRECTIVE", "wire needs a preceding router directive")
		}
		return
	}
	first := marks[0]
	for _, d := range marks[1:] {
		ok := false
		switch first.kind {
		case "router":
			ok = d.kind == "wire"
		case "method", "bare":
			ok = d.kind == first.kind && d.name == first.name && d.trailing == first.trailing && d.readonly == first.readonly
		}
		if !ok {
			u.fail(d.at.Pos(), "E_DIRECTIVE", "directive conflicts with the preceding one")
		}
	}
}
