package flowplan

import (
	"slices"

	"syntaxir.dev/sxir/internal/middleend/flowlower"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// Rule ends.
//
// A rule whose body matched makes its value. The general end of the runtime decides, at each call, what
// that takes from the entry of the rule in the rule table: no value, an action, a splice, a tuple, the
// captures, the node type. All of it is a constant of the rule, so the pass rule-ends has the tables of
// the Node runtime end each rule with a function of its own, which the lowering writes from the rule's
// Core IR (flowlower, lowerdata.End).
//
// These are the Node table, which a parser with typed values has too unless it is typed-only, and the
// recognizer table, where the rules whose values the parse itself reads, as a predicate does, make them.
//
// The value of a text rule, one of an #atomic body, depends on the range of its match alone. Its end
// makes it from the start and the position, so its body runs without a value, and flat where a value-free
// rule may (lowerdata.Options.TextRules).

// PassRuleEnds is the name of the pass rule-ends (EndingRules), and of the flag that turns it on.
const PassRuleEnds = "rule-ends"

// CounterRuleEnds is the counter of rule-ends: the rules that it gives an end of their own.
const CounterRuleEnds = "rule-ends"

func init() {
	pass.Register(pass.Flag{Name: PassRuleEnds, Kind: pass.KindFlowPass, Default: 1,
		Doc:       "each rule of a generated Go parser or recognizer that makes a node makes it in a function printed for its end",
		Tradeoff:  "Faster parses that build trees, against one more function for each different end of a rule",
		Mechanism: "G670", Record: 247, Backends: pass.GeneratedGo,
		Witnesses: []string{"rule ends", "text captures"}})
}

// EndingRules is the pass rule-ends: it asks the planning of each Node and recognizer table of the
// program for the ends of its rules (lowerdata.Options.RuleEnds) and holds those of the lines of its
// Operators Rules (plandata.TableIR.LineEnds), but for a traced table, whose rows
// are copies of those of the table that it traces and have its ends. The bodies of the text rules leave
// their value to those ends in both (lowerdata.Options.TextRules). A Node table that only fixes the
// frame layouts of another table (plandata.Unit.NoOperators) prints no rule, so it has no ends. The
// units that share a table keep sharing it. The tables it is given are unchanged.
var EndingRules = pipe.New(pipe.Def[*plandata.Cores, *plandata.Cores]{
	Decl: pipe.Decl{Name: PassRuleEnds, Counters: []string{CounterRuleEnds},
		Obligation: "The end of a rule makes the value, the units and the errors that the general end of the runtime makes for it."},
	In: plandata.CoresIR, Out: plandata.CoresIR,
	Run: func(x *pipe.Ctx[*plandata.Cores], c *plandata.Cores) (*plandata.Cores, pass.PreservedSet, error) {
		out := *c
		out.Units = slices.Clone(c.Units)
		tables := map[*plandata.TableIR]*plandata.TableIR{}
		for i, u := range out.Units {
			if !u.IR.Opts.Node || u.NoOperators {
				continue
			}
			ir, ok := tables[u.IR]
			if !ok {
				ending := *u.IR
				ending.Opts.TextRules = true
				if !ending.Opts.Traced {
					ending.Opts.RuleEnds = true
					ending.LineEnds = flowlower.LineEnds(&ending)
					n := 0
					for _, r := range ending.M.Rules {
						if r != nil && flowlower.HasEnd(r) {
							n++
						}
					}
					x.Count(CounterRuleEnds, n)
				}
				ir = &ending
				tables[u.IR] = ir
			}
			out.Units[i].IR = ir
		}
		return &out, pass.PreserveNone(), nil
	},
})
