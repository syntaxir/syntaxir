// Package exec declares the operations of the SyntaxIR parser VM in Exec IR (design 065): their
// signatures, behavior contracts, preconditions, effects and cost bounds. The declarations are
// shared by every target; each target implements them, and the conformance suite
// (internal/ir/code/exec/conform) checks an implementation against a reference model
// (internal/ir/code/exec/ref).
//
// Parser returns the whole module, which the compositions and the conformance cases of every family
// are written over. Cost quantities are named by the constants Q…, which the reference
// models compute.
package exec

import "syntaxir.dev/sxir/internal/ir/code"

// Features of the parser VM.
const (
	Budget   = "budget"
	Document = "document"
	Observe  = "observe"
	Missing  = "missing"
	Stream   = "stream"
	Typed    = "typed"
	// Units is the feature of a parse that counts logical compute units (spec/runtime/parsing.md,
	// Compute Units): the compositions count the events of the call protocol and check the counter
	// at the points that the specification lists. It replaces Budget, whose charges it does not make.
	Units = "units"
)

// State components.
const (
	Memo  = "memo"
	Seen  = "seen"
	Bud   = "budget"
	Depth = "depth"
	Env   = "env"
	// Host is the host: the values and nodes it builds, opaque to the parser VM.
	Host = "host"
	// Rec is the recovered-error list.
	Rec = "recovered"
	// Rules is the grammar's rules: their descriptors and bodies.
	Rules = "rules"
	// Thr is the state of the threshold policy: the evaluation of a threshold rule in progress and the
	// start table.
	Thr = "threshold"
)

// Cost quantities: abstract measures of the state before a call, computed by the reference model.
const (
	// QPending is the number of edits since the entry under the call's key was stored or last found,
	// counting an entry that memo.splice removed and a target may still hold: the edits that a target
	// which applies them to an entry when it finds it has yet to apply.
	QPending = "pending_edits"
	// QN is the argument n of budget.charge.
	QN = "n"
	// QPruned is the number of memo entries stored before the call's position argument.
	QPruned = "pruned"
	// QCovered is the number of positions the memo covers from its floor: what a target that keeps
	// slots per position pays for at most when it prunes them, moves the rest and drops the indexes of
	// crowded positions. It bounds one call; the rest moves only when at least as many slots were
	// dropped since it last did.
	QCovered = "covered"
	// QVars is the number of variables of the rule's memo key.
	QVars = "vars"
	// QKeyBytes is the sum of the lengths, in bytes of UTF-8, of the string values of the variables of
	// the rule's memo key.
	QKeyBytes = "key_bytes"
	// QEnvPath is the number of nodes on the path to a slot of a persistent vector of the variables
	// with 16 children for each node: the levels above the leaves, and the leaf. It is the same for
	// every slot.
	QEnvPath = "env_path"
	// QEnvRebind is QEnvPath when the value of the call differs from the one the slot holds, and 0
	// when they are equal: the nodes that a rebind copies.
	QEnvRebind = "env_rebind"
	// QErrs is the number of recovered errors that the call copies: those of its argument, or those
	// recovered after its mark.
	QErrs = "errs"
	// QTokens is the number of missing tokens that the call removes (those inserted after its mark, or
	// for rule.invokePlain those that its failed body inserted), copies (for opr.attemptMissing those
	// inserted after its mark) or records again (those that the call of its entry or the match
	// inserted).
	QTokens = "tokens"
	// QSegs is the number of entries of the recovered-error list after the mark of the call, or for
	// grow.adopt and grow.keepStep after the mark that the growth took when it began: errors that rec.push recorded and
	// lists that rec.add recorded or rec.since put in their place.
	QSegs = "segs"
	// QValueCompare is what comparing the value of the call with the one the slot holds inspects: two
	// for each byte of two strings of the same length that are not the same bytes of the same memory,
	// one for two such strings that are (the comparison reads none of them), and 0 for anything else.
	QValueCompare = "value_compare"
)

// Names of handle types.
const (
	Entry = "Entry"
	// Draft is a result on its way into the memo.
	Draft  = "Draft"
	Values = "Values"
	// Value is a value or node of a rule's result.
	Value = "Value"
	// Errs is a list of recovered errors that a memo entry keeps.
	Errs = "Errs"
	// Err is one recovered error.
	Err = "Err"
	// Datum is a value that a variable holds or an action expression produces.
	Datum = "Datum"
	// Scope is a variable environment.
	Scope = "Scope"
	// Rule is a rule's descriptor.
	Rule = "Rule"
)

// Parser returns the module of every operation of the Exec dialect, without functions: the state and
// operations of a memoized rule call (memoizedCall) and those with which rules parse the input and report
// on it (addParsing). The operations on values and the application of action expressions are those of the Action
// dialect (internal/ir/code/action), which action.Declare adds to the module; the compositions of the
// abstract machine are written over both.
func Parser() *code.Module {
	m := memoizedCall()
	addParsing(m)
	return m
}

// memoizedCall returns the module of the state and operations of a memoized rule call, without
// functions: the memo table, deferred memoization, the budget, the nesting depth, the variable
// environment and the recovered errors, with the host and the rules they refer to.
func memoizedCall() *code.Module {
	m := code.NewModule("parser", Budget, Document, Observe, Missing, Stream, Typed, Units)
	m.AddComponent(Memo, `The memo table: results of rule calls by key. A key is a rule, a position,
a binding level and the values of the rule's variables.`)
	m.AddComponent(Seen, `The record of deferred memoization: which rules were called at which positions,
and per rule the counts that decide when it is memoized eagerly. It is created with the number of
rules whose memoization is deferred.`)
	m.AddComponent(Bud, `The work budget of the parse: the units charged or counted so far and the limit, zero
for none.`)
	m.AddComponent(Depth, `The nesting depth of rule calls and its limit.`)
	m.AddComponent(Env, `The variable environment: one current value for each declared variable, in a slot
that the grammar fixes. An environment is persistent: a binding makes a new one and changes none that a
backtracking point holds. Values handles stand for the values of a rule's variables, compared by the
host's value equality.`)

	m.AddComponent(Host, `The host: values and nodes, which the parser VM passes on without reading.`)
	m.AddComponent(Rec, `The list of errors recovered so far in the parse.`)
	m.AddComponent(Rules, `The rules of the grammar: their descriptors and bodies.`)

	entry := m.AddHandle(Entry, Memo, "A memo entry: the result of a rule call with its outcome and end.")
	draft := m.AddHandle(Draft, Memo, "The result of a rule call on its way into the memo, which its call fills before it is stored.")
	values := m.AddHandle(Values, Env, "The values of a rule's variables, as a memo key.")
	value := m.AddHandle(Value, Host, "The value of a rule's result: a node or a typed value.")
	errs := m.AddHandle(Errs, Rec, "The errors recovered in a rule call, kept with its memo entry.")
	datum := m.AddHandle(Datum, Host, "A value that a variable holds or an action expression produces, which only the host reads.")
	scope := m.AddHandle(Scope, Env, "A variable environment, which bindings replace and never change.")
	rule := m.AddHandle(Rule, Rules, "A rule's descriptor.")
	result := []code.Param{code.P("silent", code.TBool), code.P("value", value), code.P("errs", errs)}
	key := []code.Param{code.P("rule", code.TInt), code.P("pos", code.TInt), code.P("level", code.TInt), code.P("key", values)}
	// Looking a key up and storing an entry cost nothing: the call charges or counts its key
	// (budget.chargeKey, units.key). A lookup in a Document costs the edits it applies to the entry it
	// finds.
	scan := code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QPending}}}
	with := func(ps []code.Param, more ...code.Param) []code.Param {
		return append(append([]code.Param(nil), ps...), more...)
	}

	docOnly := code.P("docOnly", code.TBool)
	m.AddOp(&code.Op{Name: "memo.lookup", NoReturn: true, Component: Memo, Params: with(key, docOnly), Results: []code.Type{entry, code.TBool},
		Reads: []string{Memo}, Cost: scan,
		Contract: `Returns the entry stored under the key, if one is there and not replaced, and true;
otherwise false and an entry that must not be used. Two keys are equal when their rules, positions
and levels are equal and the host's value equality holds for their values. A lookup with docOnly set,
for a rule that only a Document memoizes, finds an entry only if each string of the key holds the
value of the same assignment as the entry's (env.key), or the initial value of the variable on both
sides, not merely an equal value, which it decides at a constant cost for each variable. It finds
that entry however many entries are stored at the position, as a lookup without docOnly does: the
evaluation after a miss can reuse a recorded run, whose iterations count no unit, so the units do
not bound what a miss costs (Work of a Document Parse in spec/runtime/documents.md).`,
		Laws: []string{"two lookups with no write of memo between them return the same result"}})
	m.AddOp(&code.Op{Name: "memo.draft", Component: Memo, Params: with([]code.Param{code.P("pos", code.TInt), code.P("ok", code.TBool),
		code.P("end", code.TInt)}, result...), Results: []code.Type{draft}, Writes: []string{Memo},
		Contract: `Returns the draft of an entry at pos: the result of a call with the outcome ok, its end, whether it
was computed in a silent context, its value and its recovered errors. The other operations on a draft add
to it what its entry records besides. It is no entry before memo.store stores it.`,
		Requires: `end is at least pos.`})
	m.AddOp(&code.Op{Name: "memo.store", Component: Memo, Params: with(key, code.P("d", draft), docOnly),
		Reads: []string{Memo}, Writes: []string{Memo},
		Contract: `Stores the draft d as the entry under the key, in place of the entry stored under the same key.
The store never narrows the calls that the entry under the key answers: when a lookup would return that
entry and it was computed outside a silent context while d was computed inside one, the store keeps it and
adds the present set of d to its own; otherwise the new entry has what d holds, and in its present set also
that of the entry it replaces if a lookup would return that one. Either way the entry answers the calls in
contexts whose growths are all in the union (ctx.allows), since a result stored in the memo read no growing
result and is the same in each of them. Entries under other keys are unchanged. With docOnly set, the key of
a stored entry matches only the key of a lookup with the same values (see memo.lookup), so the store replaces
the entry of the same values only, and finds it however many entries are stored at the position.`,
		Requires: `memo.draft made d at pos, and no store took it. The handle of the entry that the store replaces is
not used after it: an implementation may reuse it for a later entry.`})
	m.AddOp(&code.Op{Name: "memo.storeThreshold", Component: Memo, Params: with(key, code.P("d", draft)),
		Reads: []string{Memo}, Writes: []string{Memo},
		Contract: `Stores the draft d of a threshold rule under the key as memo.store does with docOnly not set. The
storage that a memo takes may depend on whether it holds entries of threshold rules only, and nothing
else of the memo does.`,
		Requires: `memo.draft made d at pos, and no store took it. The handle of the entry that the store replaces is
not used after it: an implementation may reuse it for a later entry.`})
	m.AddOp(&code.Op{Name: "memo.prune", Component: Memo, Params: []code.Param{code.P("pos", code.TInt)},
		Reads: []string{Memo}, Writes: []string{Memo}, Features: []string{Stream}, NoReturn: true,
		Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QPruned}, {Coef: 3, Quantity: QCovered}}},
		Contract: `Removes the entries stored at positions before pos and raises the floor of the memo to pos.
Below the floor the memo keeps nothing: a lookup there finds no entry, and a store there has no effect.
The removed entries are no longer valid; entries at or after pos are unchanged. The cost bounds one prune:
a target that keeps slots per position moves those at or after pos only when at least as many were dropped
before, so that all prunes of a parse together do not pay for the entries that stay at each.`,
		Requires: `pos is at least the floor (memo.floor). The handles of the removed entries are not used
after the prune: an implementation may reuse them for later entries.`})
	m.AddOp(&code.Op{Name: "memo.floor", Component: Memo, Results: []code.Type{code.TInt}, Reads: []string{Memo},
		Features: []string{Stream},
		Contract: `Returns the floor of the memo: 0 at the start of a parse, then the position of the last
memo.prune.`})
	doc := []string{Document}
	m.AddOp(&code.Op{Name: "memo.examine", Component: Memo,
		Params: []code.Param{code.P("d", draft), code.P("before", code.TBool), code.P("end", code.TInt)},
		Writes: []string{Memo}, Features: doc,
		Contract: `Records with the draft d the input that the call which computed it examined, for the reuse of
its entry after an edit (memo.splice): from the position of d, or from the unit before it if before (a call
reads at most that unit before its position, to tell a line start), to end, exclusive, and for the
report of a call that reuses the entry in an observed parse (memo.examined).`,
		Requires: `end is at or after the position of d.`})
	m.AddOp(&code.Op{Name: "memo.examined", Component: Memo, Params: []code.Param{code.P("e", entry)},
		Results: []code.Type{code.TInt}, Reads: []string{Memo}, Features: doc,
		Contract: `Returns the end of the input that memo.examine recorded with the draft of entry e.`,
		Requires: `memo.examine recorded the input that entry e examined.`})
	m.AddOp(&code.Op{Name: "memo.before", Component: Memo, Params: []code.Param{code.P("e", entry)},
		Results: []code.Type{code.TBool}, Reads: []string{Memo}, Features: doc,
		Contract: `Reports whether the input that memo.examine recorded with the draft of entry e starts before its position;
false if none was recorded.`})
	m.AddOp(&code.Op{Name: "memo.pin", Component: Memo, Params: []code.Param{code.P("d", draft)},
		Writes: []string{Memo}, Features: doc,
		Contract: `Marks the entry of the draft d as depending on positions, not only on the input it examined: an
edit before it removes it instead of moving it (memo.splice).`})
	m.AddOp(&code.Op{Name: "memo.splice", Component: Memo,
		Params: []code.Param{code.P("start", code.TInt), code.P("end", code.TInt), code.P("delta", code.TInt)},
		Reads:  []string{Memo}, Writes: []string{Memo}, Features: doc,
		Contract: `Applies an edit of the input that replaces [start, end) with input delta units longer. An
entry whose recorded examined input ends at or before start stays where it is. An entry whose recorded
examined input starts at or after end, that is not pinned and has no recovered errors, moves by delta:
it is found at its position plus delta, and its end and its examined input move with it, and its
value moves when it is reused (doc.move). Every other entry is removed. An edit that deletes input
and puts none in its place can bring an entry that stays and one that moves to one key, and the memo
then keeps one of them: the one computed outside a silent context if the other was computed inside
one, and otherwise the one that moved, with the union of the present sets of the two (memo.setPresent).
In a parse neither examined any input, so both hold the same result, and the one kept answers every
call that either would answer. The handles of all entries from
before the edit are no longer valid: a target may copy the entries it keeps. What a target records with
an entry besides these moves with it as that record says (memo.setExpected). The operation costs
nothing: a target may apply the edit to an entry when it next finds the entry instead of at once, so
that memo.lookup does that work, one step for each edit applied. Lookups then see what they would have
seen had the edit applied at once.`,
		Requires: `0 <= start <= end, and start <= end + delta.`})
	for _, a := range []struct {
		name     string
		t        code.Type
		doc      string
		requires string
	}{
		{"memo.ok", code.TBool, "Returns whether the call of entry e succeeded.", ""},
		{"memo.end", code.TInt, "Returns the end of the match of entry e.", `memo.ok(e): a failure has no end, and an
entry need not keep the one that memo.draft took.`},
		{"memo.silent", code.TBool, "Returns whether entry e was computed in a silent context.", ""},
		{"memo.value", value, "Returns the value of entry e.", ""},
		{"memo.errs", errs, "Returns the recovered errors of entry e.", ""},
	} {
		m.AddOp(&code.Op{Name: a.name, Component: Memo, Params: []code.Param{code.P("e", entry)},
			Results: []code.Type{a.t}, Reads: []string{Memo}, Contract: a.doc, Requires: a.requires})
	}

	m.AddOp(&code.Op{Name: "seen.first", Component: Seen,
		Params:  []code.Param{code.P("rule", code.TInt), code.P("pos", code.TInt)},
		Results: []code.Type{code.TBool}, Reads: []string{Seen}, Writes: []string{Seen},
		Contract: `Records a call of the rule at pos and reports whether its memoization is deferred: true
when the rule is not eager and has not been called at pos before. Each rule counts its calls and its
repeated calls, the calls at a position where it was called before. A call that finds the rule eager
returns false and records nothing. Otherwise the call count grows by one, and when it reaches 2^31
both counts are halved (rounding down); a repeated call then grows the repeat count, and when the
repeats exceed the calls divided by 16 (rounding down), the rule becomes eager for the rest of the
parse. The policy decides how
many rule bodies run, which the statistics report, so every target follows it exactly. The record
costs nothing, and deferring memoization changes no unit that a call charges or counts.`,
		Requires: `0 <= rule < the number of rules the component was created with; pos >= 0.`})

	m.AddOp(&code.Op{Name: "seen.defers", Component: Seen, Results: []code.Type{code.TBool}, Reads: []string{Seen},
		Contract: `Reports whether the parse defers the memoization of a rule at a position to the rule's second
call there (seen.first): a parse of a whole input or of a prefix does, and a stream parse and a
Document parse memoize on the first call.`})

	m.AddOp(&code.Op{Name: "budget.charge", Component: Bud, Params: []code.Param{code.P("n", code.TU64)},
		Reads: []string{Bud}, Writes: []string{Bud}, Features: []string{Budget}, NoReturn: true,
		Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QN}}},
		Contract: `Charges n units, as n charges of one unit do. When the limit is not zero and the units used
plus n exceed it, the parse ends with a limit interruption at the first unit that does not fit, which
reports the limit as the units used and one unit requested; otherwise n is added to them.
Charges are never rolled back. A target may also observe cancellation here, at intervals of its
choice, and end the parse with a cancellation interruption.`,
		Laws: []string{"charge(a); charge(b) may merge into charge(a+b) when nothing observable lies between them and no commit separates them"}})
	m.AddOp(&code.Op{Name: "budget.chargeKey", Component: Bud, Params: []code.Param{code.P("r", rule)},
		Reads: []string{Bud, Env, Rules}, Writes: []string{Bud}, Features: []string{Budget}, NoReturn: true,
		Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QVars}, {Coef: 1, Quantity: QKeyBytes}}},
		Contract: `Charges the lookup of the memo key of a call of the rule, as budget.charge does: one unit for
each variable that the rule reads and one for each byte of the UTF-8 encoding of each string value
that such a variable holds. A call of a rule that a parse from scratch memoizes pays it whether or not
it looks the key up, so that deferring memoization changes no unit; a rule that reads no variable
charges nothing.`})
	m.AddOp(&code.Op{Name: "budget.poll", Component: Bud, Kind: code.OpHost, Reads: []string{Bud}, Writes: []string{Bud}, NoReturn: true,
		Contract: `Counts a step of work that charges no unit toward the interval at which the parse observes
cancellation and its memory limit, and observes them at the end of each interval: with budget controls
where budget.charge of one unit would, and with logical compute units, which such work does not
advance, after each interval of as many of these steps. It charges and counts nothing, so it never ends the parse
with a limit interruption of Compute; it may end it with a cancellation or memory interruption. Only
builds with budget controls or logical units (Budget, Units) call it.`})
	m.AddOp(&code.Op{Name: "budget.used", Component: Bud, Results: []code.Type{code.TU64},
		Reads: []string{Bud}, Features: []string{Budget},
		Contract: `Returns the units charged so far: by budget.charge and inside other operations.`})

	m.AddOp(&code.Op{Name: "budget.freeBegin", Component: Bud, Params: []code.Param{code.P("on", code.TBool)}, Results: []code.Type{code.TU64},
		Reads: []string{Bud}, Writes: []string{Bud}, Features: []string{Budget, Document},
		Contract: `Opens a region of Document work when on is true, and returns the mark that budget.freeEnd takes.
The units that the region charges are work that only a Document parse does: no Compute limit, the default
or an explicit one, counts them, and they are no event of the parse. They still advance the polls for
cancellation and memory. The region must end before any work that a parse from scratch counts starts, and a
region does not nest. When on is false, it opens no region and charges nothing.`})
	m.AddOp(&code.Op{Name: "budget.freeEnd", Component: Bud, Params: []code.Param{code.P("mark", code.TU64)},
		Reads: []string{Bud}, Writes: []string{Bud}, Features: []string{Budget, Document}, NoReturn: true,
		Contract: `Ends the region that budget.freeBegin opened with mark, if it opened one. It charges nothing.`})

	m.AddOp(&code.Op{Name: "units.count", Component: Bud, Params: []code.Param{code.P("n", code.TU64)},
		Reads: []string{Bud}, Writes: []string{Bud}, Features: []string{Units},
		Contract: `Counts n logical compute units: adds n to the units counted so far, without comparing them with
the limit. A count never runs ahead of the events it counts.`})
	m.AddOp(&code.Op{Name: "units.check", Component: Bud, Reads: []string{Bud}, Writes: []string{Bud}, Features: []string{Units},
		NoReturn: true,
		Contract: `Checks the units counted so far. When the limit is not zero and they exceed it, the parse ends with a
limit interruption that reports the limit and the units counted, and no units requested. The check also
observes cancellation, and then the memory count, once at least 256 units have been counted since they were
last observed, and ends the parse with their interruption first. The parse adds the units of the events
performed so far before it checks, so that the count compared is exactly their sum.`})
	m.AddOp(&code.Op{Name: "units.key", Component: Bud, Params: []code.Param{code.P("r", rule)},
		Reads: []string{Bud, Env, Rules}, Writes: []string{Bud}, Features: []string{Units}, NoReturn: true,
		Contract: `Counts the key of a call of the rule, a sized event: one unit for each variable that the rule reads
and one for each byte of the UTF-8 encoding of each string value that such a variable holds, and checks
the counter as units.check does when it counts any. A rule that reads no variable counts nothing.`})

	m.AddOp(&code.Op{Name: "depth.enter", Component: Depth, Reads: []string{Depth}, Writes: []string{Depth}, NoReturn: true,
		Contract: `Enters a rule call: adds one to the depth. When the depth then exceeds the limit, the parse
ends with a nesting interruption.`})
	m.AddOp(&code.Op{Name: "depth.exit", Component: Depth, Reads: []string{Depth}, Writes: []string{Depth},
		Contract: `Leaves a rule call: subtracts one from the depth.`,
		Requires: `The depth is greater than zero.`})
	m.AddOp(&code.Op{Name: "depth.current", Component: Depth, Results: []code.Type{code.TInt}, Reads: []string{Depth},
		Contract: `Returns the depth.`})
	addEnvironment(m, datum, scope, rule, values)
	addRecovery(m, errs)
	return m
}

// addRecovery adds the operations of the recovered-error list. The list is a sequence of entries,
// each an error that rec.push recorded or a list that rec.add recorded or rec.since put in place of
// the entries after its mark. A list is immutable and shared: rec.since makes one of the entries
// after its mark, at a cost of one step for each, which a parse that counts compute units counts as
// the entries taken (rec.entries), and rec.add records one as one entry, which costs nothing, so a
// list of any length is replayed for a constant. Recording an error costs nothing, because making it
// is the event that the parse counts. The errors of a list keep the positions they were
// made at: no list moves, since an entry of a Document that holds recovered errors does not move
// after an edit (memo.advance). It stays if it examined only input before the edit, and otherwise
// stops being valid.
func addRecovery(m *code.Module, errs code.Type) {
	err := m.AddHandle(Err, Rec, "A syntax error that a recovery made.")
	mark := []code.Param{code.P("mark", code.TInt)}
	const atMost = `mark is a mark of the list: a result of rec.mark at most its current length, and no
rec.since with a smaller mark has run since rec.mark returned it.`
	m.AddOp(&code.Op{Name: "rec.mark", Component: Rec, Results: []code.Type{code.TInt}, Reads: []string{Rec},
		Contract: `Returns the number of entries of the list, which rec.truncate and rec.since take.`})
	m.AddOp(&code.Op{Name: "rec.push", Component: Rec, Params: []code.Param{code.P("e", err)}, Writes: []string{Rec},
		Contract: `Records e after the recovered errors, as one entry.`})
	m.AddOp(&code.Op{Name: "rec.entries", Component: Rec, Params: mark, Results: []code.Type{code.TInt}, Reads: []string{Rec},
		Contract: `Returns the number of entries after the mark: those that rec.since takes as its list.`, Requires: atMost})
	m.AddOp(&code.Op{Name: "rec.truncate", Component: Rec, Params: mark, Writes: []string{Rec},
		Contract: `Drops the entries after the mark, and with them their errors.`, Requires: atMost})
	m.AddOp(&code.Op{Name: "rec.since", Component: Rec, Params: mark, Results: []code.Type{errs}, Reads: []string{Rec},
		Writes: []string{Rec}, NoReturn: true, Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QSegs}}},
		Contract: `Returns the list of the errors recovered after the mark, and puts it in place of the
entries after the mark, so that the errors stay the same and the list has one entry after the mark. When
there is one entry after the mark, an error or a list, returns it as the list, and the list does not
change. When there is none, returns an empty list and the list does not change. A list never changes once
made: later writes of the list do not change it.`, Requires: atMost})
	m.AddOp(&code.Op{Name: "rec.add", Component: Rec, Params: []code.Param{code.P("errs", errs)}, Writes: []string{Rec},
		Contract: `Records the errors of errs again, after the recovered errors, as one entry that shares
errs; an empty list records nothing.`})
	m.AddOp(&code.Op{Name: "rec.none", Component: Rec, Params: []code.Param{code.P("errs", errs)}, Results: []code.Type{code.TBool},
		Contract: `Reports whether the list of errors is empty. The null handle is the empty list.`})
	m.AddOp(&code.Op{Name: "stream.settleErrors", Component: Rec, Writes: []string{Rec}, Features: []string{Stream},
		NoReturn: true, Cost: code.Cost{Const: 16},
		Contract: `Forgets the recovered errors, which were delivered and collected, and counts none as delivered.
It costs one step for each slot it clears of the scratch it keeps for the next element, which holds at
most 16; a larger list is released without clearing it.`,
		Requires: `The parse retains the tail (stream.tail), and no call holds a mark of the list.`})
}

// addEnvironment adds the operations of the variable environment. Each is one step over the
// representation of the environment, so no composition divides them further; a target chooses that
// representation, and shares the key of the initial environment if it likes.
func addEnvironment(m *code.Module, datum, scope, rule, values code.Type) {
	slot := code.P("slot", code.TInt)
	m.AddOp(&code.Op{Name: "env.lookup", Component: Env, Params: []code.Param{slot}, Results: []code.Type{datum},
		Reads: []string{Env}, NoReturn: true, Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QEnvPath}}},
		Contract: `Returns the current value of the variable in slot.`,
		Requires: `slot is the slot of a declared variable.`,
		Laws:     []string{"two lookups with no write of env between them return the same value"}})
	m.AddOp(&code.Op{Name: "env.bind", Component: Env, Params: []code.Param{slot, code.P("v", datum)},
		Reads: []string{Env}, Writes: []string{Env}, NoReturn: true,
		Cost: code.Cost{Const: 1, Terms: []code.CostTerm{{Coef: 1, Quantity: QValueCompare}, {Coef: 1, Quantity: QEnvRebind}}},
		Contract: `Makes v the value of the variable in slot, in a new environment that shares what it can with
the current one. When the host's value equality holds between v and the value the slot holds, the
environment stays the one it is, so that equal bindings keep what depends on its identity. Environments
that env.scope returned earlier do not change.`,
		Requires: `slot is the slot of a declared variable, and v is a value that it may hold.`})
	m.AddOp(&code.Op{Name: "env.scope", Component: Env, Results: []code.Type{scope}, Reads: []string{Env},
		Contract: `Returns the current environment, which env.restore takes.`})
	m.AddOp(&code.Op{Name: "env.restore", Component: Env, Params: []code.Param{code.P("s", scope)}, Writes: []string{Env},
		Contract: `Makes s the current environment: the bindings made since it was current are gone.`})
	m.AddOp(&code.Op{Name: "env.key", Component: Env, Params: []code.Param{code.P("r", rule)}, Results: []code.Type{values},
		Reads: []string{Env},
		Contract: `Returns the values of the variables the rule reads, as its memo key. Two keys are equal when
they have the same length and the host's value equality holds for each pair of their values. Taking
the key costs nothing: the call charged or counted it (budget.chargeKey, units.key).`})
}
