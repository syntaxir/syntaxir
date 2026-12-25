package print_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// blockUnitsOn generates with the setting block-units on.
var blockUnitsOn = map[string]int{common.BlockUnits: 1}

// The per-event forms of the counter that block units replace, as the TypeScript printer prints them
// with the setting off: the add of a terminal's units after its advance, a move of the position, and
// a check that reads only the base.
var (
	perEventAdvance = regexp.MustCompile(`(p\.pos \+= ([^;\n]+);\n)[ \t]*p\.units \+= ([^;\n]+);\n`)
	perEventMove    = regexp.MustCompile(`p\.pos = ([^;\n]+);`)
)

// blockForm returns the parser text off, printed with block units off, in the form that block units
// give it: each advance without the add of its units, each move of the position through jump, and each
// check of the counter with the position. It reports false if an add after an advance adds other
// units than the advance, which the per-event form never prints.
func blockForm(off string) (string, bool) {
	ok := true
	s := perEventAdvance.ReplaceAllStringFunc(off, func(m string) string {
		sub := perEventAdvance.FindStringSubmatch(m)
		if sub[2] != sub[3] {
			ok = false
		}
		return sub[1]
	})
	s = perEventMove.ReplaceAllString(s, "p.jump($1);")
	return strings.ReplaceAll(s, "p.units > p.unitsCheck", "p.units + p.pos > p.unitsCheck"), ok
}

// TestBlockUnitsPrintsThePlanTS checks that the TypeScript printer prints the plan of block units in
// every function of a parser with limit controls, in each mode of generation: the setting is the
// printer's, so the Exec stage and its plan are those of the parser with the setting off, and the
// printed parser must differ from that one only in the form of the counter (Generator.blockUnits). Each
// advance of a terminal adds no units, each move of the position that advances over no input folds
// through jump, each check reads the counter as units + pos, and the grammar declares the form to the
// library once. A printer that ignores the setting, or that prints the plan only in some functions or
// some modes, leaves a per-event form there, which the comparison finds.
func TestBlockUnitsPrintsThePlanTS(t *testing.T) {
	t.Parallel()
	cases := codegentest.Representative(append(codegentest.CorpusWithParsers(t), codegentest.CoreExtraGrammars...))
	cases = append(cases, codegentest.FlagParityCases()...)
	cases = append(cases, codegentest.EqualUnitsCases()...)
	modes := []struct {
		name string
		opts common.GenOptions
	}{
		{"limits", common.GenOptions{}},
		{"recognize", common.GenOptions{Recognize: true}},
		{"types", common.GenOptions{Types: true}},
		{"document", common.GenOptions{Document: true}},
		{"observe", common.GenOptions{Observability: true}},
	}
	type parser struct {
		name string
		g    *ast.Grammar
		opts common.GenOptions
		gen  func(*ast.Grammar, common.GenOptions) ([]common.GeneratedFile, error)
	}
	var parsers []parser
	tsGen := func(g *ast.Grammar, o common.GenOptions) ([]common.GeneratedFile, error) {
		return generateTS(g, o, driver.Options{}, nil)
	}
	for _, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			continue
		}
		for _, m := range modes {
			parsers = append(parsers, parser{c.Name + "/" + m.name, g, m.opts, tsGen})
		}
	}
	for _, src := range []string{streamModeGrammar, codegentest.FoldFailureStreamGrammar} {
		g, err := parseTest(src)
		if err != nil {
			t.Fatal(err)
		}
		parsers = append(parsers, parser{"stream", g, common.GenOptions{Start: "main"}, codegentest.GenerateTSStream})
	}
	compared, moved, advanced, checked := 0, 0, 0, 0
	for _, p := range parsers {
		offFiles, err := p.gen(p.g, p.opts)
		if err != nil {
			continue // a grammar that the mode rejects
		}
		on := p.opts
		on.Opt = blockUnitsOn
		onFiles, err := p.gen(p.g, on)
		if err != nil {
			t.Errorf("%s: block units: %v", p.name, err)
			continue
		}
		if len(onFiles) != len(offFiles) {
			t.Errorf("%s: %d files with block units, %d without", p.name, len(onFiles), len(offFiles))
			continue
		}
		compared++
		for i, f := range offFiles {
			off, got := string(f.Content), string(onFiles[i].Content)
			if f.Path == "parser.ts" {
				const decl = "G.blockUnits = true;\n"
				if strings.Count(got, decl) != 1 {
					t.Errorf("%s: the parser declares block units %d times, want once", p.name, strings.Count(got, decl))
				}
				got = strings.Replace(got, decl, "", 1)
				moved += len(perEventMove.FindAllString(off, -1))
				advanced += len(perEventAdvance.FindAllString(off, -1))
				checked += strings.Count(off, "p.units > p.unitsCheck")
			}
			want, ok := blockForm(off)
			if !ok {
				t.Errorf("%s: %s: an advance adds other units than it advances over", p.name, f.Path)
			}
			if got != want {
				t.Errorf("%s: %s: the parser with block units differs from the plan in more than the form of the counter:\n%s", p.name, f.Path, firstDiff(want, got))
			}
		}
	}
	// The comparison sees the forms it rewrites: the parsers have moves, advances and checks.
	if compared == 0 || moved == 0 || advanced == 0 || checked == 0 {
		t.Fatalf("%d parsers compared, with %d moves, %d advances and %d checks: the comparison sees no form of the counter", compared, moved, advanced, checked)
	}
}

// firstDiff returns the lines around the first line where want and got differ.
func firstDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < len(w) || i < len(g); i++ {
		if i < len(w) && i < len(g) && w[i] == g[i] {
			continue
		}
		at := func(l []string) string {
			lo, hi := max(i-2, 0), min(i+3, len(l))
			if lo >= hi {
				return "(end)"
			}
			return strings.Join(l[lo:hi], "\n")
		}
		return fmt.Sprintf("line %d, want:\n%s\ngot:\n%s", i+1, at(w), at(g))
	}
	return ""
}

// tsBlockBound parses a long input under a small compute limit and prints the units that the limit
// error reports.
const tsBlockBound = `
import { parseWithOptions } from "./parser.ts";
const r = parseWithOptions("ab;".repeat(LINES), { limits: { compute: LIMIT } });
const e = r.error as { kind?: string; used?: number } | null;
console.log(e !== null && e.kind === "compute-limit" ? String(e.used) : "no limit error: " + String(r.error));
`

// TestBlockUnitsCheckBoundTS checks the check that a TypeScript parser generated with block units prints,
// as TestBlockUnitsCheckBound checks that of a Go parser: it reads the counter with the input in the
// position, so a parse past the compute limit stops within the overshoot of the limit (Checks and
// Interruptions, spec/runtime/parsing.md). Its mutant, a check that reads only the base of the counter,
// sees none of the input that the loop's terminals advance over (the loop makes no call and no fold until
// its last iteration fails), so the parse runs on to the check at its end.
func TestBlockUnitsCheckBoundTS(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	g, err := parseTest("@start\nrule main = ([a-z] [a-z] \";\")* $$\n")
	if err != nil {
		t.Fatal(err)
	}
	const (
		lines = 20000 // the parse counts 3 units for each
		limit = 1000
		// bound is the limit with its overshoot, K + B (Checks and Interruptions): K is 4096 for this
		// grammar, and B, the most units between two checks in its loop, is well below the rest.
		bound = limit + 4096 + 64
		check = "p.units + p.pos > p.unitsCheck"
	)
	script := strings.NewReplacer("LINES", strconv.Itoa(lines), "LIMIT", strconv.Itoa(limit)).Replace(tsBlockBound)
	opts := common.GenOptions{Start: "main", Opt: blockUnitsOn}
	used := func(t *testing.T, mutate func(string) string) uint64 {
		t.Helper()
		bundle := func(g *ast.Grammar, o common.GenOptions) ([]byte, error) {
			b, err := codegentest.GenerateTSBundle(g, o)
			if err != nil {
				return nil, err
			}
			if !strings.Contains(string(b), check) {
				t.Fatalf("the parser prints no check of the counter %q", check)
			}
			return []byte(mutate(string(b))), nil
		}
		out := strings.TrimSpace(codegentest.RunTSGrammarScriptBundle(t, g, script, opts, bundle))
		n, err := strconv.ParseUint(out, 10, 64)
		if err != nil {
			t.Fatalf("output %q", out)
		}
		return n
	}
	good := used(t, func(s string) string { return s })
	broken := used(t, func(s string) string { return strings.ReplaceAll(s, check, "p.units > p.unitsCheck") })
	if good <= limit || good > bound {
		t.Errorf("the parse stopped at %d units, want past the limit %d and within %d", good, limit, bound)
	}
	if broken <= bound {
		t.Errorf("the mutant whose check reads only the base stopped at %d units, within the bound %d: the test does not see the check", broken, bound)
	}
}

// tsBlockStreamLiteral feeds each input to a stream under its default compute limit, one byte at a time,
// with the counter set to TARGET before the first literal that the stream matches, and prints how the
// stream ends: ok, syntax or the kind of its interruption. With MUTANT, the counter of the stream reads
// the position inside a literal too.
const tsBlockStreamLiteral = `
import { createStream, StreamParser, Bytes, CodePoints } from "./parser.ts";
const proto = StreamParser.prototype as any;
if (MUTANT) {
  proto.unitsNow = function (this: any): number { return this.blockUnits ? this.units + this.pos : this.units; };
}
for (const m of ["matchLiteral", "matchLiteralFold"]) {
  const orig = proto[m];
  proto[m] = function (this: any, ...args: unknown[]) {
    if (!this.primed) {
      this.primed = true;
      this.units += TARGET - this.unitsNow();
    }
    return orig.apply(this, args);
  };
}
for (const unit of [Bytes, CodePoints]) {
  for (const s of INPUTS as string[]) {
    const input = new TextEncoder().encode(s);
    const { stream, error } = createStream({ unit });
    if (stream === null) throw error;
    for (let i = 0; ; i++) {
      const end = Math.min(i + 1, input.length);
      const r = stream.feed(input.subarray(i, end), end === input.length);
      if (r.state === "waiting") continue;
      const e = r.error as { kind?: string; name?: string } | null;
      console.log(unit + " " + s + " " + (r.state !== "failed" ? "ok" : e !== null && e.kind !== undefined ? e.kind : "syntax"));
      break;
    }
  }
}
`

// TestBlockUnitsStreamLiteralTS checks the literals of a TypeScript stream under block units, as
// TestBlockUnitsStreamTerminalLiteral checks those of the Go library: a literal is one event, which
// happens when it has matched, so the demands that it makes while it compares, which check the counter
// under the default limit of a stream (check 5), compare the counter at its start. With the counter one
// below the default limit before the literal "abc" (case-sensitive, and case-insensitive, which advances
// the position while it compares), the input abx fails with a syntax error and abc with the compute
// limit, in both position units and with block units on and off. The mutant whose counter reads the
// position inside a literal stops abx at the compute limit under block units.
func TestBlockUnitsStreamLiteralTS(t *testing.T) {
	t.Parallel()
	tooltest.RequireNode(t)
	const target = 1<<20 - 1 // one below the default limit of a short input
	inputs := []string{"abx", "abc"}
	want := func(block, mutant, fold bool) string {
		var b strings.Builder
		for _, unit := range []int{1, 0} {
			for _, s := range inputs {
				kind := "compute-limit"
				if s == "abx" && !(block && mutant && fold) {
					kind = "syntax"
				}
				fmt.Fprintf(&b, "%d %s %s\n", unit, s, kind)
			}
		}
		return b.String()
	}
	for _, lit := range []string{`"abc"`, `"abc"i`} {
		fold := strings.HasSuffix(lit, "i")
		g, err := parseTest("rule main = item* #stream $$\nrule item = " + lit + "\n")
		if err != nil {
			t.Fatal(err)
		}
		for _, block := range []bool{false, true} {
			for _, mutant := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/block=%v/mutant=%v", lit, block, mutant), func(t *testing.T) {
					t.Parallel()
					opts := common.GenOptions{Start: "main"}
					if block {
						opts.Opt = blockUnitsOn
					}
					script := strings.NewReplacer("TARGET", strconv.Itoa(target), "MUTANT", strconv.FormatBool(mutant),
						"INPUTS", `["abx", "abc"]`).Replace(tsBlockStreamLiteral)
					got := codegentest.RunTSGrammarScriptBundle(t, g, script, opts, codegentest.GenerateTSStreamBundle)
					if w := want(block, mutant, fold); strings.TrimSpace(got) != strings.TrimSpace(w) {
						t.Errorf("got\n%s\nwant\n%s", got, w)
					}
				})
			}
		}
	}
}
