package flowplan

import (
	"fmt"
	"slices"
	"strconv"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// SuspendFeature reports that the table is lowered for a suspended stream (lowerdata.Options.Suspend): its
// functions demand their input, and the table has resumable functions (Resumable).
var SuspendFeature = pipe.NewFeature("suspend", strconv.FormatBool, strconv.ParseBool)

// DeepFeature reports that the table marks as resumable the functions of the rules on a cycle of the call graph that
// call a rule of their own cycle (lowerdata.Options.Deep), so that a backend can run a deep nesting of calls on a
// stack of its own. Only a cycle nests without bound: the nesting that the other rules add is the length of a chain of
// calls between components, which does not depend on the input.
var DeepFeature = pipe.NewFeature("deep", strconv.FormatBool, strconv.ParseBool)

// PassResumable is the name of the pass Resumable.
const PassResumable = "resumable"

// Resumable marks the resumable functions of a table lowered for a suspended stream (SuspendFeature) or
// for a deep nesting (DeepFeature): a function is resumable when it demands input (flow.inputDemand) in a
// suspended stream, or calls a resumable function of the table,
// a rule through its body, an Operators Rule through the functions of its skip and its lines, and an
// outlined node through its outlined function (Plan.Outlined). A table that is only deep marks, instead, the
// functions of a rule on a cycle of the call graph (core.Policy.Rec) that call a rule of the same component of the graph
// (core.Module.SCC), and the outlined functions and the lines of that rule that call such a function: a call of a rule
// of another component, or of a rule off every cycle, adds a nesting bounded by the longest chain of components, so
// it stays on the host stack. The functions
// get the flag as flow.Attrs.Resumable, which the TypeScript printer reads to print them as generators and
// the Go printer to print their resumable forms beside them. The pass
// runs right after the lowering, before the Flow passes, so that it sees the demands the lowering emitted.
var Resumable = pipe.New(pipe.Def[*plandata.Table[code.Flow], *plandata.Table[code.Flow]]{
	Decl: pipe.Decl{Name: PassResumable, Required: true, Obligation: "A function of a suspended table is resumable exactly when it demands input or calls a resumable function of its table; a function of a deep table is resumable exactly when it calls a rule of its own rule's cycle of the call graph, or an outlined function or a line of its own rule that is resumable.",
		Features: []pipe.FeatureID{SuspendFeature.ID(), DeepFeature.ID()}},
	In: plandata.FlowTable, Out: plandata.FlowTable,
	// The pass is required, so it runs whenever the table is lowered, and marks nothing for a table that is not
	// suspended: a required pass has no flag and no Applies.
	Run: func(c *pipe.Ctx[*plandata.Table[code.Flow]], t *plandata.Table[code.Flow]) (*plandata.Table[code.Flow], pass.PreservedSet, error) {
		suspend, deep := pipe.Feature(c, SuspendFeature), pipe.Feature(c, DeepFeature)
		if !suspend && !deep {
			return t, pass.PreserveAll(), nil
		}
		if err := markResumable(t, suspend, deep, cancel.New(c.Context())); err != nil {
			return nil, pass.PreserveNone(), err
		}
		return t, pass.PreserveNone(), nil
	},
})

// mutateSeed and skipCycleCheck are set by the tests that break the analysis, to show that each break fails a test:
// mutateSeed changes the functions that the analysis seeds, and skipCycleCheck turns the check of the cycles off.
var (
	mutateSeed     func(seed []bool)
	skipCycleCheck bool
)

// markResumable sets flow.Attrs.Resumable on each function of t by the fixpoint of its calls: the functions
// are marked by their demands, and a function that calls a marked one is marked in turn. It polls
// control, which may be nil, for each expression it visits and for each function in each round.
func markResumable(t *plandata.Table[code.Flow], suspend, deep bool, control *cancel.Control) error {
	fs := t.Module.Module().Funcs
	m := t.IR.M
	seed := make([]bool, len(fs))
	callees := make([][]int, len(fs))
	// deepOnly is a table that is deep and not suspended: its resumable functions are those of the cycles of the call
	// graph. recCalls holds the rules on a cycle that each function calls, and owner the rule that each function of
	// the plan, or outlined from it, belongs to.
	deepOnly := deep && !suspend
	recCalls := make([][]int, len(fs))
	owner := map[int]int{}
	if t.Plan != nil {
		for _, s := range t.Plan.Funcs {
			if j, ok := t.Index(s.Key); ok {
				owner[j] = s.Key.Rule
			}
		}
	}
	// An Operators Rule has no body function: a call of it runs the functions of its skip and its lines.
	lines := map[int][]int{}
	if t.Plan != nil {
		for i, s := range t.Plan.Funcs {
			if s.Key.Use == plandata.OperatorsSkip || s.Key.Use == plandata.OperatorsLine {
				lines[s.Key.Rule] = append(lines[s.Key.Rule], i)
			}
		}
	}
	for i, fn := range fs {
		a := flow.AttrsOf(fn)
		if a == nil {
			return fmt.Errorf("internal error: function %s of a suspended table has no Flow attributes", fn.Name)
		}
		var err error
		code.Walk(fn.Body, nil, func(e code.Expr) {
			control.Poll()
			c, ok := e.(*code.Call)
			if !ok || err != nil {
				return
			}
			var k plandata.Key
			switch c.Callee {
			case flow.OpInputDemand:
				seed[i] = suspend || seed[i]
				return
			case flow.OpCallRule:
				r := c.Imm.(prim.RuleCall).Rule
				if deep && m.Rules[r].Policy.Rec {
					recCalls[i] = append(recCalls[i], r)
					if !deepOnly {
						seed[i] = true
					}
				}
				if deepOnly {
					// The nesting that a call of a rule adds beyond the cycle is bounded, so it stays on the host stack.
					return
				}
				k = plandata.Key{Use: plandata.RuleBody, Rule: r}
				if _, ok := t.Index(k); !ok && len(lines[r]) > 0 {
					callees[i] = append(callees[i], lines[r]...)
					return
				}
			case flow.OpCallOutline:
				outlined := c.Imm.(prim.Outline).Call
				var ok bool
				if k, ok = t.Plan.Outlined(outlined); !ok {
					err = fmt.Errorf("internal error: outlined call %d of %s has no function of the plan", outlined, fn.Name)
					return
				}
				if j, ok := t.Index(k); ok {
					owner[j] = k.Rule
				}
			default:
				return
			}
			j, ok := t.Index(k)
			if !ok {
				err = fmt.Errorf("internal error: a call in %s has no function of the plan (%v)", fn.Name, k)
				return
			}
			callees[i] = append(callees[i], j)
		})
		if err != nil {
			return err
		}
	}
	if deepOnly {
		// A function is deep resumable by a call of a rule of its own cycle; the closure follows the helpers of a rule only.
		for i, rs := range recCalls {
			for _, r := range rs {
				// A function whose rule is unknown is marked: a function that is not may lose a deep nesting.
				if o, ok := owner[i]; !ok || m.SCC[r] == m.SCC[o] {
					seed[i] = true
				}
			}
		}
	}
	if mutateSeed != nil {
		mutateSeed(seed)
	}
	resumable := slices.Clone(seed)
	for changed := true; changed; {
		changed = false
		for i := range fs {
			control.Poll()
			if resumable[i] {
				continue
			}
			for _, j := range callees[i] {
				if resumable[j] {
					resumable[i], changed = true, true
					break
				}
			}
		}
	}
	if deep && !skipCycleCheck {
		// Whatever marked the functions, a cycle of rule calls that the code runs must pass through resumable ones.
		if err := checkCycles(t, recCalls, owner, resumable); err != nil {
			return err
		}
	}
	for i, fn := range fs {
		flow.AttrsOf(fn).Resumable = resumable[i]
	}
	return nil
}

// checkCycles checks that every rule on a cycle of the calls that the functions of t make has a resumable function: a
// rule that the code of the table calls from a rule of its cycle (recCalls, by function; owner, the rule of each
// function) and that has none would nest on the host stack at a deep nesting. A cycle of the call graph of the
// module that no code of the table follows, as a rule after an alternative that cannot fail, is no cycle here.
func checkCycles(t *plandata.Table[code.Flow], recCalls [][]int, owner map[int]int, resumable []bool) error {
	m := t.IR.M
	n := len(m.Rules)
	adj := make([][]int, n)
	for i, rs := range recCalls {
		if o, ok := owner[i]; ok {
			adj[o] = append(adj[o], rs...)
		}
	}
	// Tarjan's components of the graph of the rules, with its own stack.
	index, low, comp := make([]int, n), make([]int, n), make([]int, n)
	for i := range index {
		index[i], comp[i] = -1, -1
	}
	cyclic := []bool{}
	onStack := make([]bool, n)
	var stack []int
	next := 0
	type frame struct{ v, edge int }
	for root := 0; root < n; root++ {
		if index[root] >= 0 {
			continue
		}
		work := []frame{{root, 0}}
		index[root], low[root] = next, next
		next++
		stack, onStack[root] = append(stack, root), true
		for len(work) > 0 {
			f := &work[len(work)-1]
			if f.edge < len(adj[f.v]) {
				w := adj[f.v][f.edge]
				f.edge++
				if index[w] < 0 {
					index[w], low[w] = next, next
					next++
					stack, onStack[w] = append(stack, w), true
					work = append(work, frame{w, 0})
				} else if onStack[w] {
					low[f.v] = min(low[f.v], index[w])
				}
				continue
			}
			v := f.v
			work = work[:len(work)-1]
			if len(work) > 0 {
				p := work[len(work)-1].v
				low[p] = min(low[p], low[v])
			}
			if low[v] != index[v] {
				continue
			}
			size := 0
			for {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				comp[w] = len(cyclic)
				size++
				if w == v {
					break
				}
			}
			cyclic = append(cyclic, size > 1 || slices.Contains(adj[v], v))
		}
	}
	// Each call that closes a cycle, from a rule to a rule of its own component, is in a resumable function.
	for i, rs := range recCalls {
		o, ok := owner[i]
		if !ok || resumable[i] {
			continue
		}
		for _, r := range rs {
			if comp[r] == comp[o] && cyclic[comp[o]] {
				return fmt.Errorf("internal error: the function %s of the rule %s calls the rule %s on a cycle of the calls of the table but has no resumable form, so a deep nesting of it would grow the host stack", t.Module.Module().Funcs[i].Name, m.Rules[o].Name, m.Rules[r].Name)
			}
		}
	}
	return nil
}
