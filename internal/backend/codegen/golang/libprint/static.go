package libprint

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/library"
)

// StaticOperators returns the Go source of the functions of one static Operators Rule
// (compose.StaticOperators) for a generated parser: the specialized functions of the requests reqs
// of the library l, printed as functions of the parser's package over the operations as the node
// library, or the typed library if typed, implements them (goTarget). The functions take the parser
// as their first parameter. The line numbered n of the rule runs as the call run(n)(p) of the
// function of its expression (opr.runLine), and the trivia as skip(p). The parser counts its logical
// units with block units if blockUnits (libgo, Block Units): its checks read the counter with the
// position, and its moves of the position go through Jump; otherwise they read Units and set the
// position, as the rest of the parser does. A name that the source takes
// from the library is unqualified, as the rest of the parser's source is before the generator
// qualifies it.
func StaticOperators(l *library.Library, reqs []int, typed, blockUnits bool, run func(line int) string, skip string) (string, error) {
	if l == nil || l.Funcs == nil {
		return "", fmt.Errorf("internal error: the library of the static Operators Rule functions is not specialized")
	}
	own := map[string]bool{}
	for _, i := range reqs {
		own[l.Requests[i].Name] = true
	}
	t := goTarget(goSpec{typed: typed})
	recv := "p *Parser"
	if typed {
		recv = "p *TParser"
	}
	t.Recv, t.Params = "", recv
	// The parser's package names a stored node by its alias in the library.
	handle := t.Handle
	t.Handle = func(name string) string { return strings.ReplaceAll(handle(name), "valueimpl.Node", "StoredNode") }
	t.FuncName = func(name string) string { return name }
	if !blockUnits {
		t.Move = nil
	}
	t.Call = func(name string, args []string) (string, bool) {
		switch {
		case own[name]:
			return name + "(" + strings.Join(append([]string{"p"}, args...), ", ") + ")", true
		case name == "reset":
			return "p.Reset(" + strings.Join(args, ", ") + ")", true
		}
		panic("libprint: a static Operators Rule function calls " + name + ", which it does not print")
	}
	op := t.Op
	t.Op = func(c *code.Call, a []string) string {
		switch c.Callee {
		case "opr.runLine":
			return run(c.Imm.(int)) + "(p)"
		case "units.check":
			if blockUnits {
				return "if p.Units+uint64(p.Pos-p.Adj) > p.UnitsCheck {\np.PollUnits()\n}"
			}
			return "if p.Units > p.UnitsCheck {\np.PollUnits()\n}"
		}
		return op(c, a)
	}
	stmt := t.Stmt
	t.Stmt = func(c *code.Call, a []string, dst []string, define bool) (string, bool) {
		if c.Callee == "opr.skip" {
			if skip == "" {
				panic("libprint: a static Operators Rule without trivia skips it")
			}
			o := " = "
			if define {
				o = " := "
			}
			return fmt.Sprintf("_, %s%s%s(p)", dst[0], o, skip), true
		}
		return stmt(c, a, dst, define)
	}
	var b strings.Builder
	for _, i := range reqs {
		f := code.CloneFunc(l.Funcs[i])
		src, err := print.Func(l.Module, f, t)
		if err != nil {
			return "", err
		}
		b.WriteString("\n" + src)
	}
	return b.String(), nil
}
