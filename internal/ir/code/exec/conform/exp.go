package conform

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// Expectations is an Impl that provides the expectation record (component expected).
type Expectations interface {
	// Exp returns the implementation's expectation for the conformance identifier id, at least 0.
	Exp(id int64) any
	// Placeholder returns the implementation's placeholder entry (exp.placeholder).
	Placeholder() any
}

// ExpOp is the operation that conformance cases use to make an expectation from an identifier. It is
// not an operation of the parser VM.
const ExpOp = "test.exp"

// PlaceholderOp is the operation that conformance cases use to name the placeholder entry, which
// exp.placeholder adds and exp.at may return. It is not an operation of the parser VM.
const PlaceholderOp = "test.placeholder"

// ExpOps are the operations of the expectation record, with those of the memo that keep the
// expectations of an entry and the memo operations their cases need.
var ExpOps = []string{
	"exp.isolate", "exp.unisolate", "exp.isolateFrom", "exp.unisolateFrom", "exp.farthest", "exp.recording", "exp.reset", "exp.advance", "exp.advances", "exp.fresh",
	"exp.placeholder", "exp.maybe", "exp.count", "exp.at", "exp.add", "exp.setCount", "exp.setAt",
	"exp.keptCount", "exp.keptAt", "exp.empty", "exp.last", "exp.copy",
	"memo.far", "memo.expected", "memo.setExpected",
	"memo.lookup", "memo.draft", "memo.store", "memo.examine", "memo.splice",
}

// RecordOps are the operations of the expectation record alone, which randomized cases draw from.
var RecordOps = ExpOps[:22]

// ExpOpsWithoutEdits are ExpOps without the edits of the Document memo, for a memo that no Document
// edits: the cases that move an entry by an edit do not run on it.
var ExpOpsWithoutEdits = ExpOps[:len(ExpOps)-2]

// ExpModule returns the declarations of Module with ExpOp and PlaceholderOp.
func ExpModule() *code.Module {
	m := Module()
	m.AddOp(&code.Op{Name: ExpOp, Component: exec.Exp, Params: []code.Param{code.P("id", code.TInt)},
		Results:  []code.Type{code.THandle(exec.ExpID)},
		Contract: "Returns the expectation of a conformance identifier; equal identifiers are equal expectations."})
	m.AddOp(&code.Op{Name: PlaceholderOp, Component: exec.Exp, Results: []code.Type{code.THandle(exec.ExpID)},
		Contract: "Returns the placeholder entry of a record."})
	return m
}

// mayResults are the operations whose result is a filter: an implementation may answer true where the
// model answers false (exp.maybe: true means that the expectation may be in the record).
var mayResults = map[string]bool{"exp.maybe": true}

// mayNotResults are the operations whose result is a permission: an implementation may answer false
// where the model answers true (exp.advances: false takes the full record path, which reaches the same
// record; memo.put: false stores nothing, and the case then stores the draft).
var mayNotResults = map[string]bool{"exp.advances": true, "memo.put": true}

// freshResults are the operations whose result handle is not compared by identity: the result equals
// another result that an implementation may return or copy, and no operation changes a result, so
// only what the result holds can be observed (ctx.ok, ctx.value, ctx.end, ctx.errs, and the memo
// that stores it). The model numbers it as a new handle. The carry of an Operators Rule activation and
// the match taken from it are values that an implementation may copy (opr.carry, opr.take), and so is
// a row of a dispatch table, which a target may also hold once for each character (opr.row).
var freshResults = map[string]bool{"grow.end": true, "opr.carry": true, "opr.take": true, "opr.row": true}

// ExpCases returns the handwritten conformance cases of the expectation record, in one module. As
// with Cases, the model checks each case first.
func ExpCases() []Case {
	m := ExpModule()
	var cs []Case
	add := func(name string, cfg ref.Config, body func(b *code.Builder)) {
		cs = append(cs, Case{Module: m, Func: m.AddFunc(name, nil, nil, []string{"budget", "stream", "document"}, body), Config: cfg})
	}
	id := func(n int64) code.Expr { return code.C(ExpOp, code.Int(n)) }
	at := func(i int64) code.Expr { return code.C("exp.at", code.Int(i)) }
	count := func(n int64) code.Expr { return code.Eq(code.C("exp.count"), code.Int(n)) }
	far := func(n int64) code.Expr { return code.Eq(code.C("exp.farthest"), code.Int(n)) }
	setAt := func(s string, i int64) code.Expr { return code.C("exp.setAt", code.L(s), code.Int(i)) }
	keptAt := func(k string, i int64) code.Expr { return code.C("exp.keptAt", code.L(k), code.Int(i)) }
	setCount := func(s string, n int64) code.Expr { return code.Eq(code.C("exp.setCount", code.L(s)), code.Int(n)) }
	keptCount := func(k string, n int64) code.Expr { return code.Eq(code.C("exp.keptCount", code.L(k)), code.Int(n)) }

	add("exp_record", ref.Config{}, func(b *code.Builder) {
		b.Assert(code.And(far(0), code.C("exp.fresh")), "a parse starts with an empty record at 0")
		b.Assert(code.C("exp.recording"), "a parse records expectations unless configured otherwise")
		b.Do("exp.reset", code.Int(3))
		b.Do("exp.add", id(2))
		b.Do("exp.add", id(1))
		b.Do("exp.add", id(4))
		b.Assert(code.And(far(3), count(3)), "the record keeps its farthest position and every entry")
		b.Assert(code.Not(code.C("exp.fresh")), "a record with entries is not fresh")
		// A parse that records expectations never only moves the position.
		b.Do("exp.advances")
		b.Assert(code.And(code.Eq(at(0), id(2)), code.And(code.Eq(at(1), id(1)), code.Eq(at(2), id(4)))),
			"entries keep the order they were added in")
		b.Assert(code.And(code.C("exp.maybe", id(1)), code.C("exp.maybe", id(4))), "an entry may be in the record")
		b.Do("exp.add", id(1))
		b.Assert(code.And(count(4), code.Eq(at(3), id(1))), "exp.add appends without looking for the entry")
		b.Do("exp.reset", code.Int(2))
		b.Assert(code.And(far(2), code.C("exp.fresh")), "exp.reset sets the position and drops the entries, also backwards")
		b.Do("exp.maybe", id(2))
		b.Do("exp.add", id(3))
		b.Assert(code.And(count(1), code.Eq(at(0), id(3))), "a reset record grows from its start")
	})

	add("exp_placeholder", ref.Config{NoExpectations: true}, func(b *code.Builder) {
		b.Assert(code.Not(code.C("exp.recording")), "the parse records no expectations")
		b.Do("exp.reset", code.Int(5))
		b.Do("exp.placeholder")
		b.Assert(code.And(count(1), code.Eq(at(0), code.C(PlaceholderOp))), "the placeholder is an entry of the record")
		b.Assert(code.Not(code.C("exp.fresh")), "a record with the placeholder is not fresh")
		b.Do("exp.advances")
		b.Do("exp.advance", code.Int(7))
		b.Assert(code.And(far(7), code.And(count(1), code.Eq(at(0), code.C(PlaceholderOp)))), "exp.advance moves the position and keeps the placeholder")
		b.Do("exp.advance", code.Int(7))
		b.Assert(code.And(far(7), count(1)), "exp.advance to the farthest position changes nothing")
		b.Do("exp.reset", code.Int(5))
		b.Do("exp.placeholder")
		b.Let("m", code.C("exp.isolate", code.Int(5)))
		b.Do("exp.placeholder")
		r := b.LetN([]string{"f", "s"}, code.C("exp.unisolate", code.L("m")))
		b.Assert(code.And(code.Eq(r[0], code.Int(5)), setCount("s", 1)), "an isolated record returns its placeholder")
		b.Assert(code.Eq(setAt("s", 0), code.C(PlaceholderOp)), "as its entry")
		b.Let("k", code.C("exp.copy", code.L("s")))
		b.Assert(code.And(keptCount("k", 1), code.Eq(keptAt("k", 0), code.C(PlaceholderOp))), "a kept set keeps the placeholder")
	})

	add("exp_isolate_nested", ref.Config{}, func(b *code.Builder) {
		b.Do("exp.reset", code.Int(3))
		b.Do("exp.add", id(1))
		b.Let("m1", code.C("exp.isolate", code.Int(7)))
		b.Assert(code.And(far(7), code.C("exp.fresh")), "an isolation starts an empty record at its position")
		b.Do("exp.add", id(2))
		b.Let("m2", code.C("exp.isolate", code.Int(4)))
		b.Assert(code.And(far(4), code.C("exp.fresh")), "a nested isolation starts its own record, also before the farthest one")
		b.Do("exp.add", id(3))
		b.Do("exp.add", id(1))
		r2 := b.LetN([]string{"f2", "s2"}, code.C("exp.unisolate", code.L("m2")))
		b.Assert(code.And(code.Eq(r2[0], code.Int(4)), setCount("s2", 2)), "unisolate returns the farthest position and the entries of the ended record")
		b.Assert(code.And(code.Eq(setAt("s2", 0), id(3)), code.Eq(setAt("s2", 1), id(1))), "in order")
		b.Assert(code.And(far(7), code.And(count(1), code.Eq(at(0), id(2)))), "and restores the record set aside")
		b.Let("k", code.C("exp.copy", code.L("s2")))
		r1 := b.LetN([]string{"f1", "s1"}, code.C("exp.unisolate", code.L("m1")))
		b.Assert(code.And(code.Eq(r1[0], code.Int(7)), code.And(setCount("s1", 1), code.Eq(setAt("s1", 0), id(2)))), "the outer isolation ends with its own entries")
		b.Assert(code.And(far(3), code.And(count(1), code.Eq(at(0), id(1)))), "the outermost record is as it was")
		b.Assert(code.And(keptCount("k", 2), code.And(code.Eq(keptAt("k", 0), id(3)), code.Eq(keptAt("k", 1), id(1)))), "a kept set outlives its record")
	})

	add("exp_isolate_from_shared", ref.Config{}, func(b *code.Builder) {
		// The record is before the position: the mark shares it, and what is recorded from the position
		// on replaces it.
		b.Do("exp.reset", code.Int(3))
		b.Do("exp.add", id(1))
		b.Let("m", code.C("exp.isolateFrom", code.Int(5)))
		b.Assert(code.And(far(3), code.And(count(1), code.Eq(at(0), id(1)))), "a record before the position stays in place")
		b.Do("exp.reset", code.Int(6))
		b.Do("exp.add", id(2))
		b.Do("exp.add", id(4))
		r := b.LetN([]string{"f", "s"}, code.C("exp.unisolateFrom", code.L("m")))
		b.Assert(code.And(code.Eq(r[0], code.Int(6)), setCount("s", 2)), "the shared record is what the evaluation recorded")
		b.Assert(code.And(code.Eq(setAt("s", 0), id(2)), code.Eq(setAt("s", 1), id(4))), "in order")
		b.Assert(code.And(far(6), code.And(count(2), code.Eq(at(1), id(4)))), "and the record stays as it is")
		b.Let("k", code.C("exp.copy", code.L("s")))
		b.Assert(code.And(keptCount("k", 2), code.Eq(keptAt("k", 0), id(2))), "its set is kept as any set")
	})

	add("exp_isolate_from_shared_silent", ref.Config{}, func(b *code.Builder) {
		// Nothing was recorded from the position on: the evaluation has no expectation, at its position.
		b.Do("exp.reset", code.Int(3))
		b.Do("exp.add", id(1))
		b.Let("m", code.C("exp.isolateFrom", code.Int(5)))
		r := b.LetN([]string{"f", "s"}, code.C("exp.unisolateFrom", code.L("m")))
		b.Assert(code.And(code.Eq(r[0], code.Int(5)), setCount("s", 0)), "a shared record before the position returns the position and no expectation")
		b.Assert(code.And(far(3), code.And(count(1), code.Eq(at(0), id(1)))), "and the record stays as it is")
	})

	add("exp_isolate_from_shared_nested", ref.Config{}, func(b *code.Builder) {
		// An isolation inside a shared record sets it aside and gives it back, as inside any record.
		b.Do("exp.reset", code.Int(2))
		b.Do("exp.add", id(1))
		b.Let("m", code.C("exp.isolateFrom", code.Int(4)))
		b.Let("n", code.C("exp.isolate", code.Int(4)))
		b.Do("exp.add", id(3))
		rn := b.LetN([]string{"nf", "ns"}, code.C("exp.unisolate", code.L("n")))
		b.Assert(code.And(code.Eq(rn[0], code.Int(4)), setCount("ns", 1)), "the nested isolation ends with its own entries")
		b.Assert(code.And(far(2), count(1)), "and the shared record is as it was")
		b.Do("exp.reset", code.Int(4))
		b.Do("exp.add", code.C("exp.setAt", code.L("ns"), code.Int(0)))
		r := b.LetN([]string{"f", "s"}, code.C("exp.unisolateFrom", code.L("m")))
		b.Assert(code.And(code.Eq(r[0], code.Int(4)), code.And(setCount("s", 1), code.Eq(setAt("s", 0), id(3)))), "what it merged is what the evaluation recorded")
	})

	add("exp_isolate_from_aside", ref.Config{}, func(b *code.Builder) {
		// The record is at the position or later: the evaluation gets a record of its own.
		for _, at0 := range []int64{5, 8} {
			b.Do("exp.reset", code.Int(at0))
			b.Do("exp.add", id(1))
			v := fmt.Sprintf("%d", at0)
			b.Let("m"+v, code.C("exp.isolateFrom", code.Int(5)))
			b.Assert(code.And(far(5), code.C("exp.fresh")), "a record at the position or later is set aside")
			b.Do("exp.add", id(2))
			r := b.LetN([]string{"f" + v, "s" + v}, code.C("exp.unisolateFrom", code.L("m"+v)))
			b.Assert(code.And(code.Eq(r[0], code.Int(5)), code.And(setCount("s"+v, 1), code.Eq(setAt("s"+v, 0), id(2)))), "the evaluation ends with its own entries")
			b.Assert(code.And(far(at0), code.And(count(1), code.Eq(at(0), id(1)))), "and the record set aside is restored")
		}
	})

	add("exp_isolate_from_placeholder", ref.Config{NoExpectations: true}, func(b *code.Builder) {
		b.Do("exp.reset", code.Int(3))
		b.Do("exp.placeholder")
		b.Let("m", code.C("exp.isolateFrom", code.Int(5)))
		b.Do("exp.advance", code.Int(7))
		r := b.LetN([]string{"f", "s"}, code.C("exp.unisolateFrom", code.L("m")))
		b.Assert(code.And(code.Eq(r[0], code.Int(7)), setCount("s", 1)), "a shared record of a parse without expectations returns its placeholder")
		b.Assert(code.Eq(setAt("s", 0), code.C(PlaceholderOp)), "as its entry")
	})

	add("exp_isolate_empty", ref.Config{}, func(b *code.Builder) {
		b.Do("exp.add", id(1))
		b.Let("m", code.C("exp.isolate", code.Int(9)))
		b.Do("exp.reset", code.Int(11))
		r := b.LetN([]string{"f", "s"}, code.C("exp.unisolate", code.L("m")))
		b.Assert(code.And(code.Eq(r[0], code.Int(11)), setCount("s", 0)), "an isolated record without entries returns an empty set at its farthest position")
		b.Assert(code.And(far(0), code.And(count(1), code.Eq(at(0), id(1)))), "a reset in an isolation leaves the record set aside")
	})

	add("exp_merge_aliasing", ref.Config{}, func(b *code.Builder) {
		// The merge of an isolated record into the restored one, entry by entry, as mergeExpected does:
		// each write follows the read of the entry it may overwrite.
		b.Do("exp.add", id(1))
		b.Let("m", code.C("exp.isolate", code.Int(0)))
		for _, n := range []int64{2, 3, 4} {
			b.Do("exp.add", id(n))
		}
		b.LetN([]string{"f", "s"}, code.C("exp.unisolate", code.L("m")))
		for i := range int64(3) {
			b.Do("exp.add", setAt("s", i))
		}
		b.Assert(count(4), "the merged record holds every entry")
		for i, n := range []int64{1, 2, 3, 4} {
			b.Assert(code.Eq(at(int64(i)), id(n)), fmt.Sprintf("entry %d is merged in order", i))
		}
		// A merge into a record that a farther position starts anew.
		b.Let("m2", code.C("exp.isolate", code.Int(6)))
		b.Do("exp.add", id(5))
		b.Do("exp.add", id(6))
		b.LetN([]string{"f2", "s2"}, code.C("exp.unisolate", code.L("m2")))
		b.Do("exp.reset", code.Int(6))
		b.Do("exp.add", setAt("s2", 0))
		b.Do("exp.add", setAt("s2", 1))
		b.Assert(code.And(far(6), code.And(count(2), code.And(code.Eq(at(0), id(5)), code.Eq(at(1), id(6))))), "a merge after a reset")
	})

	add("exp_keep", ref.Config{}, func(b *code.Builder) {
		b.Let("e", code.C("exp.empty"))
		b.Assert(keptCount("e", 0), "the empty set has no expectations")
		b.Assert(code.Eq(code.C("exp.last"), code.L("e")), "the set kept last is the empty set before the first copy")
		b.Let("m", code.C("exp.isolate", code.Int(2)))
		b.Do("exp.add", id(1))
		b.Do("exp.add", id(2))
		b.LetN([]string{"f", "s"}, code.C("exp.unisolate", code.L("m")))
		b.Let("k", code.C("exp.copy", code.L("s")))
		b.Assert(code.And(keptCount("k", 2), code.And(code.Eq(keptAt("k", 0), id(1)), code.Eq(keptAt("k", 1), id(2)))), "a copy keeps the entries in order")
		b.Assert(code.Eq(code.C("exp.last"), code.L("k")), "a copy becomes the set kept last")
		b.Let("k2", code.C("exp.copy", code.L("s")))
		b.Assert(code.And(code.Not(code.Eq(code.L("k2"), code.L("k"))), code.Eq(code.C("exp.last"), code.L("k2"))), "every copy is a new set")
		b.Do("exp.add", id(3))
		b.Do("exp.reset", code.Int(8))
		b.Do("exp.add", id(4))
		b.Assert(code.And(keptCount("k", 2), code.And(code.Eq(keptAt("k", 0), id(1)), code.Eq(keptAt("k", 1), id(2)))), "a kept set does not change with the record")
		b.Assert(code.Eq(code.C("exp.empty"), code.L("e")), "the empty set is one set")
		b.Let("m3", code.C("exp.isolate", code.Int(8)))
		b.Do("exp.add", id(5))
		b.LetN([]string{"f3", "s3"}, code.C("exp.unisolate", code.L("m3")))
		b.Let("k3", code.C("exp.copy", code.L("s3")))
		b.Assert(code.And(keptCount("k3", 1), code.Eq(keptAt("k3", 0), id(5))), "a copy of other entries")
		b.Assert(code.And(code.Eq(keptAt("k", 0), id(1)), code.Eq(keptAt("k", 1), id(2))), "leaves the sets kept before it")
	})

	add("exp_memo_entry", ref.Config{}, func(b *code.Builder) {
		k := []code.Expr{code.Int(0), code.Int(5), code.Int(0), code.C(ValuesOp, code.Int(0))}
		b.Let("m", code.C("exp.isolate", code.Int(5)))
		b.Do("exp.add", id(1))
		b.LetN([]string{"f", "s"}, code.C("exp.unisolate", code.L("m")))
		b.Let("kept", code.C("exp.copy", code.L("s")))
		// store stores a match with the expectations k at far.
		store := func(name string, far int64, kept code.Expr) code.Expr {
			d := b.Let(name+"Draft", code.C("memo.draft", code.Int(5), code.BoolC(true), code.Int(7), code.BoolC(false), noValue, noErrs))
			b.Do("memo.setExpected", d, code.Int(far), kept)
			b.Do("memo.store", append(append([]code.Expr{}, k...), d, noDocOnly)...)
			return b.LetN([]string{name, name + "Found"}, code.C("memo.lookup", append(append([]code.Expr{}, k...), noDocOnly)...))[0]
		}
		e := store("e", 9, code.L("kept"))
		b.Assert(code.And(code.Eq(code.C("memo.far", e), code.Int(9)), code.Eq(code.C("memo.expected", e), code.L("kept"))), "an entry keeps its expectations")
		e = store("e2", 8, code.C("exp.empty"))
		b.Assert(code.And(code.Eq(code.C("memo.far", e), code.Int(8)), code.Eq(code.C("memo.expected", e), code.C("exp.empty"))), "a later store replaces them")
	})

	add("exp_memo_entry_moved", ref.Config{}, func(b *code.Builder) {
		k := []code.Expr{code.Int(0), code.Int(5), code.Int(0), code.C(ValuesOp, code.Int(0))}
		b.Let("m", code.C("exp.isolate", code.Int(5)))
		b.Do("exp.add", id(1))
		b.LetN([]string{"f", "s"}, code.C("exp.unisolate", code.L("m")))
		b.Let("kept", code.C("exp.copy", code.L("s")))
		d := b.Let("d", code.C("memo.draft", code.Int(5), code.BoolC(true), code.Int(7), code.BoolC(false), noValue, noErrs))
		b.Do("memo.setExpected", d, code.Int(9), code.L("kept"))
		b.Do("memo.examine", d, code.BoolC(false), code.Int(10))
		b.Do("memo.store", append(append([]code.Expr{}, k...), d, noDocOnly)...)
		// An edit before the entry moves it, and the far position of its expectations with it.
		b.Do("memo.splice", code.Int(1), code.Int(2), code.Int(3))
		r := b.LetN([]string{"moved", "found"}, code.C("memo.lookup", code.Int(0), code.Int(8), code.Int(0), code.C(ValuesOp, code.Int(0)), noDocOnly))
		b.Assert(r[1], "the edit moves the entry")
		b.Assert(code.And(code.Eq(code.C("memo.far", r[0]), code.Int(12)), code.Eq(code.C("memo.expected", r[0]), code.L("kept"))), "with the far position of its expectations")
	})
	return cs
}

// RandomExp returns a randomized case of n calls of the operations of the expectation record from
// opNames, drawn with rng, that meets every precondition. Identifiers and positions come from small
// domains, so that entries repeat and records start anew often.
func RandomExp(name string, rng *rand.Rand, opNames []string, n int, cfg ref.Config) Case {
	m := ExpModule()
	mirror := ref.New(cfg)
	type named[T any] struct {
		name string
		ref  T
	}
	var marks []named[*ref.ExpMark]
	var sets []named[*ref.ExpSet]
	var kept []named[*ref.ExpKept]
	// ids are expectations that the case read from the record or a set, besides those of ExpOp.
	var ids []named[ref.ExpID]
	f := m.AddFunc(name, nil, nil, []string{"budget", "stream", "document"}, func(b *code.Builder) {
		calls := 0
		for i := 0; calls < n && i < 50*n; i++ {
			o := m.Op(opNames[rng.IntN(len(opNames))])
			var args []any
			var exprs []code.Expr
			// markAt is the index in marks of the mark that the call ends.
			markAt := 0
			intArg := func(v int64) { args = append(args, v); exprs = append(exprs, code.Int(v)) }
			idArg := func() {
				if len(ids) > 0 && rng.IntN(4) == 0 {
					x := ids[rng.IntN(len(ids))]
					args, exprs = append(args, x.ref), append(exprs, code.L(x.name))
					return
				}
				v := rng.Int64N(6)
				args, exprs = append(args, ref.ExpID{ID: v}), append(exprs, code.C(ExpOp, code.Int(v)))
			}
			switch o.Name {
			case "exp.isolate", "exp.isolateFrom", "exp.reset", "exp.advance":
				intArg(rng.Int64N(6))
			case "exp.unisolate", "exp.unisolateFrom":
				if len(marks) == 0 {
					continue
				}
				// Mostly the mark made last, which is the innermost isolation unless it shares the
				// record; the precondition decides.
				markAt = len(marks) - 1
				if rng.IntN(4) == 0 {
					markAt = rng.IntN(len(marks))
				}
				x := marks[markAt]
				args, exprs = append(args, x.ref), append(exprs, code.L(x.name))
			case "exp.maybe", "exp.add":
				idArg()
			case "exp.at":
				intArg(rng.Int64N(4))
			case "exp.setCount", "exp.setAt", "exp.copy":
				if len(sets) == 0 {
					continue
				}
				x := sets[rng.IntN(len(sets))]
				args, exprs = append(args, x.ref), append(exprs, code.L(x.name))
				if o.Name == "exp.setAt" {
					intArg(rng.Int64N(max(mirror.Call(m.Op("exp.setCount"), args)[0].(int64), 1)))
				}
			case "exp.keptCount", "exp.keptAt":
				if len(kept) == 0 {
					continue
				}
				x := kept[rng.IntN(len(kept))]
				args, exprs = append(args, x.ref), append(exprs, code.L(x.name))
				if o.Name == "exp.keptAt" {
					intArg(rng.Int64N(max(mirror.Call(m.Op("exp.keptCount"), args)[0].(int64), 1)))
				}
			case "exp.placeholder":
				// The placeholder belongs to a parse without expectations, once per record; the contract
				// allows it anywhere, and cases draw it in both kinds of parse.
			}
			if !mirror.Allows(o, args) {
				continue
			}
			res, stop := mirrorCall(mirror, o, args)
			calls++
			v := fmt.Sprintf("x%d", calls)
			switch o.Name {
			case "exp.isolate", "exp.isolateFrom":
				b.Let(v, code.C(o.Name, exprs...))
				marks = append(marks, named[*ref.ExpMark]{v, res[0].(*ref.ExpMark)})
			case "exp.unisolate", "exp.unisolateFrom":
				b.LetN([]string{v + "f", v}, code.C(o.Name, exprs...))
				shared := marks[markAt].ref.Shared()
				marks = slices.Delete(marks, markAt, markAt+1)
				x := res[1].(*ref.ExpSet)
				sets = append(sets, named[*ref.ExpSet]{v, x})
				// Half of the sets are kept at once, as a memo entry keeps them, and half are merged into
				// the restored record, entry by entry, as mergeExpected merges them; the others stay for
				// later calls. The set of a shared record is the record itself, which already holds it.
				if len(x.IDs()) > 0 && rng.IntN(2) == 0 {
					k := mirror.Call(m.Op("exp.copy"), []any{x})[0].(*ref.ExpKept)
					b.Let(v+"k", code.C("exp.copy", code.L(v)))
					kept = append(kept, named[*ref.ExpKept]{v + "k", k})
				}
				if !shared && rng.IntN(2) == 0 {
					setAt, add := m.Op("exp.setAt"), m.Op("exp.add")
					for j := range mirror.Call(m.Op("exp.setCount"), []any{x})[0].(int64) {
						id := mirror.Call(setAt, []any{x, j})[0]
						mirror.Call(add, []any{id})
						b.Do("exp.add", code.C("exp.setAt", code.L(v), code.Int(j)))
					}
				}
			case "exp.copy", "exp.empty", "exp.last":
				b.Let(v, code.C(o.Name, exprs...))
				kept = append(kept, named[*ref.ExpKept]{v, res[0].(*ref.ExpKept)})
			case "exp.at", "exp.setAt", "exp.keptAt":
				b.Let(v, code.C(o.Name, exprs...))
				ids = append(ids, named[ref.ExpID]{v, res[0].(ref.ExpID)})
			default:
				if len(o.Results) > 0 {
					b.Let(v, code.C(o.Name, exprs...))
				} else {
					b.Do(o.Name, exprs...)
				}
			}
			if stop {
				return
			}
		}
	})
	return Case{Module: m, Func: f, Config: cfg}
}
