package exec

import "syntaxir.dev/sxir/internal/ir/code"

// streamWindow adds to m the window of a stream parse and its host operations: the input buffer,
// the memory of delivered elements, the delivery callbacks and cancellation at stream boundaries.
// Stream commitment composes them with memo.prune. Each has a contract and a cost bound but no
// reference model: its effect lies outside the parser VM's state or is not observable in the
// parse result, so it is checked against the work that the target which implements it charges under
// the budget feature.
func streamWindow(m *code.Module, value code.Type) {
	m.AddComponent(Win, `The window of a stream parse: the input read and kept, the callback that receives the
elements of the #stream repetition, the recovered errors delivered so far, and the memory that the
delivered elements held.`)
	stream := []string{Stream}
	host := func(o *code.Op) {
		o.Kind = code.OpHost
		m.AddOp(o)
	}
	host(&code.Op{Name: "stream.emits", Component: Win, Results: []code.Type{code.TBool}, Reads: []string{Win},
		Features: stream,
		Contract: `Reports whether the parse delivers the elements of a #stream repetition to a callback.`})
	host(&code.Op{Name: "stream.start", Component: Win, Results: []code.Type{code.TInt}, Reads: []string{Win},
		Features: stream, Contract: `Returns the id of the start rule of the stream parse.`,
		Requires: `The parse delivers elements (stream.emits).`})
	host(&code.Op{Name: "stream.check", Component: Bud, Reads: []string{Bud}, Writes: []string{Bud}, Features: stream,
		NoReturn: true,
		Contract: `Observes cancellation and the limits of the parse at a stream boundary, and ends the parse with
the interruption that applies.`})
	host(&code.Op{Name: "stream.report", Component: Win, Reads: []string{Win}, Writes: []string{Win}, Features: stream,
		NoReturn: true,
		Contract: `Delivers the recovered errors committed since the last report to the diagnostic callback and the
retained tail. An error of the callback ends the parse with it, before the element is delivered.`})
	host(&code.Op{Name: "stream.deliver", Component: Win, Params: []code.Param{code.P("v", value)},
		Reads: []string{Win}, Writes: []string{Win}, Features: stream, NoReturn: true,
		Contract: `Passes the element v, nil for a value-free repetition, to the callback; v is final from then on.
An error of the callback ends the parse unchanged.`,
		Requires: `The parse delivers elements.`})
	host(&code.Op{Name: "stream.discard", Component: Win, Params: []code.Param{code.P("keep", code.TInt)},
		Reads: []string{Win}, Writes: []string{Win}, Features: stream, NoReturn: true, Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QStreamScan}}},
		Contract: `Discards the input before keep, when at least half of the buffer can go; later reads before keep
are not supported. The line and column of the new base are kept.`})
	host(&code.Op{Name: "stream.cutText", Component: Win, Params: []code.Param{code.P("pos", code.TInt)},
		Reads: []string{Win}, Writes: []string{Win}, Features: stream, NoReturn: true,
		Contract: `Makes pos the commit point of the text: from then on no text of a node begins before pos
(node.rangeText), and a host read of the text of a range [start, end), as a trace makes, is the input
of [max(start, pos), max(end, pos)), whatever input the stream still holds before pos, so it never
depends on how the input arrives.`})
	host(&code.Op{Name: "stream.release", Component: Win, Reads: []string{Win}, Writes: []string{Win}, Features: stream,
		NoReturn: true, Cost: code.Cost{Terms: []code.CostTerm{{Coef: 2, Quantity: QStreamFrames}}},
		Contract: `Releases what the elements committed so far held: the trail, the capture frames and the node
chunks that no active call refers to, so that a delivered element is not kept alive through the parser.
The effect is memory held, which the parse result does not show.`,
		Requires: `Every call of the delivered elements has returned.`})
	host(&code.Op{Name: "stream.dropRecords", Component: Win, Params: []code.Param{code.P("pos", code.TInt)},
		Reads: []string{Win}, Writes: []string{Win}, Features: stream,
		NoReturn: true, Cost: code.Cost{Terms: []code.CostTerm{{Coef: 1, Quantity: QStreamInactive}}},
		Contract: `Discards what the parse keeps about the positions before pos besides the memo, which no later
call reads: the records of skips and of the profile, and what the inactive capacity of the trail and of a
target's value stack refers to. Later calls never read them, so the parse result does not show the
difference.`})
	host(&code.Op{Name: "stream.floorBehind", Component: Win,
		Params: []code.Param{code.P("pos", code.TInt), code.P("n", code.TInt)}, Results: []code.Type{code.TBool},
		Reads: []string{Win, Memo}, Features: stream,
		Contract: `Reports whether the floor of the memo (memo.floor) lies at least n units before pos, in the
position unit of the parse: a target whose positions are byte offsets counts the characters between them in
a parse in code points. Counting them can decode what the target has not converted yet, each character
once, so all calls together add a constant for each unit of the input.`,
		Requires: `pos is at or after the floor, and the last commit point (stream.cutText).`})
	host(&code.Op{Name: "stream.tail", Component: Win, Results: []code.Type{code.TBool}, Reads: []string{Win},
		Features: stream,
		Contract: `Reports whether the parse retains the tail of its recovered errors (a diagnostic limit is set).`})
}
