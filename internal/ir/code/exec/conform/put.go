package conform

import (
	"fmt"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// PutOps are the operations that the cases of memo.put call: an implementation of the family is also one
// of Expectations and of Operators, for the values of OprNodeOp.
var PutOps = slices.Concat(ExpOpsWithoutEdits, []string{"memo.put", "memo.ok", "memo.end", "memo.silent", "memo.value", ref.CtxStateOp})

// PutModule returns the declarations of CtxModule with the conformance operation that makes the state of a
// call with a present set.
func PutModule() *code.Module {
	m := CtxModule()
	m.AddOp(&code.Op{Name: ref.CtxStateOp, Component: exec.Growth, Params: []code.Param{code.P("present", code.TInt)},
		Results:  []code.Type{code.THandle(exec.Ctx)},
		Contract: "Returns the state of a call with the present set whose word of bits is present."})
	return m
}

// PutCases returns the handwritten conformance cases of memo.put, in one module. A case stores by memo.put, or by the
// draft where memo.put leaves the store, as a call does, so that an implementation may leave any store; a test of one
// that takes some counts those it took.
func PutCases() []Case {
	m := PutModule()
	var cs []Case
	add := func(name string, body func(b *code.Builder)) {
		cs = append(cs, Case{Module: m, Func: m.AddFunc(name, nil, nil, []string{"budget", "stream", "document"}, body)})
	}
	i := code.Int
	const rule, last = 2, 30
	key := func(pos, level, vars int64) []code.Expr {
		return []code.Expr{i(rule), i(pos), i(level), code.C(ValuesOp, i(vars))}
	}
	lookup := func(b *code.Builder, name string, k []code.Expr) (entry, found code.Expr) {
		r := b.LetN([]string{name, name + "Found"}, code.C("memo.lookup", append(slices.Clone(k), noDocOnly)...))
		return r[0], r[1]
	}
	// kept defines name as a kept set of the expectations ids.
	kept := func(b *code.Builder, name string, ids ...int64) code.Expr {
		b.Let(name+"Mark", code.C("exp.isolate", i(0)))
		for _, id := range ids {
			b.Do("exp.add", code.C(ExpOp, i(id)))
		}
		b.LetN([]string{name + "Far", name + "Set"}, code.C("exp.unisolate", code.L(name+"Mark")))
		return b.Let(name, code.C("exp.copy", code.L(name+"Set")))
	}
	type result struct {
		ok     bool
		end    int64
		silent bool
		value  code.Expr // nil for none
		far    int64
		kept   code.Expr
	}
	// put stores the result r under the key k at pos, and checks the entry that a lookup finds then.
	put := func(b *code.Builder, name string, pos int64, k []code.Expr, c code.Expr, r result) {
		value := r.value
		if value == nil {
			value = noValue
		}
		took := code.C("memo.put", append(slices.Clone(k), c, code.BoolC(r.ok), i(r.end), code.BoolC(r.silent), value, i(r.far), r.kept)...)
		b.If(code.Not(took), func(b *code.Builder) {
			d := b.Let(name+"Draft", code.C("memo.draft", i(pos), code.BoolC(r.ok), i(r.end), code.BoolC(r.silent), value, noErrs))
			b.Do("memo.setExpected", d, i(r.far), r.kept)
			b.Do("memo.store", append(slices.Clone(k), d, noDocOnly)...)
		})
		e, found := lookup(b, name, k)
		b.Assert(found, "the key has an entry")
		b.Assert(code.Eq(code.C("memo.ok", e), code.BoolC(r.ok)), "with the outcome")
		if r.ok {
			b.Assert(code.Eq(code.C("memo.end", e), i(r.end)), "with the end")
		}
		b.Assert(code.Eq(code.C("memo.silent", e), code.BoolC(r.silent)), "with the silent context")
		if r.value != nil {
			b.Assert(code.Eq(code.C("memo.value", e), value), "with the value")
		} else {
			b.Do("memo.value", e)
		}
		b.Assert(code.Eq(code.C("memo.far", e), i(r.far)), "with the far position")
		b.Assert(code.Eq(code.C("memo.expected", e), r.kept), "with the expectations")
	}
	// begin stores an entry with a value and one without at the last position of the cases, so that a table that takes
	// its room in its store has some for memo.put, and returns the state of a call with no growth present.
	begin := func(b *code.Builder) code.Expr {
		for n, value := range []code.Expr{code.C(OprNodeOp), noValue} {
			d := b.Let(fmt.Sprint("room", n), code.C("memo.draft", i(last), code.BoolC(true), i(last), code.BoolC(false), value, noErrs))
			b.Do("memo.store", append(key(last, int64(n), 0), d, noDocOnly)...)
		}
		return b.Let("c", code.C(ref.CtxStateOp, i(0)))
	}

	add("put_results", func(b *code.Builder) {
		c := begin(b)
		one := kept(b, "one", 1)
		two := kept(b, "two", 1, 2)
		none := code.C("exp.empty")
		v := b.Let("v", code.C(OprNodeOp))
		w := b.Let("w", code.C(OprNodeOp))
		// The higher level first: an entry stored under the lower one in its place is not refused, but found missing.
		put(b, "level", 3, key(3, 1, 0), c, result{ok: true, end: 5, value: w, far: 5, kept: none})
		put(b, "match", 3, key(3, 0, 0), c, result{ok: true, end: 7, value: v, far: 12, kept: one})
		put(b, "failure", 4, key(4, 0, 0), c, result{end: 6, far: 9, kept: one})
		put(b, "silent", 5, key(5, 0, 0), c, result{ok: true, end: 8, silent: true, value: v, far: 10, kept: none})
		put(b, "empty", 6, key(6, 0, 0), c, result{ok: true, end: 6, far: 11, kept: one})
		put(b, "several", 7, key(7, 0, 0), c, result{ok: true, end: 9, value: v, far: 13, kept: two})
		e, found := lookup(b, "again", key(3, 0, 0))
		b.Assert(code.And(found, code.Eq(code.C("memo.value", e), v)), "an entry stays when others are stored")
	})

	add("put_keys", func(b *code.Builder) {
		c := begin(b)
		one := kept(b, "one", 1)
		v := b.Let("v", code.C(OprNodeOp))
		w := b.Let("w", code.C(OprNodeOp))
		put(b, "vars", 3, key(3, 0, 1), c, result{ok: true, end: 7, value: v, far: 12, kept: one})
		_, found := lookup(b, "without", key(3, 0, 0))
		b.Assert(code.Not(found), "a key with variables is not the key without")
		put(b, "first", 4, key(4, 0, 0), c, result{ok: true, end: 6, value: v, far: 8, kept: one})
		put(b, "second", 4, key(4, 0, 0), c, result{ok: true, end: 9, value: w, far: 11, kept: one})
	})

	add("put_present", func(b *code.Builder) {
		begin(b)
		one := kept(b, "one", 1)
		v := b.Let("v", code.C(OprNodeOp))
		grows := b.Let("grows", code.C(ref.CtxStateOp, i(5)))
		took := code.C("memo.put", append(key(3, 0, 0), grows, code.BoolC(true), i(7), code.BoolC(false), v, i(12), one)...)
		b.Assert(code.Not(took), "a result computed while a leader grows has a present set, which only its draft holds")
		_, found := lookup(b, "e", key(3, 0, 0))
		b.Assert(code.Not(found), "and nothing is stored")
		put(b, "after", 3, key(3, 0, 0), code.L("c"), result{ok: true, end: 7, value: v, far: 12, kept: one})
	})
	return cs
}
