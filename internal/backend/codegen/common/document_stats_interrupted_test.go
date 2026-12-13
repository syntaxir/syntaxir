package common_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// interruptedStatsGrammar nests recursive rule calls, in a rule of its own and in an Operators Rule,
// so that the nesting limit stops a call of a rule on a cycle before its body runs and the compute
// limit stops a parse inside a body.
const interruptedStatsGrammar = `@start
rule main = e $$
rule e = "(" e ")" / "[" o "]" / "x"
rule o = #operators {
    operand e
    operand "y"
    level { infix right "^" }
    level { prefix "-" }
    level { postfix "!" }
}`

// interruptedStatsTexts are the texts of TestDocumentStatsAfterInterruption.
var interruptedStatsTexts = []string{"((x))", "(((x)))", "[y^y^y^y]", "[(x)^-y!]"}

// interruptedStatsLimits are the limits of the parses of TestDocumentStatsAfterInterruption, by the
// name each prints: none, the nesting limit 3 and the compute limits 3, 5 and 8.
var interruptedStatsLimits = []struct {
	name  string
	depth uint64
	units uint64
}{{"none", 0, 0}, {"depth3", 3, 0}, {"compute3", 0, 3}, {"compute5", 0, 5}, {"compute8", 0, 8}}

// TestDocumentStatsAfterInterruption requires the statistics of a Document after a parse that a limit
// interrupts, and after the parse without limits that follows it, to be the same on the backends of
// the engine and in the Parse and ParseValue of the generated Go and TypeScript parsers: an
// interrupted parse counts its work up to the interruption, and a call that the nesting limit stops
// evaluates nothing.
func TestDocumentStatsAfterInterruption(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	tooltest.RequireNode(t)
	if testing.Short() {
		t.Skip("builds a generated Go program")
	}
	g, err := parser.Parse(interruptedStatsGrammar)
	if err != nil {
		t.Fatal(err)
	}
	prog := compileBare(t, interruptedStatsGrammar)
	goOut := interruptedStatsGo(t, g)
	tsOut := codegentest.RunTSGrammarScriptWith(t, g, interruptedStatsTS, common.GenOptions{Start: "main", Document: true, Types: true})
	interrupted := 0
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		p, err := engine.NewParser(prog, "main")
		if err != nil {
			t.Fatal(err)
		}
		p = p.OnBackend(b)
		var out strings.Builder
		for _, text := range interruptedStatsTexts {
			for _, l := range interruptedStatsLimits {
				d, err := p.NewDocument(text)
				if err != nil {
					t.Fatal(err)
				}
				_, err = d.Parse(engine.WithLimits(runtime.Limits{Depth: l.depth, Compute: l.units}))
				s := d.Stats()
				fmt.Fprintln(&out, text, l.name, s.Evaluated, s.Reused, s.MemoHits, s.ResumedElements, err != nil)
				if err != nil {
					interrupted++
				}
				_, err = d.Parse()
				s = d.Stats()
				fmt.Fprintln(&out, text, l.name, "retry", s.Evaluated, s.Reused, s.MemoHits, s.ResumedElements, err != nil)
			}
		}
		engineOut := out.String()
		const fields = "text limit evaluated reused memo-hits resumed failed"
		for _, m := range []string{"Parse", "ParseValue"} {
			compareDocumentStats(t, fmt.Sprintf("engine (%v)", b), engineOut, "Go "+m, pick(goOut, m), fields)
			compareDocumentStats(t, fmt.Sprintf("engine (%v)", b), engineOut, "TypeScript "+m, pick(tsOut, m), fields)
		}
	}
	if interrupted == 0 {
		t.Fatal("no limit interrupted a parse")
	}
}

// pick returns the lines of out that begin with the method m, without it.
func pick(out, m string) string {
	var b strings.Builder
	for l := range strings.Lines(out) {
		if rest, ok := strings.CutPrefix(l, m+" "); ok {
			b.WriteString(rest)
		}
	}
	return b.String()
}

// interruptedStatsGo runs the parses of TestDocumentStatsAfterInterruption on Documents of the
// generated Go parser of g, with Parse and with ParseValue, and returns what they print, each line
// after the method.
func interruptedStatsGo(t *testing.T, g *ast.Grammar) string {
	t.Helper()
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "fixture", Start: "main", Document: true, Types: true})
	if err != nil {
		t.Fatal(err)
	}
	var texts, limits []string
	for _, text := range interruptedStatsTexts {
		texts = append(texts, fmt.Sprintf("%q", text))
	}
	for _, l := range interruptedStatsLimits {
		limits = append(limits, fmt.Sprintf("{%q, %d, %d}", l.name, l.depth, l.units))
	}
	main := strings.NewReplacer("TEXTS", strings.Join(texts, ", "), "LIMITS", strings.Join(limits, ", ")).Replace(interruptedStatsMain)
	return runGoMain(t, string(code), main)
}

// interruptedStatsMain is the program of interruptedStatsGo.
const interruptedStatsMain = `package main

import (
	"fmt"

	p "fixture"
)

func main() {
	texts := []string{TEXTS}
	limits := []struct {
		name         string
		depth, units uint64
	}{LIMITS}
	methods := []struct {
		name  string
		parse func(d *p.Document, opts ...p.ParseOption) error
	}{
		{"Parse", func(d *p.Document, opts ...p.ParseOption) error { _, err := d.Parse(opts...); return err }},
		{"ParseValue", func(d *p.Document, opts ...p.ParseOption) error { _, err := d.ParseValue(opts...); return err }},
	}
	for _, m := range methods {
		for _, text := range texts {
			for _, l := range limits {
				d, err := p.NewDocument(text)
				if err != nil {
					panic(err)
				}
				err = m.parse(d, p.WithLimits(p.Limits{Depth: l.depth, Compute: l.units}))
				s := d.Stats()
				fmt.Println(m.name, text, l.name, s.Evaluated, s.Reused, s.MemoHits, s.ResumedElements, err != nil)
				err = m.parse(d)
				s = d.Stats()
				fmt.Println(m.name, text, l.name, "retry", s.Evaluated, s.Reused, s.MemoHits, s.ResumedElements, err != nil)
			}
		}
	}
}
`

// interruptedStatsTS is the script of TestDocumentStatsAfterInterruption for the generated
// TypeScript parser: the parses of interruptedStatsGo, with parse and parseValue.
var interruptedStatsTS = func() string {
	var texts, limits []string
	for _, text := range interruptedStatsTexts {
		texts = append(texts, fmt.Sprintf("%q", text))
	}
	for _, l := range interruptedStatsLimits {
		lim := "{}"
		switch {
		case l.depth != 0:
			lim = fmt.Sprintf("{ depth: %d }", l.depth)
		case l.units != 0:
			lim = fmt.Sprintf("{ compute: %d }", l.units)
		}
		limits = append(limits, fmt.Sprintf("[%q, %s]", l.name, lim))
	}
	return `import { createDocument } from "./parser.ts";
const texts: string[] = [` + strings.Join(texts, ", ") + `];
const limits: [string, object][] = [` + strings.Join(limits, ", ") + `];
for (const m of ["Parse", "ParseValue"]) {
  for (const text of texts) {
    for (const [name, lim] of limits) {
      const d = createDocument(text).document!;
      const run = (o?: object) => (m === "Parse" ? d.parse(o) : d.parseValue(o)).error !== null;
      let failed = run({ limits: lim });
      let s = d.stats();
      console.log(m, text, name, s.evaluated, s.reused, s.memoHits, s.resumedElements, failed);
      failed = run();
      s = d.stats();
      console.log(m, text, name, "retry", s.evaluated, s.reused, s.memoHits, s.resumedElements, failed);
    }
  }
}
`
}()

// missingLimitStatsGrammar inserts missing tokens inside a repetition and an Operators Rule, so that
// a parse with a small missing-token limit stops at the limit.
const missingLimitStatsGrammar = `@start(default)
rule main = (level(e, l1)) (r1 / r2 / r3 / e)*
rule r1 = (x:((("\n" / "a" / [a-b]) ("b" #missing / r1))) => text($x))
@start
rule r2 = "a"
rule r3 = r3 e / r2
rule e = #operators {
    operand r2
    operand "b"
    level l1 { postfix "a" }
    level l2 { postfix "c" }
}`

// TestDocumentStatsAfterMissingTokenLimit requires the statistics of a Document in bytes with the
// missing-token limit 2 to be the same on the backends of the engine and in the generated Go and
// TypeScript parsers after a parse, after an edit, after the parse of the edited text, which the
// limit stops, and after parses of it with the nesting limits 2 to 5.
func TestDocumentStatsAfterMissingTokenLimit(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	tooltest.RequireNode(t)
	if testing.Short() {
		t.Skip("builds a generated Go program")
	}
	g, err := parser.Parse(missingLimitStatsGrammar)
	if err != nil {
		t.Fatal(err)
	}
	const fields = "step evaluated reused memo-hits resumed failed"
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "fixture", Start: "main", Document: true})
	if err != nil {
		t.Fatal(err)
	}
	goOut := runGoMain(t, string(code), missingLimitStatsMain)
	tsOut := codegentest.RunTSGrammarScriptWith(t, g, `import { createDocument, Bytes } from "./parser.ts";
const d = createDocument("a", { unit: Bytes, missingTokens: 2 }).document!;
const show = (step: string, failed: boolean) => { const s = d.stats(); console.log(step, s.evaluated, s.reused, s.memoHits, s.resumedElements, failed); };
show("parse", d.parse().error !== null);
const err = d.edit(1, 1, "baa");
if (err !== null) console.log("edit", String(err));
show("edit", false);
show("reparse", d.parse().error !== null);
for (const n of [2, 3, 4, 5]) show("depth" + n, d.parse({ limits: { depth: n } }).error !== null);
`, common.GenOptions{Start: "main", Document: true})
	prog := compileBare(t, missingLimitStatsGrammar)
	limited := false
	for _, b := range []engine.Backend{engine.Closure, engine.Bytecode, engine.BytecodeIterative} {
		p, err := engine.NewParser(prog, "main")
		if err != nil {
			t.Fatal(err)
		}
		d, err := p.OnBackend(b).NewDocument("a", engine.WithUnit(input.Bytes), engine.WithMissingTokens(2))
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		show := func(step string, failed bool) {
			s := d.Stats()
			fmt.Fprintln(&out, step, s.Evaluated, s.Reused, s.MemoHits, s.ResumedElements, failed)
		}
		_, err = d.Parse()
		show("parse", err != nil)
		if err := d.Edit(1, 1, "baa"); err != nil {
			fmt.Fprintln(&out, "edit", err)
		}
		show("edit", false)
		_, err = d.Parse()
		if err != nil {
			limited = true
		}
		show("reparse", err != nil)
		for n := range uint64(4) {
			_, err = d.Parse(engine.WithLimits(runtime.Limits{Depth: n + 2}))
			show(fmt.Sprint("depth", n+2), err != nil)
		}
		compareDocumentStats(t, fmt.Sprintf("engine (%v)", b), out.String(), "Go", goOut, fields)
		compareDocumentStats(t, fmt.Sprintf("engine (%v)", b), out.String(), "TypeScript", tsOut, fields)
	}
	if !limited {
		t.Fatal("the missing-token limit stopped no parse")
	}
}

// missingLimitStatsMain is the program of TestDocumentStatsAfterMissingTokenLimit for the generated
// Go parser.
const missingLimitStatsMain = `package main

import (
	"fmt"

	p "fixture"
)

func main() {
	d, err := p.NewDocument("a", p.WithUnit(p.Bytes), p.WithMissingTokens(2))
	if err != nil {
		panic(err)
	}
	show := func(step string, failed bool) {
		s := d.Stats()
		fmt.Println(step, s.Evaluated, s.Reused, s.MemoHits, s.ResumedElements, failed)
	}
	_, err = d.Parse()
	show("parse", err != nil)
	if err := d.Edit(1, 1, "baa"); err != nil {
		fmt.Println("edit", err)
	}
	show("edit", false)
	_, err = d.Parse()
	show("reparse", err != nil)
	for n := range uint64(4) {
		_, err = d.Parse(p.WithLimits(p.Limits{Depth: n + 2}))
		show(fmt.Sprint("depth", n+2), err != nil)
	}
}
`

// runGoMain builds the generated Go parser code as the module fixture with the program main and
// returns what the program prints.
func runGoMain(t *testing.T, code, main string) string {
	t.Helper()
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":       codegentest.GoMod("fixture"),
		"parser.go":    code,
		"main/main.go": main,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "run", "./main")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return string(out)
}
