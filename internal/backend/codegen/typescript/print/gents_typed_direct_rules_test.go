package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// typedDirectRulesSource has three start rules whose every value has a TypeScript type of its own, so
// that each is a site of typed-direct-rules: the default start rule, which parseValue and
// parseRuleValue enter, and two that only parseRuleValue enters.
const typedDirectRulesSource = `@start(default)
rule main = item+ $$
@start
rule item = "a"
@start
rule pair = "(" item item ")"
`

// tsTypedRoutes returns the route of each typed entry point of a generated parser: "direct" when it
// runs a rule function of the typed table (trun), "convert" when it converts the Node result
// (astResult); for parseValue and for each case of ruleValue, by the ID of its rule.
func tsTypedRoutes(t *testing.T, src string) map[string]string {
	t.Helper()
	route := func(call string) string {
		switch {
		case strings.HasPrefix(call, "trun("):
			return "direct"
		case strings.HasPrefix(call, "astResult<"):
			return "convert"
		}
		t.Fatalf("an entry point neither builds nor converts its value: %s", call)
		return ""
	}
	routes := map[string]string{}
	if m := regexp.MustCompile(`\n    control => (\S+)`).FindStringSubmatch(src[strings.Index(src, "export function parseValueWithOptions("):]); m != nil {
		routes["parseValue"] = route(m[1])
	}
	for _, m := range regexp.MustCompile(`\n    case (\d+): return (\S+)`).FindAllStringSubmatch(src[strings.Index(src, "function ruleValue("):], -1) {
		routes["rule "+m[1]] = route(m[2])
	}
	if len(routes) != 4 {
		t.Fatalf("the entry points of the parser: %v", routes)
	}
	return routes
}

// TestTypedDirectRulesOffConvertsTS checks that typed-direct-rules off generates, in each typed form
// of a TypeScript parser, the parser whose every typed entry point converts its Node result: with the
// converter of Node results (astConvert) and without the typed table (tnseen), so that a typed-only
// parser keeps the Node rules it converts the results of; and that on it builds the values of each
// start rule directly, with the typed table and without the converter, which only a Document keeps:
// its typed values convert the Node results of its parses.
func TestTypedDirectRulesOffConvertsTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest(typedDirectRulesSource)
	if err != nil {
		t.Fatal(err)
	}
	for _, base := range []common.GenOptions{
		{Types: true},
		{Types: true, TypedOnly: true},
		{Types: true, Document: true},
		{Types: true, Recognize: true, Observability: true},
	} {
		gen := func(o common.GenOptions) string {
			t.Helper()
			files, err := codegentest.GenerateTSRaw(g, o)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range files {
				if filepath.Base(f.Path) == "parser.ts" {
					return string(f.Content)
				}
			}
			t.Fatal("no parser.ts")
			return ""
		}
		off := base
		off.NoOpt = codegentest.ConvertIf(true)
		on, offCode := gen(base), gen(off)
		for _, c := range []struct {
			name           string
			code           string
			table, convert bool
		}{{"on", on, true, base.Document}, {"off", offCode, false, true}} {
			if got := strings.Contains(c.code, "const tnseen"); got != c.table {
				t.Errorf("%+v, setting %s: the typed table is present: %v, want %v", base, c.name, got, c.table)
			}
			if got := strings.Contains(c.code, "function astConvert("); got != c.convert {
				t.Errorf("%+v, setting %s: the converter is present: %v, want %v", base, c.name, got, c.convert)
			}
		}
		for name, route := range tsTypedRoutes(t, on) {
			if route != "direct" {
				t.Errorf("%+v: %s converts with the setting on", base, name)
			}
		}
		for name, route := range tsTypedRoutes(t, offCode) {
			if route != "convert" {
				t.Errorf("%+v: %s builds directly with the setting off", base, name)
			}
		}
	}
}

// typedDirectLimitsSource is a typed grammar whose values nest as deep as its input: an Operators Rule
// with parentheses, prefix and infix operators, a left-recursive rule and lists of structs.
const typedDirectLimitsSource = `type Num = node[string]
type Bin = { L Expr; Op node[string]; R Expr }
type Un = { Op node[string]; X Expr }
type Expr ~ Num | Bin | Un
type Call = { F Chain; Args []Expr }
type Chain ~ Num | Call
type Top = { E Expr; C []Chain }
@start
rule main Top = e:expr ws c:(";" ws x:chain => $x)* $$ => Top{E: $e, C: $c.Value}
rule expr Expr = #operators {
    skip ws
    operand num
    operand "(" e:expr ws ")" => $e
    level { infix left [+\-] => Bin{L: $lhs, Op: $op, R: $rhs} }
    level { infix right "^" => Bin{L: $lhs, Op: $op, R: $rhs} }
    level { prefix "-" / "~" => Un{Op: $op, X: $rhs} }
}
rule chain Chain = call / num
rule call Call = f:chain "(" a:(x:expr ws => $x)* ")" => Call{F: $f, Args: $a.Value}
rule num Num = ([0-9]+) #atomic
rule ws = [ \t]*
`

// TestTypedDirectRulesMatchConversionUnderLimits checks the direct route of parseValue against the
// route that converts the Node results, the reference, under the limits of a parse: with the default
// limits, with depth limits below, at and above the nesting of the input, with compute limits that
// stop the parse at several points and with an input limit below the input's length, each parse has
// the same typed value, error and compute units on both routes.
func TestTypedDirectRulesMatchConversionUnderLimits(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript parsers")
	}
	node := tooltest.RequireNode(t)
	g, err := parseTest(typedDirectLimitsSource)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"type": "module"}`+"\n")
	for i, o := range []common.GenOptions{{Types: true}, {Types: true, NoOpt: codegentest.ConvertIf(true)}} {
		b, err := codegentest.GenerateTSBundle(g, o)
		if err != nil {
			t.Fatal(err)
		}
		write(fmt.Sprintf("r%d.ts", i), string(b))
	}
	deep := func(open, leaf, close string, n int) string {
		return strings.Repeat(open, n) + leaf + strings.Repeat(close, n)
	}
	inputs := []string{
		"1", "1+2-3", "2^3^4", "-~1", "1;2(3)(4+5)", "1;2()(3)", "1+", "1;", "(1", "",
		deep("(", "1", ")", 300), deep("-", "1", "", 300), deep("1^", "1", "", 300),
		"1;" + deep("", "2", "(1)", 300), strings.Repeat("1+", 2000) + "1",
	}
	quoted := make([]string, len(inputs))
	for i, s := range inputs {
		quoted[i] = fmt.Sprintf("%q", s)
	}
	write("limits.mjs", `import { Worker, isMainThread } from "node:worker_threads";

if (isMainThread) {
  const w = new Worker(new URL(import.meta.url), { resourceLimits: { stackSizeMb: 256 } });
  w.on("error", (e) => { console.error(e); process.exit(1); });
  w.on("exit", (code) => process.exit(code));
} else {
  const typedJSON = `+codegentest.TSTypedValueJSON+`;
  const inputs = [`+strings.Join(quoted, ", ")+`];
  const limits = [{}, { depth: 2 }, { depth: 40 }, { depth: 299 }, { depth: 400 }, { compute: 1 }, { compute: 30 }, { compute: 300 }, { compute: 3000 }, { input: 3 }];
  const out = [];
  for (const r of [0, 1]) {
    const m = await import("./r" + r + ".ts");
    const lines = [];
    for (const s of inputs) {
      for (const l of limits) {
        const used = { units: 0 };
        let line;
        try {
          const v = m.parseValueWithOptions(s, { unit: m.CodePoints, computeReport: used, limits: l });
          line = typedJSON(m, v.value) + " " + (v.error === null ? "<nil>" : v.error.message);
        } catch (e) {
          line = "thrown: " + e.message;
        }
        lines.push(JSON.stringify(s.length > 40 ? s.slice(0, 40) + "..." : s) + " " + JSON.stringify(l) + ": " + line + " units=" + used.units);
      }
    }
    out.push(lines);
  }
  for (let i = 0; i < out[0].length; i++) {
    if (out[0][i] !== out[1][i]) console.log("direct:  " + out[0][i] + "\nconvert: " + out[1][i]);
  }
  console.log("compared " + out[0].length);
}
`)
	ctx, cancel := codegentest.ChildContext(t, 0)
	defer cancel()
	cmd := childexec.CommandContext(ctx, node, "limits.mjs")
	cmd.Dir = dir
	cmd.WaitDelay = codegentest.ChildWaitDelay
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	want := fmt.Sprintf("compared %d\n", len(inputs)*10)
	if string(out) != want {
		t.Errorf("the routes differ:\n%s", out)
	}
}

// tsPublicationInterrupt cancels parseValue while it hands over its value: the signal reports aborted
// only when the function FN reads it, the publication of the direct route (TParser.tget) or the
// conversion of the Node result (astConvert), each of which observes the signal every 256 steps. The
// parse runs to its end, the value takes more steps than that, and the interruption fails the parse
// as one during the parse does; the same parse without the signal returns the value.
const tsPublicationInterrupt = `
import { parseValueWithOptions, ParseInterruptionError } from "./parser.ts";

const signal = {
  get aborted(): boolean { return (new Error().stack ?? "").includes(FN); },
  reason: "publishing",
} as unknown as AbortSignal;
const input = "ab;" + "x".repeat(600) + ";cd;";
const r = parseValueWithOptions(input, { signal });
const e = r.error;
console.log(r.value === null, e instanceof ParseInterruptionError ? e.kind + " " + String(e.cause) : String(e));
const ok = parseValueWithOptions(input);
console.log(ok.error, JSON.stringify(ok.value).length);
`

// TestParseValuePublicationInterrupted checks, on each route of parseValue, that an interruption while
// the parser hands over the value of a parse fails the parse with it.
func TestParseValuePublicationInterrupted(t *testing.T) {
	t.Parallel()
	g, err := parseTest("@start\nrule main = item* $$\nrule item = xs:[a-z]* \";\" => $xs\n")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []struct {
		name, fn string
		opts     common.GenOptions
	}{{"direct", "tget", common.GenOptions{}}, {"convert", "astConvert", codegentest.ConvertRoute()}} {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			opts := r.opts
			opts.Start, opts.Types = "main", true
			out := codegentest.RunTSGrammarScriptWith(t, g, strings.Replace(tsPublicationInterrupt, "FN", fmt.Sprintf("%q", r.fn), 1), opts)
			if want := "true canceled publishing\nnull "; !strings.HasPrefix(out, want) {
				t.Fatalf("got\n%s\nwant the prefix\n%s", out, want)
			}
		})
	}
}
