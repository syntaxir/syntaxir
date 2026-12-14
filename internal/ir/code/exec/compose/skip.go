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
	skipFail := m.AddFunc("skipFail", []Param{P("f", summary)}, nil, []string{exec.Typed}, func(b *Builder) {
		b.Var("i", TInt)
		b.Var("frame", THandle(exec.Frame))
		b.Var("v", THandle(exec.Value))
		b.Var("ok", TBool)
		b.For("steps", Assign("i", Int(0)), Lt(L("i"), C("fail.steps", f)), Assign("i", Add(L("i"), Int(1))), func(b *Builder) {
			k := b.Let("k", C("fail.kind", f, L("i")))
			b.IfElse(Eq(k, Int(exec.FailExp)), func(b *Builder) {
				b.Do("expect", R(exec.Pos), C("fail.exp", f, L("i")))
			}, func(b *Builder) {
				b.IfElse(Eq(k, Int(exec.FailFrame)), func(b *Builder) {
					// The frame lives until the call that took it ends, as the element frame of the evaluation does.
					b.Set("frame", C("frame.open", C("fail.slots", f, L("i")), C("fail.fresh", f, L("i"))))
				}, func(b *Builder) {
					callee := func(name string) func(b *Builder) {
						return func(b *Builder) {
							b.SetN([]Place{{Name: "v"}, {Name: "ok"}}, C(name, C("fail.rule", f, L("i")), C("fail.body", f, L("i"))))
						}
					}
					b.IfElse(F(exec.Typed), callee("skipTyped"), callee("skipCall"))
				})
			})
		})
	})
	skipFail.Doc = `skipFail makes, at the position, the events of the failure summary f in order: it records each
expectation (expect), takes each capture frame of a repetition element as the evaluation takes it, and
makes the skip of each call (skipCall, or skipTyped in the typed library), whose call protocol runs as
the evaluation's call runs it with the rule's body replaced by the walk of the call's own summary. The
position does not move. The walk recurses along the summary, whose depth the grammar bounds: a summary
never enters a call of a rule already on its way.`

	skipBody := m.AddFunc("skipBody", []Param{P("r", rule), P("f", summary), P("open", TBool)}, nil,
		[]string{exec.Document}, func(b *Builder) {
			b.Var("rf", THandle(exec.Frame))
			b.If(L("open"), func(b *Builder) { b.Set("rf", C("frame.open", C("rule.slots", r), C("rule.freshFrame", r))) })
			b.If(C("rule.rec", r), func(b *Builder) { b.Do("depth.enter") })
			b.If(F(exec.Document), func(b *Builder) {
				b.If(C("doc.tracking"), func(b *Builder) { b.Do("doc.touch", C("fail.examined", f)) })
			})
			b.Do("skipFail", f)
			b.If(C("rule.rec", r), func(b *Builder) { b.Do("depth.exit") })
			b.If(L("open"), func(b *Builder) { b.Do("frame.close", L("rf")) })
		})
	skipBody.Doc = `skipBody is the invocation of rule r with the evaluation of its body left out, whose failure has
the summary f: it opens the frame of the rule's scope if open (the invocation of a rule that is not
plain, or of any rule through the memo), enters a nesting level for a rule that counts toward the
nesting limit (rule.rec), which checks the limit where the evaluation's entry does, records the input
that the terminals of f examine, makes the events of f (skipFail), and leaves the level and closes the
frame as the invocation does on a failure. It does not count the body as evaluated. The caller's
position does not move.`
}
