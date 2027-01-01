package print

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/middleend/execlower/execdata"
	"syntaxir.dev/sxir/internal/middleend/fastsubset"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// The fast tier of Recognize (design record 092). That of ParseValue is printed by the same printer from
// the typed table, with the differences that fast_tier_typed.go states. That of Parse, whose functions keep
// the captures and the code point position in locals too, has a printer of its own functions
// (fast_tier_nodes.go) over the parts that this one prints for all three.
//
// The fast tier's functions are printed from the same lowered recognizer table as the exact tier's
// (fastTier), with another Target (fastPrinter.target). A function of the fast tier keeps the
// position in the local pos, which it takes and returns: fastK(p, pos) calls rule K and returns the
// end of its match and true, or its start and false. p is the host, the exact tier's parser that
// StartFast started, which holds the counter, the nesting count, the lookahead depth (Silent), the
// memo and the records of sites. The functions count units into p.Units as the exact tier's do, at
// the same events, so the count is exact at every check and at every host call; the memo doors
// (FastFirst, FastLookup, FastStore), the walks of sites and the bookkeeping of skipped alternatives are the
// host calls, before which the position is stored in p.Pos and after which a position that the call
// moves is read back. Expectations are left out: a parse that the fast tier does not complete bails
// out, and the exact tier parses again.
//
// The captures that predicates read are offsets in locals, and the predicates of the in-place
// fragment are printed in place over them (design record 098, stage F1; fast_tier_values.go).
//
// The growth of an eligible left-recursion leader (fastsubset.Analysis.Leaders; design record 098,
// stage F2) is a loop in the leader's call function: grown holds the end of the current result, or -1
// for the failure that the first step reads, and each step evaluates the leader's body with it
// (fastGrowth). The body passes it on to the step rules that it calls, and a left call reads it
// (leftCall). The growth has no other context, so every other call goes through the memo doors as
// outside every growth, and the leader stores its last result.
//
// A grammar whose recognizer reaches a construct outside the fast tier's subset from its start rule
// has no fast tier, and the generator says which construct (fastEntry.off): first a construct that
// the entry point's eligibility rules out (fastsubset.Analysis.Entry), then one that the printer
// does not print.

// fastLowerings are the lowerings of the fast tier's printer, each on by default. The variable is a
// test hook: each off setting is a printer that leaves the lowering out, which the parity tests
// against the exact tier must detect (TestFastTierMutants).
//   - sync off calls the host without storing the position in p.Pos first.
//   - readBack off leaves the position where it was after a host call that moves it.
//   - units off counts no unit at the call of a plain rule.
//   - poll off does not check the counter at the call of a plain rule on a cycle of calls that has a function.
//   - nesting off enters no nesting level at the call of a rule on a cycle of calls.
//   - door off calls a memoized rule as a plain one, without the memo.
//   - doorPoll off does not check the counter at the call of a memoized rule on a cycle of calls.
//   - skipPoll off does not check the counter at a skipped call of a rule on a cycle of calls.
//   - doorIndex off records the first calls of every memoized rule as those of one rule.
//   - doorSync off looks up the memo without storing the position in p.Pos first.
//   - failBegin off returns the position where a call failed instead of the position of the call.
//   - failDepth off does not leave the nesting count at the end of a call that fails.
//   - emptyUnit off counts no unit at a call of a scan rule that its first byte answers.
//   - emptyPoll off does not check the counter at such a call.
//   - emptyWide off answers such a call at a byte past ASCII too.
//   - skipFirst off records no first call of a memoized rule that a skipped alternative would call.
//   - skipMemo off leaves the memo out of such a call that is not the first at its position.
//   - storeEnd off stores the start of a call in the memo instead of the position its body ended at.
//   - silent off keeps the lookahead depth out of the host.
//   - wideRead off reads every character in place as one byte, multi-byte and invalid ones too.
//   - fold off matches a literal of a case-insensitive match without folding the input.
//
// Those of the captures and predicates (design record 098, fast_tier_values.go):
//   - restore off leaves the offsets of the captures where they were at the reset of a mark.
//   - setFlag off leaves a slot unset when a capture sets it, for the nil tests.
//   - frameReset off keeps the offsets of the frame of the iteration before in a new frame.
//   - walkCount off counts none of the elements of a walk of a run site that builds values.
//   - shorter off counts a string comparison by its longer operand.
//   - positions off takes len of a string node as the bytes of its range, not its positions.
//   - dispatchUncontrolled off tests a literal set at once under limit controls too, counting none
//     of its comparisons.
//   - dispatchLiterals off leaves the last literal of a literal set out of its dispatch.
//   - decodedText off reads the text of a capture as its bytes in the input, not as its decoded
//     text, which takes U+FFFD for each invalid byte.
//   - restoreMark off restores the slots at a reset from the first other mark of the function.
//   - scanEnd off leaves out the end of a walk of a scan site that builds a list (ScanEnd).
//   - scanThreshold off ends such a walk as a long one from 17 elements, not 16.
//   - hitCount off counts the elements of such a walk that a record completed by those it
//     matched itself, not by the record's count.
//
// Those of the growth of a leader (design record 098, stage F2):
//   - growUnit off counts no unit at a step of a growth.
//   - growPoll off does not check the counter at a step of a growth.
//   - leftUnit off counts no unit at a left call.
//   - leftPoll off does not check the counter at a left call.
//   - growBase off evaluates the calls in the leader's body other than those of step rules in the
//     first step only: a later step takes the outcome and the units of the first in their place.
//   - growEnd off gives a growth the end of the step that stopped it, where that step matched.
//   - growStore off leaves the result of a growth out of the memo.
//
// Those of the characters that are read as bytes (fast_tier_bytes.go):
//   - byteMembers off takes a negated class for one whose members are all ASCII, if it names only ASCII
//     characters.
//
// Those of the rules that are printed in their caller (fast_tier_calls.go):
//   - inlineUnit off counts no unit at the call of such a rule.
//   - inlinePoll off does not check the counter at the call of such a rule on a cycle of calls.
//   - inlineMemo off prints a memoized rule in its caller too, without the memo.
//
// Those of the stretches of scan loops (fast_tier_stretch.go):
//   - stretchPoll off takes a run past the count at which a check has something to do.
//   - stretchSpan off takes a run past the hot span of a scan site.
//   - stretchWide off takes the bytes of characters past ASCII into a run.
//   - stretchLate off takes a run at the end of an iteration whose unit made a check due.
//   - stretchAll off takes a character past ASCII without a test where not all of them are members.
//   - stretchSite off does so in the loop of a scan site too, without the look at the site's records.
//   - stretchEnd off ends a loop where a run ends, although a character past ASCII may be a member.
var fastLowerings = map[string]bool{
	"sync": true, "readBack": true, "units": true, "poll": true, "nesting": true, "door": true,
	"doorPoll": true, "doorIndex": true, "doorSync": true, "skipPoll": true, "skipFirst": true, "skipMemo": true,
	"failBegin": true, "failDepth": true, "emptyUnit": true, "emptyPoll": true, "emptyWide": true,
	"storeEnd": true, "silent": true, "wideRead": true, "fold": true,
	"restore": true, "setFlag": true, "frameReset": true, "walkCount": true, "shorter": true, "positions": true,
	"dispatchUncontrolled": true, "dispatchLiterals": true, "decodedText": true,
	"byteMembers": true, "inlineUnit": true, "inlinePoll": true, "inlineMemo": true,
	"stretchPoll": true, "stretchSpan": true, "stretchWide": true, "stretchLate": true, "stretchAll": true,
	"stretchSite": true, "stretchEnd": true,
	"restoreMark": true, "scanEnd": true, "scanThreshold": true, "hitCount": true,
	"growUnit": true, "growPoll": true, "leftUnit": true, "leftPoll": true, "growBase": true,
	"growEnd": true, "growStore": true,
}

// fastTypedLowerings are the lowerings that only the typed fast tier's printer makes (fast_tier_typed.go), a
// test hook as fastLowerings is, for TestTypedFastTierMutants.
//   - valueEnd off ends the values at the position of the host, not at that of the function.
//   - storeBegin off stores the position that a body without captures left where it fails, not that of the call.
//   - captureSync and scopeSync off make the value of a shape without the position stored in the host
//     (fastShapeSyncs).
var fastTypedLowerings = map[string]bool{
	"valueEnd": true, "storeBegin": true, "captureSync": true, "scopeSync": true,
}

// fastFn is the lowered function of a rule's body copied and rewritten for the fast tier
// (fastValues, fastRewrite), with the calls of matchLit that fail where hasLit failed before them
// (markFailing) and the predicates printed in place.
type fastFn struct {
	// leader reports an eligible left-recursion leader, and step a step rule of one.
	leader, step bool

	l       *execdata.Lowered
	failing map[*code.Call]bool
	preds   map[*code.Call]*fastPred
	lens    map[fastSlot]fastsubset.LenKind
	// bytes are the reads and tests of characters that compare a byte (byteReads).
	bytes map[*code.Call]bool
	// stretches are the statements that stand for the stretch of a scan loop (Generator.stretches).
	stretches map[*code.Call]scanStretch
	// inlined are the calls whose rules are printed in place of the call (inlineCalls).
	inlined map[*code.Call]*fastFn
	// flat is the flat form of a rule of the typed table, whose function returns its value too, and nil for a
	// rule of the recognizer's (fast_tier_typed.go).
	flat *flatRule
}

// fastEntry is an entry point that the printer gives a fast tier where it can: start is its start rule in
// the program of the table that it runs, nil if the program has none. Once the table is printed, run is
// the function of the fast tier that runs the start rule, or empty, and off then says why the entry point
// has no fast tier: the first construct outside the fast tier's subset that its start rule reaches.
type fastEntry struct {
	start    *common.Rule
	run, off string
}

// note returns the comment that says why the entry point named name has no fast tier, or "" if the printer was not
// asked for one (e is nil).
func (e *fastEntry) note(name string) string {
	if e == nil {
		return ""
	}
	return fmt.Sprintf("//\n// %s has no fast tier: %s is outside its subset.\n", name, e.off)
}

// fastRuleFunc names the function of the fast tier that calls rule id of the table being printed, and
// fastBodyFunc the one of the body of a leader.
func (g *Generator) fastRuleFunc(id int) string {
	if g.typed() {
		return fastTypedFuncs + strconv.Itoa(id)
	}
	return fastRuleFuncs + strconv.Itoa(id)
}
func (g *Generator) fastBodyFunc(id int) string { return fastBodyFuncs + strconv.Itoa(id) }

// fastGrown is the parameter of the body of an eligible leader, and of the functions of its step rules,
// that holds the end of the current result of the growth in progress, or -1 while it is a failure.
const fastGrown = "grown"

// fastHostMoves are the host calls of the fast tier after which the position is read back: those
// that move it (a reuse of a run or a scan).
var fastHostMoves = map[string]bool{prim.OpSkipHit: true, prim.OpScanReach: true}

// fastHostValues are the operations of the walks of run sites that build values, which the fast
// tier makes with one nil element for each iteration (fast_tier_values.go).
var fastHostValues = map[string]bool{prim.OpSkipValue: true, prim.OpSkipKids: true}

// fastHostCalls are the operations that the fast tier makes as host calls, with the position stored
// in p.Pos before them.
var fastHostCalls = map[string]bool{
	prim.OpSkipHit: true, prim.OpScanReach: true, prim.OpSkipVisit: true, prim.OpSkipEnd: true,
	prim.OpSkipBegin: true, prim.OpRunHot: true, prim.OpRunBegin: true, prim.OpRunWalked: true,
	prim.OpScanEnd: true, prim.OpSkippedCalls: true, prim.OpSkipUnits: true,
}

// fastOps are the operations of the fast tier's subset; a function that calls another one is outside.
var fastOps = map[string]bool{
	prim.OpStep: true, prim.OpSilent: true, prim.OpPeek: true, prim.OpAdvance: true, prim.OpAdvanceLit: true,
	prim.OpExpect: true, prim.OpReset: true, prim.OpMarkState: true, prim.OpMarkPos: true,
	prim.OpHasLit: true, prim.OpMatchLit: true, prim.OpInClass: true, prim.OpGuardFails: true,
	prim.OpGuardLitFails: true, prim.OpAtEnd: true, prim.OpCallRule: true, prim.OpPred: true,
	prim.OpSkipValue: true, prim.OpSkipKids: true,
	// The host reads the whole input in place and tracks nothing, as the exact tier's parser does
	// (StartFast), so a literal missed in place reads the host's flag as the exact tier does.
	prim.OpUntrackedInPlace: true,
}

// fastValueReads are the operations of the tiers that build values, other than fastHostCalls, that read the
// position of the host.
var fastValueReads = opSet(prim.OpSkipKids, prim.OpScanKids, prim.OpShapeSingle, prim.OpShapeCapture, prim.OpScopeValue, prim.OpPred)

// fastDiagnostics are the operations of expectations, which count no unit and have no effect on the match.
var fastDiagnostics = opSet(prim.OpExpect, prim.OpIsolate, prim.OpUnisolate, prim.OpMergeExpected, prim.OpMergeRenamed)

// fastConstructs names the construct of the grammar that the operations outside the subsets of the fast tiers come
// from, where neither fastsubset.Analysis.Entry nor the checks of the printers name it first. An operation that is not
// here keeps its own name (outsideOp).
var fastConstructs = map[string]string{
	// Every rule of a table with a #recover or a #missing marks the recovered errors, also one that reaches neither.
	prim.OpRecLen:   "the mark of the errors that #recover or #missing records",
	prim.OpAtAnchor: "a line anchor",
}

// outsideOp returns the reason why a function that calls the operation op, which is outside a fast tier's subset,
// has no fast tier: the construct of the grammar that op comes from (fastConstructs), or the operation.
func outsideOp(op string) string {
	if construct := fastConstructs[op]; construct != "" {
		return construct
	}
	return "the operation " + strings.TrimPrefix(op, "runtime.")
}

// opSet returns the set of the operations ops.
func opSet(ops ...string) map[string]bool {
	set := map[string]bool{}
	for _, op := range ops {
		set[op] = true
	}
	return set
}

// joinOps returns the set of the operations of the sets.
func joinOps(sets ...map[string]bool) map[string]bool {
	all := map[string]bool{}
	for _, set := range sets {
		maps.Copy(all, set)
	}
	return all
}

// withoutOps returns the operations of the set that none of the sets less holds.
func withoutOps(set map[string]bool, less ...map[string]bool) map[string]bool {
	out := joinOps(less...)
	rest := map[string]bool{}
	for op := range set {
		if !out[op] {
			rest[op] = true
		}
	}
	return rest
}

func init() {
	for op := range fastHostCalls {
		fastOps[op] = true
	}
}

// fastPrinter prints the functions of the fast tier of a recognizer table.
type fastPrinter struct {
	g *Generator
	// exact prints the forms that the fast tier shares with the exact tier.
	exact *primPrinter
	// failing are the calls of matchLit that only run where hasLit of the same literal failed, and
	// that fail with it: a literal that is compared in place as its bytes (no folding, no U+FFFD,
	// which also matches an invalid byte).
	failing map[*code.Call]bool
	preds   map[*code.Call]*fastPred
	// lens holds how len of each slot that the predicates read is computed.
	lens map[fastSlot]fastsubset.LenKind
	// leader reports the function of an eligible leader, and steps holds the step rules of the eligible
	// leaders of the module, by ID.
	leader bool
	steps  map[int]int
	// scans holds the class of each scan rule, by ID, whose calls are answered at the first byte
	// (fast_tier_scans.go).
	scans map[int]prim.ClassID
	// bytes are the reads and tests of characters that the printer answers with a byte
	// (fast_tier_bytes.go).
	bytes map[*code.Call]bool
	// stretches are the statements that stand for the stretch of a scan loop (fast_tier_stretch.go).
	stretches map[*code.Call]scanStretch
	// inlined are the calls whose rules are printed in place of the call (fast_tier_calls.go), and texts the
	// statements printed for them.
	inlined map[*code.Call]*fastFn
	texts   []string
	tmp     int
	// flat is the flat form of the rule if its table is the typed one, and else nil (fastFn.flat).
	flat *flatRule
}

// fastTier prints the fast tier of the entry point e, which runs the table being printed, whose rules
// g.rules has printed (flats holds the flat ones), and records its outcome in e. It runs inside rules, with
// the table's plan.
func (g *Generator) fastTier(e *fastEntry, flats map[*common.Rule]*flatRule) {
	start := e.start
	if start == nil {
		e.off = "no start rule"
		return
	}
	m := g.Core()
	if len(m.Calls) != len(m.Rules) || start.ID >= len(m.Rules) {
		e.off = "a table without its call graph"
		return
	}
	sub := fastsubset.Analyze(m)
	for _, b := range sub.Entry(start.ID).Blockers {
		if b.Construct == fastsubset.Predicate && g.typed() {
			continue // evaluated as the exact tier evaluates it (fast_tier_typed.go)
		}
		e.off = b.String()
		return
	}
	funcs := map[int]*fastFn{}
	why := g.eachFastRule(start.ID, func(r *common.Rule) ([]int, string) {
		var fn *fastFn
		var why string
		if g.typed() {
			fn, why = g.fastTypedFunc(r, flats[r])
		} else {
			fn, why = g.fastFunc(r, sub)
		}
		if why != "" {
			return nil, why
		}
		funcs[r.ID] = fn
		return g.callsOf(fn.l.Func), ""
	})
	if why != "" {
		e.off = why
		return
	}
	scans := map[int]prim.ClassID{}
	for id, fn := range funcs {
		if class, ok := scanRule(g.RuleOf(id), fn); ok && leavesOutASCII(grammarClass(g.Tables().Class(class))) {
			scans[id] = class
		}
	}
	known := g.singleOutcomes(funcs)
	for _, fn := range funcs {
		fn.stretches = g.stretches(fn.l.Func)
		fn.bytes = g.byteReads(fn.l.Func)
	}
	// A rule that only code which no path reaches calls has no function.
	order := []int{}
	g.eachFastRule(start.ID, func(r *common.Rule) ([]int, string) {
		order = append(order, r.ID)
		return g.callsOf(funcs[r.ID].l.Func), ""
	})
	sort.Ints(order)
	inside := g.inlineCalls(start.ID, order, funcs, scans, known)
	if !fastLowerings["growBase"] {
		g.Methods.WriteString(fastFirstCall)
	}
	for _, id := range order {
		if inside[id] {
			continue
		}
		r := g.RuleOf(id)
		g.Cur = r
		g.fastRule(r, funcs[id], sub, scans)
	}
	e.run = g.fastRuleFunc(start.ID)
	if g.typed() {
		e.run = g.fastTypedStart(start, flats[start])
	}
}

// eachFastRule calls fn once for the rule start and for each rule whose ID fn returns, which are those that the
// function of its rule calls, until fn returns a reason why its rule is outside the fast tier's subset. It returns
// that reason with the name of the rule, or the #recover of a rule that start reaches, if the table has one
// (recovery), and "" if fn returned none.
func (g *Generator) eachFastRule(start int, fn func(r *common.Rule) ([]int, string)) string {
	work := []int{start}
	seen := map[int]bool{start: true}
	for len(work) > 0 {
		r := g.RuleOf(work[0])
		work = work[1:]
		calls, why := fn(r)
		if why != "" {
			if by := g.recovery(start); by != nil {
				return fmt.Sprintf("#recover in rule %s", by.Name)
			}
			return fmt.Sprintf("rule %s: %s", r.Name, why)
		}
		for _, k := range calls {
			if !seen[k] {
				seen[k] = true
				work = append(work, k)
			}
		}
	}
	return ""
}

// recovery returns the first rule that the rule start reaches in the table being printed, itself included, with a
// function that recovers from a syntax error, or nil if there is none. No fast tier recovers, so a #recover that the
// lowering keeps is outside every subset, and it is the construct to name for an entry point without a fast tier: what
// it lowers to differs between the tables, and the rules that do not hold it are lowered differently for it too. The
// lowering drops the recovery of an expression that cannot fail, which is outside no subset.
func (g *Generator) recovery(start int) *common.Rule {
	funcs := map[int][]*code.Func{}
	for _, s := range g.plan.Funcs {
		if l, ok := execdata.Func(g.table, s.Key); ok {
			funcs[s.Key.Rule] = append(funcs[s.Key.Rule], l.Func)
		}
	}
	work := []int{start}
	seen := map[int]bool{start: true}
	for len(work) > 0 {
		id := work[0]
		work = work[1:]
		for _, f := range funcs[id] {
			if callsOp(f, prim.OpMakeError) {
				return g.RuleOf(id)
			}
			for _, k := range g.callsOf(f) {
				if !seen[k] {
					seen[k] = true
					work = append(work, k)
				}
			}
		}
	}
	return nil
}

// callsOp reports whether the lowered function f calls the operation op.
func callsOp(f *code.Func, op string) bool {
	found := false
	code.Walk(f.Body, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == op {
			found = true
		}
	})
	return found
}

// callsOf returns the IDs of the rules that the lowered function f calls, in the order of its calls.
func (g *Generator) callsOf(f *code.Func) []int {
	var calls []int
	code.Walk(f.Body, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && c.Callee == prim.OpCallRule {
			calls = append(calls, g.RuleOf(c.Imm.(prim.RuleCall).Rule).ID)
		}
	})
	return calls
}

// fastFunc returns the lowered function of the body of rule r, copied and rewritten for the fast
// tier's printer (fastValues, fastRewrite), or the reason why the rule is outside the fast tier's
// subset.
func (g *Generator) fastFunc(r *common.Rule, sub *fastsubset.Analysis) (*fastFn, string) {
	if _, ok := r.Def.Expr.(*ast.OperatorsRule); ok {
		return nil, "an Operators Rule"
	}
	shape, leader := sub.Leaders[r.ID]
	if r.Leader && !leader {
		return nil, "left recursion"
	}
	// grows is the leader whose growing result the left calls of the function read, and lefts the
	// number of its step alternatives that the function holds the left call of.
	grows, lefts := r.ID, shape.Inline
	leads, step := sub.Steps[r.ID]
	if step {
		grows, lefts = leads, 1
	}
	spec, ok := g.plan.Func(plandata.Key{Use: plandata.RuleBody, Rule: r.ID})
	if !ok || spec.Form != lowerdata.Flat && spec.Form != lowerdata.Frame {
		return nil, "a body with outlined parts"
	}
	c := &fastFn{l: g.planned(spec.Key).Clone(), leader: leader, step: step}
	preds, lens, why := g.fastValues(c.l.Func, sub)
	if why != "" {
		return nil, why
	}
	c.preds, c.lens = preds, lens
	l := c.l
	a := prim.AttrsOf(l.Func)
	code.Walk(l.Func.Body, nil, func(e code.Expr) {
		c, ok := e.(*code.Call)
		if !ok || why != "" {
			return
		}
		if !fastOps[c.Callee] {
			why = outsideOp(c.Callee)
			return
		}
		switch c.Callee {
		case prim.OpCallRule:
			x := c.Imm.(prim.RuleCall)
			switch {
			case x.Level != 0:
				why = "a call at a binding level"
			case x.Growing && (leader || step) && g.RuleOf(x.Rule).ID == grows:
				lefts--
			case x.Growing || x.Left:
				why = "a left call outside the growth of an eligible leader"
			}
		case prim.OpAtEnd:
			if k := c.Imm.(prim.Anchor); k != prim.EndInput && k != prim.BeginInput {
				why = "a line anchor"
			}
		}
	})
	if why == "" && lefts > 0 {
		// A left call that the lowering does not name would grow the leader again at its position.
		why = "a left call that the lowering does not name"
	}
	if why != "" {
		return nil, why
	}
	if a.Ctx != "" && readsLocal(l.Func.Body, a.Ctx) {
		return nil, "an action"
	}
	c.failing = markFailing(c.l.Func.Body)
	if why := fastRewrite(c.l.Func, c.failing); why != "" {
		return nil, why
	}
	return c, ""
}

// fastRewrite rewrites the copy f of a lowered function for the fast tier's printer: the calls of
// rules and literals assign the position (their results are the end and the outcome), and a host
// call in the condition of an If is made by a Let before it, so that the position is stored before
// it and read back after. A left call that reads a growing result, which the printer answers with
// statements (fastPrinter.leftCall), is a statement of its own before an If that tests its outcome.
func fastRewrite(f *code.Func, failing map[*code.Call]bool) string {
	var why string
	n := 0
	lefts := 0 // the left calls that are statements of their own
	var block func(b *code.Block)
	block = func(b *code.Block) {
		if b == nil {
			return
		}
		var out []code.Stmt
		for _, st := range b.Stmts {
			switch s := st.(type) {
			case *code.Block:
				block(s)
			case *code.Loop:
				block(s.Body)
				if hostIn(s.Cond) || s.Init != nil && hostSet(s.Init) || s.Post != nil && hostSet(s.Post) {
					why = "a host call in a loop header"
				}
			case *code.If:
				if s.Init != nil {
					posResult(s.Init, failing)
					if growingSet(s.Init) {
						lefts++
						out = append(out, s.Init)
						s.Init = nil
					}
				}
				c, _ := s.Cond.(*code.Call)
				neg := false
				if u, ok := s.Cond.(*code.Unary); ok && u.Op == "!" {
					c, _ = u.X.(*code.Call)
					neg = true
				}
				if c != nil && fastHostCalls[c.Callee] {
					n++
					name := "h" + strconv.Itoa(n)
					out = append(out, &code.Let{Names: []string{name}, Value: c})
					var cond code.Expr = &code.Local{Name: name}
					if neg {
						cond = &code.Unary{Op: "!", X: cond}
					}
					s.Cond = cond
				} else if hostIn(s.Cond) {
					why = "a host call inside a condition"
				}
				block(s.Then)
				block(s.Else)
			case *code.Set:
				posResult(s, failing)
				if growingSet(s) {
					lefts++
				}
			case *code.Return:
				// A framed function returns its outcome; the fast tier returns its end with it.
				if len(s.Values) == 2 {
					s.Values[0] = &code.Reg{Name: prim.Pos}
				}
			case *code.Let:
				if c, ok := s.Value.(*code.Call); ok && (c.Callee == prim.OpCallRule || c.Callee == prim.OpMatchLit) {
					why = "a call whose value is kept"
				}
			}
			out = append(out, st)
		}
		b.Stmts = out
	}
	block(f.Body)
	code.Walk(f.Body, nil, func(e code.Expr) {
		if growingCall(e) {
			lefts--
		}
	})
	if why == "" && lefts != 0 {
		why = "a left call inside an expression"
	}
	return why
}

// growingCall reports whether e is a left call that reads a growing result (prim.RuleCall.Growing).
func growingCall(e code.Expr) bool {
	c, ok := e.(*code.Call)
	return ok && c.Callee == prim.OpCallRule && c.Imm.(prim.RuleCall).Growing
}

// growingSet reports whether s assigns the results of a left call that reads a growing result.
func growingSet(s *code.Set) bool {
	return len(s.Values) == 1 && len(s.Dst) == 2 && growingCall(s.Values[0])
}

// posResult makes a Set of the result of a rule call or a literal match assign the position with
// its first result, which the fast tier's form of the call returns.
func posResult(s *code.Set, failing map[*code.Call]bool) {
	if len(s.Values) != 1 || len(s.Dst) != 2 {
		return
	}
	if c, ok := s.Values[0].(*code.Call); ok && (c.Callee == prim.OpCallRule || c.Callee == prim.OpMatchLit) && !failing[c] {
		s.Dst[0] = code.Place{Name: prim.Pos, Reg: true}
	}
}

// hostIn reports whether x calls a host operation of the fast tier.
func hostIn(x code.Expr) bool {
	if x == nil {
		return false
	}
	found := false
	code.Walk(&code.Block{Stmts: []code.Stmt{&code.Assert{Cond: x}}}, nil, func(e code.Expr) {
		if c, ok := e.(*code.Call); ok && fastHostCalls[c.Callee] {
			found = true
		}
	})
	return found
}

func hostSet(s *code.Set) bool {
	for _, v := range s.Values {
		if hostIn(v) {
			return true
		}
	}
	return false
}

// readsLocal reports whether the statements of b read the local name.
func readsLocal(b *code.Block, name string) bool {
	found := false
	code.Walk(b, nil, func(e code.Expr) {
		if l, ok := e.(*code.Local); ok && l.Name == name {
			found = true
		}
	})
	return found
}

// fastRule prints the fast tier's function of rule r from the rewritten lowered function l, fastK: the
// events of the call (one unit, checked on a cycle of calls, for a plain rule; the memo door otherwise,
// fastDoor), the entry against the nesting limit for a rule on a cycle, the body, and at each exit of
// the body the end of the call (fastExits). The functions of a step rule also take the end of the
// leader's current result (fastGrown). The body of an eligible leader is a function of its own,
// fastBodyK, which takes that end too, since the call of a leader evaluates it repeatedly (fastGrowth).
func (g *Generator) fastRule(r *common.Rule, fn *fastFn, sub *fastsubset.Analysis, scans map[int]prim.ClassID) {
	fp := g.fastPrinter(fn, sub.Steps, scans)
	row := fmt.Sprintf("%s[%d]", g.tableVar(), r.ID)
	// A step rule is neither memoized nor a leader, so its call has the events of a plain rule's, also
	// where the rule has captures.
	memo := memoizes(r) && !fn.leader && !fn.step && fastLowerings["door"]
	x := g.fastExits(r, fn)
	x.body = fn.leader
	if memo {
		x.store, x.row = freshLocal(fn.l.Func, "store"), row
	}
	text := fp.function(fn, x, nil)
	m := &g.Methods
	params := ""
	if fn.leader || fn.step {
		params = ", " + fastGrown + " int"
	}
	if fn.leader {
		if !fastLowerings["growBase"] {
			params += ", first *fastFirst"
		}
		fmt.Fprintf(m, "// %s, the body of the fast tier (design record 092).\nfunc %s(p *Parser, pos int%s) (int, bool) {\n", r.Name, g.fastBodyFunc(r.ID), params)
	} else {
		host, results := "*Parser", "int, bool"
		if fn.flat != nil {
			host, results = "*TParser", g.resultType(fn.flat)+", int, bool"
		}
		fmt.Fprintf(m, "// %s, called in the fast tier (design record 092).\nfunc %s(p %s, pos int%s) (%s) {\n", r.Name, g.fastRuleFunc(r.ID), host, params, results)
		if memo {
			m.WriteString(g.fastDoor(r, x.store, fmt.Sprintf(x.lookup, row)))
		} else {
			m.WriteString(g.fastUnit(r, "units", "poll"))
		}
		if fastLowerings["nesting"] {
			m.WriteString(enterRec(r))
		}
	}
	m.WriteString(text)
	m.WriteString("}\n\n")
	if fn.leader {
		g.fastGrowth(r, fn, row)
	}
}

// fastPrinter returns the printer of the function fn.
func (g *Generator) fastPrinter(fn *fastFn, steps map[int]int, scans map[int]prim.ClassID) *fastPrinter {
	fp := &fastPrinter{g: g, exact: newPrimPrinter(g, false, fn.l), failing: fn.failing, preds: fn.preds, lens: fn.lens,
		leader: fn.leader, steps: steps, scans: scans, bytes: fn.bytes, stretches: fn.stretches, inlined: fn.inlined, flat: fn.flat}
	if fn.flat != nil && fastTypedLowerings["valueEnd"] {
		fp.exact.at = "pos"
	}
	return fp
}

// fastExits returns the exits of the function fn of the rule r.
func (g *Generator) fastExits(r *common.Rule, fn *fastFn) *fastExits {
	x := &fastExits{r: r, begin: freshLocal(fn.l.Func, "begin"),
		lookup: fastAnswer("p.FastLookup(%s)", "return p.Pos, true", "return pos, false")}
	if d := fn.flat; d != nil {
		x.value, x.zero, x.form = prim.AttrsOf(fn.l.Func).Result, d.failed(), g.memoForm(d)
		x.lookup = fastAnswer("v, outcome := p.FastLookup(%s); outcome", "return "+x.form.hit+", p.Pos, true", "return "+x.zero+", pos, false")
		// The exact tier's body of a rule without captures restores the position where it fails, before the call
		// stores it.
		x.restores = len(r.Scope.Names) == 0 && fastTypedLowerings["storeBegin"]
	}
	return x
}

// fastAnswer returns the statements of a memo door that return what the memo answers: outcome is the header of the
// switch on the outcome of the lookup, and matched and failed are the statements for a match and for a failure.
func fastAnswer(outcome, matched, failed string) string {
	return "switch " + outcome + " {\ncase FastMatched:\n" + matched + "\ncase FastFailed:\n" + failed + "\n}\n"
}

// function returns the statements of the function fn of a rule after the events that its call makes at the
// start: its locals, its body, and the exits x at each end of the body. label is nil for a function of its own;
// for a body that is printed in its caller, it returns the labels of the caller's function (inlineCall).
func (fp *fastPrinter) function(fn *fastFn, x *fastExits, label func(string) string) string {
	g, l := fp.g, fn.l
	a := prim.AttrsOf(l.Func)
	t := fp.target()
	if fn.flat != nil {
		t = fp.typedTarget()
	}
	if label == nil {
		t.Return = x.returns
	} else {
		x.fail = label("fail")
		t.Return = x.inlineReturns
	}
	res := bodyIn(l.Module, l.Func, t, l.Vars, label)
	end := ""
	if res.End {
		end = x.exit(true)
	}
	if res.Exited {
		end += res.Label + ":\n"
	}
	if x.failed {
		end += x.fail + ":\n"
	}
	if x.fails = res.Exited || x.failed; x.fails {
		end += x.exit(false)
	} else if x.inline && res.End {
		// The end of the body is the end of the statements, so the success needs no jump.
		end = strings.TrimSuffix(end, "goto "+x.done+"\n")
		x.jumps--
	}
	st := res.Stores
	m := &strings.Builder{}
	if x.begins {
		fmt.Fprintf(m, "\t%s := pos\n", x.begin)
	}
	var vs []dvar
	dead, quiet := map[string]bool{}, map[string]bool{}
	var unread []string
	// The statements of a rule that is printed in this one have locals of their own.
	own := res.Text
	for _, s := range fp.texts {
		own = strings.Replace(own, s, "", 1)
	}
	named := map[string]bool{}
	for _, id := range freeIdents(own) {
		named[id] = true
	}
	// The entry variables of a flat function, which its caller declares: its start and its value.
	entry := func(name, typ string) {
		if name != "" && named[name] {
			vs = append(vs, dvar{name, typ})
			if !st.Read[name] {
				quiet[name] = true
			}
		}
	}
	entry(a.Start, "int")
	if d := fn.flat; d != nil {
		fp.exact.execVars(l, &BodyResult{Text: own, Stores: st})
		if res.End {
			vs = append(vs, dvar{a.Result, g.resultType(d)}) // the exit returns it
		} else {
			entry(a.Result, g.resultType(d))
		}
		entry(a.Ctx, "*TActCtx")
	} else {
		entry(a.Result, "*StoredNode")
	}
	for _, v := range prim.VarsOf(l.Func) {
		var typ string
		if fn.flat != nil {
			typ = fp.exact.varType(l.Module, v.Type)
		} else if t := prim.TypeOf(v.Type); t == prim.TypeMark {
			typ = "int" // a mark of the fast tier is its position
		} else {
			typ, _ = untypedGoType(t)
		}
		vs = append(vs, dvar{v.Name, typ})
		switch {
		case st.Dead[v.Name]:
			dead[v.Name] = true
		case !st.Named[v.Name]:
			unread = append(unread, v.Name)
		case !st.Read[v.Name]:
			quiet[v.Name] = true
		}
	}
	if label == nil && slices.Contains(freeIdents(res.Text), "src") {
		m.WriteString("\tsrc := p.Src\n")
	}
	m.WriteString(varLinesExcept(vs, dead, quiet))
	if len(unread) > 0 {
		fmt.Fprintf(m, "%s_ = %s\n", strings.Repeat("_, ", len(unread)-1), strings.Join(unread, ", "))
	}
	if a.Start != "" && named[a.Start] {
		fmt.Fprintf(m, "\t%s = pos\n", a.Start)
	}
	m.WriteString(res.Text)
	m.WriteString(end)
	return m.String()
}

// fastExits prints the exits of the function of a rule: the end of the call for each outcome, at the
// place where the body reaches it.
type fastExits struct {
	r *common.Rule
	// body reports that the function is the body of a leader, whose caller makes the end of the call.
	body bool
	// begin is the local that holds the position of the call, and begins reports that an exit reads it.
	begin  string
	begins bool
	// store is the local that says whether the call stores its result in the memo, and row the rule's
	// row; empty for a call without a memo door.
	store, row string
	// inline reports the exits of a body that is printed in its caller, where the end of a success is the
	// jump to the label done and that of a failure the end of the statements. fail is the label of the failure
	// that a Return of the body jumps to; failed says that one does, fails that the body can fail, and jumps counts
	// the jumps to done.
	inline        bool
	done, fail    string
	failed, fails bool
	jumps         int
	// lookup is the lookup of the memo door of the call (fastDoor), with the row of the rule left open.
	lookup string
	// Of a function that returns a value too: value is the local that holds it, zero what a failure returns, form
	// how the memo holds it, and into the local of the caller that takes it, for a body that is printed in its
	// caller. restores reports that a failure stores the position of the call. value is empty for a recognizer.
	value, zero, into string
	form              memoForm
	restores          bool
}

// exit returns the statements that end the call with the outcome ok: they leave the nesting count that
// the call entered, store the result with the position where the body ended, as the exact tier's call
// stores it (the end of a match, and for a failure the position that the body left, which its own
// restores set as the exact tier's do), and return the end of a match or the position of the call.
func (x *fastExits) exit(ok bool) string {
	if x.body {
		return fmt.Sprintf("return pos, %t\n", ok)
	}
	s, pos := "", "pos"
	if fastLowerings["nesting"] && (ok || fastLowerings["failDepth"]) {
		s = leaveRec(x.r)
	}
	if x.store != "" {
		end, cell, stored := "pos", "", ""
		if x.value != "" {
			stored = ", nil"
			if ok {
				cell, stored = x.form.cell, ", "+x.form.stored
			}
		}
		if !fastLowerings["storeEnd"] || !ok && x.restores {
			end = x.begin
		}
		s += fmt.Sprintf("if %s {\n%sp.Pos = %s\np.FastStore(%s, %s%s, %t)\n}\n", x.store, cell, end, x.row, x.begin, stored, ok)
		x.begins = true
	}
	if !ok && fastLowerings["failBegin"] {
		pos = x.begin
		x.begins = true
	}
	switch {
	case x.inline && ok:
		x.jumps++
		if x.value != "" {
			s += x.into + " = " + x.value + "\n"
		}
		return s + "goto " + x.done + "\n"
	case x.inline:
		return s + fmt.Sprintf("pos = %s\n", pos)
	case x.value != "" && ok:
		return s + fmt.Sprintf("return %s, %s, true\n", x.value, pos)
	case x.value != "":
		return s + fmt.Sprintf("return %s, %s, false\n", x.zero, pos)
	}
	return s + fmt.Sprintf("return %s, %t\n", pos, ok)
}

// inlineReturns is returns for a body that is printed in its caller.
func (x *fastExits) inlineReturns(vals []string) string {
	fail := "goto " + x.fail + "\n"
	switch vals[1] {
	case "true":
		return x.exit(true)
	case "false":
		x.failed = true
		return fail
	}
	x.failed = true
	return "if " + vals[1] + " {\n" + x.exit(true) + "}\n" + fail
}

// returns returns the statements of a Return of a framed body, whose values are the position and the
// outcome.
func (x *fastExits) returns(vals []string) string {
	switch {
	case x.body:
		return "return " + strings.Join(vals, ", ") + "\n"
	case vals[1] == "true" || vals[1] == "false":
		return x.exit(vals[1] == "true")
	}
	return "if " + vals[1] + " {\n" + x.exit(true) + "}\n" + x.exit(false)
}

// freshLocal returns name, or name with the first number that makes it the name of no local of f.
func freshLocal(f *code.Func, name string) string {
	taken := func(n string) bool {
		return slices.ContainsFunc(f.Locals, func(l code.Param) bool { return l.Name == n })
	}
	fresh := name
	for i := 1; taken(fresh); i++ {
		fresh = name + strconv.Itoa(i)
	}
	return fresh
}

// memoizes reports whether a parse from scratch memoizes the calls of r. A transient rule is memoized
// only by a Document, so its call has the events of a plain rule's.
func memoizes(r *common.Rule) bool { return r.Leader || r.Memo && !r.Transient }

// skipMemoizes reports whether a skipped call of r has the effects of the memo: r's row in the table
// has the flag that the library's skipCalls reads.
func skipMemoizes(r *common.Rule) bool { return r.Memo && !r.Transient }

// fastDoor returns the statements of the memo door of a call of the memoized rule r. They make the events of the exact tier's call (compose.Core, call) that r's flags
// select, which are all known here: the unit of the call, checked if r is on a cycle of calls; no unit
// for the key, since the subset has no rule that reads a variable (fastsubset.Variable); the record of
// the first call, if r has an index among the rules whose memoization the parse defers, which a host
// always does (StartFast); and the lookup, if the memoization is not deferred. The lookup is the only
// part that reads the host's position: its statements are lookup, which return a result that the memo
// holds (fastAnswer). If store is not empty, it names the local that says whether the call stores its
// result: not where its memoization is deferred. A leader's growth stores its result always, since no
// leader's memoization is deferred.
func (g *Generator) fastDoor(r *common.Rule, store, lookup string) string {
	var b strings.Builder
	b.WriteString(g.fastUnit(r, "units", "doorPoll"))
	deferred := r.Seen >= 0
	if deferred && store == "" {
		panic("a deferred rule whose result is always stored: " + r.Name)
	}
	if store != "" {
		fmt.Fprintf(&b, "%s := %t\n", store, !deferred)
	}
	if deferred {
		fmt.Fprintf(&b, "if !%s {\n", g.fastFirst(r))
	}
	if fastLowerings["doorSync"] {
		b.WriteString("p.Pos = pos\n")
	}
	b.WriteString(lookup)
	if deferred {
		fmt.Fprintf(&b, "%s = true\n}\n", store)
	}
	return b.String()
}

// fastFirst returns the call that records a call of r, whose memoization the parse defers, and reports
// whether it is deferred for this call.
func (g *Generator) fastFirst(r *common.Rule) string {
	seen := r.Seen
	if !fastLowerings["doorIndex"] {
		seen = 0
	}
	return fmt.Sprintf("p.FastFirst(pos, %d)", seen)
}

// fastSkipped returns the statements of the effects of the calls that an alternative which a guard skips
// would make (primPrinter.skippedCalls), where one of the rules is memoized: each rule calls the next
// before its first terminal, and the last fails at it. They are those of the first call; a function of its
// own makes those of the calls inside it (fastSkipFunc).
func (fp *fastPrinter) fastSkipped(x prim.SkippedCalls) string {
	return strings.TrimSuffix(fp.g.fastSkipCall(x.Rules), "\n") // the statement ends the line
}

// fastSkipCall returns the statements of the effects of a skipped call of the first of rules, in which the
// others are called. They are the events of fastDoor: the unit; for a memoized rule the record of the first
// call, if the parse defers its memoization, and where it is not deferred the lookup and the store, which
// the library makes around the calls inside (FastSkip).
func (g *Generator) fastSkipCall(rules []int) string {
	r := g.RuleOf(rules[0])
	s := g.fastUnit(r, "units", "skipPoll")
	inner, arg := "", "nil"
	if len(rules) > 1 {
		arg = g.fastSkipFunc(rules[1:])
		inner = arg + "(p, pos)\n"
	}
	if !skipMemoizes(r) {
		return s + inner
	}
	skip := fmt.Sprintf("p.FastSkip(%s[%d], pos, %s)\n", g.tableVar(), r.ID, arg)
	if !fastLowerings["skipMemo"] {
		skip = ""
	}
	switch {
	case r.Seen < 0:
		return s + skip
	case !fastLowerings["skipFirst"]:
		return s + inner
	case inner == "":
		return s + fmt.Sprintf("if !%s {\n%s}\n", g.fastFirst(r), skip)
	}
	return s + fmt.Sprintf("if %s {\n%s} else {\n%s}\n", g.fastFirst(r), inner, skip)
}

// fastSkipFunc returns the name of the function that makes the effects of the skipped calls of rules at the
// position pos, declaring it on first use. The guards over a chain of rules share the functions of its ends,
// so the code of all of them grows with the rules and the guards, and not with the lengths of the chains.
func (g *Generator) fastSkipFunc(rules []int) string {
	key := g.tableVar() + fmt.Sprint(rules)
	if name := g.fastSkips[key]; name != "" {
		return name
	}
	if g.fastSkips == nil {
		g.fastSkips = map[string]string{}
	}
	name := fastSkipFuncs + strconv.Itoa(len(g.fastSkips)+1)
	g.fastSkips[key] = name
	body := g.fastSkipCall(rules)
	fmt.Fprintf(&g.Methods, "// A skipped call of %s in the fast tier (design record 092).\nfunc %s(p *%s, pos int) {\n%s}\n\n", g.RuleOf(rules[0]).Name, name, g.recv(), body)
	return name
}

// fastUnit returns the statements that count the unit of a call of r, checked if r is on a cycle of
// calls, or with r nil that of a step of a growth, checked, as the exact tier's (callUnit): without the
// count or the check where the lowering units or poll of fastLowerings is off.
func (g *Generator) fastUnit(r *common.Rule, units, poll string) string {
	s := g.callUnit("p", r)
	if !fastLowerings[units] {
		s = strings.Replace(s, "p.Units++\n", "", 1)
	}
	if !fastLowerings[poll] {
		s = strings.Replace(s, "if p.Units > p.UnitsCheck {\np.PollUnits()\n}\n", "", 1)
	}
	return s
}

// fastGrowth prints the call of the eligible leader r, whose row in the rule table is row: the memo
// door of its entry and, where the memo does not answer the call, the growth of r at the position. Each
// step counts one unit, checked, and evaluates the body with the end of the current result, entered
// against the nesting limit as the exact tier's evaluation of the body is. The growth stops at the first
// step that fails or does not end past the current result, which is then the result of the call and
// is stored, a failure with the start as its end, as the exact tier's growth ends and stores it.
func (g *Generator) fastGrowth(r *common.Rule, fn *fastFn, row string) {
	m := &g.Methods
	fmt.Fprintf(m, "// %s, a left-recursion leader, called in the fast tier: its growth (design record 098).\nfunc %s(p *Parser, pos int) (int, bool) {\n", r.Name, g.fastRuleFunc(r.ID))
	door := fastLowerings["door"]
	if door {
		m.WriteString(g.fastDoor(r, "", fmt.Sprintf(g.fastExits(r, fn).lookup, row)))
	} else {
		m.WriteString(g.fastUnit(r, "units", "poll"))
	}
	first := ""
	if !fastLowerings["growBase"] {
		m.WriteString("\tvar first fastFirst\n")
		first = ", &first"
	}
	fmt.Fprintf(m, "\t%s := -1\n\tfor {\n", fastGrown)
	m.WriteString(g.fastUnit(nil, "growUnit", "growPoll"))
	if fastLowerings["nesting"] {
		m.WriteString(enterRec(r))
	}
	fmt.Fprintf(m, "\t\tend, ok := %s(p, pos, %s%s)\n", g.fastBodyFunc(r.ID), fastGrown, first)
	if fastLowerings["nesting"] {
		m.WriteString(leaveRec(r))
	}
	last := ""
	if !fastLowerings["growEnd"] {
		last = fmt.Sprintf("\t\t\tif ok {\n\t\t\t\t%s = end\n\t\t\t}\n", fastGrown)
	}
	fmt.Fprintf(m, "\t\tif !ok || end <= %[1]s {\n%[2]s\t\t\tbreak\n\t\t}\n\t\t%[1]s = end\n\t}\n", fastGrown, last)
	result := func(end, ok string) string {
		s := ""
		if door && fastLowerings["growStore"] {
			s = fmt.Sprintf("\t\tp.Pos = %s\n\t\tp.FastStore(%s, pos, %s)\n", end, row, ok)
		}
		return s + fmt.Sprintf("\t\treturn %s, %s\n", end, ok)
	}
	fmt.Fprintf(m, "\tif %s < 0 {\n%s\t}\n%s}\n\n", fastGrown, result("pos", "false"), result(fastGrown, "true"))
}

// fastFirstCall declares the calls of a leader's body without the lowering growBase of fastLowerings: a
// call evaluated in the first step of a growth keeps its outcome and its units, which every later step
// takes in place of the evaluation.
const fastFirstCall = `type fastFirst struct {
	end   int
	ok    bool
	units uint64
}

func (f *fastFirst) call(p *Parser, pos, grown int, rule func(*Parser, int) (int, bool)) (int, bool) {
	if grown < 0 {
		units := p.Units
		f.end, f.ok = rule(p, pos)
		f.units = p.Units - units
	} else {
		p.Units += f.units
	}
	return f.end, f.ok
}

`

// markFailing records the calls of matchLit in the Else of an If on hasLit of the same literal that
// fail where hasLit fails (fastPrinter.failing).
func markFailing(b *code.Block) map[*code.Call]bool {
	failing := map[*code.Call]bool{}
	code.Walk(b, func(st code.Stmt) {
		s, ok := st.(*code.If)
		if !ok || s.Else == nil {
			return
		}
		h, ok := s.Cond.(*code.Call)
		if !ok || h.Callee != prim.OpHasLit {
			return
		}
		lit := h.Imm.(prim.Lit)
		if lit.Fold || strings.ContainsRune(lit.Text, utf8.RuneError) {
			return
		}
		for _, e := range s.Else.Stmts {
			var c *code.Call
			switch e := e.(type) {
			case *code.If:
				if e.Init != nil && len(e.Init.Values) == 1 {
					c, _ = e.Init.Values[0].(*code.Call)
				}
			case *code.Set:
				if len(e.Values) == 1 {
					c, _ = e.Values[0].(*code.Call)
				}
			}
			if c != nil && c.Callee == prim.OpMatchLit && c.Imm.(prim.Lit).Text == lit.Text && !c.Imm.(prim.Lit).Fold {
				failing[c] = true
			}
			break
		}
	}, nil)
	return failing
}

// target returns the Go implementation of the operations of the fast tier.
func (fp *fastPrinter) target() *Target {
	t := fp.exact.target()
	// The ASCII stretch of a scan loop reads at the parser's position (scan_stretch.go). The fast tier's
	// loops have stretches of their own (fast_tier_stretch.go), at its own position.
	t.Scan = nil
	t.Reg = func(name string) string {
		return map[string]string{prim.Pos: "pos", prim.Cut: "p.Cut"}[name]
	}
	t.Op = fp.op
	t.Inline = fp.inlineCall
	t.Negate = func(c *code.Call, args []string) (string, bool) { return fp.negate(c, args), true }
	t.Stmt = func(c *code.Call, args []string, dst []string, define bool) (string, bool) {
		assign := func(s string) string {
			if len(dst) == 0 {
				return s
			}
			op := " = "
			if define {
				op = " := "
			}
			return strings.Join(dst, ", ") + op + s
		}
		if r, class, ok := fp.g.scanOf(c, fp.scans); ok && !define && len(dst) >= 2 && !takesValue(dst) {
			return fp.scanCall(c, r, class, dst), true
		}
		if x, ok := fp.stretches[c]; ok {
			return fp.stretch(x, dst), true
		}
		switch {
		case c.Callee == prim.OpPeek && fp.bytes[c]:
			return fmt.Sprintf("if %[2]s = pos < len(src); %[2]s {\n%[1]s = rune(src[pos])\n}", dst[0], dst[2]), true
		case c.Callee == prim.OpPeek:
			ascii := " && src[pos] < 0x80"
			if !fastLowerings["wideRead"] {
				ascii = ""
			}
			return fmt.Sprintf("if pos < len(src)"+ascii+" {\n%[1]s, %[2]s, %[3]s = rune(src[pos]), 1, true\n} else {\n%[1]s, %[2]s, %[3]s = p.FastPeek(pos)\n}", dst[0], dst[1], dst[2]), true
		case growingCall(c):
			return fp.leftCall(c, dst), true
		case c.Callee == prim.OpSkipValue:
			// The element of the iteration, which the fast tier does not build (fast_tier_values.go).
			return "p.SkipValue(nil)", true
		case c.Callee == prim.OpSkipKids:
			if len(dst) == 0 {
				return "p.Pos = pos\np.SkipKids()", true
			}
			return "p.Pos = pos\n" + assign("len(p.SkipKids())"), true
		case c.Callee == prim.OpSkippedCalls && fp.skipsMemoized(c.Imm.(prim.SkippedCalls)):
			return fp.fastSkipped(c.Imm.(prim.SkippedCalls)), true
		case fastHostCalls[c.Callee]:
			s := assign(fp.exact.op(c, args))
			if s == "" {
				return "", true // skipped calls without an effect, which need no position
			}
			if fastLowerings["sync"] {
				s = "p.Pos = pos\n" + s
			}
			if fastHostMoves[c.Callee] && fastLowerings["readBack"] {
				s += "\npos = p.Pos"
			}
			return s, true
		}
		return "", false
	}
	return t
}

// op returns the Go text of the call c of an operation of the fast tier with the printed arguments
// args.
func (fp *fastPrinter) op(c *code.Call, args []string) string {
	g := fp.g
	switch c.Callee {
	case prim.OpExpect:
		return "" // the fast tier keeps no expectations
	case prim.OpSilent:
		// The lookahead depth is the host's, which the memo doors and the walks of sites read.
		s := c.Imm.(prim.Silence)
		if !fastLowerings["silent"] {
			return ""
		}
		if s.Site != 0 {
			return "p.Pos = pos\n" + fp.exact.op(c, args)
		}
		return fp.exact.op(c, args)
	case prim.OpAdvance, prim.OpAdvanceLit:
		return strings.ReplaceAll(fp.exact.op(c, args), "p.Pos", "pos")
	case prim.OpReset:
		return "pos = " + args[0]
	case prim.OpMarkState:
		return "pos"
	case prim.OpMarkPos:
		return args[0]
	case prim.OpHasLit:
		t := c.Imm.(prim.Lit).Text
		if len(t) == 1 {
			return fmt.Sprintf("pos < len(src) && src[pos] == %d", t[0])
		}
		return fmt.Sprintf("pos+%d <= len(src) && src[pos:pos+%[1]d] == %q", len(t), t)
	case prim.OpMatchLit:
		if fp.failing[c] {
			return "0, false"
		}
		lit := c.Imm.(prim.Lit)
		text := lit.Text
		if lit.Fold {
			text = string(common.FoldedRunes([]rune(text)))
		}
		return fmt.Sprintf("p.FastLiteral(%s, pos, %t)", g.literal(text), lit.Fold && fastLowerings["fold"])
	case prim.OpInClass:
		if fp.bytes[c] {
			return "!(" + fp.byteFails(c.Imm.(prim.ClassID)) + ")"
		}
	case prim.OpGuardFails:
		if fp.bytes[c] {
			guard := c.Imm.(prim.Guard)
			return "(" + fp.byteFails(guard.Class) + ") && " + depthLimit(guard.Depth)
		}
	case prim.OpGuardLitFails:
		guard := c.Imm.(prim.Guard)
		if !guard.Fold && guard.Rune < utf8.RuneSelf {
			return fmt.Sprintf("!(pos < len(src) && src[pos] == %d) && %s", guard.Rune, depthLimit(guard.Depth))
		}
		return fmt.Sprintf("!p.FastHasChar(pos, %d, %t) && %s", guard.Rune, guard.Fold, depthLimit(guard.Depth))
	case prim.OpCallRule:
		id := g.RuleOf(c.Imm.(prim.RuleCall).Rule).ID
		if _, ok := fp.steps[id]; ok {
			return g.fastRuleFunc(id) + "(p, pos, " + fastGrown + ")" // only the leader's body calls it
		}
		if fp.leader && !fastLowerings["growBase"] {
			return "first.call(p, pos, " + fastGrown + ", " + g.fastRuleFunc(id) + ")"
		}
		return g.fastRuleFunc(id) + "(p, pos)"
	case prim.OpPred:
		return fp.predExpr(fp.preds[c])
	}
	return fp.exact.op(c, args)
}

// skipsMemoized reports whether one of the calls x is of a memoized rule.
func (fp *fastPrinter) skipsMemoized(x prim.SkippedCalls) bool {
	return slices.ContainsFunc(x.Rules, func(k int) bool { return skipMemoizes(fp.g.RuleOf(k)) })
}

// leftCall returns the statements of the left call c of an eligible leader, which assign its end and its
// outcome to dst: it counts the unit of the call, checked, as the exact tier's (the leader reads no
// variable, so its key counts nothing), and is answered by the current result of the growth in progress.
func (fp *fastPrinter) leftCall(c *code.Call, dst []string) string {
	r := fp.g.RuleOf(c.Imm.(prim.RuleCall).Rule)
	return fp.g.fastUnit(r, "leftUnit", "leftPoll") +
		fmt.Sprintf("if %[1]s >= 0 {\n%[2]s, %[3]s = %[1]s, true\n} else {\n%[3]s = false\n}", fastGrown, dst[0], dst[1])
}

// negate returns the negation of the call c of an operation of the fast tier.
func (fp *fastPrinter) negate(c *code.Call, args []string) string {
	switch c.Callee {
	case prim.OpAtEnd, prim.OpAtAnchor:
		if c.Imm.(prim.Anchor) == prim.BeginInput {
			return "pos != 0"
		}
		return "pos != len(src)"
	case prim.OpInClass:
		if fp.bytes[c] {
			return fp.byteFails(c.Imm.(prim.ClassID))
		}
		return fp.exact.negate(c, args)
	}
	s := fp.op(c, args)
	if !code.Atomic(s) {
		return "!(" + s + ")"
	}
	return "!" + s
}
