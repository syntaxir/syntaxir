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
	e, log, pos := L("e"), L("log"), L("pos")
	entry, edits := THandle(exec.Entry), THandle(exec.EditLog)
	advance := m.AddFunc("memoAdvance", []Param{P("e", entry), P("log", edits), P("pos", TInt)}, []Type{TBool}, []string{exec.Document, exec.Budget}, func(b *Builder) {
		// A guard for memo.seed: a seed lives within one parse, when no edit is pending, so a lookup never
		// applies edits to one.
		b.If(C("memo.seed", e), func(b *Builder) { b.Return(BoolC(false)) })
		// The edits of a Document are work that a parse from scratch does not do: one step for the
		// queries of the index, whatever the number of edits.
		b.Var("fm", TU64)
		b.If(And(F(exec.Document), F(exec.Budget)), func(b *Builder) { b.Set("fm", C("budget.freeBegin", BoolC(true))) })
		b.If(F(exec.Budget), func(b *Builder) { b.Do("budget.charge", U64(1)) })
		fail := func(b *Builder) {
			b.If(And(F(exec.Document), F(exec.Budget)), func(b *Builder) { b.Do("budget.freeEnd", L("fm")) })
			b.Return(BoolC(false))
		}
		b.Let("applied", C("memo.applied", e))
		applied := L("applied")
		// An edit before the entry that changed the length of the text moves it: the positions that a pinned
		// result read do not move with the input. Any edit before it may change the lines and columns of
		// its recovered errors.
		b.Let("left", C("edit.left", log, applied, pos))
		b.If(And(L("left"), C("memo.pinned", e)), fail)
		b.If(And(Not(C("rec.none", C("memo.errs", e))), C("edit.anyLeft", log, applied, pos)), fail)
		// The entry examined input up to the same distance from its position as when it accounted for the
		// edits it does; an edit after it that starts before that end replaced input it examined.
		b.Let("at", C("memo.at", e))
		b.Let("examined", C("memo.examined", e))
		b.Let("next", C("edit.next", log, applied, pos))
		b.If(And(Bin(">=", L("next"), Int(0)), Bin(">", Add(pos, Bin("-", L("examined"), L("at"))), L("next"))), fail)
		b.Let("shift", Bin("-", pos, L("at")))
		b.Var("vshift", TInt)
		// The value moves by the edits in the position unit.
		b.If(L("left"), func(b *Builder) { b.Set("vshift", C("edit.valueShift", log, e, pos, L("shift"))) })
		b.Do("memo.advance", e, Add(C("memo.from", e), L("shift")), Add(L("examined"), L("shift")), L("shift"), C("edit.count", log), L("vshift"))
		b.If(And(F(exec.Document), F(exec.Budget)), func(b *Builder) { b.Do("budget.freeEnd", L("fm")) })
		b.Return(BoolC(true))
	})
	advance.Doc = `memoAdvance applies to the memo entry e, which a lookup found at the position pos of the current text,
the edits of log it does not account for yet, and reports whether it is still valid. For each edit, in
order, an entry that examined only input before it stays, one that examined only input after it moves by
the edit's change in length (in offsets, and its value in positions), unless the edit changed the length
of the text and the entry is pinned, or the entry holds recovered errors, and any other is invalid,
however many edits there are: the composed shift index of the log decides all of them at once
(edit.left, edit.anyLeft, edit.next), since each lies before or after an entry that no
edit decided at once. A form specialized for budget charges one unit of the Document's work, which a parse
from scratch does not do. The entry changes only if it is still valid: one that is not valid stays in
its slot until a walk or a store removes it. The first test, of memo.seed, is a guard that no
production path reaches: the seed of a growth lives within one parse, when no edit is pending, and a
lookup applies edits only to an entry of an earlier parse.`
}
