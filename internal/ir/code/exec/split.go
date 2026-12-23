package exec

import "syntaxir.dev/sxir/internal/ir/code"

// Suspended is the state component of the calls whose split protocol is suspended while their rule
// body runs.
const Suspended = "suspended"

// CallState is the name of the handle type of the state of a suspended call.
const CallState = "CallState"

// splitCall adds to m the operations of the split call protocol, which holds the state of a call
// between its begin and its end while a target that does not recurse runs the rule body, and the
// operations of the missing-token mode, which only the engine has: the mode records the tokens it
// inserts with the recovered errors (Rec).
func splitCall(m *code.Module, rule, values, ctx, mark, entry code.Type) {
	m.AddComponent(Suspended, `The calls whose rule body runs between the begin and the end of the split call
protocol, each with the state that its begin saved for its end in a record that its caller holds.`)
	st := m.AddHandle(CallState, Suspended, "The record of a suspended call, which its caller holds.")
	stArg := code.P("st", st)
	m.AddOp(&code.Op{Name: "call.state", Component: Suspended, Results: []code.Type{st}, Writes: []string{Suspended},
		Contract: `Returns a record for the state of a call that the caller holds until the call ends.`})
	m.AddOp(&code.Op{Name: "call.save", Component: Suspended,
		Params: []code.Param{stArg, code.P("start", code.TInt), code.P("min", code.TInt), code.P("key", values), code.P("c", ctx),
			code.P("rec", code.TInt), code.P("m", mark)},
		Writes: []string{Suspended},
		Contract: `Saves in st the state that the end of the call needs: its position, its binding level, the
values of its key, its context state, the mark of its recovered errors and the record that its
isolation set aside.`})
	m.AddOp(&code.Op{Name: "call.saveExamined", Component: Suspended,
		Params: []code.Param{stArg, code.P("examined", code.TInt), code.P("low", code.TInt)}, Writes: []string{Suspended},
		Features: []string{Document},
		Contract: `Saves in st the examined input of the enclosing call, which doc.enter returned.`})
	m.AddOp(&code.Op{Name: "call.saveMissing", Component: Suspended,
		Params: []code.Param{stArg, code.P("mark", code.TInt)}, Writes: []string{Suspended}, Features: []string{Missing},
		Contract: `Saves in st the mark of the missing-token record, which missing.mark returned.`})
	for _, a := range []struct {
		name     string
		t        code.Type
		features []string
		doc      string
	}{
		{"call.start", code.TInt, nil, "the position of the call"},
		{"call.min", code.TInt, nil, "the binding level of the call"},
		{"call.key", values, nil, "the values of the key of the call"},
		{"call.ctx", ctx, nil, "the context state of the call"},
		{"call.rec", code.TInt, nil, "the mark of the recovered errors of the call"},
		{"call.mark", mark, nil, "the record that the isolation of the call set aside"},
		{"call.examined", code.TInt, []string{Document}, "the end of the examined input of the enclosing call"},
		{"call.low", code.TInt, []string{Document}, "the start of the examined input of the enclosing call"},
		{"call.missing", code.TInt, []string{Missing}, "the mark of the missing-token record"},
	} {
		m.AddOp(&code.Op{Name: a.name, Component: Suspended, Params: []code.Param{stArg}, Results: []code.Type{a.t},
			Reads: []string{Suspended}, Features: a.features,
			Contract: "Returns " + a.doc + " that st holds.",
			Requires: "st holds a call that call.save saved."})
	}

	miss := []string{Missing}
	m.AddOp(&code.Op{Name: "missing.active", Component: Rec, Results: []code.Type{code.TBool},
		Reads: []string{Rec}, Features: miss,
		Contract: `Reports whether the parse runs in the missing-token mode.`})
	m.AddOp(&code.Op{Name: "missing.recompute", Component: Rec, Params: []code.Param{code.P("r", rule)},
		Results: []code.Type{code.TBool}, Reads: []string{Rec, Rules}, Features: miss,
		Contract: `Reports whether a result of the rule is evaluated again instead of being reused from the memo:
the parse runs in the missing-token mode and the rule is inserting (spec/proofs/memoization.md#setting).`})
	m.AddOp(&code.Op{Name: "missing.mark", Component: Rec, Results: []code.Type{code.TInt},
		Reads: []string{Rec}, Features: miss,
		Contract: `Returns a mark of the missing-token record, for missing.reset.`})
	m.AddOp(&code.Op{Name: "missing.activation", Component: Rec, Results: []code.Type{code.TInt},
		Reads: []string{Rec}, Features: miss,
		Contract: `Returns the start of the innermost activation of an Operators Rule, which missing.setActivation
set: the activation that a #missing site of a line of the rule inserts for. It is 0 outside the
missing-token mode.`})
	m.AddOp(&code.Op{Name: "missing.setActivation", NoReturn: true, Component: Rec, Params: []code.Param{code.P("start", code.TInt)},
		Writes: []string{Rec}, Features: miss,
		Contract: `Sets the start of the innermost activation of an Operators Rule, which missing.activation returns, to
start, in the missing-token mode; does nothing outside it.`})
	m.AddOp(&code.Op{Name: "missing.newest", Component: Rec, Results: []code.Type{code.TInt},
		Reads: []string{Rec}, Features: miss,
		Contract: `Returns the identity of the newest insertion event of the path, 0 when the path is empty. Each
recording of a token on the path is an event of its own, also when an attempt, a reused result or a seed
records it again, so two equal identities mark the same tokens on the path.`})
	m.AddOp(&code.Op{Name: "missing.reset", NoReturn: true, Component: Rec, Params: []code.Param{code.P("mark", code.TInt)},
		Writes: []string{Rec}, Features: miss, Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QTokens}}},
		Contract: `Removes the tokens inserted after mark, in the missing-token mode; does nothing outside it.`,
		Requires: `mark is a result of missing.mark at or before every later mark that is still in use.`})
	m.AddOp(&code.Op{Name: "missing.commit", NoReturn: true, Component: Rec, Params: []code.Param{code.P("pos", code.TInt)},
		Writes: []string{Rec}, Features: []string{Missing, Stream}, Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QTokens}}},
		Contract: `Forgets the tokens inserted before pos, in the missing-token mode, at a cost of one step for each
token it forgets; does nothing outside it. The path still counts them: missing.mark counts them,
missing.newest returns the identity of the newest of them while no token after them is on the path, and
a mark taken at or after the last of them resets as before. No site inserts again where a forgotten
token is.`,
		Requires: `pos is a commit point of a stream, at or before the position and at or after the pos of every
earlier missing.commit, so that the tokens before pos are the first tokens of the path. No later step
inserts a token before pos, replays a token before pos (missing.replay, missing.replayResult) or copies
or resets the tokens after a mark taken before a forgotten token (opr.attemptMissing, the seeds of
growths, missing.reset), except the failure of a call open at the commit, which ends the parse: after
it, the parse calls no operation of the mode but missing.reset, missing.mark and those that read the
rules or the activation.`})
	m.AddOp(&code.Op{Name: "missing.replay", Component: Rec, Params: []code.Param{code.P("e", entry)},
		Writes: []string{Rec}, Features: miss, NoReturn: true,
		Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QTokens}, {Coef: 1, Quantity: QErrs}}},
		Contract: `Records again the tokens that the call of entry e inserted and the errors it recovered, as
rec.add does for the errors outside the missing-token mode. When the call inserted a token and none of its
tokens is recorded anew, each being present already, it records on the path an entry that holds no token, so
that the path grows: missing.newest is unchanged, missing.reset removes the entry as it removes a token, a
copy of the entries after a mark keeps it, and it costs nothing.`,
		Requires: `The parse runs in the missing-token mode, and no token of e is before the pos of the last
missing.commit.`})
	m.AddOp(&code.Op{Name: "missing.replayResult", Component: Rec, Params: []code.Param{code.P("s", code.THandle(Res))},
		Writes: []string{Rec}, Features: miss, NoReturn: true,
		Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QTokens}, {Coef: 1, Quantity: QErrs}}},
		Contract: `Records again the tokens that the call of the result s that a context kept inserted and the
errors it recovered, as missing.replay does for a memo entry.`,
		Requires: `The parse runs in the missing-token mode, and no token of s is before the pos of the last
missing.commit.`})
}
