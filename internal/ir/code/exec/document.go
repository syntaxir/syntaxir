package exec

import (
	"strings"

	"syntaxir.dev/sxir/internal/ir/code"
)

// QMoved is the size of the reused value, of the entry (doc.move) or of the old run element
// (run.take), that a target which copies reused values copies: for each distinct node in it, one and
// the number of its children and fields. It is zero for a target that places a reused value under a
// shift.
const QMoved = "moved"

// Names of the handle types of the operations of Document edits and runs.
const (
	// EditLog is the edits of a Document, in order.
	EditLog = "EditLog"
	// Run is a repetition run in progress in a Document parse.
	Run = "Run"
)

// Runs is the repetition runs of a Document: for each repetition of the last parse that a parse may
// resume, the elements it matched.
const Runs = "runs"

// documentMove adds to m the host operation that brings the positions of the value of a memo entry
// that an edit of a Document moved (memo.splice) up to date. The positions in a value lie outside the
// parser VM's state, so the operation is checked against the work that the target which implements it
// charges under the budget feature, not against a model.
func documentMove(m *code.Module) {
	entry := code.THandle(Entry)
	m.AddOp(&code.Op{Name: "doc.move", Component: Memo, Params: []code.Param{code.P("e", entry)},
		Results: []code.Type{code.TBool}, Reads: []string{Memo, Host}, Writes: []string{Memo},
		Features: []string{Document}, Kind: code.OpHost, NoReturn: true,
		Cost: code.Cost{Const: 1, Terms: []code.CostTerm{{Coef: 2, Quantity: QMoved}}},
		Contract: `Makes the value of entry e valid at the position of e, after memo.splice moved e: the value
then stands as many positions further as the edits moved e since the value was made valid there. A
target whose values are references places the value under one shift (record 082), which the entry
keeps, so that a later lookup in the same parse returns the same value; it visits no node of the
value. A target that may not change a value that the parse returned moves a copy. Returns false,
changing nothing, when the target cannot move the value (a value of the host that is not made of
nodes and of basic values); the call that finds e then evaluates the rule again. Returns true for an
entry whose value already stands at its position.
The cost is one step for placing the shift. A target that copies also checks the value and then
copies it, in two passes, each of which costs, for each distinct node it visits, one step and one for
each child and field; a refusal costs no more than the check of the nodes it reached.`})
}

// documentEdits adds to m the host operations of the edits that a target applies to a memo entry when
// it finds the entry: the engine and the generated libraries apply an edit at once only to the entries
// at its positions. They are what such an implementation of memo.splice reads and writes, and have no
// reference model: a lazy edit changes no result that a composition could observe, so conformance
// checks them through memo.splice and memo.lookup.
//
// The log keeps the number of its edits, the last edit, which the runs read, and the composed shift
// index of the edits (spec/runtime/documents.md, "Reuse"): for each edit one point, its start as the
// later edits moved it, labeled with its number, the edits from 1. An edit removes the points in the
// positions [start, end], both included, that it replaced, moves those after end and adds its own, which
// also carries the number of the last edit among those it removed and its own that changed the length of
// the text in positions, its moving gen. Every edit that a lookup applies to an entry lies either before
// the entry or after it, since an edit decides at once the entries at its positions, and a later edit
// that removes the point of an earlier one lies on the same side of every such entry and decides at least
// as much; so the points of the edits that an entry does not account for decide it (edit.left, edit.anyLeft,
// edit.next).
func documentEdits(m *code.Module) {
	entry := code.THandle(Entry)
	log := m.AddHandle(EditLog, Memo, "The edits of a Document since its memo was last dropped: their number, the last of them and their composed shift index.")
	host := func(o *code.Op) {
		o.Kind = code.OpHost
		o.Features = []string{Document}
		m.AddOp(o)
	}
	attribute := func(name string, t code.Type, doc string) {
		host(&code.Op{Name: name, Component: Memo, Params: []code.Param{code.P("e", entry)}, Results: []code.Type{t},
			Reads: []string{Memo}, Contract: doc})
	}
	attribute("memo.seed", code.TBool, `Reports whether entry e is the seed of a growth, which no edit keeps. It guards memoAdvance: a seed
lives within one parse, when no edit is pending, so the guard is not reached in a parse; only a case of
conformance, which stores seeds without a parse, reaches it.`)
	attribute("memo.from", code.TInt, `Returns the start of the input that entry e examined, as of the edits it accounts for.`)
	attribute("memo.at", code.TInt, `Returns the position of entry e, as of the edits it accounts for: its start, or the end of the
unit before it that it examined (memo.examine).`)
	attribute("memo.pinned", code.TBool, `Reports whether a call pinned entry e (memo.pin).`)
	attribute("memo.applied", code.TInt, `Returns the number of edits that entry e accounts for.`)
	host(&code.Op{Name: "memo.advance", Component: Memo, Writes: []string{Memo},
		Params: []code.Param{code.P("e", entry), code.P("from", code.TInt), code.P("examined", code.TInt), code.P("shift", code.TInt),
			code.P("applied", code.TInt), code.P("valueShift", code.TInt)},
		Contract: `Records that entry e accounts for the first applied edits: its examined input is [from, examined),
its position, its end and the far position of its expectations move by shift offsets, and the shift of
its value grows by valueShift positions.`})
	count := []code.Param{code.P("log", log)}
	at := []code.Param{code.P("log", log), code.P("i", code.TInt)}
	host(&code.Op{Name: "edit.count", Component: Memo, Params: count, Results: []code.Type{code.TInt}, Reads: []string{Memo},
		Contract: `Returns the number of edits of the log.`})
	for _, a := range [][2]string{{"edit.start", "Returns the start of the input that edit i replaced."},
		{"edit.end", "Returns the end of the input that edit i replaced."},
		{"edit.delta", "Returns how many offsets longer the replacement of edit i is than the input it replaced."},
		{"edit.shift", "Returns how many position units longer the replacement of edit i is than the input it replaced: the shift of the values after it, which is edit.delta where offsets are positions."}} {
		host(&code.Op{Name: a[0], Component: Memo, Params: at, Results: []code.Type{code.TInt}, Reads: []string{Memo},
			Contract: a[1] + " The log keeps only its last edit.", Requires: `i = edit.count(log) - 1 >= 0.`})
	}
	host(&code.Op{Name: "edit.valueShift", Component: Memo, Params: []code.Param{code.P("log", log), code.P("e", entry), code.P("pos", code.TInt), code.P("shift", code.TInt)},
		Results: []code.Type{code.TInt}, Reads: []string{Memo},
		Contract: `Returns how many position units the value of entry e moves when the edits of the log that it does
not account for move it from memo.at(e) to the position pos of the text after them, shift offsets further:
shift where offsets are positions.`,
		Requires: `no edit that e does not account for replaced input that e examined.`})
	since := []code.Param{code.P("log", log), code.P("applied", code.TInt), code.P("pos", code.TInt)}
	host(&code.Op{Name: "edit.left", Component: Memo, Params: since, Results: []code.Type{code.TBool}, Reads: []string{Memo},
		Contract: `Reports whether a point of the index of a moving gen above applied lies before the position pos of
the current text: whether an edit that changed the length of the text in positions, and that an entry
at pos, which accounts for the first applied edits and which no edit since decided at once, does not
account for, lies before it. The moving gen of a point is its edit's number if that edit changed the
length, and otherwise the greatest moving gen of the points the edit removed: the edit lies on the same
side as those of every entry that does not account for them. It counts no unit: its work is at most
EditIndexSteps steps.`,
		Requires: `0 <= applied <= edit.count(log).`})
	host(&code.Op{Name: "edit.anyLeft", Component: Memo, Params: since, Results: []code.Type{code.TBool}, Reads: []string{Memo},
		Contract: `Reports whether a point of the index of an edit after the first applied lies before the position pos
of the current text: whether an edit, of any length, that an entry at pos, which accounts for the first
applied edits and which no edit since decided at once, does not account for, lies before it. It counts
no unit: its work is at most EditIndexSteps steps.`,
		Requires: `0 <= applied <= edit.count(log).`})
	host(&code.Op{Name: "edit.next", Component: Memo, Params: since, Results: []code.Type{code.TInt}, Reads: []string{Memo},
		Contract: `Returns the first point of the index of an edit after the first applied that lies after the position pos
of the current text, or -1 if there is none: the least start, as the later edits moved it, of the edits
that an entry at pos, which accounts for the first applied edits and which no edit since decided at once,
does not account for and that lie after it. Such an entry is kept by all of them exactly when the end
of its examined input, moved as its position was, is at most that start. It counts no unit: its work
is at most EditIndexSteps steps.`,
		Requires: `0 <= applied <= edit.count(log).`})
}

// EditIndexSteps bounds the steps of a query of the composed shift index of a log of at most
// MaxDocumentEdits edits: at most two items of each of the editFan items of a node on each of its at
// most six levels (pkg/runtime/libgo/edit_index.go).
const EditIndexSteps = 2 * 16 * 6

// MaxDocumentEdits is the number of edits that the log of a Document holds at most: the edit that finds
// it full drops the memo entries and the run records and empties the log instead of adding to it.
const MaxDocumentEdits = 1 << 16

// RunField is a field of the record of a run in progress (handle Run), which the operation run.<name>
// reads and run.set<Name> writes.
type RunField struct {
	Name string
	Type code.Type
	Doc  string
}

// RunFields are the fields of the record of a run in progress. A target holds them as fields of its
// record of the run, under the names with the first letter upper-cased where its language needs that
// for access from the printed functions.
func RunFields() []RunField {
	f := func(n string, t code.Type, doc string) RunField { return RunField{n, t, doc} }
	return []RunField{
		f("min", code.TInt, "The least number of elements of the repetition."),
		f("max", code.TInt, "The greatest number of elements of the repetition, or -1 for no bound."),
		f("shiftable", code.TBool, "Whether the values of the elements may move with an edit (no position in them)."),
		f("count", code.TInt, "The number of elements of the run so far, reused or evaluated."),
		f("done", code.TBool, "Whether a reused element ended the repetition: it was empty, or the run reached max."),
		f("moved", code.TBool, "Whether the old run is the one that the edit moved here: none of it lies before the edit."),
		f("editStart", code.TInt, "The start of the input that the one edit since the old run replaced; the greatest int when the old run is of this text."),
		f("editEnd", code.TInt, "The end of the input that the edit replaced; the greatest int when the old run is of this text."),
		f("editDelta", code.TInt, "How many offsets longer the replacement of the edit is than what it replaced; 0 when the old run is of this text."),
		f("editShift", code.TInt, "How many position units longer the replacement of the edit is than what it replaced, the shift of the values after it; 0 when the old run is of this text."),
		f("prefixed", code.TBool, "Whether the run is past its reused prefix (runNext)."),
		f("k", code.TInt, "The number of old elements before the edit that the run reused."),
		f("j", code.TInt, "The index of the first old element after the edit that the run reuses, or -1 before the run is back in step."),
		f("t", code.TInt, "The number of old elements from j on that the run reused."),
		f("seek", code.TInt, "The old element at which the search for the old element after the edit that the run resyncs at resumes (runResync)."),
		f("barred", code.TInt, "The number of old elements that the run cannot resync at: one past the last old element that the scan found to examine input before the end of the edit (runResync)."),
		f("elemStart", code.TInt, "Where the element being evaluated started."),
		f("outerExamined", code.TInt, "The examined end of the enclosing call, set aside while an element is evaluated (doc.enter)."),
		f("outerLow", code.TInt, "The examined start of the enclosing call, set aside while an element is evaluated (doc.enter)."),
		f("mark", code.THandle(Mark), "The isolation of the expectations of the element being evaluated (exp.isolate)."),
	}
}

// documentRuns adds to m the host operations of the repetition runs of a Document (spec/runtime/documents.md,
// "Runs"). A backend calls the compositions of the runs (runStart, runMore, runNext, runBegin, runEnd,
// runFinish) where a repetition of a Document parse starts, reuses elements and evaluates its
// element expression, which it runs itself, so that no operation runs grammar code. The operations hold
// the records of runs and their elements; which record a run takes over, which elements it reuses, and
// what it records are decided by the compositions. They charge nothing: what a run reuses is not an
// event of the parse, and the compositions charge the work of the Document in its free regions.
func documentRuns(m *code.Module, value code.Type) {
	m.AddComponent(Runs, `The repetition runs of a Document: for each repetition of the last parse that a parse may
resume, the positions, the examined input, the value and the expectations of its elements; and the runs
recorded so far in this parse.`)
	run := m.AddHandle(Run, Runs, "A repetition run in progress in a Document parse.")
	r := code.P("r", run)
	i := code.P("i", code.TInt)
	host := func(o *code.Op) {
		o.Kind = code.OpHost
		o.Component = Runs
		if o.Reads == nil {
			o.Reads = []string{Runs}
		}
		o.Features = []string{Document}
		m.AddOp(o)
	}
	host(&code.Op{Name: "run.init", Writes: []string{Runs},
		Params: []code.Param{r, code.P("site", code.TInt), code.P("min", code.TInt), code.P("max", code.TInt), code.P("shiftable", code.TBool)},
		Reads:  []string{Runs, Pos, Rec},
		Contract: `Starts the run r of the repetition site at the position: its fields are the zero values except min, max
and shiftable, j is -1, editStart and editEnd are the greatest int; it has no old run and no new
elements. It notes the recovered errors and the reads of growing results so far, for run.clean.`})
	host(&code.Op{Name: "run.takeHere", Params: []code.Param{r}, Results: []code.Type{code.TBool}, Writes: []string{Runs},
		Contract: `Takes over as the old run of r the record that this parse holds for the site of r at its start, and
reports whether there is one. The records that this parse holds are those it made, and those of the parse
before when no edit came since.`})
	host(&code.Op{Name: "run.previous", Results: []code.Type{code.TBool},
		Contract: `Reports whether the parse may take over the records of the parse before: an edit came since it, and
its records were kept.`})
	host(&code.Op{Name: "run.takeLast", Params: []code.Param{r, code.P("at", code.TInt), code.P("gen", code.TInt)},
		Results: []code.Type{code.TBool}, Writes: []string{Runs},
		Contract: `Takes over as the old run of r the record of the parse before for the site of r at the position at,
if that parse recorded it when the Document had had gen edits, removes it from the records of that parse,
and reports whether it did.`})
	host(&code.Op{Name: "run.oldCount", Params: []code.Param{r}, Results: []code.Type{code.TInt},
		Contract: `Returns the number of elements of the old run of r, 0 if it has none.`})
	for _, a := range [][2]string{{"run.oldStart", "where it started"}, {"run.oldEnd", "where it ended"},
		{"run.oldFrom", "the start of the input it examined"}, {"run.oldExamined", "the end of the input it examined, exclusive"},
		{"run.oldFar", "the position of the expectations it recorded"}} {
		host(&code.Op{Name: a[0], Params: []code.Param{r, i}, Results: []code.Type{code.TInt},
			Requires: `0 <= i < run.oldCount(r).`, Contract: `Returns, for the old element i of r, ` + a[1] + `, as of the edits that r took up to now.`})
	}
	host(&code.Op{Name: "run.oldKept", Params: []code.Param{r, i}, Results: []code.Type{code.THandle(Kept)},
		Requires: `0 <= i < run.oldCount(r).`, Contract: `Returns the expectations that the old element i of r recorded at run.oldFar(r, i).`})
	host(&code.Op{Name: "run.take", Params: []code.Param{r, i, code.P("shift", code.TInt), code.P("valueShift", code.TInt), code.P("gen", code.TInt)},
		Results: []code.Type{value}, Reads: []string{Runs, Host}, Writes: []string{Runs}, NoReturn: true,
		Cost:     code.Cost{Const: 1, Terms: []code.CostTerm{{Coef: 2, Quantity: QMoved}}},
		Requires: `0 <= i < run.oldCount(r); valueShift is 0 unless r is shiftable.`,
		Contract: `Moves the old element i of r: its positions, examined input and far position move by shift offsets, and
its value, which the parse that recorded it made when the Document had had gen edits, then stands
valueShift positions further, placed as doc.move places the value of an entry. Returns its value. With
both 0 it changes nothing.
The cost is one step for placing the value; a target that copies also makes the two passes of doc.move
over the value.`})
	host(&code.Op{Name: "run.resumed", Writes: []string{Runs},
		Contract: `Counts an element that the parse reused from a run, in the statistics of the Document (as doc.reused)
and in its count of resumed elements.`})
	host(&code.Op{Name: "run.add", Writes: []string{Runs},
		Params: []code.Param{r, code.P("after", code.TBool), code.P("start", code.TInt), code.P("end", code.TInt), code.P("from", code.TInt),
			code.P("examined", code.TInt), code.P("far", code.TInt), code.P("kept", code.THandle(Kept)), code.P("v", value)},
		Contract: `Adds to r an element that the parse evaluated: from start to end, having examined [from, examined),
with the expectations kept at far and the value v. It belongs to the new elements before the old elements
after the edit that r reuses, or, with after, to those after them.`})
	host(&code.Op{Name: "run.clean", Params: []code.Param{r}, Results: []code.Type{code.TBool}, Reads: []string{Runs, Rec},
		Contract: `Reports whether, since run.init(r), no recovered error remains and no call read the current result of
a growth, directly or by reusing a result that read one, even of a growth that started and ended within
the run.`})
	host(&code.Op{Name: "run.minimum", Results: []code.Type{code.TInt},
		Contract: `Returns the least number of elements of a run that a Document records, MinRecordedRun outside tests.`})
	host(&code.Op{Name: "run.record", Params: []code.Param{r}, Writes: []string{Runs},
		Contract: `Records in this parse the run r for its site and start, replacing any record there, with the generation
of the Document: the old elements before k, the new elements before the old elements after the edit, the
old elements from j to j + t when j >= 0, and the new elements after them.`})
	host(&code.Op{Name: "doc.log", Results: []code.Type{code.THandle(EditLog)}, Reads: []string{Memo},
		Contract: `Returns the log of the edits of the Document since its memo was last dropped; the parse is of the text
after them all.`})
	for _, f := range RunFields() {
		host(&code.Op{Name: "run." + f.Name, Params: []code.Param{r}, Results: []code.Type{f.Type},
			Contract: `Returns the field ` + f.Name + ` of the run r: ` + f.Doc})
		host(&code.Op{Name: "run.set" + strings.ToUpper(f.Name[:1]) + f.Name[1:], Params: []code.Param{r, code.P("x", f.Type)},
			Writes: []string{Runs}, Contract: `Sets the field ` + f.Name + ` of the run r to x.`})
	}
}

// MinRecordedRun is the number of elements below which a Document records no run of a repetition
// (run.minimum): a short repetition costs little to run again. Every backend records the same runs, so
// that each reuses the same elements.
const MinRecordedRun = 16
