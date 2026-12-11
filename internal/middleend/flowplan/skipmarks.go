package flowplan

import (
	"maps"
	"slices"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowlower/lowerdata"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// Skip marks.
//
// A table without logical units keeps every guard, and its skips make none of the effects of the calls
// that the skipped alternative would make (Guarded): the parse observes none of them. One of them still
// changes the work of later calls. A memoized rule defers its memoization to its second call at a
// position, so an alternative whose evaluation calls the rule there leaves the first call marked, and a
// later call is memoized; a skip of the alternative leaves it unmarked, so the later call is a first
// call that is not memoized, and the call after it evaluates the rule once more. The pass skip-marks
// has the skips of such a table mark the first calls of the memoized rules that the evaluation would
// call (flow.skipMarks), without the units, entries and expectations of a logical skip.

// PassSkipMarks is the name of the pass skip-marks (SkipMarking), and of the flag that turns it on.
const PassSkipMarks = "skip-marks"

// CounterSkipMarks is the counter of skip-marks: the guards whose skip marks first calls.
const CounterSkipMarks = "marking guards"

func init() {
	pass.Register(pass.Flag{Name: PassSkipMarks, Kind: pass.KindCorePass, Experiment: true,
		Doc:       "the guard of a parse without limit controls marks the first calls of the memoized rules that the skipped alternative would call (Go)",
		Tradeoff:  "A later call of such a rule at the position is memoized as after the evaluation, saving an evaluation of the rule, against a test of the seen marks on each skip that passes over a memoized call",
		Mechanism: "G380", Record: 197, Backends: pass.GeneratedGo,
		Witnesses: []string{"many memoized rules"}})
}

// SkipMarking is the pass skip-marks: in each table of the program without logical units, it sets the
// memoized rules whose first calls the skip of each guarded alternative marks (lowerdata.Guard.Marks).
// The units that share a table keep sharing it. The tables it is given are unchanged.
var SkipMarking = pipe.New(pipe.Def[*plandata.Cores, *plandata.Cores]{
	Decl: pipe.Decl{Name: PassSkipMarks, Counters: []string{CounterSkipMarks},
		Obligation: "A skip that marks first calls leaves the result, the units and the expectations of the skip without marks: only memoization changes, which a parse without logical units does not observe."},
	In: plandata.CoresIR, Out: plandata.CoresIR,
	Run: func(x *pipe.Ctx[*plandata.Cores], c *plandata.Cores) (*plandata.Cores, pass.PreservedSet, error) {
		out := *c
		out.Units = slices.Clone(c.Units)
		tables := map[*plandata.TableIR]*plandata.TableIR{}
		for i, u := range out.Units {
			ir, ok := tables[u.IR]
			if !ok {
				var n int
				ir, n = skipMarks(u.IR, cancel.New(x.Context()))
				x.Count(CounterSkipMarks, n)
				tables[u.IR] = ir
			}
			out.Units[i].IR = ir
		}
		return &out, pass.PreserveNone(), nil
	},
})

// skipMarks returns the table ir with the marks of its guarded alternatives (markedGuards) and their
// number, or ir itself when no skip marks a call. ir is unchanged. It polls control, which may be nil,
// for each guard.
func skipMarks(ir *plandata.TableIR, control *cancel.Control) (*plandata.TableIR, int) {
	g, n := markedGuards(ir.M, ir.Opts, control)
	if n == 0 {
		return ir, 0
	}
	out := *ir
	out.Opts.Guarded = g
	return &out, n
}

// markedGuards returns the guarded alternatives of the module m lowered with the options o with the
// marks of their skips, and the number of skips that mark a call. Only a table without logical units
// marks: under logical units a skip makes the calls themselves (lowerdata.Guard.Calls). A guard
// through trivia passes over no memoized call. A skip marks the memoized rules among the calls that
// core.GuardCalls describes, which a parse that is not a Document's memoizes (core.Policy): a Document
// parse evaluates every alternative whose skip passes over such a call (docMemoized).
func markedGuards(m *core.Module, o lowerdata.Options, control *cancel.Control) (map[*core.Alt]lowerdata.Guard, int) {
	if o.Logical || len(o.Guarded) == 0 {
		return o.Guarded, 0
	}
	out := maps.Clone(o.Guarded)
	n := 0
	for a, g := range o.Guarded {
		control.Poll()
		if g.Trivia {
			continue
		}
		calls, ok := core.GuardCalls(m, a.Body)
		if !ok {
			continue
		}
		var marks []int
		for _, k := range calls {
			if p := m.Rules[k].Policy; p.Memo && !p.Transient {
				marks = append(marks, k)
			}
		}
		if len(marks) > 0 {
			g.Marks = marks
			out[a] = g
			n++
		}
	}
	return out, n
}
