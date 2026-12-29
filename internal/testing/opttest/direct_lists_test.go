package opttest

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/middleend/actionlower"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// directLists returns the default settings with direct-lists on.
func directLists(t *testing.T) pass.Settings {
	t.Helper()
	s, err := pass.Settings{}.With(corepass.PassDirectLists, 1)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// holds returns the number of HOLDKIDS of the module that the ordinary parses of prog run.
func holds(prog *engine.Program) int {
	n := 0
	for _, f := range prog.Module().Flows {
		for _, in := range f.Code {
			if in.Op == bytecode.FlowHoldKids {
				n++
			}
		}
	}
	return n
}

// actionOps returns the number of instructions op in the actions of the module that the ordinary parses of
// prog run.
func actionOps(prog *engine.Program, op state.ActionOp) int {
	n := 0
	for _, a := range prog.Module().Actions {
		for _, in := range a.Code {
			if state.ActionOp(in.Op) == op {
				n++
			}
		}
	}
	return n
}

// TestDirectListsTakeListsAsTheyAre checks that the VM's actions copy fewer lists with the setting on on
// each grammar with such lists (codegentest.SameListCases), and make a list of its own of those that differ
// from their copy.
func TestDirectListsTakeListsAsTheyAre(t *testing.T) {
	t.Parallel()
	for i, c := range codegentest.SameListCases() {
		prog, on := compileCase(t, c, pass.Settings{}), compileCase(t, c, directLists(t))
		if n, m := actionOps(on, state.TPushAll), actionOps(prog, state.TPushAll); n >= m {
			t.Errorf("%s: %d lists are copied, %d without the setting", c.Name, n, m)
		}
		if n := actionOps(prog, state.TShare); n != 0 {
			t.Errorf("%s: %d lists take the elements of another without the setting", c.Name, n)
		}
		// In the second grammar the lists of ints, of a repetition and of a lambda's parameter; in the
		// fourth the elements, the content, and those of a filter and of a list in both calls; in the last
		// both lists, since the type of a list with error values does not exclude scalars.
		if n := actionOps(on, state.TShare); n != []int{0, 3, 0, 5, 2}[i] {
			t.Errorf("%s: %d lists take the elements of another, want %d", c.Name, n, []int{0, 3, 0, 5, 2}[i])
		}
	}
}

// TestDirectListsKeepTheEngines checks that the engines that hold lists on the working stack return the
// results, the errors, the units and the Document statistics of the default build, on the grammars
// that hold lists (codegentest.HeldListCases) and on the corpus, and that each of those grammars holds
// one. Without concat-fusion the comparison is with the default build without it, so that only direct-lists
// differs.
func TestDirectListsKeepTheEngines(t *testing.T) {
	t.Parallel()
	on := directLists(t)
	unfused, err := on.Without(actionlower.ConcatFusion)
	if err != nil {
		t.Fatal(err)
	}
	offUnfused, err := pass.Settings{}.Without(actionlower.ConcatFusion)
	if err != nil {
		t.Fatal(err)
	}
	held := map[string]bool{}
	for _, c := range codegentest.HeldListCases() {
		held[c.Name] = true
	}
	for _, c := range append(Corpus(), codegentest.HeldListsThatFail()) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			if held[c.Name] {
				if holds(compileCase(t, c, on)) == 0 {
					t.Error("no list is held")
				}
				if holds(compileCase(t, c, unfused)) == 0 {
					t.Error("no list is held without concat-fusion")
				}
				enginesAgree(t, c, on)
			}
			want := engineRuns(t, c, pass.Settings{})
			if got := engineRuns(t, c, on); got != want {
				t.Errorf("the engines differ from the default build\n%s\n default %s\n held    %s", c.Src, want, got)
			}
			want = engineRuns(t, c, offUnfused)
			if got := engineRuns(t, c, unfused); got != want {
				t.Errorf("without concat-fusion the engines differ from the build that makes the lists\n%s\n made %s\n held %s", c.Src, want, got)
			}
		})
	}
}

// walked returns the nodes of the tree of n in the order of value.Walk, once for each edge that leads to
// one. The scalars and the nil values are left out.
func walked(t *testing.T, n value.Node) []value.Node {
	t.Helper()
	var nodes []value.Node
	if !n.IsValid() {
		return nil
	}
	if err := value.Walk(n, func(v value.WalkVisit) (value.WalkAction, error) {
		if v.Node.IsValid() && v.Node.Kind() != value.KindValue {
			nodes = append(nodes, v.Node)
		}
		return value.WalkContinue, nil
	}); err != nil {
		t.Fatal(err)
	}
	return nodes
}

// TestDirectListsKeepTheNodes checks which places of a result hold one node. Both VMs with the setting on
// give the same view of each result, the identity of its nodes included (codegentest.NodeViews). Against the
// build without the setting, two places that held one node still do, and two places that held two nodes hold
// one only where both are lists that actions make, of the same range and elements.
func TestDirectListsKeepTheNodes(t *testing.T) {
	t.Parallel()
	joined := false
	for _, c := range append(codegentest.HeldListCases(), codegentest.SameListCases()...) {
		off, on := compileCase(t, c, pass.Settings{}), compileCase(t, c, directLists(t))
		for _, in := range c.Inputs {
			parse := func(p *engine.Program, b engine.Backend) value.Node {
				n, _ := p.ParseWith("", in, engine.ParseOptions{Backend: b})
				return n
			}
			vm := codegentest.NodeViews(parse(on, engine.Bytecode))
			if got := codegentest.NodeViews(parse(on, engine.BytecodeIterative)); got != vm {
				t.Errorf("%s: %q: the VMs give two views\n%s\n%s", c.Name, in, vm, got)
			}
			for _, b := range enginesRun {
				a, n := walked(t, parse(off, b)), walked(t, parse(on, b))
				if len(a) != len(n) {
					t.Errorf("%s: %v on %q: %d nodes, %d without the setting", c.Name, b, in, len(n), len(a))
					continue
				}
				to, from := map[value.Node]value.Node{}, map[value.Node]value.Node{}
				for i := range a {
					if x, ok := to[a[i]]; ok && x != n[i] {
						t.Errorf("%s: %v on %q: one node is two with the setting: %v", c.Name, b, in, a[i])
					}
					if x, ok := from[n[i]]; ok && x != a[i] {
						joined = true
						if n[i].Kind() != value.KindListValue || x.Start() != a[i].Start() || x.End() != a[i].End() || x.String() != a[i].String() {
							t.Errorf("%s: %v on %q: two nodes are one with the setting: %v and %v", c.Name, b, in, x, a[i])
						}
					}
					to[a[i]], from[n[i]] = n[i], a[i]
				}
			}
		}
	}
	if !joined {
		t.Error("no action gives one list in two places")
	}
}

// TestDirectListsTakenTwice pins the node of a list that an action takes twice: with the setting on, the VMs
// give one node in both places, and without it, and on the closure engine, which copies, two equal ones. An
// empty list is a new one in each place.
func TestDirectListsTakenTwice(t *testing.T) {
	t.Parallel()
	c := codegentest.Case{Name: "taken twice", Src: codegentest.ListTakenTwice}
	off, on := compileCase(t, c, pass.Settings{}), compileCase(t, c, directLists(t))
	for _, in := range []string{"", "a", "abc"} {
		for _, b := range enginesRun {
			for _, p := range []*engine.Program{off, on} {
				n, err := p.ParseWith("", in, engine.ParseOptions{Backend: b})
				if err != nil {
					t.Fatal(err)
				}
				l, r := n.Field("Left"), n.Field("Right")
				if l.Len() != len(in) || l.String() != r.String() || l.Start() != r.Start() || l.End() != r.End() {
					t.Errorf("%v on %q: the lists %v and %v differ", b, in, l, r)
				}
				if want := p == on && b != engine.Closure && in != ""; (l == r) != want {
					t.Errorf("%v on %q, setting on %t: one node %t, want %t", b, in, p == on, l == r, want)
				}
			}
		}
	}
}

// TestDirectListsComputeLimit checks that a parse that holds lists passes with a compute limit of the
// units that it counts and fails with one less, as the default build does, on every engine.
func TestDirectListsComputeLimit(t *testing.T) {
	t.Parallel()
	for _, c := range append(codegentest.HeldListCases(), codegentest.SameListCases()...) {
		off, on := compileCase(t, c, pass.Settings{}), compileCase(t, c, directLists(t))
		for _, in := range c.Inputs {
			for _, b := range enginesRun {
				var units uint64
				_, _ = off.ParseWith("", in, engine.ParseOptions{Backend: b, ComputeReport: &units})
				if units == 0 {
					continue
				}
				for _, limit := range []uint64{units, units - 1} {
					if limit == 0 {
						continue
					}
					run := func(p *engine.Program) string {
						n, err := p.ParseWith("", in, engine.ParseOptions{Backend: b, Limits: runtime.Limits{Compute: limit}})
						return codegentest.ResultJSON(n, err)
					}
					if got, want := run(on), run(off); got != want {
						t.Errorf("%s: %v on %q under %d units: %s, want %s", c.Name, b, in, limit, got, want)
					}
				}
			}
		}
	}
}

// TestDirectListsReuseTheScratch checks that the parses of one program after each other give what
// single parses give: a parse that ends early, by a failure or a limit, leaves no list held for the
// next one, which takes its scratch.
func TestDirectListsReuseTheScratch(t *testing.T) {
	for _, c := range codegentest.HeldListCases() {
		on := compileCase(t, c, directLists(t))
		for _, b := range enginesRun {
			single := make([]string, len(c.Inputs))
			for i, in := range c.Inputs {
				n, err := on.ParseWith("", in, engine.ParseOptions{Backend: b})
				single[i] = codegentest.ResultJSON(n, err)
			}
			for i, in := range c.Inputs {
				for _, limit := range []uint64{1, 20, 60, 150} {
					_, _ = on.ParseWith("", in, engine.ParseOptions{Backend: b, Limits: runtime.Limits{Compute: limit}})
					j := (i + 1) % len(c.Inputs)
					n, err := on.ParseWith("", c.Inputs[j], engine.ParseOptions{Backend: b})
					if got := codegentest.ResultJSON(n, err); got != single[j] {
						t.Errorf("%s: %v on %q after %q under %d units: %s, want %s", c.Name, b, c.Inputs[j], in, limit, got, single[j])
					}
				}
			}
		}
	}
}

// TestDirectListsOfStream checks a stream grammar whose start rule and element rule hold lists, parsed as a
// stream and whole.
func TestDirectListsOfStream(t *testing.T) {
	t.Parallel()
	c := codegentest.Case{Name: "stream", Src: `rule main = hs:head* rs:record* #stream $$ => concat(map($hs, (h) => h), map($rs, (r) => r))
rule head = [a-z] ":"
rule record = "(" first:item rest:(-"," r:item)* ")" => concat(list($first), map($rest, (e) => e.$r))
rule item = record / [a-z]
`, Inputs: []string{"", "a:", "a:b:(c)", "(a,b)(c,(d,e),f)", "a:(b,c)(d,", "(a,b)" + strings.Repeat("(a,b,(c,d))", 100)}}
	off, on := compileCase(t, c, pass.Settings{}), compileCase(t, c, directLists(t))
	if holds(on) == 0 {
		t.Fatal("no list is held")
	}
	for _, in := range c.Inputs {
		for _, b := range enginesRun {
			run := func(p *engine.Program) string {
				var out strings.Builder
				n, err := p.ParseWith("", in, engine.ParseOptions{Backend: b})
				fmt.Fprintln(&out, codegentest.ResultJSON(n, err))
				err = p.ParseStreamWith("", strings.NewReader(in), func(n value.Node) error {
					fmt.Fprintln(&out, codegentest.ResultJSON(n, nil))
					return nil
				}, engine.ParseOptions{Backend: b})
				fmt.Fprintln(&out, err)
				return out.String()
			}
			if got, want := run(on), run(off); got != want {
				t.Errorf("%v on %q:\n%s\nwant\n%s", b, in, got, want)
			}
		}
	}
}
