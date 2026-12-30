package compose

import (
	. "syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// addDocument adds the composition of the edits that a target applies to a memo entry when a lookup finds
// it, which with the edit of the entries at the edited positions is its implementation of memo.splice: the
// engine's and the generated Go library's. The contract of memo.splice decides which entries stay, move and
// go.
func addDocument(m *Module) {
	e, pos, log := L("e"), L("pos"), L("log")
	entry, edits := THandle(exec.Entry), THandle(exec.EditLog)
	advance := m.AddFunc("memoAdvance", []Param{P("e", entry), P("pos", TInt), P("log", edits)}, []Type{TBool}, []string{exec.Document, exec.Budget}, func(b *Builder) {
		// A guard for memo.seed: a seed lives within one parse, when no edit is pending, so a lookup never
		// applies edits to one.
		b.If(C("memo.seed", e), func(b *Builder) { b.Return(BoolC(false)) })
		// An entry that lags behind more edits than the limit is not applied them: the call evaluates
		// again what it would reuse, which costs less than the edits do.
		b.If(Bin(">", Bin("-", C("edit.count", log), C("memo.applied", e)), Int(exec.PendingEditLimit)), func(b *Builder) { b.Return(BoolC(false)) })
		// The edits of a Document are work that a parse from scratch does not do.
		b.Var("fm", TU64)
		b.If(And(F(exec.Document), F(exec.Budget)), func(b *Builder) { b.Set("fm", C("budget.freeBegin", BoolC(true))) })
		b.Let("at", pos)
		b.Let("reach", C("memo.reach", e))
		b.Let("vshift", Int(0))
		b.Var("i", TInt)
		at, reach, i := L("at"), L("reach"), L("i")
		// From the last edit to the first: at is the position of the entry after edit i.
		b.For("edits", Assign("i", Add(C("edit.count", log), Int(-1))), Bin(">=", i, C("memo.applied", e)), Assign("i", Add(i, Int(-1))), func(b *Builder) {
			b.If(F(exec.Budget), func(b *Builder) { b.Do("budget.charge", U64(1)) })
			b.Let("delta", C("edit.delta", log, i))
			// memo.splice decided the entries at the positions of the edit at once, so the entry stood before
			// its start, where it stays if it examined nothing past that, or after its end, and moved.
			b.If(Bin("<=", at, Add(C("edit.end", log, i), L("delta"))), func(b *Builder) {
				b.If(Bin(">", Add(at, reach), C("edit.start", log, i)), func(b *Builder) {
					b.If(And(F(exec.Document), F(exec.Budget)), func(b *Builder) { b.Do("budget.freeEnd", L("fm")) })
					b.Return(BoolC(false))
				})
				b.Continue("edits")
			})
			// The positions of recovered errors and of a pinned result do not move with the input.
			b.If(Not(And(Not(C("memo.pinned", e)), C("rec.none", C("memo.errs", e)))), func(b *Builder) {
				b.If(And(F(exec.Document), F(exec.Budget)), func(b *Builder) { b.Do("budget.freeEnd", L("fm")) })
				b.Return(BoolC(false))
			})
			b.Set("at", Bin("-", at, L("delta")))
			// The value moves by the edit's change in length in the position unit.
			b.Let("vdelta", C("edit.shift", log, i))
			b.Set("vshift", Add(L("vshift"), L("vdelta")))
		})
		b.Do("memo.advance", e, pos, C("edit.count", log), L("vshift"))
		b.If(And(F(exec.Document), F(exec.Budget)), func(b *Builder) { b.Do("budget.freeEnd", L("fm")) })
		b.Return(BoolC(true))
	})
	advance.Doc = `memoAdvance applies to the memo entry e, found at the position pos of the current text, the edits of log
it does not account for yet, and reports whether it is still valid. An entry that examined only input
before an edit stays, one that examined only input after it moves by the edit's change in length (in offsets,
and its value in positions), unless it is pinned or holds recovered errors, and any other is invalid. The
walk goes from the last edit back, since the position that it knows is the one after all of them. An
entry that lags behind more than PendingEditLimit edits is invalid. A form specialized for budget charges
one unit for each edit it applies, as work of the Document that a parse from scratch does not do. The
entry changes only if it is still valid, and after every charge: one that is not valid stays in its slot
until a store replaces it, and a lookup before that applies the same edits again. The first test, of
memo.seed, is a guard that no production path reaches: the seed of a growth lives within one parse, when
no edit is pending, and a lookup applies edits only to an entry of an earlier parse.`
}
