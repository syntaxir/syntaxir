package compose

import (
	. "syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// addDocument adds the compositions of the edits of a Document: which edit drops its history, and the edits
// that a target applies to a memo entry when a lookup finds it. The second, with the edit of the entries at the edited positions is its implementation of memo.splice: the
// engine's and the generated Go library's. The contract of memo.splice decides which entries stay, move and
// go.
func addDocument(m *Module) {
	e, log := L("e"), L("log")
	entry, edits := THandle(exec.Entry), THandle(exec.EditLog)
	advance := m.AddFunc("memoAdvance", []Param{P("e", entry), P("log", edits)}, []Type{TBool}, []string{exec.Document, exec.Budget}, func(b *Builder) {
		// A guard for memo.seed: a seed lives within one parse, when no edit is pending, so a lookup never
		// applies edits to one.
		b.If(C("memo.seed", e), func(b *Builder) { b.Return(BoolC(false)) })
		// An entry that lags behind more edits than the limit is not applied them: the call evaluates
		// again what it would reuse, which costs less than the edits do.
		b.If(Bin(">", Bin("-", C("edit.count", log), C("memo.applied", e)), Int(exec.PendingEditLimit)), func(b *Builder) { b.Return(BoolC(false)) })
		// The edits of a Document are work that a parse from scratch does not do.
		b.Var("fm", TU64)
		b.If(And(F(exec.Document), F(exec.Budget)), func(b *Builder) { b.Set("fm", C("budget.freeBegin", BoolC(true))) })
		b.Let("from", C("memo.from", e))
		b.Let("examined", C("memo.examined", e))
		b.Let("shift", Int(0))
		b.Let("vshift", Int(0))
		b.Var("i", TInt)
		from, examined, shift, i := L("from"), L("examined"), L("shift"), L("i")
		b.For("edits", Assign("i", C("memo.applied", e)), Lt(i, C("edit.count", log)), Assign("i", Add(i, Int(1))), func(b *Builder) {
			b.If(F(exec.Budget), func(b *Builder) { b.Do("budget.charge", U64(1)) })
			b.If(Bin("<=", examined, C("edit.start", log, i)), func(b *Builder) { b.Continue("edits") })
			// The positions of recovered errors and of a pinned result do not move with the input.
			b.If(Not(And(And(Bin(">=", from, C("edit.end", log, i)), Not(C("memo.pinned", e))), C("rec.none", C("memo.errs", e)))),
				func(b *Builder) {
					b.If(And(F(exec.Document), F(exec.Budget)), func(b *Builder) { b.Do("budget.freeEnd", L("fm")) })
					b.Return(BoolC(false))
				})
			b.Let("delta", C("edit.delta", log, i))
			b.Set("from", Add(from, L("delta")))
			b.Set("examined", Add(examined, L("delta")))
			b.Set("shift", Add(shift, L("delta")))
			// The value moves by the edit's change in length in the position unit.
			b.Let("vdelta", C("edit.shift", log, i))
			b.Set("vshift", Add(L("vshift"), L("vdelta")))
		})
		b.Do("memo.advance", e, from, examined, shift, C("edit.count", log), L("vshift"))
		b.If(And(F(exec.Document), F(exec.Budget)), func(b *Builder) { b.Do("budget.freeEnd", L("fm")) })
		b.Return(BoolC(true))
	})
	advance.Doc = `memoAdvance applies to the memo entry e the edits of log it does not account for yet, and reports
whether it is still valid. For each edit, in order, an entry that examined only input before it stays, one
that examined only input after it moves by the edit's change in length (in offsets, and its value in
positions), unless it is pinned or holds
recovered errors, and any other is invalid. An entry that lags behind more than PendingEditLimit edits is invalid.
A form specialized for budget charges one unit for each edit it applies, as work of the Document that a parse
from scratch does not do. The entry changes only if it is still valid, and after every charge: one that is not valid
stays in its slot until a store replaces it, and a lookup before that applies the same edits again. The
first test, of memo.seed, is a guard that no production path reaches: the seed of a growth lives within one parse,
when no edit is pending, and a lookup applies edits only to an entry of an earlier parse.`

	kept, longest := L("kept"), L("longest")
	drops := m.AddFunc("historyDrops", []Param{P("kept", TInt), P("longest", TInt)}, []Type{TBool}, []string{exec.Document}, func(b *Builder) {
		// kept < longest/4 in the integers: longest is positive, and the product could pass the width of an int.
		b.Return(And(Bin(">=", longest, Int(exec.HistoryDropMin)), Bin("<=", kept, Bin("/", Bin("-", longest, Int(1)), Int(exec.HistoryDropFactor)))))
	})
	drops.Doc = `historyDrops reports whether an edit of a Document drops everything that the Document keeps of its earlier
parses: kept is the number of units of the text before the edit that the edit keeps, and longest the length of the
longest text since the history was last dropped, the text after the edit included. It does when longest is at least
HistoryDropMin and kept is less than a HistoryDropFactor-th of it.`
}
