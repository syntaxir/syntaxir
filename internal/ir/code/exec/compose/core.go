// Package compose holds the compositions of the parser VM (design 065): the algorithms that the
// hand-written runtimes repeat, written once in Exec IR over the operations of
// internal/ir/code/exec.
//
// The compositions are the call protocol of a rule (deferred memoization, memo lookup with its
// reuse conditions, the dependency memo of left-recursion contexts, store and restore on failure),
// left-recursion growth, the observation of a call and the bookkeeping of a call in a Document
// parse. The compositions know no target: internal/backend/codegen/golang/libprint prints them into the generated Go
// runtime and the engine, and the TypeScript generator (internal/backend/codegen/typescript/print) into the TypeScript
// runtime, each choosing the specializations it needs.
package compose

import (
	. "syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	"syntaxir.dev/sxir/internal/ir/code/exec"
)

// docMode selects the Document bookkeeping of a memoized call.
type docMode int

const (
	// nodeDoc keeps it when the parse reads a Document (doc.active), with the record in the entry, and
	// the examined end when the parse tracks it (doc.tracking).
	nodeDoc docMode = iota
	// typedTrack keeps only the examined end, in the typed runtime's call outside a Document parse,
	// when the parse tracks it (doc.tracking): an observed parse reports it. The node runtime's call
	// leaves such a parse to its tracked path (memoized), so only the typed form keeps it.
	typedTrack
	// engineDoc keeps it always, with the record in the entry, as the engine does in every parse.
	// A call's examined input starts empty and ends where its matches read to; a call restores the
	// enclosing call's examined input when it ends; and a reused entry's value is moved after the
	// entry's expectations are merged: the engine's values are nodes, which it can always move.
	//
	// A call with every bookkeeping keeps the missing-token mode, which evaluates again the calls that
	// can insert a missing token and records the tokens a reused result inserted.
	engineDoc
)

// The outcomes of fastLookup, which the libraries name with the same numbers.
const (
	// FastStore: evaluate the body and store its result with fastStore.
	FastStore = iota
	// FastMatched: the memo answers the call with a match, and the position is at its end.
	FastMatched
	// FastFailed: the memo answers the call with a failure.
	FastFailed
)

// streamPruneWindow is the number of position units that a stream commits between prunings of the memo.
const streamPruneWindow = 1024

// takeEntries counts the entries of recovered errors after mark that rec.since takes as the list of
// a stored result, one unit for each (spec/runtime/parsing.md, Compute Units), and checks the counter
// after them as after a sized event. It is for functions specialized for exec.Units.
func takeEntries(b *Builder, mark Expr) {
	b.If(Bin(">", C("rec.entries", mark), Int(0)), func(b *Builder) {
		b.Do("units.count", Conv(TU64, C("rec.entries", mark)))
		b.Do("units.check")
	})
}

// Build returns the module of the operations and the compositions, verified.
func Build() *Module {
	m := exec.Parser()
	action.Declare(m)
	rule, value := THandle(exec.Rule), THandle(exec.Value)
	result := []Type{value, TBool}
	r := L("r")
	silent := Bin(">", R(exec.Silent), Int(0))
	id := C("rule.id", r)
	locals := func(b *Builder) {
		b.Var("v", value)
		b.Var("ok", TBool)
	}
	pair := []Place{{Name: "v"}, {Name: "ok"}}
	ret := func(b *Builder) { b.Return(L("v"), L("ok")) }
	// charge charges one unit of the work budget in a form for parses with budget controls.
	charge := func(b *Builder) {
		b.If(F(exec.Budget), func(b *Builder) { b.Do("budget.charge", U64(1)) })
	}
	// enter charges a call of r: one unit, and the lookup of its memo key when a parse from scratch
	// memoizes the rule (budget.chargeKey), whether or not this call looks it up. Deferring the
	// memoization of a first call, and memoizing a rule that only a Document memoizes, change no unit.
	//
	// A parse that counts compute units (exec.Units) counts the call as one unit and checks the
	// counter at the entry of a rule on a cycle of the call graph, then counts the key of a rule that a
	// parse from scratch memoizes as a sized event (units.key).
	enter := func(b *Builder) {
		b.If(F(exec.Budget), func(b *Builder) {
			b.Do("budget.charge", U64(1))
			b.If(Bin("||", C("rule.leader", r), And(C("rule.memo", r), Not(C("rule.docOnlyMemo", r)))), func(b *Builder) {
				b.Do("budget.chargeKey", r)
			})
		})
		b.If(F(exec.Units), func(b *Builder) {
			b.Do("units.count", U64(1))
			b.If(C("rule.cyclic", r), func(b *Builder) { b.Do("units.check") })
			b.If(Bin("||", C("rule.leader", r), And(C("rule.memo", r), Not(C("rule.docOnlyMemo", r)))), func(b *Builder) {
				b.Do("units.key", r)
			})
		})
	}
	// take counts, in a parse that counts compute units, the entries of recovered errors after the
	// mark rec that rec.since takes where a result is stored: one unit for each, checked as a sized
	// event.
	take := func(b *Builder, rec Expr) {
		b.If(F(exec.Units), func(b *Builder) { takeEntries(b, rec) })
	}

	// leave returns the result of the call c from the call protocol.
	leave := func(c *Call) func(b *Builder) {
		return func(b *Builder) {
			b.SetN(pair, c)
			ret(b)
		}
	}
	// tracked leaves the call protocol of a node rule call that is also the entry of Document parses
	// for the tracked path: the call of a Document or an observed parse for tracked, which observes the
	// call and keeps the Document's bookkeeping. A typed call has no tracked path: the typed runtime
	// parses no Document (a typed Document parses nodes and reads them through views).
	tracked := func(b *Builder, level Expr) {
		b.If(And(Not(F(exec.Typed)), F(exec.Document)), func(b *Builder) {
			b.If(Bin("||", C("obs.active"), C("doc.active")), leave(C("tracked", r, level)))
		})
	}
	// observedHere reports whether a call that leaves its parse to tracked can run in an observed parse:
	// the node call with Document bookkeeping hands every observed parse to the tracked path.
	observedHere := And(F(exec.Observe), Bin("||", F(exec.Typed), Not(F(exec.Document))))
	// engineTracked leaves the engine's call protocol for its traced path.
	engineTracked := func(b *Builder) {
		b.If(And(F(exec.Document), C("call.tracked")), leave(C("call.track", r, L("min"))))
	}
	// inDocument adds the Document bookkeeping body as doc tells.
	inDocument := func(b *Builder, doc docMode, body func(b *Builder)) {
		switch doc {
		case nodeDoc:
			b.If(C("doc.active"), body)
		case engineDoc:
			body(b)
		}
	}
	// tracking adds body, the record of an examined end, where the parse tracks it as doc tells: under
	// doc.tracking in the node runtime, which tracks in Document and observed parses, and in the typed
	// runtime's call outside a Document parse; always where the Document bookkeeping is kept always.
	tracking := func(b *Builder, doc docMode, body func(b *Builder)) {
		switch doc {
		case nodeDoc:
			b.If(C("doc.tracking"), body)
		case typedTrack:
			b.If(F(exec.Typed), func(b *Builder) { b.If(C("doc.tracking"), body) })
		case engineDoc:
			body(b)
		}
	}
	// docOpen and docClose bracket the memo protocol of a rule that only a Document parse memoizes, in the
	// node and typed runtimes, as work that only a Document does: no Compute limit counts what the bracketed
	// code charges. A parse from scratch does not
	// memoize such a rule, so its protocol has no counterpart that the Document parse could be held to;
	// the protocol of every other rule counts, except the work of moving an entry and its value after
	// an edit, which opens its own region. The body of the rule is outside the brackets. A node
	// runtime's call is also the call of an observed parse that reads no Document, which has no such
	// work. The local fm holds the mark of the open bracket.
	// A call that opens no region leaves fm at the mark that FreeBegin returns for none, and pays no call.
	noFree := U64(^uint64(0))
	docOpen := func(b *Builder, doc docMode) {
		b.If(F(exec.Budget), func(b *Builder) {
			b.Set("fm", noFree)
			var on Expr = C("rule.docOnlyMemo", r)
			if doc == nodeDoc {
				on = And(C("doc.active"), on)
			}
			b.If(on, func(b *Builder) { b.Set("fm", C("budget.freeBegin", BoolC(true))) })
		})
	}
	docClose := func(b *Builder) {
		b.If(F(exec.Budget), func(b *Builder) {
			b.If(Not(Eq(L("fm"), noFree)), func(b *Builder) { b.Do("budget.freeEnd", L("fm")) })
		})
	}
	// exit returns the value and success of a call that reuse found: the result of the call, or with
	// hit set, the result of the begin of a split call (callBegin).
	exit := func(b *Builder, v, ok Expr) { b.Return(v, ok) }
	hit := func(b *Builder, v, ok Expr) { b.Return(v, ok, BoolC(true)) }
	// replay returns through exit the result s that the context of the call at start keeps (a seed if
	// seed is set), applied as the call that it records would have, as reuse applies a memo entry:
	// observed reports the reuse, the Document bookkeeping extends the examined input of the call to the
	// result's, and the expectations of a result that is not a seed are merged. A result does not move
	// after an edit: it lives within one parse.
	replay := func(b *Builder, s Expr, seed bool, doc docMode, observed Expr, exit func(b *Builder, v, ok Expr)) {
		b.If(observed, func(b *Builder) { b.Do("obs.memoHit") })
		tracking(b, doc, func(b *Builder) {
			b.Do("doc.touch", C("ctx.examined", s))
			inDocument(b, doc, func(b *Builder) {
				b.If(C("ctx.before", s, L("start")), func(b *Builder) { b.Do("doc.touchFrom", Add(L("start"), Int(-1))) })
				b.Do("doc.reused")
			})
		})
		if !seed {
			b.Do("mergeKept", C("ctx.far", s), C("ctx.expected", s))
		}
		b.If(Not(C("ctx.ok", s)), func(b *Builder) { exit(b, Null(value), BoolC(false)) })
		b.SetReg(exec.Pos, C("ctx.end", s))
		b.IfElse(And(F(exec.Missing), C("missing.active")), func(b *Builder) { b.Do("missing.replayResult", s) },
			func(b *Builder) { b.Do("rec.add", C("ctx.errs", s)) })
		exit(b, C("ctx.value", s), BoolC(true))
	}
	// lexicalDoc is the test of a call of a value-less lexical twin in a Document parse, with the Document
	// bookkeeping that doc tells. Only a Document parse memoizes such a twin.
	lexicalDoc := func(doc docMode) Expr {
		if doc == nodeDoc {
			return And(C("doc.active"), C("rule.lexical", r))
		}
		return C("rule.lexical", r)
	}
	// reuse returns through exit a result that the call at start may reuse: the seed of the rule if it
	// grows at the position; the entry stored for the call, if the leaders growing at the position
	// allow it and, when it was computed in a silent context, the call is in one too; or the result
	// kept in the context of the call. Otherwise it starts recording the dependencies of the call and
	// isolates its expectations.
	//
	// With Document bookkeeping, a call in a Document parse reuses an entry that an edit moved once
	// its value is moved too (doc.move), and extends the input it examined to the entry's. With the
	// engine's bookkeeping, it also starts the examined input of the call (doc.enter), whose ends
	// finish restores from oldExamined and oldLow.
	reuse := func(b *Builder, level Expr, doc docMode, exit func(b *Builder, v, ok Expr)) {
		b.Let("env", C("env.key", r))
		// The node call that leaves observed parses to the tracked path reports no reuse itself.
		var observed Expr = F(exec.Observe)
		if doc == typedTrack {
			observed = observedHere
		}
		cs := b.LetN([]string{"c", "seed"}, C("ctx.enter", r, level))
		c := cs[0]
		b.If(C("ctx.found", cs[1]), func(b *Builder) { replay(b, cs[1], true, doc, observed, exit) })
		b.LetN([]string{"e", "found"}, C("memo.lookup", id, L("start"), level, L("env"), C("rule.docOnlyMemo", r)))
		e := L("e")
		reusable := And(And(L("found"), C("ctx.allows", c, e)), Bin("||", Not(C("memo.silent", e)), silent))
		// After an edit, an entry is reused once its value is moved to its position.
		switch doc {
		case nodeDoc:
			reusable = And(reusable, Bin("||", Not(C("doc.active")), C("doc.move", e)))
		}
		// In the missing-token mode, a result of a rule that can insert is evaluated again.
		reusable = And(reusable, Not(And(F(exec.Missing), C("missing.recompute", r))))
		b.If(reusable, func(b *Builder) {
			b.If(observed, func(b *Builder) { b.Do("obs.memoHit") })
			// A Document parse tracks the examined end, so its bookkeeping nests in the tracking: a parse
			// that tracks nothing tests once, as before a parse could track without a Document.
			tracking(b, doc, func(b *Builder) {
				b.Do("doc.touch", C("memo.examined", e))
				inDocument(b, doc, func(b *Builder) {
					b.If(C("memo.before", e), func(b *Builder) { b.Do("doc.touchFrom", Add(L("start"), Int(-1))) })
					b.Do("doc.reused")
					b.Do("ctx.replayRead", e)
				})
			})
			b.Do("mergeKept", C("memo.far", e), C("memo.expected", e))
			if doc == engineDoc {
				// The engine moves every value, so the result of doc.move is always true.
				b.Do("doc.move", e)
			}
			b.If(Not(C("memo.ok", e)), func(b *Builder) { exit(b, Null(value), BoolC(false)) })
			b.SetReg(exec.Pos, C("memo.end", e))
			// A reused entry is of a rule that cannot insert (missing.recompute), so it holds no insertion.
			b.Do("rec.add", C("memo.errs", e))
			exit(b, C("memo.value", e), BoolC(true))
		})
		b.If(C("ctx.active", c), func(b *Builder) {
			held := b.Let("held", C("ctx.lookup", c, r, level, L("env")))
			b.If(C("ctx.found", held), func(b *Builder) { replay(b, held, false, doc, observed, exit) })
		})
		b.Let("rec", C("rec.mark"))
		b.Do("ctx.push", c)
		if doc != typedTrack {
			b.Do("ctx.readsBegin", c)
		}
		if doc == engineDoc {
			b.LetN([]string{"oldExamined", "oldLow"}, C("doc.enter", L("start")))
		}
		// The memoized result includes the expectations recorded in this call.
		b.Let("m", C("exp.isolate", L("start")))
		// The evaluation of a value-less lexical twin that is a threshold rule tells whether it is long,
		// which decides whether finish stores it.
		if doc != typedTrack {
			b.If(lexicalDoc(doc), func(b *Builder) { b.Do("thr.enter", r, L("start")) })
		}
	}
	// examined records with the draft of the call, with doc, the input that the call examined and whether it
	// read a growing result, and pins the entry of a rule whose results depend on positions.
	examined := func(b *Builder, draft Expr, doc docMode) {
		// The start of the examined input serves only a Document (doc.low), the end also the report of a
		// reuse in an observed parse.
		examine := func(before Expr) func(b *Builder) {
			return func(b *Builder) { b.Do("memo.examine", draft, before, C("doc.examined")) }
		}
		pin := func(b *Builder) { b.If(C("rule.positional", r), func(b *Builder) { b.Do("memo.pin", draft) }) }
		tracking(b, doc, func(b *Builder) {
			switch doc {
			case nodeDoc:
				b.IfElse(C("doc.active"), func(b *Builder) {
					examine(Bin("<", C("doc.low"), L("start")))(b)
					b.Do("memo.keepRead", draft)
					pin(b)
				}, examine(BoolC(false)))
			case typedTrack:
				examine(BoolC(false))(b)
			default:
				examine(Bin("<", C("doc.low"), L("start")))(b)
				b.Do("memo.keepRead", draft)
				pin(b)
			}
		})
	}
	// finish records the result of the evaluated call where its dependencies send it: in the memo,
	// joined with the entry stored there (memo.store), or in the table of its context, with the expectations
	// of the call. It passes the dependencies to the enclosing evaluation and returns the result.
	//
	// With doc, a call in a Document parse also records with its entry the input it examined, and
	// pins the entry of a rule whose results depend on positions. It stores the evaluation of a value-less
	// lexical twin only if it goes far: it matched 16 position units or more (thr.far), or the twin is a
	// threshold rule and the evaluation is long (thr.long), whether or not it matched. Any other
	// evaluation of such a twin is made again at the next call, as in a parse from scratch, and keeps
	// nothing. The twin reads no growing result, so its dependencies never send a result to a context.
	finish := func(b *Builder, level Expr, doc docMode) {
		c := L("c")
		if doc == nodeDoc {
			docOpen(b, doc)
		}
		// The entries of recovered errors that the stored result of a rule that only a Document parse
		// memoizes takes are Document work, like the rest of its memo protocol, which a parse from scratch
		// does not make: a parse that counts compute units counts them only for the other rules, as the
		// engine's call leaves them out of the reported units.
		takeCounted := take
		if doc == nodeDoc {
			var docOnly Expr = C("rule.docOnlyMemo", r)
			if doc == nodeDoc {
				docOnly = And(C("doc.active"), docOnly)
			}
			takeCounted = func(b *Builder, rec Expr) {
				b.If(Not(docOnly), func(b *Builder) { take(b, rec) })
			}
		}
		b.LetN([]string{"far", "inner"}, C("exp.unisolate", L("m")))
		if doc == typedTrack {
			b.Let("kept", C("keep", L("inner")))
			b.Let("store", C("ctx.pop", c))
		} else {
			b.Let("short", And(lexicalDoc(doc), And(Not(And(L("ok"), C("thr.far", L("start")))), Not(And(C("rule.reaches", r), C("thr.long"))))))
			b.Var("kept", THandle(exec.Kept))
			b.If(Not(L("short")), func(b *Builder) { b.Set("kept", C("keep", L("inner"))) })
			b.Let("store", C("ctx.pop", c))
		}
		stored := func(to string) Expr {
			if doc == typedTrack {
				return Eq(L("store"), C(to))
			}
			return And(Eq(L("store"), C(to)), Not(L("short")))
		}
		b.IfElse(stored("ctx.storeMemo"), func(b *Builder) {
			// The entry is complete before the store, which writes it once: the store joins it with the entry
			// under its key.
			takeCounted(b, L("rec"))
			store := func(b *Builder) {
				draft := b.Let("draft", C("memo.draft", L("start"), L("ok"), R(exec.Pos), silent, L("v"), C("rec.since", L("rec"))))
				b.Do("memo.setExpected", draft, L("far"), L("kept"))
				b.Do("memo.setPresent", draft, c)
				examined(b, draft, doc)
				b.Do("memo.store", id, L("start"), level, L("env"), draft, C("rule.docOnlyMemo", r))
			}
			if doc != typedTrack {
				store(b)
				return
			}
			// A typed result that records neither errors nor examined input needs no draft, if the memo takes
			// it as it is.
			b.IfElse(F(exec.Typed), func(b *Builder) {
				noDraft := And(And(Not(C("doc.tracking")), Eq(C("rec.mark"), L("rec"))), C("memo.put", id, L("start"), level, L("env"), c,
					L("ok"), R(exec.Pos), silent, L("v"), L("far"), L("kept")))
				b.If(Not(noDraft), store)
			}, store)
		}, func(b *Builder) {
			b.If(stored("ctx.storeCtx"), func(b *Builder) {
				takeCounted(b, L("rec"))
				b.Do("ctx.keep", c, r, L("start"), level, L("env"), L("ok"), R(exec.Pos), silent, L("v"),
					C("rec.since", L("rec")), L("far"), L("kept"))
			})
		})
		b.Do("ctx.done", c)
		if doc != typedTrack {
			b.Do("ctx.readsEnd", c)
		}
		b.Do("mergeExpected", L("far"), L("inner"))
		if doc == engineDoc {
			b.Do("doc.leave", L("oldExamined"), L("oldLow"))
		}
		b.If(Not(L("ok")), func(b *Builder) { b.SetReg(exec.Pos, L("start")) })
		if doc == nodeDoc {
			docClose(b)
		}
		ret(b)
	}

	// keyUnits counts the key of the rule r as a call that looks it up or stores under it does: the units
	// of the values of the variables that the rule reads.
	keyUnits := func(b *Builder) {
		b.If(F(exec.Budget), func(b *Builder) { b.Do("budget.chargeKey", r) })
		b.If(F(exec.Units), func(b *Builder) { b.Do("units.key", r) })
	}
	// thresholdTracking adds body, the record of an examined end, where a call of a threshold rule tracks
	// it: always with the engine's bookkeeping, and otherwise when the parse tracks it (doc.tracking), in a
	// runtime that tracks.
	thresholdTracking := func(b *Builder, doc docMode, body func(b *Builder)) {
		if doc == engineDoc {
			body(b)
			return
		}
		b.If(And(F(exec.Document), C("doc.tracking")), body)
	}
	// thresholdLookup returns through exit the threshold entry that the call of the threshold rule r at
	// start may reuse: the parse looks one up only where the start table marks the position, and counts
	// the key of the rule only there. thresholdReuse then isolates the expectations of the call, as every
	// call of a threshold rule that evaluates does, and begins its evaluation (thr.enter). A threshold
	// rule calls no rule, so it is on no cycle and its call has no context, and its body records
	// expectations only at the start of the call or later and reads the record only through an isolation
	// of its own (a #recover). So the isolation is that of exp.isolateFrom: where the record around the
	// call is before the start, the call shares it, since its first expectation replaces what the record
	// holds, as merging a record of its own would. A call that records nothing leaves the record as it
	// was, as merging no expectation would.
	thresholdLookup := func(b *Builder, level Expr, doc docMode, exit func(b *Builder, v, ok Expr)) {
		b.If(C("thr.marked", L("start")), func(b *Builder) {
			keyUnits(b)
			b.Let("env", C("env.key", r))
			b.LetN([]string{"e", "found"}, C("memo.lookup", id, L("start"), level, L("env"), BoolC(false)))
			e := L("e")
			b.If(And(L("found"), Bin("||", Not(C("memo.silent", e)), silent)), func(b *Builder) {
				b.If(F(exec.Observe), func(b *Builder) { b.Do("obs.memoHit") })
				thresholdTracking(b, doc, func(b *Builder) { b.Do("doc.touch", C("memo.examined", e)) })
				b.Do("mergeKept", C("memo.far", e), C("memo.expected", e))
				b.If(Not(C("memo.ok", e)), func(b *Builder) { exit(b, Null(value), BoolC(false)) })
				b.SetReg(exec.Pos, C("memo.end", e))
				b.Do("rec.add", C("memo.errs", e))
				exit(b, C("memo.value", e), BoolC(true))
			})
		})
	}
	thresholdReuse := func(b *Builder, level Expr, doc docMode, exit func(b *Builder, v, ok Expr)) {
		thresholdLookup(b, level, doc, exit)
		b.Let("rec", C("rec.mark"))
		if doc == engineDoc {
			b.LetN([]string{"oldExamined", "oldLow"}, C("doc.enter", L("start")))
		}
		b.Let("m", C("exp.isolateFrom", L("start")))
		b.Do("thr.enter", r, L("start"))
	}
	// thresholdClose ends the evaluated call of the threshold rule r with the value v and success ok of
	// its body: a failure leaves the position and the recovered errors as they were at the start; it
	// stores the result if the evaluation was long (thr.long), under the key whose units it counts there,
	// with the entries of recovered errors that the result takes and the expectations of the call, which
	// it keeps for the entry, and marks its start in the start table. thresholdFinish then returns the
	// result.
	thresholdClose := func(b *Builder, level Expr, doc docMode, store bool) {
		b.If(Not(L("ok")), func(b *Builder) {
			b.Do("rec.truncate", L("rec"))
			b.SetReg(exec.Pos, L("start"))
		})
		b.LetN([]string{"far", "inner"}, C("exp.unisolateFrom", L("m")))
		if store {
			b.If(C("thr.long"), func(b *Builder) {
				keyUnits(b)
				take(b, L("rec"))
				b.Let("env", C("env.key", r))
				draft := b.Let("draft", C("memo.draft", L("start"), L("ok"), R(exec.Pos), silent, L("v"), C("rec.since", L("rec"))))
				// Only a stored result keeps its expectations: an evaluation that is not long holds no
				// copy of them.
				b.Do("memo.setExpected", draft, L("far"), C("keep", L("inner")))
				thresholdTracking(b, doc, func(b *Builder) {
					b.Do("memo.examine", draft, BoolC(false), C("doc.examined"))
				})
				b.Do("memo.storeThreshold", id, L("start"), level, L("env"), draft)
				b.Do("thr.mark", L("start"))
			})
		}
		b.Do("mergeExpected", L("far"), L("inner"))
		if doc == engineDoc {
			b.Do("doc.leave", L("oldExamined"), L("oldLow"))
		}
	}
	thresholdFinish := func(b *Builder, level Expr, doc docMode) {
		thresholdClose(b, level, doc, true)
		ret(b)
	}
	// undoing runs body, which evaluates the call, and fail if the call failed; in the missing-token mode
	// a failure also drops the tokens that body inserted.
	undoing := func(b *Builder, body, fail func(b *Builder)) {
		b.IfElse(F(exec.Missing), func(b *Builder) {
			mm := b.Let("mm", C("missing.mark"))
			body(b)
			b.If(Not(L("ok")), func(b *Builder) {
				fail(b)
				b.Do("missing.reset", mm)
			})
		}, func(b *Builder) {
			body(b)
			b.If(Not(L("ok")), fail)
		})
	}
	// unmemoized is a call without memo bookkeeping, whose expectations need no isolation, from start.
	unmemoized := func(b *Builder) {
		b.If(C("rule.plain", r), func(b *Builder) {
			b.SetN(pair, C("rule.invokePlain", r, L("min")))
			ret(b)
		})
		b.Let("rec", C("rec.mark"))
		undoing(b, func(b *Builder) { b.SetN(pair, C("rule.invoke", r, L("min"))) }, func(b *Builder) {
			b.SetReg(exec.Pos, L("start"))
			b.Do("rec.truncate", L("rec"))
		})
		ret(b)
	}

	// evaluate evaluates the call after reuse found nothing to reuse: it grows a leader's seed, and
	// otherwise evaluates the body with run, dropping the errors recovered, and in the missing-token mode
	// the tokens inserted, by a failure.
	evaluate := func(b *Builder, level Expr, doc docMode, run func(b *Builder)) {
		b.IfElse(C("rule.leader", r), func(b *Builder) {
			b.SetN(pair, C("grow", r, level))
		}, func(b *Builder) {
			undoing(b, run, func(b *Builder) { b.Do("rec.truncate", L("rec")) })
		})
	}
	// direct is the condition of a call that runs unmemoized: the rule is not memoized (rule.memo, which
	// in the missing-token mode excludes a rule that can insert) and is not a leader; or its
	// memoization is deferred.
	direct := func() Expr {
		return Bin("||", And(Not(C("rule.memo", r)), Not(C("rule.leader", r))), C("firstCall", r))
	}
	invoke := func(b *Builder) { b.SetN(pair, C("rule.invoke", r, L("min"))) }

	firstCall := m.AddFunc("firstCall", []Param{P("r", rule)}, []Type{TBool}, nil, func(b *Builder) {
		b.Let("s", C("rule.seen", r))
		b.If(Not(And(C("seen.defers"), Bin(">=", L("s"), Int(0)))), func(b *Builder) { b.Return(BoolC(false)) })
		b.Return(C("seen.first", L("s"), R(exec.Pos)))
	})
	firstCall.Doc = `firstCall records a call of the memoized rule r at the position and reports whether its
memoization is deferred, in which case the call is not memoized. A result is reused only when the rule
is called again at the same position, which in practice is rare, so memoizing every first call would
cost a memo entry per call for nothing. Deferring memoization to the second call evaluates the body of
a rule at most twice per position, binding level and combination of variable values. That bounds how
often a rule body runs, not the time of a parse: loops inside a body, left-recursion growth and
variable environments do work that the memo does not share. A parse that memoizes on the first call, a
rule without a seen index and an eager rule are memoized at once.`

	thresholdFeats := []string{exec.Document, exec.Observe, exec.Typed, exec.Budget, exec.Units}
	threshold := m.AddFunc("threshold", []Param{P("r", rule), P("min", TInt)}, result, thresholdFeats, func(b *Builder) {
		locals(b)
		b.Let("start", R(exec.Pos))
		thresholdReuse(b, L("min"), typedTrack, exit)
		invoke(b)
		thresholdFinish(b, L("min"), typedTrack)
	})
	threshold.Doc = `threshold calls the threshold rule r at binding level min in a parse that keeps threshold
entries (rule.threshold): it reuses the entry stored for the call if the start table marks the position,
and otherwise evaluates the body with the expectations of the call isolated and stores the result only
if the evaluation was long. The caller has counted the unit of the call.`
	thresholdHit := m.AddFunc("thresholdHit", []Param{P("r", rule)}, []Type{value, TBool, TBool}, thresholdFeats, func(b *Builder) {
		b.Let("start", R(exec.Pos))
		thresholdLookup(b, Int(0), typedTrack, hit)
		b.Return(Null(value), BoolC(false), BoolC(false))
	})
	thresholdHit.Doc = `thresholdHit is the first part of threshold at binding level 0 for a generated call that
evaluates the body of the rule r itself (core.Policy.Direct), at a position that the start table marks: it
returns hit set with the result of the entry that the call reuses, and hit clear if the call evaluates.`
	thresholdStore := m.AddFunc("thresholdStore", []Param{P("r", rule), P("start", TInt), P("rec", TInt), P("m", THandle(exec.Mark)),
		P("v", value), P("ok", TBool)}, nil, thresholdFeats, func(b *Builder) {
		thresholdClose(b, Int(0), typedTrack, true)
	})
	thresholdStore.Doc = `thresholdStore is the last part of threshold at binding level 0 for a generated call that
evaluated the body of the rule r itself from start, with the value v and success ok: rec is the mark of the
recovered errors and m the isolation of the expectations from before the evaluation. It stores the result
if the evaluation was long and ends the isolation.`
	thresholdLeave := m.AddFunc("thresholdLeave", []Param{P("start", TInt), P("rec", TInt), P("m", THandle(exec.Mark)), P("ok", TBool)}, nil, thresholdFeats, func(b *Builder) {
		thresholdClose(b, Int(0), typedTrack, false)
	})
	thresholdLeave.Doc = `thresholdLeave is thresholdStore for an evaluation that was not long (thr.long), which stores
nothing: a generated call tests thr.long itself and so passes a value only to a store.`

	call := m.AddFunc("call", []Param{P("r", rule), P("min", TInt)}, result,
		[]string{exec.Document, exec.Observe, exec.Missing, exec.Typed, exec.Budget, exec.Units}, func(b *Builder) {
			locals(b)
			tracked(b, L("min"))
			enter(b)
			b.Let("start", R(exec.Pos))
			b.If(direct(), func(b *Builder) { unmemoized(b) })
			reuse(b, L("min"), typedTrack, exit)
			evaluate(b, L("min"), typedTrack, invoke)
			finish(b, L("min"), typedTrack)
		})
	call.Doc = `call calls rule r at binding level min: unmemoized while its memoization is deferred, and
otherwise through the memo and the dependency memo of left-recursion contexts, growing the seed of
a left-recursion leader. A node call that is also the entry of Document
parses first hands a Document parse and an observed parse to its tracked path (tracked). It keeps
no threshold entry and tests for none: a call of a threshold rule, and a call that does not know its
rule, is thresholdCall.`

	thresholdCall := m.AddFunc("thresholdCall", []Param{P("r", rule), P("min", TInt)}, result, thresholdFeats, func(b *Builder) {
		locals(b)
		b.If(Not(C("rule.threshold", r)), leave(C("call", r, L("min"))))
		// A parse that reads a Document keeps no threshold entries, so only an observed one is left.
		b.If(And(F(exec.Document), Not(F(exec.Typed))), func(b *Builder) {
			b.If(C("obs.active"), leave(C("tracked", r, L("min"))))
		})
		enter(b)
		leave(C("threshold", r, L("min")))(b)
	})
	thresholdCall.Doc = `thresholdCall calls rule r at binding level min where r is a threshold rule or the caller does not
know that it is none: under the threshold policy if the parse keeps threshold entries of r
(rule.threshold), and as call does otherwise.`

	callMemo := m.AddFunc("callMemo", []Param{P("r", rule), P("inv", THandle(exec.Body))}, result,
		[]string{exec.Document, exec.Observe, exec.Missing, exec.Typed, exec.Units}, func(b *Builder) {
			locals(b)
			tracked(b, Int(0))
			b.Let("start", R(exec.Pos))
			reuse(b, Int(0), typedTrack, exit)
			evaluate(b, Int(0), typedTrack, func(b *Builder) { b.SetN(pair, C("rule.run", L("inv"))) })
			finish(b, Int(0), typedTrack)
		})
	callMemo.Doc = `callMemo is the memoized part of a rule call, for the rule r at binding level 0 invoked by inv:
the rule is called at the position again, or its memoization is no longer deferred.`

	// The split memo door of the typed runtime: memoBegin and memoEnd are callMemo with the state of the
	// call held between them in a record that the caller keeps (call.state), so that a generated call runs
	// the body of a lowered rule between them directly and asserts the value of an entry only where it
	// reuses one. callMemo stays one implementation with them: it differs only in running inv between
	// them and in handing a Document parse to its tracked path, which a lowered rule never meets.
	memoSplit := []string{exec.Document, exec.Observe, exec.Missing, exec.Typed, exec.Units}
	mst := L("st")
	memoBegin := m.AddFunc("memoBegin", []Param{P("r", rule), P("st", THandle(exec.CallState))},
		[]Type{value, TBool, TBool}, memoSplit, func(b *Builder) {
			b.Let("start", R(exec.Pos))
			reuse(b, Int(0), typedTrack, hit)
			b.Do("call.save", mst, L("start"), Int(0), L("env"), L("c"), L("rec"), L("m"))
			b.If(F(exec.Missing), func(b *Builder) { b.Do("call.saveMissing", mst, C("missing.mark")) })
			b.Return(Null(value), BoolC(false), BoolC(false))
		})
	memoBegin.Doc = `memoBegin begins the memoized part of a call of rule r at binding level 0, which is not a
leader, in a parse that reads no Document: it returns hit set with a result that the call reuses, and
otherwise saves in st what memoEnd needs.`
	memoEnd := m.AddFunc("memoEnd", []Param{P("r", rule), P("st", THandle(exec.CallState)), P("v", value), P("ok", TBool)},
		result, memoSplit, func(b *Builder) {
			b.Let("start", C("call.start", mst))
			b.Let("env", C("call.key", mst))
			b.Let("c", C("call.ctx", mst))
			b.Let("rec", C("call.rec", mst))
			b.Let("m", C("call.mark", mst))
			b.If(Not(L("ok")), func(b *Builder) {
				b.Do("rec.truncate", L("rec"))
				b.If(F(exec.Missing), func(b *Builder) { b.Do("missing.reset", C("call.missing", mst)) })
			})
			finish(b, Int(0), typedTrack)
		})
	memoEnd.Doc = `memoEnd ends the memoized part of the call of rule r whose state memoBegin saved in st, with the
value v and success ok of its body: it records the result where its dependencies send it, and
restores the state from before the call, as callMemo does after it runs the body.`
	// fastLookup and fastStore, and their forms with a value (fastLookupValue, fastStoreValue), are the
	// lookup and the store of the memo of call for the fast tier of a generated parser (design record
	// 092), around a body that the generated code evaluates itself, from the same operations as call,
	// without the bookkeeping that only the exact tier keeps. The generated code makes the events of
	// enter and the deferral of firstCall before them, for the flags that it knows each rule to have. The
	// fast tier's subset has no growth in a context, Documents, observation, missing tokens, expectations
	// or recovered errors (a recovery bails out), so the dependency contexts, the isolation of
	// expectations, the records of recovered errors and the expectations of entries of call are empty in
	// it, and its entries answer only its own calls: a bail-out drops its parser. The generated code
	// grows a left-recursion leader itself, between the two (design record 098): the left calls, which
	// are the only calls that would read the growth, do not come here. The position that fastStore
	// passes for a failure is not kept, since the entry of a failure has no end (memo.end).
	lookup := func(name string, results []Type, leave func(b *Builder, v Expr, outcome int64)) *Func {
		return m.AddFunc(name, []Param{P("r", rule)}, results, []string{exec.Units}, func(b *Builder) {
			b.Let("start", R(exec.Pos))
			b.Let("env", C("env.key", r))
			b.LetN([]string{"e", "found"}, C("memo.lookup", id, L("start"), Int(0), L("env"), BoolC(false)))
			e := L("e")
			b.If(And(L("found"), Bin("||", Not(C("memo.silent", e)), silent)), func(b *Builder) {
				b.If(Not(C("memo.ok", e)), func(b *Builder) { leave(b, Null(value), FastFailed) })
				b.SetReg(exec.Pos, C("memo.end", e))
				leave(b, C("memo.value", e), FastMatched)
			})
			leave(b, Null(value), FastStore)
		})
	}
	store := func(name string, params []Param, v Expr, threshold bool) *Func {
		return m.AddFunc(name, params, nil, []string{exec.Units}, func(b *Builder) {
			b.Let("env", C("env.key", r))
			b.Let("draft", C("memo.draft", L("start"), L("ok"), R(exec.Pos), silent, v, C("rec.since", C("rec.mark"))))
			if threshold {
				b.Do("memo.storeThreshold", id, L("start"), Int(0), L("env"), L("draft"))
				b.Do("thr.mark", L("start"))
				return
			}
			b.Do("memo.store", id, L("start"), Int(0), L("env"), L("draft"), BoolC(false))
		})
	}
	fastLookup := lookup("fastLookup", []Type{TInt}, func(b *Builder, _ Expr, outcome int64) { b.Return(Int(outcome)) })
	fastLookup.Doc = `fastLookup looks up a call of the memoized rule r at binding level 0 in the fast tier of a
generated parser, which has counted the call and whose memoization is not deferred: it returns
FastMatched or FastFailed if the memo answers the call, with the position at the end of a match, and
FastStore if the call evaluates the body and stores the result with fastStore.`
	fastStore := store("fastStore", []Param{P("r", rule), P("start", TInt), P("ok", TBool)}, Null(value), false)
	fastStore.Doc = `fastStore stores the outcome ok of the evaluation of the body of rule r from start, which
fastLookup returned FastStore for, as call stores it. The position is the end of a match. For a failure it
may be any position from start on: the entry of a failure has no end.`
	fastLookupValue := lookup("fastLookupValue", []Type{value, TInt}, func(b *Builder, v Expr, outcome int64) { b.Return(v, Int(outcome)) })
	fastLookupValue.Doc = `fastLookupValue is fastLookup for a table that builds values: with FastMatched it also returns
the value that the memo holds for the call.`
	fastStoreValue := store("fastStoreValue", []Param{P("r", rule), P("start", TInt), P("v", value), P("ok", TBool)}, L("v"), false)
	fastStoreValue.Doc = `fastStoreValue is fastStore for a call that made the value v, which it stores with the outcome.`
	fastThreshold := store("fastThreshold", []Param{P("r", rule), P("start", TInt), P("ok", TBool)}, Null(value), true)
	fastThreshold.Doc = `fastThreshold is fastStore for a long evaluation of the threshold rule r, whose result it stores as
a threshold entry, as threshold does. The generated code asks fastLookup for such an entry only at a start
that the start table marks.`
	fastThresholdValue := store("fastThresholdValue", []Param{P("r", rule), P("start", TInt), P("v", value), P("ok", TBool)}, L("v"), true)
	fastThresholdValue.Doc = `fastThresholdValue is fastThreshold for a call that made the value v, which it stores with the outcome.`

	// step counts, in a parse that counts compute units, a step of a growth: one unit, checked.
	step := func(b *Builder) {
		b.If(F(exec.Units), func(b *Builder) {
			b.Do("units.count", U64(1))
			b.Do("units.check")
		})
	}
	// steps takes the steps of the growth g outside a context: it evaluates the body until a step does
	// not match more than the seed, and adopts each step that does with the errors it recovered after
	// the mark rec, dropping them from the record before the next step, and calling reset after.
	steps := func(b *Builder, g Expr, reset func(b *Builder)) {
		b.Loop("m", func(b *Builder) {
			step(b)
			b.LetN([]string{"v", "ok"}, C("rule.invoke", r, L("min")))
			b.If(Not(C("grow.longer", g, L("ok"))), func(b *Builder) { b.Break("m") })
			take(b, L("rec"))
			b.Do("grow.adopt", g, L("v"), C("rec.since", L("rec")))
			b.Do("rec.truncate", L("rec"))
			reset(b)
		})
	}
	// growBody is the growth with the mark rec of the recovered errors taken before it, and reset called
	// after each step that outside a context is adopted and after the growth ends. A step in a context
	// holds the errors it recovered if it succeeded, and drops them from the record after it; at the end the
	// errors of the seed replace the entries recorded since the growth began, as the missing-token mode
	// records them again if replay.
	growBody := func(b *Builder, reset func(b *Builder), replay bool) {
		g := b.Let("g", C("grow.begin", r, L("min")))
		b.IfElse(C("grow.ctx", g), func(b *Builder) {
			// The steps that the context keeps are taken from it; a step it does not keep is evaluated.
			b.Loop("l", func(b *Builder) {
				b.If(C("ctx.found", C("grow.memoStep", g)), func(b *Builder) { b.Break("l") })
				b.Do("grow.isolate", g)
				step(b)
				b.LetN([]string{"v", "ok"}, C("rule.invoke", r, L("min")))
				// A step that failed holds no errors: the ones it recovered are dropped first.
				b.If(Not(L("ok")), func(b *Builder) { b.Do("rec.truncate", L("rec")) })
				take(b, L("rec"))
				s := b.Let("s", C("grow.keepStep", g, L("v"), L("ok"), C("rec.since", L("rec"))))
				b.Do("rec.truncate", L("rec"))
				b.If(Not(C("grow.grew", g, s)), func(b *Builder) { b.Break("l") })
				b.Do("grow.adoptStep", g, s)
			})
		}, func(b *Builder) { steps(b, g, reset) })
		best := b.Let("best", C("grow.end", g))
		b.Do("rec.truncate", L("rec"))
		reset(b)
		if replay {
			b.IfElse(C("missing.active"), func(b *Builder) { b.Do("missing.replayResult", best) },
				func(b *Builder) { b.Do("rec.add", C("ctx.errs", best)) })
		} else {
			b.Do("rec.add", C("ctx.errs", best))
		}
		b.Set("bv", C("ctx.value", best))
		b.Set("bok", C("ctx.ok", best))
	}
	grow := m.AddFunc("grow", []Param{P("r", rule), P("min", TInt)}, result,
		[]string{exec.Typed, exec.Missing, exec.Units}, func(b *Builder) {
			b.Var("bv", value)
			b.Var("bok", TBool)
			b.Let("rec", C("rec.mark"))
			// In the missing-token mode, a step also drops the tokens it inserted.
			b.IfElse(F(exec.Missing), func(b *Builder) {
				mm := b.Let("mm", C("missing.mark"))
				growBody(b, func(b *Builder) { b.Do("missing.reset", mm) }, true)
			}, func(b *Builder) { growBody(b, func(*Builder) {}, false) })
			b.Return(L("bv"), L("bok"))
		})
	grow.Doc = `grow grows the seed of a left-recursive leader from a failure: it evaluates the body again while
the match gets longer, and returns the last longer result. A growth in a context takes its steps
through the context, which may give them without evaluating the body. Outside a context, the form
specialized for missing also drops the tokens that each adopted step inserted. A step holds the errors it
recovered, and the entries they made are dropped from the record after it; the growth ends with the errors
of its last result in place of the entries recorded since it began.`

	// observe reports the call that body makes to the observation, with how far it examined the input.
	observe := func(body func(b *Builder)) func(b *Builder) {
		return func(b *Builder) {
			locals(b)
			b.Do("obs.enter", r, R(exec.Pos), L("min"))
			b.Let("h", C("doc.examinedBegin"))
			body(b)
			b.Let("x", C("doc.examinedEnd", L("h")))
			b.Do("obs.exit", L("ok"), R(exec.Pos), L("x"))
			ret(b)
		}
	}
	observed := m.AddFunc("observed", []Param{P("r", rule), P("min", TInt)}, result,
		[]string{exec.Document, exec.Observe, exec.Typed}, observe(func(b *Builder) {
			b.IfElse(F(exec.Typed), func(b *Builder) { b.SetN(pair, C("thresholdCall", r, L("min"))) },
				func(b *Builder) { b.SetN(pair, C("body", r, L("min"))) })
		}))
	observed.Doc = `observed is a rule call in an observed parse: it reports the call to the observation, with how
far it examined the input, around the call without observation: the typed call, which observes nothing
itself, or the node call of the tracked path without observation.`
	observedPlain := m.AddFunc("observedPlain", []Param{P("r", rule), P("min", TInt)}, result,
		[]string{exec.Document, exec.Observe}, observe(func(b *Builder) { b.SetN(pair, C("rule.invokePlain", r, L("min"))) }))
	observedPlain.Doc = `observedPlain is the plain invocation of rule r at binding level min in an observed parse: it
reports the invocation to the observation as observed reports a call.`
	addInvoke(m)
	callUnmemoized := m.AddFunc("unmemoized", []Param{P("r", rule), P("min", TInt)}, result, []string{exec.Missing}, func(b *Builder) {
		b.Var("v", value)
		b.Var("ok", TBool)
		b.Let("start", R(exec.Pos))
		unmemoized(b)
	})
	callUnmemoized.Doc = `unmemoized calls rule r at binding level min without memo bookkeeping, as call does while the
rule's memoization is deferred: its expectations need no isolation, and a failure restores the
position and the recovered errors.`

	memoized := m.AddFunc("memoized", []Param{P("r", rule), P("min", TInt)}, result,
		[]string{exec.Document, exec.Observe, exec.Missing, exec.Budget, exec.Units}, func(b *Builder) {
			locals(b)
			b.Var("fm", TU64)
			b.Let("start", R(exec.Pos))
			docOpen(b, nodeDoc)
			reuse(b, L("min"), nodeDoc, func(b *Builder, v, ok Expr) { docClose(b); exit(b, v, ok) })
			docClose(b)
			evaluate(b, L("min"), nodeDoc, invoke)
			finish(b, L("min"), nodeDoc)
		})
	memoized.Doc = `memoized calls rule r at binding level min through the memo, as call does once the rule's
memoization is no longer deferred, with the observation of a reuse and, in a Document parse, the
bookkeeping of how far each call examined the input.`

	document := m.AddFunc("document", []Param{P("r", rule), P("min", TInt)}, result,
		[]string{exec.Document, exec.Budget, exec.Units}, func(b *Builder) {
			b.LetN([]string{"oldExamined", "oldLow"}, C("doc.enter", R(exec.Pos)))
			b.Protect(func(b *Builder) {
				b.If(Not(C("rule.docMemo", r)), func(b *Builder) {
					b.LetN([]string{"v", "ok"}, C("unmemoized", r, L("min")))
					b.Return(L("v"), L("ok"))
				})
				b.LetN([]string{"v", "ok"}, C("memoized", r, L("min")))
				b.Return(L("v"), L("ok"))
			}, func(b *Builder) { b.Do("doc.leave", L("oldExamined"), L("oldLow")) })
		})
	document.Doc = `document is a rule call in a Document parse, which memoizes the rules that the Document reuses
and records the input each call examined. The enclosing call's examined input is restored however
the call ends, an interruption included, so that a parse after it starts from the state it would
start from otherwise.`

	// The split call protocol of the engine: callBegin and callEnd hold the state of a memoized call
	// between them in a record that the caller keeps (call.state), so that a target that does not
	// recurse runs the rule body, or the growth of a leader, between them. engineCall is the
	// recursive call over them.
	engine := []string{exec.Document, exec.Observe, exec.Missing, exec.Budget, exec.Units}
	st := L("st")
	callBegin := m.AddFunc("callBegin", []Param{P("r", rule), P("min", TInt), P("st", THandle(exec.CallState))},
		[]Type{value, TBool, TBool}, engine, func(b *Builder) {
			b.Let("start", R(exec.Pos))
			reuse(b, L("min"), engineDoc, hit)
			b.Do("call.save", st, L("start"), L("min"), L("env"), L("c"), L("rec"), L("m"))
			b.Do("call.saveExamined", st, L("oldExamined"), L("oldLow"))
			b.If(F(exec.Missing), func(b *Builder) { b.Do("call.saveMissing", st, C("missing.mark")) })
			b.Return(Null(value), BoolC(false), BoolC(false))
		})
	callBegin.Doc = `callBegin begins a memoized call of rule r at binding level min, with the engine's
bookkeeping of the input each call examines: it returns hit set with a result that the call reuses,
and otherwise saves in st what the end of the call needs.`
	callEnd := m.AddFunc("callEnd", []Param{P("r", rule), P("st", THandle(exec.CallState)), P("v", value), P("ok", TBool)},
		result, engine, func(b *Builder) {
			b.Let("start", C("call.start", st))
			b.Let("min", C("call.min", st))
			b.Let("env", C("call.key", st))
			b.Let("c", C("call.ctx", st))
			b.Let("rec", C("call.rec", st))
			b.Let("m", C("call.mark", st))
			b.Let("oldExamined", C("call.examined", st))
			b.Let("oldLow", C("call.low", st))
			// The growth of a leader settles its recovered errors itself (grow.end).
			b.If(And(Not(C("rule.leader", r)), Not(L("ok"))), func(b *Builder) {
				b.Do("rec.truncate", L("rec"))
				b.If(F(exec.Missing), func(b *Builder) { b.Do("missing.reset", C("call.missing", st)) })
			})
			finish(b, L("min"), engineDoc)
		})
	callEnd.Doc = `callEnd ends the memoized call of rule r whose state its begin saved in st with the value v
and success ok of its body, or of the growth of a leader: it records the result where its
dependencies send it, and restores the state from before the call.`
	thresholdBegin := m.AddFunc("thresholdBegin", []Param{P("r", rule), P("min", TInt), P("st", THandle(exec.CallState))},
		[]Type{value, TBool, TBool}, engine, func(b *Builder) {
			b.Let("start", R(exec.Pos))
			thresholdReuse(b, L("min"), engineDoc, hit)
			b.Do("call.saveThreshold", st, L("start"), L("min"), L("rec"), L("m"))
			b.Do("call.saveExamined", st, L("oldExamined"), L("oldLow"))
			b.Return(Null(value), BoolC(false), BoolC(false))
		})
	thresholdBegin.Doc = `thresholdBegin begins a call of the threshold rule r at binding level min in a parse that keeps
threshold entries (rule.threshold), as callBegin begins a memoized call: it returns hit set with the
entry that the call reuses, which it looks up only where the start table marks the position, and
otherwise saves in st what the end of the call needs.`
	thresholdEnd := m.AddFunc("thresholdEnd", []Param{P("r", rule), P("st", THandle(exec.CallState)), P("v", value), P("ok", TBool)},
		result, engine, func(b *Builder) {
			b.Let("start", C("call.start", st))
			b.Let("min", C("call.min", st))
			b.Let("rec", C("call.rec", st))
			b.Let("m", C("call.mark", st))
			b.Let("oldExamined", C("call.examined", st))
			b.Let("oldLow", C("call.low", st))
			thresholdFinish(b, L("min"), engineDoc)
		})
	thresholdEnd.Doc = `thresholdEnd ends the call of the threshold rule r whose state its begin saved in st with the
value v and success ok of its body: it stores the result only if the evaluation was long, marks its
start in the start table, and restores the state from before the call.`
	// docWork runs body as work that only a Document parse does: no Compute limit counts what body
	// charges, if on holds and the parse reads a Document
	// (a test of one field, so that a parse from scratch pays almost nothing for the region). Other
	// forms run body as it is. The region ends before the rule body runs.
	// ret2 returns the result of the call c of a function.
	ret2 := func(b *Builder, c *Call) {
		b.LetN([]string{"v", "ok"}, c)
		b.Return(L("v"), L("ok"))
	}
	docWork := func(b *Builder, on Expr, body func(b *Builder)) {
		b.Set("fm", C("budget.freeBegin", on))
		body(b)
		b.Do("budget.freeEnd", L("fm"))
	}
	// engineBody builds the call of the engine. With doc, it is the call of a Document parse, where
	// what a parse from scratch does not do is Document work; without it, the call of any other
	// parse, which pays nothing for that work and hands a Document parse to the first.
	engineBody := func(doc bool) func(b *Builder) {
		return func(b *Builder) {
			locals(b)
			b.Var("hit", TBool)
			b.Var("direct", TBool)
			work := func(b *Builder, on Expr, body func(b *Builder)) { body(b) }
			if doc {
				b.Var("fm", TU64)
				work = docWork
			} else {
				b.If(C("doc.active"), func(b *Builder) {
					b.SetN(pair, C("engineCallDoc", r, L("min")))
					ret(b)
				})
			}
			// The traced path makes this call again, which charges it, so it charges nothing here.
			engineTracked(b)
			enter(b)
			b.Let("start", R(exec.Pos))
			// The memo protocol (the deferral, the begin and the end of the call) of a rule that only a
			// Document parse memoizes is Document work: a parse from scratch does not memoize the rule, so it has
			// no counterpart that the Document parse could be held to. The protocol of every other rule counts,
			// the copy and the replay of recovered errors included, except the work of moving an entry and its
			// value after an edit, which opens its own region.
			work(b, C("rule.docOnlyMemo", r), func(b *Builder) {
				b.Set("direct", Bin("||", And(Not(C("rule.memo", r)), Not(C("rule.leader", r))), C("firstCall", r)))
			})
			b.If(L("direct"), func(b *Builder) {
				unmemoized(b)
			})
			b.Let("st", C("call.state"))
			work(b, C("rule.docOnlyMemo", r), func(b *Builder) {
				b.SetN([]Place{{Name: "v"}, {Name: "ok"}, {Name: "hit"}}, C("callBegin", r, L("min"), st))
			})
			b.If(L("hit"), ret)
			b.IfElse(C("rule.leader", r), func(b *Builder) { b.SetN(pair, C("grow", r, L("min"))) }, invoke)
			work(b, C("rule.docOnlyMemo", r), func(b *Builder) {
				b.SetN(pair, C("callEnd", r, st, L("v"), L("ok")))
			})
			ret(b)
		}
	}
	engineCallDoc := m.AddFunc("engineCallDoc", []Param{P("r", rule), P("min", TInt)}, result, engine, engineBody(true))
	engineCall := m.AddFunc("engineCall", []Param{P("r", rule), P("min", TInt)}, result, engine, engineBody(false))
	engineCall.Doc = `engineCall calls rule r at binding level min in the engine: unmemoized while its
memoization is deferred, and otherwise between the begin and the end of the split call protocol,
growing the seed of a left-recursion leader. A parse that reads a Document makes the call of
engineCallDoc instead, which is decided by one test of a field that the parse sets once. It keeps no
threshold entry and tests for none: a call of a threshold rule, and a call that does not know its rule, is
engineThresholdCall.`
	engineThresholdCall := m.AddFunc("engineThresholdCall", []Param{P("r", rule), P("min", TInt)}, result, engine, func(b *Builder) {
		locals(b)
		b.Var("hit", TBool)
		// A parse that reads a Document keeps no threshold entries (rule.threshold).
		b.If(Not(C("rule.threshold", r)), leave(C("engineCall", r, L("min"))))
		engineTracked(b)
		enter(b)
		b.Let("st", C("call.state"))
		b.SetN([]Place{{Name: "v"}, {Name: "ok"}, {Name: "hit"}}, C("thresholdBegin", r, L("min"), st))
		b.If(L("hit"), ret)
		invoke(b)
		b.SetN(pair, C("thresholdEnd", r, st, L("v"), L("ok")))
		ret(b)
	})
	engineThresholdCall.Doc = `engineThresholdCall calls rule r at binding level min in the engine where r is a threshold rule or
the caller does not know that it is none: between thresholdBegin and thresholdEnd if the parse keeps
threshold entries of r (rule.threshold), and as engineCall does otherwise.`
	engineCallDoc.Doc = `engineCallDoc is engineCall for a parse that reads a Document. What a parse from scratch does not do is
Document work and no Compute limit counts it: the memo
protocol (its deferral, the begin and the end of the call) of a rule that a parse from scratch does
not memoize.`

	body := m.AddFunc("body", []Param{P("r", rule), P("min", TInt)}, result, []string{exec.Document, exec.Missing, exec.Budget, exec.Units}, func(b *Builder) {
		enter(b)
		b.If(And(F(exec.Document), C("doc.active")), func(b *Builder) { ret2(b, C("document", r, L("min"))) })
		b.If(C("rule.threshold", r), func(b *Builder) { ret2(b, C("threshold", r, L("min"))) })
		b.If(direct(), func(b *Builder) {
			ret2(b, C("unmemoized", r, L("min")))
		})
		ret2(b, C("memoized", r, L("min")))
	})
	body.Doc = `body is a rule call on the tracked path without observation: the Document call in a Document
parse, and otherwise the unmemoized call while the rule's memoization is deferred and the memoized
call after.`
	trackedCall := m.AddFunc("tracked", []Param{P("r", rule), P("min", TInt)}, result, []string{exec.Document, exec.Observe}, func(b *Builder) {
		b.If(And(F(exec.Observe), C("obs.active")), func(b *Builder) { ret2(b, C("observed", r, L("min"))) })
		ret2(b, C("body", r, L("min")))
	})
	trackedCall.Doc = `tracked is a rule call in an observed or Document parse: the observed call in an observed parse,
and otherwise the call without observation.`

	// The stream compositions: delivery and commitment.
	streamCommit := m.AddFunc("streamCommit", []Param{P("pos", TInt)}, nil, []string{exec.Stream}, func(b *Builder) {
		pos := L("pos")
		// The preceding unit is kept for detecting line starts.
		b.Do("stream.discard", Bin("-", pos, Int(1)))
		// No text of a node begins before the commit point, and a host read is cut there, not at the base
		// the discard left, which depends on the chunks.
		b.Do("stream.cutText", pos)
		b.Do("stream.release")
		// Pruning scans the memo, so it runs once the committed prefix has grown by a window.
		b.If(C("stream.floorBehind", pos, Int(streamPruneWindow)), func(b *Builder) {
			b.Do("stream.dropRecords", pos)
			b.Do("memo.prune", pos)
		})
		b.If(C("stream.tail"), func(b *Builder) { b.Do("stream.settleErrors") })
	})
	streamCommit.Doc = `streamCommit makes it final that the parse never backtracks before pos: the input before pos - 1
is discarded (the preceding unit stays for detecting line starts), no text of a node can begin before pos any
more, the memory the committed elements held is released, and the memo and the records before pos are pruned once at least a window of
input was committed since the last pruning.`
	streamEmit := m.AddFunc("streamEmit", []Param{P("v", value), P("end", TInt)}, nil, []string{exec.Stream, exec.Units}, func(b *Builder) {
		// A parse that counts compute units checks them before each delivery: the recovered errors and
		// the element, which the report and the delivery hand over with no event between them, and the
		// commit.
		b.If(F(exec.Units), func(b *Builder) { b.Do("units.check") })
		b.Do("stream.check")
		b.Do("stream.report")
		b.Do("stream.deliver", L("v"))
		b.Do("stream.check")
		b.If(F(exec.Units), func(b *Builder) { b.Do("units.check") })
		b.Do("streamCommit", L("end"))
	})
	streamEmit.Doc = `streamEmit passes a committed element v of the start rule's #stream repetition to the caller and
commits the input before end. The recovered errors committed so far are reported first, so that an
error of the diagnostic callback ends the parse before the element is delivered. Elements are final
once emitted: a caller error ends the parse unchanged.`
	streamsIn := m.AddFunc("streamsIn", []Param{P("id", TInt), P("rec", TBool)}, []Type{TBool}, []string{exec.Stream}, func(b *Builder) {
		b.Return(And(And(C("stream.emits"), Eq(C("stream.start"), L("id"))),
			Bin("||", Not(L("rec")), Eq(C("depth.current"), Int(1)))))
	})
	streamsIn.Doc = `streamsIn reports whether the #stream repetition of the rule id streams: the parse delivers
elements, the rule is its start rule, and the rule runs at the top (a recursive rule counts its entries,
so its outermost entry is the first; any other rule is entered once). It is not a stable API.`

	// The expectation compositions: recording one expectation.
	addExpect(m)
	mergeKept := m.AddFunc("mergeKept", []Param{P("far", TInt), P("k", THandle(exec.Kept))}, nil,
		[]string{exec.Budget}, func(b *Builder) {
			b.Var("i", TInt)
			b.For("each", Assign("i", Int(0)), Lt(L("i"), C("exp.keptCount", L("k"))), Assign("i", Add(L("i"), Int(1))), func(b *Builder) {
				charge(b)
				b.Do("expect", L("far"), C("exp.keptAt", L("k"), L("i")))
			})
		})
	mergeKept.Doc = `mergeKept records the expectations that a memo entry kept at far, as expect does for each of them.`
	mergeExpected := m.AddFunc("mergeExpected", []Param{P("far", TInt), P("s", THandle(exec.Set))}, nil,
		[]string{exec.Budget}, func(b *Builder) {
			far, s := L("far"), L("s")
			b.Var("i", TInt)
			// Each expectation costs one unit, whether or not the record keeps it. A parse that does not
			// record expectations holds only the placeholder, which needs no call of expect.
			b.IfElse(C("exp.recording"), func(b *Builder) {
				b.For("each", Assign("i", Int(0)), Lt(L("i"), C("exp.setCount", s)), Assign("i", Add(L("i"), Int(1))), func(b *Builder) {
					charge(b)
					b.Do("expect", far, C("exp.setAt", s, L("i")))
				})
			}, func(b *Builder) {
				b.For("each", Assign("i", Int(0)), Lt(L("i"), C("exp.setCount", s)), Assign("i", Add(L("i"), Int(1))), func(b *Builder) {
					charge(b)
					b.If(Not(Bin("||", silent, Lt(far, C("exp.farthest")))), func(b *Builder) {
						b.If(Bin(">", far, C("exp.farthest")), func(b *Builder) { b.Do("exp.reset", far) })
						b.If(C("exp.fresh"), func(b *Builder) { b.Do("exp.placeholder") })
					})
				})
			})
		})
	mergeExpected.Doc = `mergeExpected records the expectations of s at far, as expect does for each of them, so that the
expectations of a call that a memo entry or a finished isolation kept become those of the enclosing
record. s may alias the stack above the current record: writes only happen below the read position. It
is for parser code and not a stable API.`

	// keep: a set that outlives the record.
	keep := m.AddFunc("keep", []Param{P("s", THandle(exec.Set))}, []Type{THandle(exec.Kept)}, []string{exec.Budget}, func(b *Builder) {
		s := L("s")
		b.Let("n", C("exp.setCount", s))
		b.If(Eq(L("n"), Int(0)), func(b *Builder) { b.Return(C("exp.empty")) })
		// The same set often repeats: the set kept last is returned again when it is equal, comparing
		// entries in order and charging each comparison in a parse with budget controls.
		b.Let("last", C("exp.last"))
		b.Block("copy", func(b *Builder) {
			b.If(Bin("!=", C("exp.keptCount", L("last")), L("n")), func(b *Builder) { b.Exit("copy") })
			b.Var("i", TInt)
			b.For("cmp", Assign("i", Int(0)), Lt(L("i"), L("n")), Assign("i", Add(L("i"), Int(1))), func(b *Builder) {
				charge(b)
				b.If(Bin("!=", C("exp.keptAt", L("last"), L("i")), C("exp.setAt", s, L("i"))), func(b *Builder) { b.Exit("copy") })
			})
			b.Return(L("last"))
		})
		b.Let("k", C("exp.copy", s))
		b.Return(L("k"))
	})
	keep.Doc = `keep returns the expectations of s as a set that outlives the record, for a memo entry, a
context or a recovery to keep: the empty set for none, the set kept last when it has the same
entries in the same order, and otherwise a copy, which becomes the set kept last. It is for parser
code and not a stable API.`

	addOperators(m)
	addDocument(m)
	addRuns(m)
	addValue(m)
	addActions(m)

	if err := Verify(m); err != nil {
		panic(err)
	}
	return m
}

// addActions adds the compositions of a predicate and a binding: the application of an action expression and what
// surrounds it. An action expression runs no rule body, so neither needs a split form. The action expression is the code of a
// lowered action expression (an Action handle), whose value is never a function: the lowering accepts a lambda only as
// the function argument of a built-in that it turns into a loop.
func addActions(m *Module) {
	t := P("t", THandle(action.Action))
	// evaluate applies t and leaves what it made behind: the gathered values of an action expression that failed,
	// and the nodes it created in either outcome. An interruption unwinds past this cleanup, because
	// it ends the parse and the next parse starts without them. An action expression that failed returns false; evaluate
	// returns the value of one that did not. The context is made after the marks, so that its base of created
	// nodes is the mark.
	evaluate := func(b *Builder) Expr {
		b.Let("created", C("action.created"))
		b.Let("kids", C("action.kids"))
		ctx := b.Let("ctx", C("action.ctx"))
		r := b.LetN([]string{"v", "f"}, Ap(L("t"), ctx))
		b.If(Bin("!=", r[1], Null(THandle(action.Fail))), func(b *Builder) {
			b.Do("action.dropKids", L("kids"))
			b.Do("action.dropCreated", L("created"))
			b.Return(BoolC(false))
		})
		b.Do("action.dropCreated", L("created"))
		return r[0]
	}
	predicate := m.AddFunc("predicate", []Param{t}, []Type{TBool}, nil, func(b *Builder) {
		v := evaluate(b)
		// Only the boolean false fails: a box of false is a value of another kind.
		b.Return(Bin("||", Bin("!=", C("val.kind", v), Int(action.KindBool)), C("val.toBool", v)))
	})
	predicate.Doc = `predicate applies the action expression of a predicate to the context that action.ctx makes. It fails on the boolean
false and on an action expression that fails, and holds on every other value. The value of an action expression is never a function.`
	bind := m.AddFunc("bind", []Param{P("slot", TInt), t}, []Type{TBool}, nil, func(b *Builder) {
		v := evaluate(b)
		b.Do("env.bind", L("slot"), v)
		b.Return(BoolC(true))
	})
	bind.Doc = `bind binds the value of the action expression of a binding to the variable in slot. An action expression that fails fails the
binding and binds nothing. The compiler has checked that the value fits the variable. The value of an action expression is never a
function.`
}

// addInvoke adds the compositions of the invocation of a rule's body (rule.invoke and
// rule.invokePlain): what surrounds the body (rule.body), which a target either calls through the rule
// or splices in, specialized for one rule, where it prints the invocation of that rule alone.
func addInvoke(m *Module) {
	rule, value := THandle(exec.Rule), THandle(exec.Value)
	r := L("r")
	// plainBody runs the body of the plain rule r after the unit of the call, with the mark mm of the
	// insertions taken before it, or nil outside the missing-token mode: a failure drops the tokens that
	// the body inserted too. frames is the top of the stack of the frames in use, taken before the body, or nil
	// for a rule whose body opens none.
	plainBody := func(b *Builder, start, rec, mm, frames Expr) {
		trail := b.Let("trail", C("frame.trail"))
		env := b.Let("prevEnv", C("env.scope"))
		cut := b.Let("prevCut", R(exec.Cut))
		b.SetReg(exec.Cut, BoolC(false))
		b.If(C("rule.cyclic", r), func(b *Builder) { b.Do("depth.enter") })
		b.LetN([]string{"v", "ok"}, C("rule.body", r, L("min")))
		b.If(C("rule.cyclic", r), func(b *Builder) { b.Do("depth.exit") })
		b.SetReg(exec.Cut, cut)
		b.Do("frame.drop", trail)
		// The body has no captures and writes no frame, so the rule's value is made with the empty one.
		b.IfElse(L("ok"), func(b *Builder) {
			b.IfElse(C("rule.novalue", r), func(b *Builder) { b.Set("v", Null(value)) },
				func(b *Builder) {
					b.Set("v", C("rule.finish", r, C("frame.open", Int(0), BoolC(false)), L("v"), start))
				})
		}, func(b *Builder) {
			b.SetReg(exec.Pos, start)
			b.Do("rec.truncate", rec)
			if mm != nil {
				b.Do("missing.reset", mm)
			}
		})
		b.Do("env.restore", env)
		if frames != nil {
			b.Do("frame.rewind", frames)
		}
		b.Return(L("v"), L("ok"))
	}
	plain := func(b *Builder, start, rec, mm Expr) {
		b.IfElse(C("rule.opensFrames", r), func(b *Builder) { plainBody(b, start, rec, mm, b.Let("frames", C("frame.top"))) },
			func(b *Builder) { plainBody(b, start, rec, mm, nil) })
	}
	invokePlain := m.AddFunc("invokePlain", []Param{P("r", rule), P("min", TInt)}, []Type{value, TBool}, []string{exec.Missing, exec.Units}, func(b *Builder) {
		// The unit of the call comes before the nesting level, as in rule.invoke.
		b.If(F(exec.Units), func(b *Builder) {
			b.Do("units.count", U64(1))
			b.If(C("rule.cyclic", r), func(b *Builder) { b.Do("units.check") })
		})
		start := b.Let("start", R(exec.Pos))
		rec := b.Let("rec", C("rec.mark"))
		b.IfElse(F(exec.Missing), func(b *Builder) { plain(b, start, rec, b.Let("mm", C("missing.mark"))) },
			func(b *Builder) { plain(b, start, rec, nil) })
	})
	invoke := m.AddFunc("invoke", []Param{P("r", rule), P("min", TInt)}, []Type{value, TBool}, nil, func(b *Builder) {
		frames := b.Let("frames", C("frame.top"))
		f := b.Let("f", C("frame.open", C("rule.slots", r), C("rule.freshFrame", r)))
		frame := b.Let("prevFrame", C("frame.current"))
		env := b.Let("prevEnv", C("env.scope"))
		cut := b.Let("prevCut", R(exec.Cut))
		trail := b.Let("trail", C("frame.trail"))
		b.Do("frame.use", f)
		b.SetReg(exec.Cut, BoolC(false))
		b.If(C("rule.cyclic", r), func(b *Builder) { b.Do("depth.enter") })
		start := b.Let("start", R(exec.Pos))
		b.LetN([]string{"v", "ok"}, C("rule.body", r, L("min")))
		b.If(C("rule.cyclic", r), func(b *Builder) { b.Do("depth.exit") })
		b.Do("frame.use", frame)
		b.SetReg(exec.Cut, cut)
		b.Do("frame.drop", trail)
		b.If(L("ok"), func(b *Builder) { b.Set("v", C("rule.finish", r, f, L("v"), start)) })
		b.Do("env.restore", env)
		// Nothing refers to the frame any more: the trail is dropped, the caller's frame is current, and the
		// value has copied the captures.
		b.Do("frame.close", f)
		b.Do("frame.rewind", frames)
		b.Return(L("v"), L("ok"))
	})
	invoke.Doc = `invoke runs the body of rule r at binding level min in a frame of its own and returns the rule's
value: what rule.invoke does after the unit of the call, outside Document parses and the missing-token
mode. The rule takes a nesting level while the body runs with the cut flag cleared, and the caller's
frame, cut flag, trail and variable environment are restored after it, and the rule's frame is closed once
the value has been made from it. The frames that the call opened are given back; on failure the position
is unspecified, as for rule.invoke.`
	invokePlain.Doc = `invokePlain runs the body of rule r, which has no captures, at binding level min, and returns the
rule's value: what rule.invokePlain does. Specialized for units, it counts the unit of the call,
checked for a rule on a cycle of calls, before the rule takes a nesting level; it runs the body in the
caller's frame with the cut flag cleared, gives back the frames that the body opened, and restores the
flag, the trail and the variable environment; a failure restores the position and drops the errors the body recovered, and, specialized
for missing, the tokens it inserted. A target may print it for one rule, with the body of that rule in
place of rule.body.`
}

// addExpect adds the composition expect, which records one expectation.
func addExpect(m *Module) {
	silent := Bin(">", R(exec.Silent), Int(0))
	// charge charges one unit of the work budget in a form for parses with budget controls.
	charge := func(b *Builder) {
		b.If(F(exec.Budget), func(b *Builder) { b.Do("budget.charge", U64(1)) })
	}
	expID := THandle(exec.ExpID)
	expParams := []Param{P("pos", TInt), P("id", expID)}
	pos, eid := L("pos"), L("id")
	// record records id at pos, which is not before the farthest position: a position past it starts
	// the record anew. A parse that does not record expectations keeps only the placeholder, once
	// per record. Otherwise a scan of the record leaves out an id that is in it, charging each entry
	// it compares in a parse with budget controls.
	record := func(b *Builder) {
		b.If(Bin(">", pos, C("exp.farthest")), func(b *Builder) { b.Do("exp.reset", pos) })
		b.If(Not(C("exp.recording")), func(b *Builder) {
			b.If(C("exp.fresh"), func(b *Builder) { b.Do("exp.placeholder") })
			b.Return()
		})
		b.If(C("exp.maybe", eid), func(b *Builder) {
			b.Var("i", TInt)
			b.For("scan", Assign("i", Int(0)), Lt(L("i"), C("exp.count")), Assign("i", Add(L("i"), Int(1))), func(b *Builder) {
				charge(b)
				b.If(Eq(C("exp.at", L("i")), eid), func(b *Builder) { b.Return() })
			})
		})
		b.Do("exp.add", eid)
	}
	expect := m.AddFunc("expect", expParams, nil, []string{exec.Budget}, func(b *Builder) {
		b.If(Bin("||", silent, Lt(pos, C("exp.farthest"))), func(b *Builder) { b.Return() })
		// A parse that does not record expectations holds the placeholder in the record of a failure: a
		// failure at or past its position only moves the position, which record would reach by a reset
		// and a new placeholder. A parse fails at a new farthest position at nearly every token, so this
		// is the common case of the whole expectation record.
		b.If(C("exp.advances"), func(b *Builder) {
			b.Do("exp.advance", pos)
			b.Return()
		})
		record(b)
	})
	expect.Doc = `expect records that id was expected at pos: an expectation before the farthest failure or in a
lookahead is dropped, one past it starts the record anew, and one at it joins the entries. It records no
examined input: the read that failed at pos recorded what it examined. It is for parser code and not a
stable API.`
}
