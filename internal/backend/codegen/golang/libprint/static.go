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
// function of its expression (opr.runLine), and the trivia as skip(p). A name that the source takes
// from the library is unqualified, as the rest of the parser's source is before the generator
// qualifies it.
func StaticOperators(l *library.Library, reqs []int, typed bool, run func(line int) string, skip string) (string, error) {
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
		case "depth.enter":
			// The parser's package reaches the nesting peak through the library's exported entry.
			return "p.Enter()"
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
		if strings.HasPrefix(l.Requests[i].Fn, "operatorsLevel") {
			src, err = deepLevelEntry(src, typed)
			if err != nil {
				return "", err
			}
		}
		b.WriteString("\n" + src)
	}
	return b.String(), nil
}

// deepLevelEntry returns the source of the printed level function of an Operators Rule (operatorsLevel or
// operatorsLevelTyped, of the typed library if typed) with the handover of design record 094 at its entry: past the threshold the level
// runs in the library's resumable form (DeepOperatorsRuleLevel), as the library's own calls of a level
// do (operatorsRuleLevelAt), so that the level and every level that it nests run on the frame stack.
// The check comes before the level takes its nesting level, as there.
func deepLevelEntry(src string, typed bool) (string, error) {
	head := "(p *Parser, r *Rule, min int) (*StoredNode, bool) {\n"
	if typed {
		head = "(p *TParser, r *TRule, min int) (any, bool) {\n"
	}
	i := strings.Index(src, head)
	if i < 0 || strings.Count(src, head) != 1 {
		return "", fmt.Errorf("internal error: the level function of a static Operators Rule has no signature %q", head)
	}
	i += len(head)
	return src[:i] + "\tif p.DeepPast() {\n\t\treturn p.DeepOperatorsRuleLevel(r, min)\n\t}\n" + src[i:], nil
}
