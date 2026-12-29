package opttest

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/middleend/actionlower"
	"syntaxir.dev/sxir/internal/middleend/corepass"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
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

// TestDirectListsKeepTheEngines checks that the engines that hold lists on the working stack return the
// results, the errors, the units and the Document statistics of the default build, on the grammars
// that hold lists (codegentest.HeldListCases) and on the corpus, and that each of those grammars holds
// one. Without concat-fusion no list is held, and the comparison is with the default build without it.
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
				if n := holds(compileCase(t, c, unfused)); n != 0 {
					t.Errorf("%d lists are held without concat-fusion", n)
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

// TestDirectListsComputeLimit checks that a parse that holds lists passes with a compute limit of the
// units that it counts and fails with one less, as the default build does, on every engine.
func TestDirectListsComputeLimit(t *testing.T) {
	t.Parallel()
	for _, c := range codegentest.HeldListCases() {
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
