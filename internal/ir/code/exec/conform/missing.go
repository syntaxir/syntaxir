package conform

import (
	"fmt"
	"math/rand/v2"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec"
	"syntaxir.dev/sxir/internal/ir/code/exec/ref"
)

// MissingInsertOp inserts a missing token at a site, for the activation of its rule that began at a
// position, and at a position, as the grammar's code of a missing-token literal does: it records the
// token and its error, once for each site, activation and position, and returns whether the token was
// new. It is not an operation of the parser VM.
const MissingInsertOp = ref.MissingInsertOp

// MissingResultOp makes the result of a call that recovered errors, as the growth of a leader makes its
// seed. It is not an operation of the parser VM.
const MissingResultOp = ref.MissingResultOp

// MissingSeedOp records the tokens inserted after a mark as those that the call of a result inserted,
// as the end of a call does. It is not an operation of the parser VM.
const MissingSeedOp = ref.MissingSeedOp

// MissingOps are the operations of the missing-token mode, with those its cases need to make the tokens
// and the results of calls and the errors they recovered.
var MissingOps = []string{"missing.active", "missing.recompute", "missing.mark", "missing.newest", "missing.reset", "missing.replayResult", "missing.commit",
	"missing.activation", "missing.setActivation",
	MissingInsertOp, MissingResultOp, MissingSeedOp, "rec.mark", "rec.push", "rec.truncate", "rec.since"}

// MissingRules is the number of rules that the cases of the missing-token mode name.
const MissingRules = 3

// MissingConfig returns the configuration of a parse of the cases of the missing-token mode: a parse in
// the mode if missing, in which the first and the third rule can insert a token.
func MissingConfig(missing bool) ref.Config {
	return ref.Config{Vars: []int64{0}, RuleVars: make([][]int64, MissingRules), Rules: MissingRules,
		Missing: missing, MissingRules: []bool{true, false, true}}
}

// MissingModule returns the declarations of Module with MissingInsertOp, MissingResultOp and
// MissingSeedOp.
func MissingModule() *code.Module {
	m := Module()
	m.AddOp(&code.Op{Name: MissingInsertOp, Component: exec.Rec,
		Params:  []code.Param{code.P("site", code.TInt), code.P("act", code.TInt), code.P("pos", code.TInt), code.P("e", code.THandle(exec.Err))},
		Results: []code.Type{code.TBool}, Writes: []string{exec.Rec}, Features: []string{exec.Missing},
		Contract: "Inserts a missing token at the site, for the activation that began at act, and at the position with the error e, unless one is there."})
	m.AddOp(&code.Op{Name: MissingResultOp, Component: exec.Rec,
		Params: []code.Param{code.P("errs", code.THandle(exec.Errs))}, Results: []code.Type{code.THandle(exec.Res)},
		Features: []string{exec.Missing},
		Contract: "Returns the result of a call that matched and recovered the errors errs."})
	m.AddOp(&code.Op{Name: MissingSeedOp, Component: exec.Rec,
		Params: []code.Param{code.P("s", code.THandle(exec.Res)), code.P("mark", code.TInt)}, Writes: []string{exec.Rec},
		Features: []string{exec.Missing},
		Contract: "Records the tokens inserted after the mark as those of the call of the result s."})
	return m
}

var missingFeatures = []string{"budget", "stream", "document", "missing"}

// missingResult makes the result of a call that recovered the errors errs.
func missingResult(b *code.Builder, name string, errs code.Expr) code.Expr {
	return b.Let(name, code.C(MissingResultOp, errs))
}

// MissingCases returns the handwritten conformance cases of the missing-token mode, in one module. As
// with Cases, the model checks each case first.
func MissingCases() []Case {
	m := MissingModule()
	var cs []Case
	add := func(name string, missing bool, body func(b *code.Builder)) {
		cs = append(cs, Case{Module: m, Func: m.AddFunc(name, nil, nil, missingFeatures, body), Config: MissingConfig(missing)})
	}
	rule := func(i int64) code.Expr { return code.C(RuleOp, code.Int(i)) }
	// insertFor inserts for the activation that began at act; insert, for the one that began at 0.
	insertFor := func(b *code.Builder, site, act, pos, err int64) code.Expr {
		return code.C(MissingInsertOp, code.Int(site), code.Int(act), code.Int(pos), code.C(ErrOp, code.Int(err)))
	}
	insert := func(b *code.Builder, site, pos, err int64) code.Expr { return insertFor(b, site, 0, pos, err) }
	mark := code.C("missing.mark")

	add("missing_off", false, func(b *code.Builder) {
		b.Assert(code.Not(code.C("missing.active")), "an ordinary parse is not in the mode")
		b.Assert(code.Not(code.C("missing.recompute", rule(0))), "and recomputes no result")
		b.Assert(code.Eq(mark, code.Int(0)), "its mark of the tokens is 0")
		b.Do("missing.reset", code.Int(0))
		b.Assert(code.Eq(mark, code.Int(0)), "and resetting it does nothing")
	})

	add("missing_rules", true, func(b *code.Builder) {
		b.Assert(code.C("missing.active"), "a parse in the mode is in it")
		b.Assert(code.C("missing.recompute", rule(0)), "a rule that can insert a token is recomputed")
		b.Assert(code.Not(code.C("missing.recompute", rule(1))), "a rule that cannot is not")
		b.Assert(code.C("missing.recompute", rule(2)), "also another that can")
	})

	add("missing_tokens", true, func(b *code.Builder) {
		b.Assert(code.Eq(mark, code.Int(0)), "a parse starts with no token")
		b.Assert(insert(b, 1, 5, 11), "a token is new at its site and position")
		b.Assert(code.Not(insert(b, 1, 5, 12)), "a token at the same site and position is not")
		b.Assert(insert(b, 2, 5, 13), "the same position with another site is new")
		b.Assert(insert(b, 1, 6, 14), "and the same site at another position")
		b.Assert(code.Eq(mark, code.Int(3)), "the mark counts the tokens inserted")
		b.Do("missing.reset", code.Int(1))
		b.Assert(code.Eq(mark, code.Int(1)), "resetting removes the tokens after the mark")
		b.Assert(insert(b, 2, 5, 15), "a removed token may be inserted again")
		b.Assert(code.Not(insert(b, 1, 5, 16)), "one that stays may not")
		b.Do("missing.reset", code.Int(2))
		b.Do("missing.reset", code.Int(2))
		b.Assert(code.Eq(mark, code.Int(2)), "resetting to the mark that holds removes nothing")
		b.Do("missing.reset", code.Int(0))
		b.Assert(code.Eq(mark, code.Int(0)), "and to the start removes them all")
	})

	add("missing_activations", true, func(b *code.Builder) {
		b.Assert(insertFor(b, 1, 0, 5, 11), "a token is new for its activation")
		b.Assert(code.Not(insertFor(b, 1, 0, 5, 12)), "not again for the same activation, site and position")
		b.Assert(insertFor(b, 1, 3, 5, 13), "but new for an activation that began elsewhere")
		b.Assert(code.Not(insertFor(b, 1, 3, 5, 14)), "and then not again for that one")
		b.Assert(code.Eq(mark, code.Int(2)), "the mark counts the tokens of both activations")
		b.Do("missing.reset", code.Int(1))
		b.Assert(insertFor(b, 1, 3, 5, 15), "a removed token of an activation may be inserted again")
		b.Assert(code.Not(insertFor(b, 1, 0, 5, 16)), "one of another activation that stays may not")
		b.Assert(code.Eq(code.C("missing.activation"), code.Int(0)), "no activation of an Operators Rule began")
		b.Do("missing.setActivation", code.Int(4))
		b.Assert(code.Eq(code.C("missing.activation"), code.Int(4)), "the activation that began is the innermost")
		b.Do("missing.setActivation", code.Int(0))
		b.Assert(code.Eq(code.C("missing.activation"), code.Int(0)), "and the outer one is back after it ends")
	})

	add("missing_activation_off", false, func(b *code.Builder) {
		b.Do("missing.setActivation", code.Int(4))
		b.Assert(code.Eq(code.C("missing.activation"), code.Int(0)), "an ordinary parse keeps no activation")
	})

	add("missing_newest", true, func(b *code.Builder) {
		newest := code.C("missing.newest")
		b.Assert(code.Eq(newest, code.Int(0)), "an empty path has no newest insertion event")
		b.Assert(insert(b, 1, 5, 41), "a token")
		b.Let("n1", newest)
		b.Assert(code.Not(code.Eq(code.L("n1"), code.Int(0))), "is the newest event")
		b.Assert(insert(b, 2, 5, 42), "another token")
		b.Let("n2", newest)
		b.Assert(code.Not(code.Eq(code.L("n2"), code.L("n1"))), "is a new event")
		b.Do("missing.reset", code.Int(1))
		b.Assert(code.Eq(newest, code.L("n1")), "removing it makes the first the newest again")
		b.Assert(insert(b, 2, 5, 42), "the removed token inserted again")
		b.Assert(code.Eq(mark, code.Int(2)), "makes the path as long as it was")
		b.Assert(code.Not(code.Eq(newest, code.L("n2"))), "but is a new event, not the one removed")
		b.Do("missing.reset", code.Int(0))
		b.Assert(code.Eq(newest, code.Int(0)), "and removing every token leaves none")
	})

	add("missing_newest_replay", true, func(b *code.Builder) {
		// A call that inserted a token fails, and a later call replays it: the token is recorded again.
		b.Let("mm", mark)
		b.Let("rm", code.C("rec.mark"))
		b.Assert(insert(b, 1, 2, 51), "a call inserts a token")
		b.Let("n1", code.C("missing.newest"))
		b.Let("errs", code.C("rec.since", code.L("rm")))
		missingResult(b, "e", code.L("errs"))
		b.Do(MissingSeedOp, code.L("e"), code.L("mm"))
		b.Do("missing.reset", code.L("mm"))
		b.Do("rec.truncate", code.L("rm"))
		b.Do("missing.replayResult", code.L("e"))
		b.Assert(code.Eq(mark, code.Int(1)), "replaying the result inserts its token again")
		b.Assert(code.Not(code.Eq(code.C("missing.newest"), code.L("n1"))), "as a new event")
	})

	add("missing_replay", true, func(b *code.Builder) {
		// The end of a call that inserted two tokens: its result keeps them with the errors it recovered.
		b.Let("mm", mark)
		b.Let("rm", code.C("rec.mark"))
		b.Assert(insert(b, 1, 2, 21), "a call inserts a token")
		b.Assert(insert(b, 2, 3, 22), "and another")
		b.Let("errs", code.C("rec.since", code.L("rm")))
		missingResult(b, "e", code.L("errs"))
		b.Do(MissingSeedOp, code.L("e"), code.L("mm"))
		// The call fails and its tokens go; a later call finds the result and replays it.
		b.Do("missing.reset", code.L("mm"))
		b.Do("rec.truncate", code.L("rm"))
		b.Assert(code.Eq(mark, code.Int(0)), "the failed call leaves no token")
		b.Do("missing.replayResult", code.L("e"))
		b.Assert(code.Eq(mark, code.Int(2)), "replaying the result inserts its tokens again")
		b.Assert(code.Not(insert(b, 1, 2, 23)), "so that they are there")
		// A second replay finds the tokens present: none is inserted or recorded twice, and the path
		// grows by an entry that holds no token.
		b.Let("n", code.C("missing.newest"))
		b.Do("missing.replayResult", code.L("e"))
		b.Assert(code.Eq(mark, code.Int(3)), "a replay of a result whose tokens are present grows the path once")
		b.Assert(code.Eq(code.C("missing.newest"), code.L("n")), "and records no new event")
		// The entry without a token goes as a token does, and leaves the tokens installed.
		b.Do("missing.reset", code.Int(2))
		b.Assert(code.Eq(mark, code.Int(2)), "a reset removes the entry that holds no token")
		b.Assert(code.Not(insert(b, 2, 3, 24)), "and no token with it")
		// Only the second token is gone: its error returns, the first token's does not.
		b.Do("missing.reset", code.Int(1))
		b.Do("missing.replayResult", code.L("e"))
		b.Assert(code.Eq(mark, code.Int(2)), "a replay inserts the tokens that are missing")
	})

	add("missing_commit", true, func(b *code.Builder) {
		newest := code.C("missing.newest")
		b.Assert(insert(b, 1, 1, 61), "a token before the commit point")
		b.Assert(insert(b, 1, 2, 62), "and one at it")
		b.Let("n2", newest)
		b.Do("missing.commit", code.Int(2))
		b.Assert(code.Eq(mark, code.Int(2)), "the mark counts the tokens that the commit forgot")
		b.Assert(code.Eq(newest, code.L("n2")), "the newest event stays")
		b.Assert(code.Not(insert(b, 1, 2, 63)), "the token at the commit point stays on the path")
		b.Do("missing.reset", code.Int(1))
		b.Assert(code.Eq(mark, code.Int(1)), "a reset to the forgotten token removes the one after it")
		b.Assert(code.Not(code.Eq(newest, code.Int(0))), "and the forgotten token is the newest event")
		b.Assert(insert(b, 1, 2, 64), "the removed token may be inserted again")
		b.Let("n3", newest)
		b.Do("missing.commit", code.Int(3))
		b.Assert(code.Eq(mark, code.Int(2)), "a commit past every token keeps the mark")
		b.Assert(code.Eq(newest, code.L("n3")), "and the newest event")
		b.Do("missing.commit", code.Int(3))
		b.Assert(code.Eq(mark, code.Int(2)), "a commit at the same point forgets nothing more")
		b.Assert(insert(b, 2, 3, 65), "a token at the commit point is new")
		b.Assert(code.Eq(mark, code.Int(3)), "and counts after the forgotten ones")
	})

	add("missing_commit_empty_entry", true, func(b *code.Builder) {
		// A commit passes an entry of the path that holds no token, which a replay recorded: it goes
		// with the tokens before it and counts no token.
		newest := code.C("missing.newest")
		b.Let("mm", mark)
		b.Let("rm", code.C("rec.mark"))
		b.Assert(insert(b, 1, 1, 66), "a token before the commit point")
		b.Let("errs", code.C("rec.since", code.L("rm")))
		missingResult(b, "e", code.L("errs"))
		b.Do(MissingSeedOp, code.L("e"), code.L("mm"))
		b.Do("missing.replayResult", code.L("e"))
		b.Assert(code.Eq(mark, code.Int(2)), "replaying a present token records an entry without one")
		b.Assert(insert(b, 2, 3, 67), "a token after the commit point")
		b.Let("n", newest)
		b.Do("missing.commit", code.Int(2))
		b.Assert(code.Eq(mark, code.Int(3)), "the mark counts what the commit forgot")
		b.Assert(code.Eq(newest, code.L("n")), "the newest event stays")
		b.Assert(code.Not(insert(b, 2, 3, 68)), "the token after the commit point stays on the path")
		b.Do("missing.reset", code.Int(2))
		b.Assert(insert(b, 2, 3, 69), "and goes with a reset to the forgotten entries")
	})

	add("missing_commit_failed", true, func(b *code.Builder) {
		// The call that was open at the commit fails: its reset goes back before the forgotten tokens,
		// and the parse ends.
		b.Assert(insert(b, 1, 1, 71), "a token before the commit point")
		b.Do("missing.commit", code.Int(2))
		b.Do("missing.reset", code.Int(0))
		b.Assert(code.Eq(mark, code.Int(0)), "the failed call's reset leaves no token")
	})

	add("missing_commit_off", false, func(b *code.Builder) {
		b.Do("missing.commit", code.Int(2))
		b.Assert(code.Eq(mark, code.Int(0)), "a commit outside the mode does nothing")
	})

	add("missing_replay_no_tokens", true, func(b *code.Builder) {
		// A result whose call inserted no token, with errors that another recovery made, and one with
		// neither.
		b.Let("mm", mark)
		b.Let("rm", code.C("rec.mark"))
		b.Do("rec.push", code.C(ErrOp, code.Int(31)))
		b.Let("errs", code.C("rec.since", code.L("rm")))
		missingResult(b, "e", code.L("errs"))
		b.Do(MissingSeedOp, code.L("e"), code.L("mm"))
		missingResult(b, "f", noErrs)
		b.Do(MissingSeedOp, code.L("f"), code.L("mm"))
		b.Do("missing.replayResult", code.L("e"))
		b.Do("missing.replayResult", code.L("f"))
		b.Assert(code.Eq(mark, code.Int(0)), "no token comes back")
	})
	return cs
}

// RandomMissing returns a randomized case of n calls of the operations of the missing-token mode,
// drawn with rng, that meets every precondition. Sites and positions come from small domains, so that
// tokens repeat and results replay tokens that are present. A parse outside the mode draws the same
// operations; the model refuses those that need the mode.
func RandomMissing(name string, rng *rand.Rand, n int, missing bool) Case {
	m := MissingModule()
	cfg := MissingConfig(missing)
	mirror := ref.New(cfg)
	type result struct {
		name string
		ref  *ref.CtxResult
	}
	var results []result
	f := m.AddFunc(name, nil, nil, missingFeatures, func(b *code.Builder) {
		marks := func() int64 { return mirror.Call(m.Op("missing.mark"), nil)[0].(int64) }
		for calls, tries := 0, 0; calls < n && tries < 50*n; tries++ {
			var o *code.Op
			var args []any
			var exprs []code.Expr
			intArg := func(v int64) { args = append(args, v); exprs = append(exprs, code.Int(v)) }
			v := fmt.Sprintf("x%d", calls)
			switch rng.IntN(11) {
			case 0:
				o = m.Op("missing.active")
			case 1:
				o = m.Op("missing.recompute")
				i := rng.Int64N(MissingRules)
				args, exprs = append(args, ref.RuleRef{Index: i}), append(exprs, code.C(RuleOp, code.Int(i)))
			case 2:
				o = m.Op("missing.mark")
				if rng.IntN(2) == 0 {
					o = m.Op("missing.newest")
				}
			case 3:
				o = m.Op("missing.reset")
				if rng.IntN(4) == 0 {
					// A stream commit, at a point that the tokens at the start of the path are before.
					o = m.Op("missing.commit")
					intArg(rng.Int64N(3))
					break
				}
				// A reset before a forgotten token ends the parse, so it is rare.
				low := mirror.MissingForgotten()
				if rng.IntN(8) == 0 {
					low = 0
				}
				intArg(low + rng.Int64N(marks()-low+1))
			case 4, 5:
				o = m.Op(MissingInsertOp)
				intArg(rng.Int64N(3))
				intArg(rng.Int64N(2))
				intArg(rng.Int64N(3))
				e := rng.Int64N(50)
				args, exprs = append(args, &ref.Err{ID: e}), append(exprs, code.C(ErrOp, code.Int(e)))
			case 6:
				// The result of a call that recovered the errors since a mark, possibly with tokens.
				rm := rng.Int64N(mirror.Entries() + 1)
				errs := mirror.Call(m.Op("rec.since"), []any{rm})[0]
				b.Let(v+"s", code.C("rec.since", code.Int(rm)))
				r := mirror.Call(m.Op(MissingResultOp), []any{errs})[0].(*ref.CtxResult)
				b.Let(v, code.C(MissingResultOp, code.L(v+"s")))
				results = append(results, result{v, r})
				calls++
				continue
			case 7, 8:
				if len(results) == 0 {
					continue
				}
				e := results[rng.IntN(len(results))]
				args, exprs = append(args, e.ref), append(exprs, code.L(e.name))
				o = m.Op("missing.replayResult")
				if rng.IntN(2) == 0 {
					o = m.Op(MissingSeedOp)
					intArg(rng.Int64N(marks() + 1))
				}
			case 9:
				if rng.IntN(2) == 0 {
					o = m.Op("rec.push")
					e := rng.Int64N(50)
					args, exprs = append(args, &ref.Err{ID: e}), append(exprs, code.C(ErrOp, code.Int(e)))
					break
				}
				o = m.Op("rec.truncate")
				intArg(rng.Int64N(mirror.Entries() + 1))
			case 10:
				// The activation that the sites of an Operators Rule's lines insert for.
				o = m.Op("missing.activation")
				if rng.IntN(2) == 0 {
					o = m.Op("missing.setActivation")
					intArg(rng.Int64N(3))
				}
			}
			if !mirror.Allows(o, args) {
				continue
			}
			mirror.Call(o, args)
			calls++
			if len(o.Results) > 0 {
				b.Let(v, code.C(o.Name, exprs...))
			} else {
				b.Do(o.Name, exprs...)
			}
		}
	})
	return Case{Module: m, Func: f, Config: cfg}
}
