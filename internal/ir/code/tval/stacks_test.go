package tval

import (
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
)

// TestCheckStacks checks the discipline of the scratch stacks: each body of a correct function passes, and the same
// body with one operation missing, wrong or out of place is rejected.
func TestCheckStacks(t *testing.T) {
	const a, b = "[]A", "[]B"
	type body = func(b *code.Builder)
	mark := func(m, list string) body {
		return func(b *code.Builder) { b.Set(m, code.CI(OpMark, Type(list), code.L("s"))) }
	}
	rng := func(r, m string) body {
		return func(b *code.Builder) { b.Set(r, code.C(OpRange, code.L("s"), code.L(m))) }
	}
	cut := func(m string) body { return func(b *code.Builder) { b.Do(OpCut, code.L("s"), code.L(m)) } }
	cutEnd := func(r string) body {
		return func(b *code.Builder) { b.Do(OpCut, code.L("s"), code.C(OpEnd, code.L(r))) }
	}
	push := func(list string) body {
		return func(b *code.Builder) {
			b.Append(&code.Do{Call: code.CI(OpPush, Type(list), code.L("s"), code.L("x"))})
		}
	}
	set := func(to, from string) body { return func(b *code.Builder) { b.Set(to, code.L(from)) } }
	seq := func(of ...body) body {
		return func(b *code.Builder) {
			for _, f := range of {
				f(b)
			}
		}
	}
	// call calls a rule whose value has the type list, or none, and runs failed where it fails.
	call := func(to, list string, failed ...body) body {
		return func(b *code.Builder) {
			b.Append(&code.If{Init: &code.Set{Dst: []code.Place{{Name: to}, {Name: "ok"}}, Values: []code.Expr{code.CI(prim.OpCallRule, prim.RuleCall{Rule: 1, Static: list})}},
				Cond: code.Not(code.L("ok")), Then: &code.Block{Stmts: code.Stmts(&code.Func{}, seq(failed...))}})
		}
	}
	exit := func(label string) body { return func(b *code.Builder) { b.Exit(label) } }
	block := func(label string, of ...body) body { return func(b *code.Builder) { b.Block(label, seq(of...)) } }
	loop := func(of ...body) body { return func(b *code.Builder) { b.Loop("loop", seq(of...)) } }
	brk := func(b *code.Builder) { b.Break("loop") }
	maybe := func(of ...body) body { return func(b *code.Builder) { b.If(code.L("ok"), seq(of...)) } }
	// eval evaluates an action that takes the ranges rs, all of the list type list, whose value has the type typ. An
	// empty name ends the parts of one list and begins those of the next.
	eval := func(typ, list string, rs ...string) body {
		e := Eval{Type: typ, Lists: [][]Part{nil}}
		args := []code.Expr{code.Null(code.THandle(prim.TCtx)), code.Int(0)}
		for _, r := range rs {
			if r == "" {
				e.Lists = append(e.Lists, nil)
				continue
			}
			k := len(e.Lists) - 1
			e.Names, e.Captures, e.Lists[k] = append(e.Names, r), append(e.Captures, ""), append(e.Lists[k], Part{Name: r, List: list})
			args = append(args, code.L(r))
		}
		return func(b *code.Builder) { b.Set("v", code.CI(OpEval, e, append(args, code.L("s"))...)) }
	}
	// repeat pushes an element in each round of a loop that a failed call ends.
	repeat := loop(block("round", call("x", "", exit("round")), push(a), maybe(brk), func(b *code.Builder) { b.Continue("loop") }), brk)
	// let binds z to the value of the local from.
	let := func(from string) body { return func(b *code.Builder) { b.Let("z", code.L(from)) } }
	// drop calls a rule that returns a range of list and drops the range.
	drop := func(list string, failed ...body) body {
		return func(b *code.Builder) {
			b.Append(&code.If{Init: &code.Set{Dst: []code.Place{{}, {Name: "ok"}}, Values: []code.Expr{code.CI(prim.OpCallRule, prim.RuleCall{Rule: 1, Static: list})}},
				Cond: code.Not(code.L("ok")), Then: &code.Block{Stmts: code.Stmts(&code.Func{}, seq(failed...))}})
		}
	}
	// bare marks the functions that have no local of a mark or a range.
	const bare = "bare"
	m := code.NewModule("stacks")
	m.Statics = []*code.StaticType{{Name: "A"}, {Name: "B"}, {Name: a, Elem: code.TStatic("A")}, {Name: b, Elem: code.TStatic("B")}}
	for _, c := range []struct {
		name string
		// list is the list type of the result if the function returns a range, or bare.
		list string
		body body
		want string
	}{
		{"gathered", "", seq(mark("m", a), repeat, rng("r", "m"), call("x", "", cut("m"), exit("fail")), eval("A", a, "r"), cut("m")), ""},
		{"gathered, no cut where it fails", "", seq(mark("m", a), repeat, rng("r", "m"), call("x", "", exit("fail")), eval("A", a, "r"), cut("m")), "where it fails, it leaves elements"},
		{"gathered, no cut where it succeeds", "", seq(mark("m", a), repeat, rng("r", "m"), eval("A", a, "r")), "where it succeeds, it leaves elements"},
		{"gathered, cut before the action", "", seq(mark("m", a), repeat, rng("r", "m"), cut("m"), eval("A", a, "r")), "read of r"},
		{"gathered, marked after an element", "", seq(push(a), mark("m", a), repeat, rng("r", "m"), eval("A", a, "r"), cut("m")), "where it succeeds, it leaves elements"},
		{"gathered, cut to the mark of a later element", "", seq(mark("m", a), push(a), mark("m2", a), push(a), rng("r", "m"), eval("A", a, "r"), cut("m2")), "where it succeeds, it leaves elements"},
		{"gathered, a round cut below the elements before", "", seq(mark("m", a), push(a), rng("r", "m"), loop(block("round", call("x", "", cut("m"), exit("round")), push(a), func(b *code.Builder) { b.Continue("loop") }), brk), eval("A", a, "r"), cut("m")), "read of r"},

		{"two parts of a list", "", seq(mark("m", a), push(a), rng("r", "m"), mark("m2", a), repeat, rng("r2", "m2"), eval("A", a, "r", "r2"), cut("m")), ""},
		{"two parts, in the wrong order", "", seq(mark("m", a), push(a), rng("r", "m"), mark("m2", a), repeat, rng("r2", "m2"), eval("A", a, "r2", "r"), cut("m")), "do not follow"},
		{"two parts, an element between", "", seq(mark("m", a), push(a), rng("r", "m"), push(a), mark("m2", a), repeat, rng("r2", "m2"), eval("A", a, "r", "r2"), cut("m")), "do not follow"},
		{"two lists of a type, against the order of the stack", "", seq(mark("m", a), push(a), rng("r", "m"), mark("m2", a), repeat, rng("r2", "m2"), eval("A", a, "r2", "", "r"), cut("m")), ""},
		{"two lists of a type, an element between", "", seq(mark("m", a), push(a), rng("r", "m"), push(a), mark("m2", a), repeat, rng("r2", "m2"), eval("A", a, "r", "", "r2"), cut("m")), ""},
		{"two lists of a type, the second with an element between its parts", "", seq(mark("m", a), push(a), rng("r", "m"), mark("m2", a), push(a), rng("r2", "m2"), push(a), mark("m3", a), repeat, rng("r3", "m3"), eval("A", a, "r", "", "r2", "r3"), cut("m")), "do not follow"},
		{"two parts, cut to the second", "", seq(mark("m", a), push(a), rng("r", "m"), mark("m2", a), repeat, rng("r2", "m2"), eval("A", a, "r", "r2"), cut("m2")), "where it succeeds, it leaves elements"},
		{"two lists", "", seq(mark("m", a), push(a), rng("r", "m"), mark("n", b), push(b), rng("q", "n"), call("x", "", cut("m"), cut("n"), exit("fail")), cut("m"), cut("n")), ""},
		{"two lists, one not cut", "", seq(mark("m", a), push(a), rng("r", "m"), mark("n", b), push(b), rng("q", "n"), call("x", "", cut("m"), exit("fail")), cut("m"), cut("n")), "where it fails, it leaves elements on the stack of []B"},

		{"a push without a mark", bare, push(a), "where it succeeds, it leaves elements on the stack of []A"},
		{"a push without a mark, beside marks of another list", "", seq(mark("n", b), push(a), cut("n")), "where it succeeds, it leaves elements on the stack of []A"},
		{"a dropped range of a call", bare, drop(a, exit("fail")), "where it succeeds, it leaves elements on the stack of []A"},
		{"a dropped range of a call, beside marks of another list", "", seq(mark("n", b), drop(a, cut("n"), exit("fail")), cut("n")), "where it succeeds, it leaves elements on the stack of []A"},
		{"a dropped range of a call, cut", "", seq(mark("m", a), drop(a, exit("fail")), cut("m")), ""},
		{"a dropped range of a call without a branch", bare, func(b *code.Builder) {
			b.SetN([]code.Place{{}, {Name: "ok"}}, code.CI(prim.OpCallRule, prim.RuleCall{Rule: 1, Static: a}))
		}, "without a branch for its failure"},
		{"a cut to a bound mark", "", seq(mark("m", a), push(a), let("m"), rng("r", "m"), eval("A", a, "r"), cut("z")), ""},
		{"a cut to a bound mark before the action", "", seq(mark("m", a), push(a), rng("r", "m"), let("m"), cut("z"), eval("A", a, "r"), cut("m")), "read of r"},
		{"a cut to a bound mark that a cut dropped", "", seq(mark("m", a), push(a), mark("m2", a), let("m2"), cut("m"), cut("z")), "read of z"},
		{"a bound range as a part", "", seq(mark("m", a), push(a), rng("r", "m"), func(b *code.Builder) { b.Let("z", code.L("r")) }, eval("A", a, "z"), cut("m")), ""},
		{"a cut to a mark of a register", "", seq(mark("m", a), push(a), func(b *code.Builder) { b.Do(OpCut, code.L("s"), &code.Reg{Name: "mark"}) }, cut("m")), "does not know"},

		{"a range of a call", "", seq(mark("m", a), call("r", a, exit("fail")), eval("A", a, "r"), cut("m")), ""},
		{"a range of a call, not cut", "", seq(mark("m", a), call("r", a, exit("fail")), eval("A", a, "r")), "where it succeeds, it leaves elements"},
		{"a range of a call, read where it fails", "", seq(mark("m", a), call("r", a, set("r2", "r"), exit("fail")), cut("m")), "read of r"},
		{"a range of a call without a branch", "", seq(mark("m", a), func(b *code.Builder) {
			b.SetN([]code.Place{{Name: "r"}, {Name: "ok"}}, code.CI(prim.OpCallRule, prim.RuleCall{Rule: 1, Static: a}))
		}, cut("m")), "without a branch for its failure"},
		{"an optional call", "", seq(mark("m", a), block("after", block("none", call("r", a, exit("none")), exit("after")), cut("m"), rng("r", "m")), eval("A", a, "r"), cut("m")), ""},
		{"an optional call that gives nothing where it fails", "", seq(mark("m", a), block("after", call("r", a, exit("after"))), eval("A", a, "r"), cut("m")), "read of r"},
		{"an alternative that fails after its call", "", seq(mark("m", a), rng("r", "m"), set("r2", "r"), block("after", block("other", call("r", a, exit("other")), call("x", "", set("r", "r2"), cutEnd("r"), exit("other")), exit("after")), call("r", a, exit("fail"))), eval("A", a, "r"), cut("m")), ""},
		{"an alternative that leaves the elements of its call", "", seq(mark("m", a), rng("r", "m"), set("r2", "r"), block("after", block("other", call("r", a, exit("other")), call("x", "", set("r", "r2"), exit("other")), exit("after")), call("r", a, exit("fail"))), eval("A", a, "r"), cut("m")), "where it fails, it leaves elements"},

		{"a range as the value", a, seq(mark("m", a), repeat, rng("v", "m")), ""},
		{"a range as the value, of an action", a, seq(mark("m", a), push(a), rng("r", "m"), call("r2", a, cut("m"), exit("fail")), eval(a, a, "r", "r2")), ""},
		{"a range as the value, of an action without a part", a, seq(mark("m", a), push(a), rng("r", "m"), call("r2", a, cut("m"), exit("fail")), eval(a, a, "r")), "not all that it leaves"},
		{"a range as the value, of an action with two lists", a, seq(mark("m", a), push(a), rng("r", "m"), mark("m2", a), repeat, rng("r2", "m2"), eval(a, a, "r", "", "r2")), "not all that it leaves"},
		{"a range as the value, of the elements after the first", a, seq(push(a), mark("m", a), repeat, rng("v", "m")), "not all that it leaves"},
		{"a range as the value, an element after it", a, seq(mark("m", a), repeat, rng("v", "m"), push(a)), "not all that it leaves"},
		{"a range as the value, cut", a, seq(mark("m", a), push(a), rng("v", "m"), cut("m")), "not all that it leaves"},
		{"a range as the value, left where it fails", a, seq(mark("m", a), push(a), rng("v", "m"), call("x", "", exit("fail"))), "where it fails, it leaves elements"},
	} {
		result := code.TStatic("A")
		if c.list != "" && c.list != bare {
			result = code.TRange(c.list)
		}
		f := &code.Func{Name: "f", Attrs: &prim.Attrs{Result: "v"}, Locals: []code.Param{
			code.P("v", result), code.P("x", code.THandle(prim.TValue)), code.P("ok", code.TBool), code.P("s", code.THandle(TScratch)),
			code.P("m", code.TMark(a)), code.P("m2", code.TMark(a)), code.P("m3", code.TMark(a)),
			code.P("r", code.TRange(a)), code.P("r2", code.TRange(a)), code.P("r3", code.TRange(a)),
			code.P("n", code.TMark(b)), code.P("q", code.TRange(b)),
		}}
		if c.list == bare {
			f.Locals = slices.DeleteFunc(f.Locals, func(p code.Param) bool { return p.Type.Kind == code.KMark || p.Type.Kind == code.KRange })
		}
		f.Body = &code.Block{Label: "fail"}
		f.Body.Stmts = code.Stmts(f, c.body)
		err := checkStacks(m, f)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: %v, want an error with %q", c.name, err, c.want)
		}
	}
}
