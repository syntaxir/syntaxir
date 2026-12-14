package compose

import (
	. "syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// addSkip adds the walk of a failure summary (record 095): the events that the evaluation of an
// alternative, a line or a call would make where a guard skips it because the next character cannot
// begin it. The skips of the calls on the way (skipCall and its forms in Build) run the call
// protocol around skipBody, the replaced body of the rule.
func addSkip(m *Module) {
	rule, summary := THandle(exec.Rule), THandle(exec.Summary)
	r, f := L("r"), L("f")
	skipFail := m.AddFunc("skipFail", []Param{P("f", summary)}, nil, []string{exec.Observe, exec.Typed}, func(b *Builder) {
		b.Var("i", TInt)
		b.Var("v", THandle(exec.Value))
		b.Var("ok", TBool)
		b.For("steps", Assign("i", Int(0)), Lt(L("i"), C("fail.steps", f)), Assign("i", Add(L("i"), Int(1))), func(b *Builder) {
			k := b.Let("k", C("fail.kind", f, L("i")))
			b.IfElse(Eq(k, Int(exec.FailExp)), func(b *Builder) {
				b.Do("expect", R(exec.Pos), C("fail.exp", f, L("i")))
			}, func(b *Builder) {
				b.IfElse(Eq(k, Int(exec.FailFrame)), func(b *Builder) {
					// The frame lives until the call that took it ends, as the element frame of the evaluation does.
					b.Do("frame.open", C("fail.slots", f, L("i")), C("fail.fresh", f, L("i")))
				}, func(b *Builder) {
					callee := func(name string) func(b *Builder) {
						return func(b *Builder) {
							b.SetN([]Place{{Name: "v"}, {Name: "ok"}}, C(name, C("fail.rule", f, L("i")), C("fail.body", f, L("i"))))
						}
					}
					b.IfElse(And(F(exec.Observe), C("obs.active")), func(b *Builder) {
						b.Do("skipObserved", C("fail.rule", f, L("i")), C("fail.body", f, L("i")))
					}, func(b *Builder) { b.IfElse(F(exec.Typed), callee("skipTyped"), callee("skipCall")) })
				})
			})
		})
	})
	skipFail.Doc = `skipFail makes, at the position, the events of the failure summary f in order: it records each
expectation (expect), takes each capture frame of a repetition element as the evaluation takes it, and
makes the skip of each call (skipCall, or skipTyped in the typed library, within skipObserved in an
observed parse), whose call protocol runs as
the evaluation's call runs it with the rule's body replaced by the walk of the call's own summary. The
position does not move. The walk recurses along the summary, whose depth the grammar bounds: a summary
never enters a call of a rule already on its way.`

	skipObserved := m.AddFunc("skipObserved", []Param{P("r", rule), P("f", summary)}, nil,
		[]string{exec.Document, exec.Observe, exec.Typed}, func(b *Builder) {
			b.Var("v", THandle(exec.Value))
			b.Var("ok", TBool)
			h := b.Let("h", C("doc.examinedBegin"))
			b.IfElse(F(exec.Typed), func(b *Builder) { b.SetN([]Place{{Name: "v"}, {Name: "ok"}}, C("skipTyped", r, f)) },
				func(b *Builder) { b.SetN([]Place{{Name: "v"}, {Name: "ok"}}, C("skipCall", r, f)) })
			b.Do("doc.examinedEnd", h)
		})
	skipObserved.Doc = `skipObserved is the skip of a call of rule r, whose body fails with the summary f, in an observed
parse: the skip of the call without observation (skipCall, or skipTyped in the typed library) within
the measure of its examined end that observed takes around the call, so that the call's examined input,
which a memo entry it stores records, starts at the position as in the evaluation. It reports nothing
to the observation: the skip's caller reports the calls it passes over.`

	skipBody := m.AddFunc("skipBody", []Param{P("r", rule), P("s", summary), P("open", TBool)}, []Type{THandle(exec.Value), TBool},
		[]string{exec.Document}, func(b *Builder) {
			// The frame is f, as in the invocation of a body, whose close the setting ts-frame-reuse
			// prints by that name.
			walk := func(b *Builder) {
				b.If(C("rule.rec", r), func(b *Builder) { b.Do("depth.enter") })
				b.If(C("doc.tracking"), func(b *Builder) { b.Do("doc.touch", C("fail.examined", L("s"))) })
				b.Do("skipFail", L("s"))
				b.If(C("rule.rec", r), func(b *Builder) { b.Do("depth.exit") })
			}
			b.If(L("open"), func(b *Builder) {
				fr := b.Let("f", C("frame.open", C("rule.slots", r), C("rule.freshFrame", r)))
				prev := b.Let("prevFrame", C("frame.current"))
				b.Do("frame.use", fr)
				walk(b)
				b.Do("frame.use", prev)
				b.Do("frame.close", fr)
				b.Return(Null(THandle(exec.Value)), BoolC(false))
			})
			walk(b)
			b.Return(Null(THandle(exec.Value)), BoolC(false))
		})
	skipBody.Doc = `skipBody is the invocation of rule r with the evaluation of its body left out, whose failure has
the summary s: if open (the invocation of a rule that is not plain, or of any rule through the memo),
it opens the frame of the rule's scope, current while the walk runs as the body's frame is; it enters a
nesting level for a rule that counts toward the nesting limit (rule.rec), which checks the limit where
the evaluation's entry does, records the input that the terminals of s examine, makes the events of s
(skipFail), and leaves the level and closes the frame as the invocation does on a failure, whose result
it returns. It does not count the body as evaluated. The caller's position does not move.`
}
