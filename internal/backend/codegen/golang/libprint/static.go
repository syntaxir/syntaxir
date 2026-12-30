package libprint

import (
	"fmt"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/compose"
	"syntaxir.dev/sxir/internal/ir/code/exec/library"
)

// StaticOperators returns the Go source of the functions of one static Operators Rule
// (compose.StaticOperators) for a generated parser: the specialized functions of the requests reqs
// of the library l, printed as functions of the parser's package over the operations as the node
// library, or the typed library if typed, implements them (goTarget). The functions take the parser
// as their first parameter. The line numbered n of the rule runs as the call run(n)(p) of the
// function of its expression (opr.runLine), or of the function that returns its value
// (compose.OpRunValue), and the trivia as skip(p). The functions of a rule that holds its values in
// registers of its static type (compose.StaticValues) are printed with values, and those that make its values by
// functions of its own (compose.StaticOperators.Ends) with ends. A name that the source takes
// from the library is unqualified, as the rest of the parser's source is before the generator
// qualifies it.
func StaticOperators(l *library.Library, reqs []int, typed bool, run func(line int) string, skip string, values *print.StaticValues, ends *print.OperatorsEnds) (string, error) {
	if l == nil || l.Funcs == nil {
		return "", fmt.Errorf("internal error: the library of the static Operators Rule functions is not specialized")
	}
	own := map[string]bool{}
	for _, i := range reqs {
		own[l.Requests[i].Name] = true
	}
	t := goTarget(goSpec{typed: typed})
	recv, settled, attempt := "p *Parser", "p.Settled", "OperatorsRuleAttempt"
	if typed {
		recv, settled, attempt = "p *TParser", "p.TSettled", "TOperatorsRuleAttempt"
	}
	t.Recv, t.Params = "", recv
	// The parser's package names a stored node by its alias in the library.
	handle := t.Handle
	t.Handle = func(name string) string {
		if _, ok := compose.StaticRegisterOf(name); ok {
			if values == nil {
				panic("libprint: a static Operators Rule holds values in registers of a static type that the parser does not print")
			}
			return values.Type
		}
		return strings.ReplaceAll(handle(name), "valueimpl.Node", "StoredNode")
	}
	t.FuncName = func(name string) string { return name }
	t.Call = func(name string, args []string) (string, bool) {
		switch {
		case own[name]:
			return name + "(" + strings.Join(append([]string{"p"}, args...), ", ") + ")", true
		case name == "reset":
			return "p.Reset(" + strings.Join(args, ", ") + ")", true
		case name == "expect":
			return "p.Expect(" + strings.Join(args, ", ") + ")", true
		}
		panic("libprint: a static Operators Rule function calls " + name + ", which it does not print")
	}
	op := t.Op
	t.Op = func(c *code.Call, a []string) string {
		switch c.Callee {
		case "opr.runLine":
			return run(c.Imm.(int)) + "(p)"
		case compose.OpRunValue:
			return run(c.Imm.(compose.StaticRun).Line) + "(p)"
		case compose.OpApplyValue:
			// The function reads the attempt in place, as the library's application does.
			return values.Apply + "(" + strings.Join(append([]string{"p", "&" + a[0]}, a[1:]...), ", ") + ")"
		case compose.OpApply:
			return ends.Apply + "(p, &" + strings.Join(a[1:], ", ") + ")"
		case compose.OpEndLine:
			return ends.Lines[c.Imm.(int)] + "(p, " + strings.Join(a[1:], ", ") + ")"
		case compose.OpValueStart:
			return values.Start + "(p, " + a[0] + ")"
		case compose.OpSettled:
			return settled
		case compose.OpSettle:
			return settled + " = " + a[0]
		case compose.OpSettleMatch:
			// The frame and the value are null constants where no operator of the rule has them.
			dst, src := []string{settled + ".Op", settled + ".Start", settled + ".End"}, []string{a[0], a[3], a[4]}
			for i, field := range []string{".Frame", ".V"} {
				if k, ok := c.Args[1+i].(*code.Const); !ok || k.Value != nil {
					dst, src = append(dst, settled+field), append(src, a[1+i])
				}
			}
			return strings.Join(dst, ", ") + " = " + strings.Join(src, ", ")
		case compose.OpMatchOf:
			return fmt.Sprintf("%s{Op: %s, Frame: %s, V: %s, Start: %s, End: %s}", attempt, a[0], a[1], a[2], a[3], a[4])
		case compose.OpStart:
			return a[0] + ".Start"
		case compose.OpFrame:
			return a[0] + ".Frame"
		case compose.OpValue:
			return a[0] + ".V"
		case "frame.trail":
			return "len(p.Trail)"
		case "frame.undo":
			return "p.UndoCaptures(" + a[0] + ")"
		case compose.OpSettleNone:
			return settled + ", p.CutFailed = " + attempt + "{}, false"
		case compose.OpPosition:
			return "int(p.At(" + a[0] + "))"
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
