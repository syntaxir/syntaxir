package common_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/runtime"
)

// actionErrorLimitCases are grammars whose actions fail at run time, each with inputs that reach the
// failing action. They place the action after the events that a compute limit stops, before and
// after the call that a nesting limit stops, and at the bottom of a recursion.
var actionErrorLimitCases = []struct {
	name, grammar string
	inputs        []string
	missing       bool // the grammar inserts missing tokens: the parses also take missing-token limits
}{
	{"sequence", `@start
rule main = "a" "b" => 10 / 0`, []string{"ab", "a"}, false},
	{"inner", `@start
rule main = x:inner "bbbbbbbb" => $x
rule inner = "a" => 10 / 0`, []string{"abbbbbbbb", "ab"}, false},
	{"depth", `@start
rule main = x:leaf nest => $x
rule leaf = "a" => 10 / 0
rule nest = "(" nest ")" / "x"`, []string{"a((((x))))", "ax"}, false},
	{"bottom", `@start
rule main = n:nest => $n
rule nest = open / leaf
rule open = "(" n:nest ")" => $n
rule leaf = "x" => 10 / 0`, []string{"((((x))))", "x"}, false},
	{"missing", `@start
rule main = "a" ("b" #missing) ("c" #missing) "d" => 10 / 0`, []string{"abcd", "ad", "a"}, true},
}

// actionErrorLimit is a set of limits of a parse of TestActionErrorLimits; zero is no limit.
type actionErrorLimit struct{ compute, depth, missing uint64 }

// actionErrorLimits are the limits of TestActionErrorLimits: each compute limit up to past the units
// of the cases with each depth limit up to past their nesting, and with missing, each with the
// missing-token limits up to past the insertions of the cases.
func actionErrorLimits(missing bool) (ls []actionErrorLimit) {
	ms := []uint64{0}
	if missing {
		ms = []uint64{0, 1, 2, 3}
	}
	for c := uint64(0); c <= 40; c++ {
		for _, d := range []uint64{0, 1, 2, 3, 4, 5, 6, 8} {
			for _, m := range ms {
				ls = append(ls, actionErrorLimit{c, d, m})
			}
		}
	}
	return ls
}

// TestActionErrorLimits requires a parse whose action fails at run time to end with the error that
// the engine reports, in the Parse, ParseValue and Recognize of the generated Go and TypeScript
// parsers, under every compute and nesting limit: a parse whose events exceed the compute limit
// before the action fails ends with LimitCompute, and one that a nesting limit stops first with
// LimitDepth, as the checks and the decision of spec/runtime/parsing.md (Checks and Interruptions)
// require on every backend.
func TestActionErrorLimits(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	tooltest.RequireNode(t)
	if testing.Short() {
		t.Skip("builds generated Go and TypeScript parsers")
	}
	for _, c := range actionErrorLimitCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.grammar)
			if err != nil {
				t.Fatal(err)
			}
			opts := common.GenOptions{Package: "fixture", Start: "main", Types: true, Recognize: true}
			code, err := codegentest.GenerateCode(t, g, opts)
			if err != nil {
				t.Fatal(err)
			}
			limits := actionErrorLimits(c.missing)
			goOut := codegentest.RunGoParserMain(t, code, actionErrorLimitsProgram(c.inputs, limits))
			tsOut := codegentest.RunTSGrammarScriptWith(t, g, actionErrorLimitsScript(c.inputs, limits), common.GenOptions{Start: "main", Types: true, Recognize: true})
			prog := compileBare(t, c.grammar)
			kinds := map[string]int{}
			for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
				p, err := engine.NewParser(prog, "main")
				if err != nil {
					t.Fatal(err)
				}
				p = p.OnBackend(b)
				var out strings.Builder
				for _, m := range []string{"Parse", "ParseValue", "Recognize"} {
					for _, in := range c.inputs {
						for _, l := range limits {
							opts := []engine.ParseOption{engine.WithLimits(runtime.Limits{Compute: l.compute, Depth: l.depth})}
							if l.missing != 0 {
								opts = append(opts, engine.WithMissingTokens(int(l.missing)))
							}
							var err error
							if m == "Recognize" {
								err = p.Recognize(in, opts...)
							} else {
								_, err = p.Parse(in, opts...)
							}
							k := actionErrorKind(err)
							kinds[k]++
							fmt.Fprintln(&out, m, in, l.compute, l.depth, l.missing, k)
						}
					}
				}
				want := out.String()
				for name, got := range map[string]string{"Go": goOut, "TypeScript": tsOut} {
					if got != want {
						at := codegentest.DiffAt(want, got)
						t.Errorf("%s differs from the engine (%v) at %d:\nengine: %s\n%s: %s", name, b, at, codegentest.Clip(want[at:], 200), name, codegentest.Clip(got[min(at, len(got)):], 200))
					}
				}
			}
			for _, k := range []string{"compute", "depth", "missing", "action"} {
				if kinds[k] == 0 && (k == "compute" || k == "action" || k == "depth" && (c.name == "depth" || c.name == "bottom") || k == "missing" && c.missing) {
					t.Errorf("no parse of the engine ended with %s", k)
				}
			}
		})
	}
}

// actionErrorKind names how a parse ended: without an error, with a compute or nesting limit, with
// the error of an action, or with another error.
func actionErrorKind(err error) string {
	var le *runtime.LimitError
	var me *runtime.MissingTokenLimitError
	switch {
	case errors.As(err, &me):
		return "missing"
	case err == nil:
		return "ok"
	case errors.As(err, &le) && le.Kind == runtime.LimitCompute:
		return "compute"
	case errors.As(err, &le) && le.Kind == runtime.LimitDepth:
		return "depth"
	case strings.HasPrefix(err.Error(), "action in "):
		return "action"
	}
	return "error"
}

// actionErrorLimitsProgram is the program that runs the parses of TestActionErrorLimits on the
// generated Go parser and prints what the engine's part of the test prints.
func actionErrorLimitsProgram(inputs []string, limits []actionErrorLimit) string {
	var ins, ls []string
	for _, in := range inputs {
		ins = append(ins, fmt.Sprintf("%q", in))
	}
	for _, l := range limits {
		ls = append(ls, fmt.Sprintf("{%d, %d, %d}", l.compute, l.depth, l.missing))
	}
	return strings.NewReplacer("INPUTS", strings.Join(ins, ", "), "LIMITS", strings.Join(ls, ", ")).Replace(`package main

import (
	"errors"
	"fmt"
	"strings"

	p "fixture"
	rt "syntaxir.dev/sxir/pkg/runtime"
)

func kind(err error) string {
	var le *p.LimitError
	var me *rt.MissingTokenLimitError
	switch {
	case errors.As(err, &me):
		return "missing"
	case err == nil:
		return "ok"
	case errors.As(err, &le) && le.Kind == rt.LimitCompute:
		return "compute"
	case errors.As(err, &le) && le.Kind == rt.LimitDepth:
		return "depth"
	case strings.HasPrefix(err.Error(), "action in "):
		return "action"
	}
	return "error"
}

func main() {
	inputs := []string{INPUTS}
	limits := [][3]uint64{LIMITS}
	for _, m := range []string{"Parse", "ParseValue", "Recognize"} {
		for _, in := range inputs {
			for _, l := range limits {
				opts := []rt.ParseOption{p.WithLimits(p.Limits{Compute: l[0], Depth: l[1]})}
				if l[2] != 0 {
					opts = append(opts, rt.WithMissingTokens(int(l[2])))
				}
				var err error
				switch m {
				case "Parse":
					_, err = p.Parse(in, opts...)
				case "ParseValue":
					_, err = p.ParseValue(in, opts...)
				default:
					err = p.Recognize(in, opts...)
				}
				fmt.Println(m, in, l[0], l[1], l[2], kind(err))
			}
		}
	}
}
`)
}

// actionErrorLimitsScript is the script that runs the parses of TestActionErrorLimits on the
// generated TypeScript parser and prints what the engine's part of the test prints.
func actionErrorLimitsScript(inputs []string, limits []actionErrorLimit) string {
	var ins, ls []string
	for _, in := range inputs {
		ins = append(ins, fmt.Sprintf("%q", in))
	}
	for _, l := range limits {
		ls = append(ls, fmt.Sprintf("[%d, %d, %d]", l.compute, l.depth, l.missing))
	}
	return `import { parseWithOptions, parseValueWithOptions, recognizeWithOptions } from "./parser.ts";
const inputs: string[] = [` + strings.Join(ins, ", ") + `];
const limits: [number, number, number][] = [` + strings.Join(ls, ", ") + `];
const kind = (e: any): string => {
  if (e === null) return "ok";
  if (e.name === "MissingTokenLimitError" || e.constructor?.name === "MissingTokenLimitError") return "missing";
  if (e.kind === "compute-limit") return "compute";
  if (e.kind === "depth-limit") return "depth";
  if (typeof e.message === "string" && e.message.startsWith("action in ")) return "action";
  return "error";
};
for (const m of ["Parse", "ParseValue", "Recognize"]) {
  for (const s of inputs) {
    for (const [compute, depth, missing] of limits) {
      const o: any = { limits: {} };
      if (compute !== 0) o.limits.compute = compute;
      if (depth !== 0) o.limits.depth = depth;
      if (missing !== 0) o.missingTokens = missing;
      const e = m === "Parse" ? parseWithOptions(s, o).error : m === "ParseValue" ? parseValueWithOptions(s, o).error : recognizeWithOptions(s, o);
      console.log(m, s, compute, depth, missing, kind(e));
    }
  }
}
`
}
