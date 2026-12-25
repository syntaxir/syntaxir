// The TypeScript backend of Exec IR (design 065) prints the functions of a
// module as methods of a TypeScript class over a target's implementation of the operations.
//
// The printed code is structured as the function is. A labeled block prints as a labeled block
// statement and an Exit to it as a labeled break; a block that declares locals prints in braces.
// An Exit or a Break of a loop prints as a break, and a Continue as a continue, labeled only when
// the loop is not the innermost one. Statements after a jump in the same block are not printed.
// Labels are unique in a printed function.
//
// Values follow the representation that keeps engines on small integers: bool is boolean, int is
// number (exact up to 2^53), i32 and u32 are numbers normalized with "| 0" and ">>> 0" after
// every operation that can leave their range (Math.imul for products), and u64 is bigint reduced
// with BigInt.asUintN. A function with several results returns them as an array, except a pair of
// the packed handle type and bool (Target.Packed), which is one value: the handle when the bool is
// true and undefined when it is false, and a pair whose second result is a failure (Target.Failure),
// which is one value too: the first result when the failure is null and the failure otherwise.
//
// Body prints grammar code at the Exec stage by the conventions of the TypeScript printer of the
// primitives instead (exec_body.go).

package print

import (
	"fmt"
	"strconv"
	"strings"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/code"
)

// Target is how printed code reaches the parser state and the operations of one TypeScript
// implementation.
type Target struct {
	// Op returns the TypeScript expression of a call of an operation, given the call (with its
	// immediate operand) and its printed arguments. A call without results may print as any
	// statement without its semicolon, or as nothing when Op returns "".
	Op func(c *code.Call, args []string) string
	// Stmt, if not nil, prints a call of an operation as statements of its own, given the call, its
	// printed arguments, the places it sets ("_" for a discarded result, none for a call without
	// results) and the declaration keyword of a Let ("const" or "let"; empty for a Set or a call
	// without results). Lines are separated by newlines and indented relative to the first. It
	// reports false to print the call with Op.
	Stmt func(c *code.Call, args []string, dst []string, decl string) (string, bool)
	// Packed, if not empty, is the handle type whose pairs with bool print as one value: the handle
	// when the bool is true, undefined when it is false. No handle of the type is undefined, and the
	// handle of a pair whose bool is false is read only to return or bind it with its bool. The bool
	// of a pair that a Let or a Set binds reads as a test of its handle and is not declared.
	Packed string
	// Failure, if not empty, is the handle type of failures whose pairs as the second of two results
	// print as one value: the first result when the failure is null, the failure otherwise. A failure
	// that is not null is an instance of the class FailClass, and no first result of a pair is one; the
	// first result of a pair whose failure is not null is read only to return or bind it with its
	// failure. The failure of a pair that a Let or a Set binds reads as a test of its first result and
	// is not declared. An operation (not a function) whose result is a failure makes one that is not null.
	Failure string
	// FailClass is the TypeScript class of the failures that are not null (Failure).
	FailClass string
	// Reg returns the TypeScript expression of the register name, which must be assignable.
	Reg func(name string) string
	// Move, if not nil, returns the expression that sets the register name to the printed value in
	// place of an assignment, or reports false to assign it: the position moves through the parser's
	// jump, which keeps the counter of logical units under block units (lib.ts, Parser.jump). A Set of
	// such a register sets nothing else.
	Move func(name, value string) (string, bool)
	// Handle returns the TypeScript type of the handle type name. It includes null (or undefined
	// for the packed type) when a handle of the type may be null.
	Handle func(name string) string
	// FuncName returns the name of the printed method name; nil keeps the name.
	FuncName func(name string) string
	// Source, if not empty, names the source of printed functions in their first comment line.
	Source string
	// Negate, if not nil, returns the TypeScript negation of a call of an operation that the operator !
	// applies to, given its printed arguments, as a comparison or an operand, or reports false to
	// print the operator.
	Negate func(c *code.Call, args []string) (string, bool)
	// Control, if not nil, is the control of the printing step, polled once for each statement and
	// expression printed (cancel.Control.Poll).
	Control *cancel.Control
	// Parts maps the handle types whose values the target holds in several locals, named after the
	// local with the suffix of each part, to their parts: a range of a stack of numbers x is xFrom and
	// xTo. A parameter of such a type prints as its parts, and so does a local of the type passed to a
	// function; an operation receives the local's name and prints the parts itself. Only locals and
	// parameters hold values of the types.
	Parts map[string][]Part
	// Self, if not empty, is the expression whose methods the functions of the module are; empty is
	// this.
	Self string
	// Zero, if not nil, returns the TypeScript value that a variable of the handle type name starts
	// with, or "" for null, which the type of the handle then includes (Handle).
	Zero func(name string) string
	// Bind, if not nil, maps parameters of the printed function to the TypeScript expressions that
	// stand for them, which the printed code reads in their place: a composition printed for one value
	// of a parameter, such as the invocation of one rule (a template), reads that value.
	Bind map[string]string
	// Generator prints the function as a generator method (function*) that yields numbers and
	// returns its result: the resumable form of a function, which yields what the functions it
	// resumes (Yields) yield.
	Generator bool
	// Yields, if not nil, reports whether the function name of the module, called by a generator
	// (Generator), is a generator too: the call prints as a yield* of it.
	Yields func(name string) bool
	// Call, if not nil, prints the call of the function callee of the module, given its arguments and the
	// call as it prints otherwise; it reports false to leave the call as it is.
	Call func(callee string, args []string, call string) (string, bool)
}

// Part is a part of a value that a target holds in several locals (Target.Parts): the suffix of the
// part's local and its TypeScript type.
type Part struct{ Suffix, Type string }

// Method returns the TypeScript method of the function f of the verified module m, indented for
// a class body by two spaces. Functions of the module are called as methods of this.
func Method(m *code.Module, f *code.Func, t *Target) (string, error) {
	p := &printer{m: m, t: t, f: f, labels: map[string]int{}, depth: 1, types: map[string]code.Type{}, partner: map[string]string{}}
	for _, x := range append(append([]code.Param(nil), f.Params...), f.Locals...) {
		p.types[x.Name] = x.Type
	}
	if err := p.pairs(); err != nil {
		return "", fmt.Errorf("tsgen: function %s: %v", f.Name, err)
	}
	if err := p.fn(); err != nil {
		return "", fmt.Errorf("tsgen: function %s: %v", f.Name, err)
	}
	return p.b.String(), nil
}

// Statements returns the statements of the body of the function f of the verified module m, without
// the function's declaration, indented by two spaces for each level of depth, for a function without
// locals or a labeled body that the caller wraps, such as a lowered action expression.
func Statements(m *code.Module, f *code.Func, t *Target, depth int) (string, error) {
	if len(f.Locals) > 0 || f.Body.Label != "" {
		return "", fmt.Errorf("tsgen: function %s: statements of a function with locals or a labeled body", f.Name)
	}
	p := &printer{m: m, t: t, f: f, labels: map[string]int{}, depth: depth, types: map[string]code.Type{}, partner: map[string]string{}}
	for _, x := range f.Params {
		p.types[x.Name] = x.Type
	}
	if err := p.pairs(); err != nil {
		return "", fmt.Errorf("tsgen: function %s: %v", f.Name, err)
	}
	p.stmts(f.Body)
	if p.err != nil {
		return "", fmt.Errorf("tsgen: function %s: %v", f.Name, p.err)
	}
	return p.b.String(), nil
}

type printer struct {
	// types holds the types of the locals declared so far; a later declaration of a name in a
	// sibling block replaces the earlier one, whose reads are printed by then.
	types  map[string]code.Type
	m      *code.Module
	t      *Target
	f      *code.Func
	b      strings.Builder
	depth  int
	labels map[string]int
	scope  []*frame
	err    error
	// partner maps the bool or the failure of a packed pair to the first result it tests.
	partner map[string]string
	// failed holds the failures of packed pairs that the statements being printed know to be not
	// null: those that the test of the enclosing if found so.
	failed map[string]bool
}

// packed reports whether the types are a packed pair: of the packed handle type and bool, or of any
// type and the failure type (failPair).
func (p *printer) packed(ts []code.Type) bool {
	return p.t.Packed != "" && len(ts) == 2 && ts[0] == code.THandle(p.t.Packed) && ts[1] == code.TBool || p.failPair(ts)
}

// failPair reports whether the types are a packed pair of a result and a failure.
func (p *printer) failPair(ts []code.Type) bool {
	return p.t.Failure != "" && len(ts) == 2 && ts[1] == code.THandle(p.t.Failure)
}

// isFailure reports whether the local name is the failure of a packed pair.
func (p *printer) isFailure(name string) bool {
	_, ok := p.partner[name]
	return ok && p.t.Failure != "" && p.types[name] == code.THandle(p.t.Failure)
}

// failTest returns the test that the packed value h holds a failure.
func (p *printer) failTest(h string) string { return h + " instanceof " + p.t.FailClass }

// failValue returns the expression of the failure f of a packed pair: its first result if the
// statements know the failure is not null, and otherwise the first result if it is a failure and null.
func (p *printer) failValue(f string) string {
	h := p.partner[f]
	if p.failed[f] {
		return h
	}
	return "(" + p.failTest(h) + " ? " + h + " : null)"
}

// packedCall reports whether x is a call whose results are a packed pair.
func (p *printer) packedCall(x code.Expr) bool {
	c, ok := x.(*code.Call)
	return ok && p.packed(p.results(c))
}

// pairs finds the bools of the packed pairs that Lets and Sets bind and checks that nothing else
// assigns them.
func (p *printer) pairs() error {
	var err error
	bind := func(h, b string) {
		if h == "" || b == "" {
			err = fmt.Errorf("a packed pair binds both its handle and its bool")
		} else if q, ok := p.partner[b]; ok && q != h {
			err = fmt.Errorf("the bool %s of a packed pair tests both %s and %s", b, q, h)
		}
		p.partner[b] = h
	}
	code.Walk(p.f.Body, func(st code.Stmt) {
		switch s := st.(type) {
		case *code.Let:
			if len(s.Names) == 2 && p.packedCall(s.Value) {
				bind(s.Names[0], s.Names[1])
			}
		case *code.Set:
			if len(s.Dst) == 2 && len(s.Values) == 1 && p.packedCall(s.Values[0]) {
				if s.Dst[0].Reg || s.Dst[1].Reg {
					err = fmt.Errorf("a packed pair is set to a register")
					return
				}
				bind(s.Dst[0].Name, s.Dst[1].Name)
			}
		}
	}, nil)
	code.Walk(p.f.Body, func(st code.Stmt) {
		if s, ok := st.(*code.Set); ok && !(len(s.Dst) == 2 && len(s.Values) == 1 && p.packedCall(s.Values[0])) {
			for _, d := range s.Dst {
				if _, ok := p.partner[d.Name]; ok && !d.Reg {
					err = fmt.Errorf("the bool %s of a packed pair is assigned alone", d.Name)
				}
			}
		}
	}, nil)
	for _, x := range p.f.Params {
		if _, ok := p.partner[x.Name]; ok {
			err = fmt.Errorf("the bool %s of a packed pair is a parameter", x.Name)
		}
	}
	return err
}

type frame struct {
	label, tsName string
	loop          bool
	used          bool
}

func (p *printer) line(format string, args ...any) {
	p.b.WriteString(strings.Repeat("  ", p.depth))
	fmt.Fprintf(&p.b, format, args...)
	p.b.WriteString("\n")
}

func (p *printer) name(n string) string {
	if p.t.FuncName != nil {
		return p.t.FuncName(n)
	}
	return strings.ReplaceAll(n, ".", "_")
}

func (p *printer) typ(t code.Type) string {
	switch t.Kind {
	case code.KBool:
		return "boolean"
	case code.KInt, code.KI32, code.KU32:
		return "number"
	case code.KU64:
		return "bigint"
	case code.KHandle:
		return p.t.Handle(t.Handle)
	}
	panic("tsgen: invalid type")
}

// zero returns the value that a variable of the type t starts with.
func (p *printer) zero(t code.Type) string {
	switch t.Kind {
	case code.KBool:
		return "false"
	case code.KU64:
		return "0n"
	case code.KHandle:
		if p.t.Zero != nil {
			if z := p.t.Zero(t.Handle); z != "" {
				return z
			}
		}
		return "null"
	}
	return "0"
}

// results returns the result types of the call c.
func (p *printer) results(c *code.Call) []code.Type {
	if c.Fn != nil {
		return p.m.HandleType(p.typeOf(c.Fn).Handle).Callable.Results
	}
	if o := p.m.Op(c.Callee); o != nil {
		return o.Results
	}
	return p.m.Func(c.Callee).Results
}

func (p *printer) resultType() string {
	switch len(p.f.Results) {
	case 0:
		return "void"
	case 1:
		return p.typ(p.f.Results[0])
	}
	if p.failPair(p.f.Results) {
		return p.typ(p.f.Results[0]) + " | " + p.t.FailClass
	}
	if p.packed(p.f.Results) {
		return p.typ(p.f.Results[0])
	}
	rs := make([]string, len(p.f.Results))
	for i, r := range p.f.Results {
		rs[i] = p.typ(r)
	}
	return "[" + strings.Join(rs, ", ") + "]"
}

func (p *printer) fn() error {
	f := p.f
	// A doc that starts with the function's name starts with its printed name.
	doc := strings.TrimSpace(f.Doc)
	if rest, ok := strings.CutPrefix(doc, f.Name+" "); ok {
		doc = p.name(f.Name) + " " + rest
	}
	for _, l := range strings.Split(doc, "\n") {
		if l != "" {
			p.line("// %s", l)
		}
	}
	source := "printed from Exec IR function " + f.Name
	if p.t.Source != "" {
		source += " of " + p.t.Source
	}
	if len(f.Features) > 0 {
		source += ", specialized for " + strings.Join(f.Features, ", ")
	}
	if f.Doc != "" {
		p.line("//")
	}
	p.line("// %s.", strings.ToUpper(source[:1])+source[1:])
	params := make([]string, len(f.Params))
	for i, x := range f.Params {
		if parts := p.parts(x.Type); parts != nil {
			var ps []string
			for _, q := range parts {
				ps = append(ps, x.Name+q.Suffix+": "+q.Type)
			}
			params[i] = strings.Join(ps, ", ")
			continue
		}
		params[i] = x.Name + ": " + p.typ(x.Type)
	}
	if p.t.Generator {
		p.line("*%s(%s): Generator<number, %s, void> {", p.name(f.Name), strings.Join(params, ", "), p.resultType())
	} else {
		p.line("%s(%s): %s {", p.name(f.Name), strings.Join(params, ", "), p.resultType())
	}
	p.depth++
	for _, l := range f.Locals {
		if _, ok := p.partner[l.Name]; ok {
			continue
		}
		if p.failFirst(l.Name) {
			// The first result of a packed pair with a failure holds the failure too.
			p.line("let %s: %s | %s = %s;", l.Name, p.typ(l.Type), p.t.FailClass, p.zero(l.Type))
			if !reads(f.Body.Stmts, l.Name) {
				p.line("void %s;", l.Name)
			}
			continue
		}
		p.line("let %s: %s = %s;", l.Name, p.typ(l.Type), p.zero(l.Type))
		if !reads(f.Body.Stmts, l.Name) {
			p.line("void %s;", l.Name)
		}
	}
	head := p.b.Len()
	if f.Body.Label == "" {
		p.stmts(f.Body)
	} else {
		p.block(f.Body)
	}
	// A part of a parameter that the body does not read, such as a part that only some specializations
	// read, is marked used, as an unread local is.
	var unread strings.Builder
	body := p.b.String()[head:]
	for _, x := range f.Params {
		for _, q := range p.parts(x.Type) {
			if name := x.Name + q.Suffix; !mentions(body, name) {
				fmt.Fprintf(&unread, "%svoid %s;\n", strings.Repeat("  ", p.depth), name)
			}
		}
	}
	if unread.Len() > 0 {
		out := p.b.String()
		p.b.Reset()
		p.b.WriteString(out[:head] + unread.String() + out[head:])
	}
	p.depth--
	p.line("}")
	return p.err
}

// mentions reports whether the printed code text names the identifier name.
func mentions(text, name string) bool {
	for i := 0; ; {
		j := strings.Index(text[i:], name)
		if j < 0 {
			return false
		}
		j += i
		end := j + len(name)
		if (j == 0 || !isIdentByte(text[j-1])) && (end == len(text) || !isIdentByte(text[end])) {
			return true
		}
		i = end
	}
}

func isIdentByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func reads(ss []code.Stmt, name string) bool {
	found := false
	code.Walk(&code.Block{Stmts: ss}, nil, func(x code.Expr) {
		if l, ok := x.(*code.Local); ok && l.Name == name {
			found = true
		}
	})
	return found
}

// hasCall reports whether x calls an operation or a function.
func hasCall(x code.Expr) bool {
	found := false
	code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: x}}}, nil, func(e code.Expr) {
		if _, ok := e.(*code.Call); ok {
			found = true
		}
	})
	return found
}

func assigns(ss []code.Stmt, name string) bool {
	found := false
	code.Walk(&code.Block{Stmts: ss}, func(st code.Stmt) {
		if s, ok := st.(*code.Set); ok {
			for _, d := range s.Dst {
				if !d.Reg && d.Name == name {
					found = true
				}
			}
		}
	}, nil)
	return found
}

// label returns a TypeScript label for the Exec IR label l that no other block or loop of the
// function has and that is not a reserved word.
func (p *printer) label(l string) string {
	p.labels[l]++
	name := l
	if reserved[l] {
		name += "_"
	}
	if n := p.labels[l]; n > 1 {
		return name + "_" + strconv.Itoa(n)
	}
	return name
}

// reserved holds the reserved words of JavaScript and TypeScript that cannot be labels.
var reserved = map[string]bool{}

func init() {
	for _, w := range strings.Fields("await break case catch class const continue debugger default delete do else enum " +
		"export extends false finally for function if implements import in instanceof interface let new null package " +
		"private protected public return static super switch this throw true try typeof var void while with yield") {
		reserved[w] = true
	}
}

func jumps(st code.Stmt) bool {
	switch st.(type) {
	case *code.Exit, *code.Break, *code.Continue, *code.Return:
		return true
	}
	return false
}

func declares(b *code.Block) bool {
	for _, st := range b.Stmts {
		if _, ok := st.(*code.Let); ok {
			return true
		}
	}
	return false
}

// stmts prints the statements of b in the current block statement.
func (p *printer) stmts(b *code.Block) {
	for i, st := range b.Stmts {
		if l, ok := st.(*code.Let); ok {
			p.let(l, b.Stmts[i+1:])
		} else {
			p.stmt(st)
		}
		if jumps(st) {
			break
		}
	}
}

// block prints a nested block: as a labeled block statement if a printed jump names its label, in
// braces if it declares locals, and in place otherwise.
func (p *printer) block(b *code.Block) {
	fr := &frame{label: b.Label}
	labeled := b.Label != "" && exitsTo(b.Stmts, b.Label)
	if labeled {
		fr.tsName = p.label(b.Label)
	}
	p.scope = append(p.scope, fr)
	defer func() { p.scope = p.scope[:len(p.scope)-1] }()
	switch {
	case labeled:
		p.line("%s: {", fr.tsName)
	case declares(b):
		p.line("{")
	default:
		p.stmts(b)
		return
	}
	p.depth++
	p.stmts(b)
	p.depth--
	p.line("}")
}

// exitsTo reports whether a statement of ss that is printed (not after a jump in its block) exits
// to the label.
func exitsTo(ss []code.Stmt, label string) bool {
	for _, st := range ss {
		switch s := st.(type) {
		case *code.Exit:
			return s.Label == label
		case *code.Block:
			if exitsTo(s.Stmts, label) {
				return true
			}
		case *code.Loop:
			if exitsTo(s.Body.Stmts, label) {
				return true
			}
		case *code.If:
			if exitsTo(s.Then.Stmts, label) || s.Else != nil && exitsTo(s.Else.Stmts, label) {
				return true
			}
		case *code.Protect:
			// The verifier keeps exits out of a cleanup.
			if exitsTo(s.Body.Stmts, label) {
				return true
			}
		}
		if jumps(st) {
			return false
		}
	}
	return false
}

func (p *printer) let(l *code.Let, rest []code.Stmt) {
	if len(l.Names) == 2 && p.packedCall(l.Value) {
		p.letPacked(l, rest)
		return
	}
	kw := "const"
	names := make([]string, len(l.Names))
	bound := false
	var unread []string
	for i, n := range l.Names {
		switch {
		case reads(rest, n):
			names[i], bound = n, true
			if assigns(rest, n) {
				kw = "let"
			}
		case assigns(rest, n):
			names[i], bound, kw = n, true, "let"
			unread = append(unread, n)
		}
	}
	if c, ok := l.Value.(*code.Call); ok && len(l.Names) > 1 {
		rs := p.results(c)
		for i, n := range l.Names {
			p.types[n] = rs[i]
		}
	} else {
		p.types[l.Names[0]] = p.typeOf(l.Value)
	}
	if c, ok := l.Value.(*code.Call); ok && bound {
		dst := make([]string, len(names))
		for i, n := range names {
			dst[i] = n
			if n == "" {
				dst[i] = "_"
			}
		}
		if p.opStmt(c, dst, kw) {
			for _, n := range unread {
				p.line("void %s;", n)
			}
			return
		}
	}
	v := p.expr(l.Value, 0)
	switch {
	case !bound && !hasCall(l.Value):
		// Nothing reads the value and computing it has no effect.
	case !bound:
		p.line("%s;", v)
	case len(names) == 1 && kw == "let" && p.types[names[0]].Kind == code.KHandle:
		// A local that is assigned later has the type of the handle, not the narrower type that
		// TypeScript would infer from its first value (a number for an int constant of a value).
		p.line("let %s: %s = %s;", names[0], p.typ(p.types[names[0]]), v)
	case len(names) == 1:
		p.line("%s %s = %s;", kw, names[0], v)
	default:
		p.line("%s [%s] = %s;", kw, strings.Join(names, ", "), v)
	}
	for _, n := range unread {
		p.line("void %s;", n)
	}
}

// letPacked prints a Let of a packed pair as a declaration of its handle.
func (p *printer) letPacked(l *code.Let, rest []code.Stmt) {
	h, b := l.Names[0], l.Names[1]
	rs := p.results(l.Value.(*code.Call))
	p.types[h], p.types[b] = rs[0], rs[1]
	read := reads(rest, h) || reads(rest, b)
	assigned := assigns(rest, h) || assigns(rest, b)
	v := p.expr(l.Value, 0)
	switch {
	case !read && !assigned:
		p.line("%s;", v)
	case assigned:
		p.line("let %s = %s;", h, v)
		if !read {
			p.line("void %s;", h)
		}
	default:
		p.line("const %s = %s;", h, v)
	}
}

// opStmt prints the call c of an operation with Target.Stmt, if it takes the call, and reports
// whether it did.
func (p *printer) opStmt(c *code.Call, dst []string, decl string) bool {
	if p.t.Stmt == nil || p.m.Op(c.Callee) == nil {
		return false
	}
	s, ok := p.t.Stmt(c, p.args(c), dst, decl)
	if ok {
		p.lines(s)
	}
	return ok
}

// lines prints the lines of s at the current depth.
func (p *printer) lines(s string) {
	if s == "" {
		return
	}
	for _, l := range strings.Split(s, "\n") {
		p.line("%s", l)
	}
}

// parts returns the parts of the values of t that the target holds in several locals, or nil.
func (p *printer) parts(t code.Type) []Part {
	if t.Kind != code.KHandle {
		return nil
	}
	return p.t.Parts[t.Handle]
}

func (p *printer) args(c *code.Call) []string {
	args := make([]string, len(c.Args))
	for i, a := range c.Args {
		args[i] = p.expr(a, 0)
	}
	return args
}

func (p *printer) stmt(st code.Stmt) {
	p.t.Control.Poll()
	switch s := st.(type) {
	case *code.Block:
		p.block(s)
	case *code.Loop:
		p.loop(s)
	case *code.If:
		if s.Init != nil {
			p.line("%s;", p.set(s.Init))
		}
		p.ifStmt(s, "if")
	case *code.Protect:
		p.line("try {")
		p.depth++
		p.stmts(s.Body)
		p.depth--
		p.line("} finally {")
		p.depth++
		p.stmts(s.Finally)
		p.depth--
		p.line("}")
	case *code.Set:
		if m, ok := p.move(s); ok {
			p.line("%s;", m)
			return
		}
		if c, ok := s.Values[0].(*code.Call); ok && len(s.Values) == 1 && !p.packedCall(c) && p.opStmt(c, p.places(s), "") {
			return
		}
		p.line("%s;", p.set(s))
	case *code.Do:
		if p.opStmt(s.Call, nil, "") {
			return
		}
		if x := p.expr(s.Call, 0); x != "" {
			p.lines(x + ";")
		}
	case *code.Exit:
		p.jump(s.Label, "")
	case *code.Break:
		p.jump(s.Label, "break")
	case *code.Continue:
		p.jump(s.Label, "continue")
	case *code.Return:
		if p.packed(p.f.Results) && len(s.Values) == 2 {
			p.line("return %s;", p.packedValue(s.Values[0], s.Values[1]))
			return
		}
		switch len(s.Values) {
		case 0:
			p.line("return;")
		case 1:
			p.line("return %s;", p.expr(s.Values[0], 0))
		default:
			vals := make([]string, len(s.Values))
			for i, x := range s.Values {
				vals[i] = p.expr(x, 0)
			}
			p.line("return [%s];", strings.Join(vals, ", "))
		}
	case *code.Assert:
		p.line("if (!(%s)) throw new Error(%q);", p.expr(s.Cond, 0), "assertion failed: "+s.Msg)
	case *code.Comment:
		p.line("// %s", s.Text)
	default:
		panic(fmt.Sprintf("tsgen: statement %T", st))
	}
}

func (p *printer) jump(l, kw string) {
	inner := true
	for i := len(p.scope) - 1; i >= 0; i-- {
		fr := p.scope[i]
		if fr.label == l {
			switch {
			case fr.loop && kw == "continue":
			case fr.loop:
				kw = "break"
			default:
				fr.used = true
				p.line("break %s;", fr.tsName)
				return
			}
			if inner {
				p.line("%s;", kw)
				return
			}
			fr.used = true
			p.line("%s %s;", kw, fr.tsName)
			return
		}
		if fr.loop {
			inner = false
		}
	}
	panic("tsgen: jump to " + l + " outside it")
}

func (p *printer) loop(s *code.Loop) {
	fr := &frame{label: s.Label, tsName: p.label(s.Label), loop: true}
	p.scope = append(p.scope, fr)
	mark := p.b.Len()
	var head string
	switch {
	case s.Init != nil || s.Post != nil:
		init, cond, post := "", "", ""
		if s.Init != nil {
			init = p.set(s.Init)
		}
		if s.Cond != nil {
			cond = " " + p.expr(s.Cond, 0)
		}
		if s.Post != nil {
			post = " " + p.set(s.Post)
		}
		head = "for (" + init + ";" + cond + ";" + post + ")"
	case s.Cond != nil:
		head = "while (" + p.expr(s.Cond, 0) + ")"
	default:
		head = "for (;;)"
	}
	p.line("%s {", head)
	p.depth++
	p.blockBody(s.Body)
	p.depth--
	p.line("}")
	p.scope = p.scope[:len(p.scope)-1]
	if fr.used {
		text := p.b.String()
		p.b.Reset()
		p.b.WriteString(text[:mark] + strings.Repeat("  ", p.depth) + fr.tsName + ":\n" + text[mark:])
	}
}

// blockBody prints a block that is the body of a statement with braces of its own: a loop or a
// branch.
func (p *printer) blockBody(b *code.Block) {
	if b.Label != "" {
		p.block(b)
		return
	}
	p.stmts(b)
}

// constCond reports whether the target library prints the condition of s as a constant, and which.
func (p *printer) constCond(s *code.If) (value, ok bool) {
	switch p.expr(s.Cond, 0) {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}

func (p *printer) ifStmt(s *code.If, kw string) {
	if v, ok := p.constCond(s); ok {
		// One branch stays, with no test.
		if v {
			p.blockBody(s.Then)
		} else if s.Else != nil {
			p.blockBody(s.Else)
		}
		return
	}
	p.line("%s (%s) {", kw, p.expr(s.Cond, 0))
	p.depth++
	if f := p.failCond(s.Cond); f != "" && !assigns(s.Then.Stmts, f) && !assigns(s.Then.Stmts, p.partner[f]) && !p.failed[f] {
		// In the branch the failure is not null, and the first result holds it.
		if p.failed == nil {
			p.failed = map[string]bool{}
		}
		p.failed[f] = true
		p.blockBody(s.Then)
		delete(p.failed, f)
	} else {
		p.blockBody(s.Then)
	}
	p.depth--
	if s.Else != nil && len(s.Else.Stmts) == 1 && s.Else.Label == "" {
		if e, ok := s.Else.Stmts[0].(*code.If); ok && e.Init == nil {
			if _, folded := p.constCond(e); folded {
				p.line("} else {")
				p.depth++
				p.blockBody(s.Else)
				p.depth--
				p.line("}")
				return
			}
			p.ifStmt(e, "} else if")
			return
		}
	}
	if s.Else != nil {
		p.line("} else {")
		p.depth++
		p.blockBody(s.Else)
		p.depth--
	}
	p.line("}")
}

// failCond returns the failure of a packed pair that the condition c tests to be not null, or "".
func (p *printer) failCond(c code.Expr) string {
	if f, ok := p.failCompare(c); ok && f.Op == "!=" {
		return f.X.(*code.Local).Name
	}
	return ""
}

// failCompare reports whether x compares the failure of a packed pair with null, with the failure
// on the left.
func (p *printer) failCompare(x code.Expr) (*code.Binary, bool) {
	b, ok := x.(*code.Binary)
	if !ok || b.Op != "==" && b.Op != "!=" {
		return nil, false
	}
	l, y := b.X, b.Y
	if _, ok := l.(*code.Local); !ok {
		l, y = y, l
	}
	f, ok := l.(*code.Local)
	if !ok || !p.isFailure(f.Name) {
		return nil, false
	}
	if c, ok := y.(*code.Const); !ok || c.Value != nil {
		return nil, false
	}
	return &code.Binary{Op: b.Op, X: f, Y: y}, true
}

// failFirst reports whether the local name is the first result of a packed pair with a failure.
func (p *printer) failFirst(name string) bool {
	for f, h := range p.partner {
		if h == name && p.isFailure(f) {
			return true
		}
	}
	return false
}

// packedValue returns the packed value of the pair h, b.
func (p *printer) packedValue(h, b code.Expr) string {
	if p.failPair(p.f.Results) {
		return p.packedFailure(h, b)
	}
	if c, ok := code.Fold(b); ok {
		if c.Value.(bool) {
			return p.expr(h, 0)
		}
		return "undefined"
	}
	if lb, ok := b.(*code.Local); ok {
		if lh, ok := h.(*code.Local); ok && p.partner[lb.Name] == lh.Name {
			return lh.Name
		}
	}
	return p.expr(b, 2) + " ? " + p.expr(h, 2) + " : undefined"
}

// packedFailure returns the packed value of the pair of the result h and the failure f.
func (p *printer) packedFailure(h, f code.Expr) string {
	if c, ok := f.(*code.Const); ok && c.Value == nil {
		return p.expr(h, 0)
	}
	if lf, ok := f.(*code.Local); ok {
		if lh, ok := h.(*code.Local); ok && p.partner[lf.Name] == lh.Name {
			return lh.Name
		}
	}
	if c, ok := h.(*code.Const); ok && c.Value == nil {
		// A failure that is null leaves the null result.
		return p.expr(f, 0)
	}
	// The failure is evaluated first, and the result only if the failure is null, so the result
	// must read and write no state.
	if !p.stateless(h) && p.err == nil {
		p.err = fmt.Errorf("the result of a packed pair with a failure reads or writes state")
	}
	if c, ok := f.(*code.Call); ok && c.Fn == nil && p.m.Op(c.Callee) != nil {
		// An operation makes a failure that is not null (Target.Failure).
		return p.expr(f, 0)
	}
	return paren(p.expr(f, 2)+" ?? "+p.expr(h, 2), 1, 0)
}

// stateless reports whether x calls only operations that read and write no state.
func (p *printer) stateless(x code.Expr) bool {
	ok := true
	code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: x}}}, nil, func(e code.Expr) {
		if c, isCall := e.(*code.Call); isCall {
			o := p.m.Op(c.Callee)
			if c.Fn != nil || o == nil || len(o.Reads) > 0 || len(o.Writes) > 0 {
				ok = false
			}
		}
	})
	return ok
}

// places returns the printed places of the Set s, with "_" for a discarded result.
func (p *printer) places(s *code.Set) []string {
	dst := p.dst(s)
	for i, d := range dst {
		if d == "" {
			dst[i] = "_"
		}
	}
	return dst
}

func (p *printer) dst(s *code.Set) []string {
	dst := make([]string, len(s.Dst))
	for i, d := range s.Dst {
		switch {
		case d.Name == "":
		case d.Reg:
			dst[i] = p.t.Reg(d.Name)
		default:
			dst[i] = d.Name
		}
	}
	return dst
}

// move returns the expression that Target.Move prints for the Set s of a register, and reports whether
// it prints one.
func (p *printer) move(s *code.Set) (string, bool) {
	if p.t.Move == nil {
		return "", false
	}
	for _, d := range s.Dst {
		if !d.Reg {
			continue
		}
		if len(s.Dst) != 1 || len(s.Values) != 1 {
			if _, ok := p.t.Move(d.Name, ""); ok {
				panic(fmt.Sprintf("tsgen: register %s moves in a Set of %d places", d.Name, len(s.Dst)))
			}
			continue
		}
		return p.t.Move(d.Name, p.expr(s.Values[0], 0))
	}
	return "", false
}

func (p *printer) set(s *code.Set) string {
	if m, ok := p.move(s); ok {
		return m
	}
	dst := p.dst(s)
	if len(dst) == 2 && len(s.Values) == 1 && p.packedCall(s.Values[0]) {
		return dst[0] + " = " + p.expr(s.Values[0], 0)
	}
	vals := make([]string, len(s.Values))
	for i, x := range s.Values {
		vals[i] = p.expr(x, 0)
	}
	if len(dst) == 1 {
		if dst[0] == "" {
			return vals[0]
		}
		if b, ok := s.Values[0].(*code.Binary); ok && !s.Dst[0].Reg && s.Values[0] != nil {
			if l, ok := b.X.(*code.Local); ok && l.Name == s.Dst[0].Name && (b.Op == "+" || b.Op == "-") {
				if c, ok := b.Y.(*code.Const); ok && c.Type == code.TInt && c.Value == int64(1) {
					return dst[0] + b.Op + b.Op
				}
			}
		}
		return dst[0] + " = " + vals[0]
	}
	if len(vals) == 1 {
		return "[" + strings.Join(dst, ", ") + "] = " + vals[0]
	}
	return "[" + strings.Join(dst, ", ") + "] = [" + strings.Join(vals, ", ") + "]"
}

// Precedences of JavaScript's binary operators.
var prec = map[string]int{
	"||": 1, "&&": 2, "|": 3, "^": 4, "&": 5,
	"===": 6, "!==": 6, "<": 7, "<=": 7, ">": 7, ">=": 7,
	"<<": 8, ">>": 8, ">>>": 8, "+": 9, "-": 9, "*": 10, "/": 10, "%": 10,
}

func paren(s string, n, outer int) string {
	if n < outer {
		return "(" + s + ")"
	}
	return s
}

func (p *printer) typeOf(x code.Expr) code.Type {
	switch x := x.(type) {
	case *code.Const:
		return x.Type
	case *code.Local:
		if t, ok := p.types[x.Name]; ok {
			return t
		}
	case *code.Reg:
		for _, r := range p.m.Registers {
			if r.Name == x.Name {
				return r.Type
			}
		}
	case *code.Unary:
		return p.typeOf(x.X)
	case *code.Binary:
		switch x.Op {
		case "==", "!=", "<", "<=", ">", ">=", "&&", "||":
			return code.TBool
		}
		return p.typeOf(x.X)
	case *code.Convert:
		return x.To
	case *code.Call:
		return p.results(x)[0]
	case *code.Feature:
		return code.TBool
	}
	panic(fmt.Sprintf("tsgen: no type for %T", x))
}

// expr returns the TypeScript expression of x where an operator of precedence outer encloses it.
// An operator or a conversion of constants prints as its value.
func (p *printer) expr(x code.Expr, outer int) string {
	p.t.Control.Poll()
	if c, ok := code.Fold(x); ok {
		x = c
	}
	switch x := x.(type) {
	case *code.Const:
		s := constant(x)
		if strings.HasPrefix(s, "-") {
			return paren(s, 11, outer)
		}
		return s
	case *code.Local:
		if p.isFailure(x.Name) {
			return p.failValue(x.Name)
		}
		if h, ok := p.partner[x.Name]; ok {
			return paren(h+" !== undefined", 6, outer)
		}
		if v, ok := p.t.Bind[x.Name]; ok {
			return v
		}
		return x.Name
	case *code.Reg:
		return p.t.Reg(x.Name)
	case *code.Feature:
		panic("tsgen: feature " + x.Name + " in a printed function; specialize it first")
	case *code.Unary:
		if x.Op == "!" {
			if c, ok := x.X.(*code.Call); ok && p.t.Negate != nil && p.m.Op(c.Callee) != nil {
				if s, ok := p.t.Negate(c, p.args(c)); ok {
					return paren(s, 6, outer)
				}
			}
			if l, ok := x.X.(*code.Local); ok {
				if h, ok := p.partner[l.Name]; ok {
					return paren(h+" === undefined", 6, outer)
				}
			}
			s := p.expr(x.X, 12)
			// The negation of a condition that the target prints as a constant is a constant.
			switch s {
			case "true":
				return "false"
			case "false":
				return "true"
			}
			return "!" + s
		}
		t := p.typeOf(x.X)
		neg := "-" + p.expr(x.X, 12)
		switch t.Kind {
		case code.KI32:
			return paren(paren(neg, 11, 3)+" | 0", 3, outer)
		case code.KU32:
			return paren(paren(neg, 11, 8)+" >>> 0", 8, outer)
		case code.KU64:
			return "BigInt.asUintN(64, " + neg + ")"
		}
		return paren(neg, 11, outer)
	case *code.Binary:
		return p.binary(x, outer)
	case *code.Convert:
		return p.convert(p.typeOf(x.X), x.To, x.X, outer)
	case *code.Call:
		args := p.args(x)
		if x.Fn != nil {
			// The application of a callable handle, which a TypeScript target holds as a function.
			return p.expr(x.Fn, 12) + "(" + strings.Join(args, ", ") + ")"
		}
		if p.m.Op(x.Callee) != nil {
			s := p.t.Op(x, args)
			if outer > 0 && !code.Atomic(s) {
				s = "(" + s + ")"
			}
			return s
		}
		for i, a := range x.Args {
			t := p.typeOf(a)
			parts := p.parts(t)
			if parts == nil {
				continue
			}
			l, ok := a.(*code.Local)
			if !ok {
				if p.err == nil {
					p.err = fmt.Errorf("an argument of the type %s held in parts is not a local", t.Handle)
				}
				continue
			}
			var ps []string
			for _, q := range parts {
				ps = append(ps, l.Name+q.Suffix)
			}
			args[i] = strings.Join(ps, ", ")
		}
		self := "this"
		if p.t.Self != "" {
			self = p.t.Self
		}
		call := self + "." + p.name(x.Callee) + "(" + strings.Join(args, ", ") + ")"
		if p.t.Call != nil {
			if c, ok := p.t.Call(x.Callee, args, call); ok {
				return c
			}
		}
		if p.t.Generator && p.t.Yields != nil && p.t.Yields(x.Callee) {
			return "(yield* " + call + ")"
		}
		return call
	}
	panic(fmt.Sprintf("tsgen: expression %T", x))
}

func (p *printer) binary(x *code.Binary, outer int) string {
	if c, ok := p.failCompare(x); ok {
		f := c.X.(*code.Local).Name
		test := p.failTest(p.partner[f])
		if p.failed[f] {
			test = "true"
		}
		if c.Op == "==" {
			return paren("!("+test+")", 12, outer)
		}
		return paren(test, 7, outer)
	}
	t := p.typeOf(x.X)
	op := x.Op
	switch op {
	case "==":
		op = "==="
	case "!=":
		op = "!=="
	}
	n := prec[op]
	plain := func() string {
		return paren(p.expr(x.X, n)+" "+op+" "+p.expr(x.Y, n+1), n, outer)
	}
	if op == "&&" {
		// An operand that the target library prints as true leaves the other alone.
		if p.expr(x.X, n) == "true" {
			return p.expr(x.Y, outer)
		}
		if p.expr(x.Y, n+1) == "true" {
			return p.expr(x.X, outer)
		}
	}
	switch op {
	case "&&", "||":
		// An operand that the target prints as a constant decides the result or drops out, where that
		// leaves out no evaluation: the left operand is always evaluated.
		absorb, unit := "false", "true"
		if op == "||" {
			absorb, unit = "true", "false"
		}
		l := p.expr(x.X, n)
		switch l {
		case absorb:
			return absorb // the right operand is never evaluated
		case unit:
			return p.expr(x.Y, outer)
		}
		r := p.expr(x.Y, n+1)
		if r == unit {
			return p.expr(x.X, outer)
		}
		return paren(l+" "+op+" "+r, n, outer)
	case "===", "!==", "<", "<=", ">", ">=":
		return plain()
	}
	switch t.Kind {
	case code.KInt:
		if op == "/" {
			return "Math.trunc(" + p.expr(x.X, 10) + " / " + p.expr(x.Y, 11) + ")"
		}
		return plain()
	case code.KI32:
		switch op {
		case "*":
			return "Math.imul(" + p.expr(x.X, 0) + ", " + p.expr(x.Y, 0) + ")"
		case "&", "|", "^", "<<", ">>":
			return plain()
		}
		// +, -, /, %: the result of the number operation, truncated to 32 bits.
		return paren(paren(p.expr(x.X, n)+" "+op+" "+p.expr(x.Y, n+1), n, 3)+" | 0", 3, outer)
	case code.KU32:
		switch op {
		case "*":
			return paren("Math.imul("+p.expr(x.X, 0)+", "+p.expr(x.Y, 0)+") >>> 0", 8, outer)
		case ">>":
			return paren(p.expr(x.X, 8)+" >>> "+p.expr(x.Y, 9), 8, outer)
		case "%":
			return plain()
		}
		return paren(paren(p.expr(x.X, n)+" "+op+" "+p.expr(x.Y, n+1), n, 8)+" >>> 0", 8, outer)
	case code.KU64:
		switch op {
		case "/", "%", "&", "|", "^", ">>":
			return plain()
		}
		return "BigInt.asUintN(64, " + p.expr(x.X, n) + " " + op + " " + p.expr(x.Y, n+1) + ")"
	}
	return plain()
}

func (p *printer) convert(from, to code.Type, x code.Expr, outer int) string {
	if from == to {
		return p.expr(x, outer)
	}
	if from.Kind == code.KU64 {
		v := p.expr(x, 0)
		switch to.Kind {
		case code.KInt:
			return "Number(BigInt.asIntN(64, " + v + "))"
		case code.KI32:
			return "Number(BigInt.asIntN(32, " + v + "))"
		case code.KU32:
			return "Number(BigInt.asUintN(32, " + v + "))"
		}
	}
	switch to.Kind {
	case code.KInt:
		return p.expr(x, outer)
	case code.KI32:
		return paren(p.expr(x, 4)+" | 0", 3, outer)
	case code.KU32:
		return paren(p.expr(x, 9)+" >>> 0", 8, outer)
	case code.KU64:
		return "BigInt.asUintN(64, BigInt(" + p.expr(x, 0) + "))"
	}
	panic("tsgen: conversion to " + to.String())
}

func constant(c *code.Const) string {
	switch c.Type.Kind {
	case code.KBool:
		return strconv.FormatBool(c.Value.(bool))
	case code.KU64:
		return strconv.FormatUint(c.Value.(uint64), 10) + "n"
	case code.KHandle:
		return "null"
	}
	return fmt.Sprint(c.Value)
}
