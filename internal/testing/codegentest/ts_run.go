package codegentest

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/backend/codegen"
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/typescript/print"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// NodeTSArgs are the arguments that run a .ts script of a directory written by writeTSFiles.
func NodeTSArgs(script string, args ...string) []string {
	return append([]string{script}, args...)
}

// TSTypedDAGTypes are the types of a typed result that is a DAG.
const TSTypedDAGTypes = `type Leaf = { Text string }
type Tree ~ Branch | Leaf
type Branch = { Left Tree; Right Tree }
rule leaf Leaf = t:("x") #atomic => Leaf{Text: text($t)}
`

var (
	TSBundleImport = regexp.MustCompile(`(?m)^(?:import|export) (?:type )?(?:\*\s+as \w+|\{[^}]*\}(?: as \w+)?)(?: from "[^"]*")?;\n`)
	TSBundleHeader = regexp.MustCompile(`(?s)\A(?://[^\n]*\n|\n|/\* eslint-disable \*/\n)*`)
)

// HasTypedTS reports whether the grammar has a typed TypeScript parser: a grammar that declares a type
// TypeScript reserves (print.TsReservedTypes) has none.
func HasTypedTS(g *ast.Grammar) bool {
	return !slices.ContainsFunc(g.Types(), func(d ast.TypeDecl) bool { return slices.Contains(print.TsReservedTypes, d.DeclName()) })
}

// GenerateTSBundle generates a TypeScript parser as one module, the way these tests have always run
// it: the three files in one scope (runtime, types, parser), without the imports between them. Test
// hooks append code that reaches the library's internals and parsers' own names this way. The tests
// of the real file split (gents_split_test.go) compile and run the files as they are written.
func GenerateTSBundle(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
	files, err := GenerateTS(g, opts)
	if err != nil {
		return nil, err
	}
	return bundleTS(files), nil
}

// GenerateTSBundleRaw is GenerateTSBundle with the options as given.
func GenerateTSBundleRaw(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
	files, err := GenerateTSRaw(g, opts)
	if err != nil {
		return nil, err
	}
	return bundleTS(files), nil
}

// GenerateTSStreamBundle is GenerateTSBundleRaw for a parser printed as with -stream (GenerateTSStream).
func GenerateTSStreamBundle(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
	files, err := GenerateTSStream(g, opts)
	if err != nil {
		return nil, err
	}
	return bundleTS(files), nil
}

// bundleTS joins the generated files into one module.
func bundleTS(files []common.GeneratedFile) []byte {
	contents := map[string]string{}
	for _, f := range files {
		contents[f.Path] = string(f.Content)
	}
	var b strings.Builder
	b.WriteString(print.TsGeneratedHeader())
	b.WriteString("/* eslint-disable */\n\n")
	for _, name := range []string{"lib.ts", "types.ts", "parser.ts"} {
		src, ok := contents[name]
		if !ok {
			continue // types.ts exists only with opts.Types
		}
		src = TSBundleHeader.ReplaceAllString(src, "")
		src = TSBundleImport.ReplaceAllString(src, "")
		switch name {
		case "types.ts":
			src = regexp.MustCompile(`\bRuntimeNode\b`).ReplaceAllString(src, "Node")
		case "parser.ts":
			src = regexp.MustCompile(`\bTypes\.`).ReplaceAllString(src, "")
			src = regexp.MustCompile(`(?m)^export type \* from [^\n]*\n`).ReplaceAllString(src, "")
		}
		b.WriteString("\n// --- " + name + " ---\n\n")
		b.WriteString(src)
	}
	return []byte(b.String())
}

// TSHarness runs the generated TypeScript parsers g<i>.ts on the inputs in inputs.json and writes
// one JSON line per input, unit and form of the input (bytes, and a string when the input is valid
// UTF-8) to out.jsonl. Given a third argument "units", each line also has the compute units of the
// node parse and of the typed parse of the input, "N/M", with "-" for M when g<i>.ts has no typed
// parse. A fourth argument is the limit of missing tokens (ParseOptions.missingTokens) of every
// parse and recognition, 0 when absent. Given a fifth argument "values", each line of a g<i>.ts with
// a typed parse also has the typed value of the input (parseValue, with the same limit of missing
// tokens), as TSTypedValueJSON writes it, and the message of its error, "<nil>" for none. Given a
// sixth argument "strict", every parse, recognition and Document is strict-only
// (ParseOptions.withoutRecovery). A g<i>.ts with createDocument also parses each input with a
// Document, with the same options, edits it at its start and at its end and back, and parses after
// each edit: doc is the first result that differs from the parse from scratch of the same text, ""
// for none. It parses
// in a worker thread with a large stack, so that nesting reaches the limit of 100,000 rule calls
// (Node's default stack holds far fewer).
const TSHarness = `import { Worker, isMainThread, workerData } from "node:worker_threads";
import { closeSync, openSync, readFileSync, writeSync } from "node:fs";

if (isMainThread) {
  const w = new Worker(new URL(import.meta.url), {
    workerData: { inputs: process.argv[2], out: process.argv[3], units: process.argv[4] === "units", missing: Number(process.argv[5] ?? 0), values: process.argv[6] === "values", strict: process.argv[7] === "strict" },
    resourceLimits: { stackSizeMb: 1024 },
  });
  w.on("error", (e) => {
    console.error(e);
    process.exit(1);
  });
  w.on("exit", (code) => process.exit(code));
} else {
  // The bytes of a string in base64, with the surrogates that stand for invalid bytes (in text
  // of byte mode) as those bytes, so that strings with them can be compared with Go's.
  const bytesOf = (s) => {
    const out = [];
    for (const ch of s) {
      const c = ch.codePointAt(0);
      if (c >= 0xdc80 && c <= 0xdcff) {
        out.push(c & 0xff);
      } else {
        out.push(...Buffer.from(ch, "utf8"));
      }
    }
    return Buffer.from(out).toString("base64");
  };
  const typedJSON = ` + TSTypedValueJSON + `;
  // errText is the text of the error of a parse as the engine writes it: the message of the compute
  // limit of a TypeScript parse names its kind (ParseInterruptionError), the engine's the parse's.
  const errText = (m, e) => e instanceof m.ParseInterruptionError && e.kind === "compute-limit"
    ? e.message.replace(/^compute-limit exceeded: /, "parse compute limit exceeded: ") : e.message;
  const inputs = JSON.parse(readFileSync(workerData.inputs, "utf8"));
  // The limit of missing tokens, an option only when there is one: a grammar without #missing takes none.
  // With strict, every parse is strict-only: the options of every parse are extra.
  const missing = { ...(workerData.missing > 0 ? { missingTokens: workerData.missing } : {}), ...(workerData.strict ? { withoutRecovery: true } : {}) };
  const withOptions = workerData.missing > 0 || workerData.strict;
  const resultText = (m, r) => m.marshal(r.node) + " " + (r.error === null ? "ok" : errText(m, r.error));
  const documentDiff = (m, x, unit, first) => {
    const made = m.createDocument(x, { unit, ...missing });
    if (made.error !== null) {
      return "createDocument: " + made.error.message;
    }
    const d = made.document;
    const diff = (what, want) => {
      const got = resultText(m, d.parse());
      return got === want ? "" : what + ": " + got + ", from scratch " + want;
    };
    let found = diff("the first parse", resultText(m, first));
    const length = unit === m.Bytes ? d.bytes().length : Array.from(d.text()).length;
    for (const [start, end, text] of [[0, 0, "a"], [0, 1, ""], [length, length, "a"], [length, length + 1, ""]]) {
      if (found !== "") {
        break;
      }
      const err = d.edit(start, end, text);
      found = err !== null ? "edit: " + err.message : diff("after the edit " + JSON.stringify([start, end, text]), resultText(m, withOptions ? m.parseWithOptions(d.bytes(), { unit, ...missing }) : m.parse(d.bytes(), unit)));
    }
    return found;
  };
  // An exception of a Document is a result that the parse from scratch does not have.
  const guardedDiff = (m, x, unit, first) => {
    try {
      return documentDiff(m, x, unit, first);
    } catch (e) {
      return "exception: " + String(e);
    }
  };
  const out = openSync(workerData.out, "w");
  for (let i = 0; i < inputs.length; i++) {
    const m = await import("./g" + i + ".ts");
    for (const input of inputs[i]) {
      const bytes = new Uint8Array(Buffer.from(input.b64, "base64"));
      for (const unit of [m.CodePoints, m.Bytes]) {
        const forms = [bytes];
        if (input.valid) {
          forms.push(Buffer.from(bytes).toString("utf8"));
        }
        for (const x of forms) {
          // With units, the parses report their compute units: the node parse and the typed parse,
          // "-" for a parser generated without types.
          const used = { units: 0 }, usedValue = { units: 0 };
          const r = workerData.units ? m.parseWithOptions(x, { unit, computeReport: used, ...missing })
            : withOptions ? m.parseWithOptions(x, { unit, ...missing }) : m.parse(x, unit);
          const typed = workerData.units && typeof m.parseValueWithOptions === "function";
          if (typed) {
            m.parseValueWithOptions(x, { unit, computeReport: usedValue, ...missing });
          }
          const rec = withOptions ? m.recognizeWithOptions(x, { unit, ...missing }) : m.recognize(x, unit);
          // With values, the typed value and its error; "" for a parser generated without types.
          let val = "", verr = "";
          if (workerData.values && typeof m.parseValue === "function") {
            const v = withOptions ? m.parseValueWithOptions(x, { unit, ...missing }) : m.parseValue(x, unit);
            val = typedJSON(m, v.value);
            verr = v.error === null ? "<nil>" : v.error.message;
          }
          writeSync(out, JSON.stringify({
            node: m.marshal(r.node),
            err: r.error === null ? null : errText(m, r.error),
            str: r.node === null ? "" : bytesOf(r.node.toString()),
            rec: rec === null ? "<nil>" : errText(m, rec),
            units: workerData.units ? used.units + "/" + (typed ? usedValue.units : "-") : "",
            val,
            verr,
            doc: typeof m.createDocument === "function" ? guardedDiff(m, x, unit, r) : "",
          }) + "\n");
        }
      }
    }
  }
  closeSync(out);
}
`

// DeepResultJSON returns codegentest.ResultJSON(n, err), also for trees nested too deeply for encoding/json
// (which fails beyond 10,000 levels, and then resultJSON returns ""): it writes the node with
// WriteJSON, which keeps its own stack, and checks that it agrees with resultJSON where that
// succeeds.
func DeepResultJSON(t *testing.T, n value.Node, err error) string {
	var b strings.Builder
	if err != nil {
		e, _ := json.Marshal(err.Error())
		b.WriteString(`{"err":` + string(e) + `,"node":`)
	} else {
		b.WriteString(`{"node":`)
	}
	if err := n.WriteJSON(&b); err != nil {
		t.Fatal(err)
	}
	b.WriteByte('}')
	if std := ResultJSON(n, err); std != "" && std != b.String() {
		t.Fatalf("DeepResultJSON differs from resultJSON:\n %s\n %s", b.String(), std)
	}
	return b.String()
}

// Clip shortens long results for error messages: s around offset at, where it differs from the
// other result.
func Clip(s string, at int) string {
	if len(s) <= 300 {
		return s
	}
	at = min(at, len(s))
	from := max(0, at-100)
	to := min(len(s), at+200)
	return fmt.Sprintf("...(%d bytes)...%s...(%d bytes)", from, s[from:to], len(s)-to)
}

// DiffAt returns the offset of the first difference between a and b.
func DiffAt(a, b string) int {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	return i
}

// RunTSGrammarScript generates the TypeScript parser of g, runs script in Node with it and returns the output.
func RunTSGrammarScript(t *testing.T, g *ast.Grammar, script string) string {
	t.Helper()
	return RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main"})
}

// RunTSGrammarScriptWith is RunTSGrammarScript with the generator options opts.
func RunTSGrammarScriptWith(t *testing.T, g *ast.Grammar, script string, opts common.GenOptions) string {
	t.Helper()
	return runTSGrammarScript(t, g, script, opts, GenerateTSBundle)
}

// RunTSGrammarScriptRaw is RunTSGrammarScriptWith with the options as given: the parser records
// expectations only with opts.Expectations.
func RunTSGrammarScriptRaw(t *testing.T, g *ast.Grammar, script string, opts common.GenOptions) string {
	t.Helper()
	return runTSGrammarScript(t, g, script, opts, GenerateTSBundleRaw)
}

// RunTSGrammarScriptBundle is RunTSGrammarScriptWith with the bundle that bundle generates, such as
// a patched GenerateTSBundle.
func RunTSGrammarScriptBundle(t *testing.T, g *ast.Grammar, script string, opts common.GenOptions, bundle func(*ast.Grammar, common.GenOptions) ([]byte, error)) string {
	t.Helper()
	return runTSGrammarScript(t, g, script, opts, bundle)
}

func runTSGrammarScript(t *testing.T, g *ast.Grammar, script string, opts common.GenOptions, bundle func(*ast.Grammar, common.GenOptions) ([]byte, error)) string {
	t.Helper()
	if testing.Short() {
		t.Skip("runs generated code")
	}
	node := tooltest.RequireNode(t)
	code, err := bundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, content := range map[string]string{"package.json": `{"type": "module"}`, "parser.ts": string(code), "main.ts": script} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := tooltest.NodeOutput(t, node, dir, "main.ts")
	if err != nil {
		t.Fatalf("node: %v\n%s", err, Clip(tooltest.NodeStderr(err), 0))
	}
	return string(out)
}

// TSParsersCorpus generates a TypeScript parser for each case with opts, runs them with the Node
// executable node (and checks their types with tsc if there is one), and compares the results on the
// inputs of the case, in positions of code points and of bytes, with those of the engine.
func TSParsersCorpus(t *testing.T, node string, cases []Case, opts common.GenOptions) {
	t.Helper()
	for _, m := range TSParsersMismatches(t, node, cases, opts, nil) {
		t.Error(m)
	}
}

// TSParsersMismatches is TSParsersCorpus but it returns a description of every result that differs
// from the engine's instead of failing on them, after changing the source of each generated parser
// with mutate (when not nil; the types are then not checked). TSParsersCorpus fails on them; a
// negative control passes a mutation and requires some. With opts.Document, the parses of a Document of each
// input, before and after edits, are also compared with the parses from scratch of the same text.
func TSParsersMismatches(t *testing.T, node string, cases []Case, opts common.GenOptions, mutate func(string) string) []string {
	t.Helper()
	return tsParsersMismatches(t, node, cases, opts, mutate, tsCompare{})
}

// TSParsersUnitsMismatches is TSParsersMismatches that also compares the compute units of each parse
// with the engine's: the parsers are generated with types (opts.Types), and the node parse and the
// typed parse of each input, in each unit and form, must each count the units of the engine's parse.
// A grammar that declares a type TypeScript reserves (print.TsReservedTypes) has no typed TypeScript
// parser, so only its node parse is compared. The parsers must be generated with limit controls.
func TSParsersUnitsMismatches(t *testing.T, node string, cases []Case, opts common.GenOptions, mutate func(string) string) []string {
	t.Helper()
	if opts.Document || opts.NoLimitControls {
		t.Fatal("the units of generated parsers are compared on parses from scratch with limit controls")
	}
	opts.Types = true
	return tsParsersMismatches(t, node, cases, opts, mutate, tsCompare{units: true})
}

// TSParsersInsertionMismatches is TSParsersMismatches for parses and recognitions with the limit of
// missing tokens missing (ParseOptions.missingTokens), which the generated parsers and the engine
// both take. With limit controls (not opts.NoLimitControls) it also compares the compute units, as
// TSParsersUnitsMismatches does; opts.Document is not supported.
func TSParsersInsertionMismatches(t *testing.T, node string, cases []Case, opts common.GenOptions, missing int, mutate func(string) string) []string {
	t.Helper()
	if opts.Document {
		t.Fatal("parses with missing tokens are compared on parses from scratch")
	}
	units := !opts.NoLimitControls
	if units {
		opts.Types = true
	}
	return tsParsersMismatches(t, node, cases, opts, mutate, tsCompare{units: units, missing: missing})
}

// TSParsersRecoveryMismatches is TSParsersMismatches for the parses with recovery options: every
// parse, recognition and Document of the generated parsers and of the engine has the limit of missing
// tokens missing (0 for none) and, with strictOnly, is strict-only (ParseOptions.withoutRecovery,
// WithoutRecovery). Without opts.Document and with limit controls it also compares the compute units,
// as TSParsersUnitsMismatches does; with opts.Document it compares the parses of a Document with the
// parses from scratch, as TSParsersMismatches does.
func TSParsersRecoveryMismatches(t *testing.T, node string, cases []Case, opts common.GenOptions, missing int, strictOnly bool, mutate func(string) string) []string {
	t.Helper()
	units := !opts.NoLimitControls && !opts.Document
	if units {
		opts.Types = true
	}
	return tsParsersMismatches(t, node, cases, opts, mutate, tsCompare{units: units, missing: missing, strict: strictOnly})
}

// TSTypedValuesMismatches is TSParsersMismatches for parsers generated with types (opts.Types) that
// also compares the typed value of each parse (parseValue), in each unit and form of the input, with
// the engine's value, as the TypeScript table of typed values maps it (CanonicalTSMatches), and its
// error with the error of the parse, with the limit of missing tokens missing (0 for none) in every
// parse. A grammar that declares a type TypeScript reserves (print.TsReservedTypes) has no typed
// TypeScript parser and is compared as by TSParsersMismatches.
func TSTypedValuesMismatches(t *testing.T, node string, cases []Case, opts common.GenOptions, missing int, mutate func(string) string) []string {
	t.Helper()
	opts.Types = true
	return tsParsersMismatches(t, node, cases, opts, mutate, tsCompare{values: true, missing: missing})
}

// tsCompare selects what tsParsersShard compares besides the results, the strings and the
// recognitions: the compute units (units), the typed values (values), the limit of missing tokens of
// every parse (missing, 0 for none), and whether every parse is strict-only (strict).
type tsCompare struct {
	units, values, strict bool
	missing               int
}

// tsParsersMismatches runs the cases in shards (Shards), each in a directory of its own, and then
// type-checks the generated files of all shards together: RunTSC batches them, so the check starts
// one tsc run per batch of TSCBatchFiles files, not one per shard. A mutated parser is compared, not
// type-checked.
func tsParsersMismatches(t *testing.T, node string, cases []Case, opts common.GenOptions, mutate func(string) string, cmp tsCompare) []string {
	t.Helper()
	// The shard directories live under root, which outlasts the shards: the one tsc run after
	// them reads the generated files of every shard.
	root := t.TempDir()
	var mu sync.Mutex
	labels := map[string]string{}
	mismatches := Shards(t, cases, func(t *testing.T, part []Case) []string {
		shardLabels, mism := tsParsersShard(t, root, node, part, opts, mutate, cmp)
		mu.Lock()
		maps.Copy(labels, shardLabels)
		mu.Unlock()
		return mism
	})
	if mutate == nil {
		tsc := tooltest.RequireTSC(t)
		// The strictest checks there are, so that the code compiles in any project; ES2021 is the
		// oldest target it supports.
		flags := []string{"--noEmit", "--target", "es2021", "--lib", "es2021", "--strict",
			"--noUnusedLocals", "--noUnusedParameters", "--noImplicitReturns", "--noFallthroughCasesInSwitch",
			"--noImplicitOverride", "--exactOptionalPropertyTypes", "--noUncheckedIndexedAccess",
			"--noPropertyAccessFromIndexSignature", "--erasableSyntaxOnly", "--verbatimModuleSyntax"}
		if opts.Types {
			// The generated files import each other by their names (./lib.ts).
			flags = append(flags, "--allowImportingTsExtensions")
		}
		// The files are absolute paths under root, so any directory runs the check. They are sorted, so
		// that the batches, and the order of the failures, do not depend on the shards' finish order.
		RunTSC(t, tsc, root, flags, slices.Sorted(maps.Keys(labels)), labels)
	}
	return mismatches
}

// tsParsersShard generates the parsers of cases in a directory of its own, runs them with node
// against the engine, and returns the absolute paths of the generated files, each with the name of
// its case, and the mismatches. The directory is made under root, not t.TempDir, so that it outlives
// this shard.
func tsParsersShard(t *testing.T, root, node string, cases []Case, opts common.GenOptions, mutate func(string) string, cmp tsCompare) (map[string]string, []string) {
	t.Helper()
	units, missing := cmp.units, cmp.missing
	dir, err := os.MkdirTemp(root, "shard")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"type": "module"}`+"\n")
	write("harness.mjs", TSHarness)
	type input struct {
		B64   string `json:"b64"`
		Valid bool   `json:"valid"`
	}
	// A want holds, with values, the canonical form of the engine's value (value), whether the engine
	// returned one (accepted), the struct types of the grammar (structs), the zero values of their
	// fields (zeros) and whether the parser is typed (typed).
	type want struct {
		out, str, rec, units string
		value                any
		accepted, typed      bool
		structs              map[string]bool
		zeros                FieldZeros
	}
	var inputs [][]input
	var wants []want
	labels := map[string]string{}
	for i, c := range cases {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		opts.Start, opts.Recognize = "main", true
		name := fmt.Sprintf("g%d.ts", i)
		typed := opts.Types && HasTypedTS(g)
		if typed {
			// The types of a grammar share no scope with the library in the generated files,
			// but would in a bundle (a grammar type R and the library's R): the files are
			// written as generated, into a directory of their own, and g<i>.ts re-exports the
			// parser.
			gen, err := GenerateTS(g, opts)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			pkg := fmt.Sprintf("g%d", i)
			if err := os.Mkdir(filepath.Join(dir, pkg), 0o755); err != nil {
				t.Fatal(err)
			}
			for _, f := range gen {
				code := string(f.Content)
				if mutate != nil {
					code = mutate(code)
				}
				write(pkg+"/"+f.Path, code)
				labels[filepath.Join(dir, pkg, f.Path)] = c.Name
			}
			write(name, "export * from \"./"+pkg+"/parser.ts\";\n")
		} else {
			o := opts
			o.Types = typed
			code, err := GenerateTSBundle(g, o)
			if err != nil {
				t.Fatalf("%s: %v", c.Name, err)
			}
			if mutate != nil {
				code = []byte(mutate(string(code)))
			}
			write(name, string(code))
			labels[filepath.Join(dir, name)] = c.Name
		}
		var in []input
		// The reference projects repetitions as the generated code does, since the projection decides
		// which calls evaluate value-free twins and so the units, and records source information as asked.
		prog := refProgram(t, c.Src, check.Options{SourceInfo: opts.SourceInfo})
		if cmp.strict {
			prog = refStrictProgram(t, c.Src, check.Options{SourceInfo: opts.SourceInfo})
		}
		// The typed values are those of the program with projections, as for the typed Go parsers
		// (generatedTypesMismatches): a projection drops only what no value holds.
		var valueProg ReferenceParse
		structs := map[string]bool{}
		var zeros FieldZeros
		if cmp.values && typed {
			valueProg = refProgram(t, c.Src, check.Options{SourceInfo: opts.SourceInfo})
			zeros = FieldZerosOf(t, c)
			for _, d := range g.Types() {
				if td, ok := d.(*ast.TypeDef); ok && td.Struct() != nil {
					structs[td.Name] = true
				}
			}
		}
		for _, s := range c.Inputs {
			in = append(in, input{base64.StdEncoding.EncodeToString([]byte(s)), utf8.ValidString(s)})
			for _, bytes := range []bool{false, true} {
				var used uint64
				report := (*uint64)(nil)
				if units {
					report = &used
				}
				n, err := prog(s, bytes, false, missing, report)
				w := want{out: DeepResultJSON(t, n, err)}
				if units {
					w.units = fmt.Sprintf("%d/%d", used, used)
					if !typed {
						w.units = fmt.Sprintf("%d/-", used)
					}
				}
				if n.IsValid() {
					w.str = n.String()
				}
				_, err = prog(s, bytes, true, missing, nil)
				w.rec = fmt.Sprint(err)
				if valueProg != nil {
					w.typed, w.structs, w.zeros = true, structs, zeros
					n, _ := valueProg(s, bytes, false, missing, nil)
					if w.accepted = n.IsValid(); w.accepted {
						if w.value, err = canonicalEngineValue(n); err != nil {
							t.Fatalf("%s: input %q: %v", c.Name, s, err)
						}
					}
				}
				wants = append(wants, w)
			}
		}
		inputs = append(inputs, in)
	}
	data, _ := json.Marshal(inputs)
	write("inputs.json", string(data))

	args := []string{"harness.mjs", "inputs.json", "out.jsonl"}
	unitsArg := "-"
	if units {
		unitsArg = "units"
	}
	args = append(args, unitsArg, fmt.Sprint(missing))
	valuesArg := "-"
	if cmp.values {
		valuesArg = "values"
	}
	args = append(args, valuesArg)
	if cmp.strict {
		args = append(args, "strict")
	}
	cmd := childexec.Command(node, args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	f, err := os.Open(filepath.Join(dir, "out.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	results := bufio.NewReader(f)
	var mismatches []string
	k, w := 0, 0
	for _, c := range cases {
		for _, s := range c.Inputs {
			for _, unit := range []string{"codepoints", "bytes"} {
				forms := []string{"bytes"}
				if utf8.ValidString(s) {
					forms = append(forms, "string")
				}
				for _, form := range forms {
					line, err := results.ReadString('\n')
					if err != nil {
						t.Fatalf("got %d results, want more: %v", k, err)
					}
					var got struct {
						Node  string
						Err   *string
						Str   string
						Rec   string
						Units string
						Val   string
						Verr  string
						Doc   string
					}
					if err := json.Unmarshal([]byte(line), &got); err != nil {
						t.Fatalf("%v: %s", err, line)
					}
					k++
					// The result as resultJSON encodes it, with the node as marshal encoded it.
					res := `{"node":` + got.Node + `}`
					if got.Err != nil {
						e, _ := json.Marshal(*got.Err)
						res = `{"err":` + string(e) + `,"node":` + got.Node + `}`
					}
					in := s
					if len(in) > 200 {
						in = in[:200] + "..."
					}
					if res != wants[w].out {
						at := DiffAt(res, wants[w].out)
						mismatches = append(mismatches, fmt.Sprintf("%s (%v, %s): input %q\n generated %s\n engine    %s", c.Name, unit, form, in, Clip(res, at), Clip(wants[w].out, at)))
					}
					str, err := base64.StdEncoding.DecodeString(got.Str)
					if err != nil {
						t.Fatal(err)
					}
					if string(str) != wants[w].str {
						at := DiffAt(string(str), wants[w].str)
						mismatches = append(mismatches, fmt.Sprintf("%s (%v, %s): input %q: String\n generated %s\n engine    %s", c.Name, unit, form, in, Clip(string(str), at), Clip(wants[w].str, at)))
					}
					if got.Doc != "" {
						mismatches = append(mismatches, fmt.Sprintf("%s (%v, %s): input %q: Document: %s", c.Name, unit, form, in, Clip(got.Doc, 0)))
					}
					if got.Rec != wants[w].rec {
						mismatches = append(mismatches, fmt.Sprintf("%s (%v, %s): input %q: recognize\n generated %s\n engine    %s", c.Name, unit, form, in, got.Rec, wants[w].rec))
					}
					if wants[w].typed {
						verr := "<nil>"
						if got.Err != nil {
							verr = *got.Err
						}
						switch {
						case got.Verr != verr:
							mismatches = append(mismatches, fmt.Sprintf("%s (%v, %s): input %q: typed value error\n generated %s\n parse     %s", c.Name, unit, form, in, got.Verr, verr))
						case !wants[w].accepted && got.Val != "null":
							mismatches = append(mismatches, fmt.Sprintf("%s (%v, %s): input %q: typed value %s, want null: the engine returns no value", c.Name, unit, form, in, Clip(got.Val, 0)))
						case wants[w].accepted:
							if err := CanonicalTSMatches(got.Val, wants[w].value, wants[w].structs, wants[w].zeros); err != nil {
								mismatches = append(mismatches, fmt.Sprintf("%s (%v, %s): input %q: typed value %s: %v", c.Name, unit, form, in, Clip(got.Val, 0), err))
							}
						}
					}
					if got.Units != wants[w].units {
						mismatches = append(mismatches, fmt.Sprintf("%s (%v, %s): input %q: units (node/typed)\n generated %s\n engine    %s", c.Name, unit, form, in, got.Units, wants[w].units))
					}
				}
				w++
			}
		}
	}
	t.Logf("compared %d results of %d grammars", k, len(cases))
	if rest, _ := results.ReadString('\n'); rest != "" {
		mismatches = append(mismatches, fmt.Sprintf("got more than %d results", k))
	}
	return labels, mismatches
}

// TSBundles generates a TypeScript parser for each case with opts, concurrently, for TSOutputs.
func TSBundles(t *testing.T, cases []Case, opts common.GenOptions) [][]byte {
	t.Helper()
	opts.Start, opts.Recognize = "main", true
	bundles := make([][]byte, len(cases))
	errs := make([]error, len(cases))
	var wg sync.WaitGroup
	sem := make(chan struct{}, runtime.GOMAXPROCS(0))
	for i, c := range cases {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			g, err := compiletest.Parse(c.Src)
			if err == nil {
				bundles[i], err = GenerateTSBundle(g, opts)
			}
			errs[i] = err
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("%s: %v", cases[i].Name, err)
		}
	}
	return bundles
}

// TSParsersOutputs generates a TypeScript parser for each case with opts, changes the source of
// each with mutate (when not nil), runs them with the Node executable node on the inputs of the
// case as TSParsersCorpus does, and returns the results, one JSON line per input, unit and form.
// Negative controls compare the results of a mutated library with those of the library as it is.
func TSParsersOutputs(t *testing.T, node string, cases []Case, opts common.GenOptions, mutate func(string) string) string {
	t.Helper()
	return TSOutputs(t, node, cases, TSBundles(t, cases, opts), mutate)
}

// TSOutputs is TSParsersOutputs for the parsers that TSBundles generated: a negative control that
// runs many mutations of the same parsers generates them once.
func TSOutputs(t *testing.T, node string, cases []Case, bundles [][]byte, mutate func(string) string) string {
	t.Helper()
	out, _, stopped := TSOutputsWithin(t, node, cases, bundles, mutate, 0, false)
	if stopped {
		t.Fatal("node: stopped before the test's deadline")
	}
	return out
}

// TSOutputsWithin is TSOutputs with the run of Node bounded by limit (none if limit <= 0) and by
// the test's deadline, as ChildContext bounds it, and with units, the compute units of each parse in
// its line (TSHarness), for parsers generated with limit controls. It also returns how long Node ran, and whether
// it was stopped at the bound (a stop at the test's deadline fails the test instead), in which case the results are those written by then. A mutation
// may make the parsers take exponential time; its negative control bounds the run and counts a
// stop as a difference.
func TSOutputsWithin(t *testing.T, node string, cases []Case, bundles [][]byte, mutate func(string) string, limit time.Duration, units bool) (string, time.Duration, bool) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("package.json", `{"type": "module"}`+"\n")
	write("harness.mjs", TSHarness)
	type input struct {
		B64   string `json:"b64"`
		Valid bool   `json:"valid"`
	}
	var inputs [][]input
	for i, c := range cases {
		src := string(bundles[i])
		if mutate != nil {
			src = mutate(src)
		}
		write(fmt.Sprintf("g%d.ts", i), src)
		var in []input
		for _, s := range c.Inputs {
			in = append(in, input{base64.StdEncoding.EncodeToString([]byte(s)), utf8.ValidString(s)})
		}
		inputs = append(inputs, in)
	}
	data, _ := json.Marshal(inputs)
	write("inputs.json", string(data))
	// The bound starts once the child holds its slot of childexec, so that neither it nor elapsed counts
	// the wait for one.
	ctx, cancel := ChildContext(t, 0)
	defer cancel()
	args := []string{"harness.mjs", "inputs.json", "out.jsonl"}
	if units {
		args = append(args, "units")
	}
	cmd := childexec.CommandWithin(ctx, limit, ErrChildBound, node, args...)
	cmd.Dir = dir
	cmd.WaitDelay = ChildWaitDelay
	runOut, runErr := cmd.CombinedOutput()
	elapsed := cmd.Elapsed()
	stopped := runErr != nil && ChildStoppedAtBound(cmd.Context())
	if runErr != nil && !stopped {
		if ctx.Err() != nil {
			t.Fatalf("node: stopped by the test's deadline, not at its bound (%v); raise -timeout\n%s", limit, runOut)
		}
		t.Fatalf("node: %v\n%s", runErr, runOut)
	}
	out, err := os.ReadFile(filepath.Join(dir, "out.jsonl"))
	if err != nil && !stopped {
		t.Fatal(err)
	}
	return string(out), elapsed, stopped
}

// TSLibPatchEnv names the environment variable through which the mutants of the observation tests
// change the library of generated TypeScript parsers: a mutanttest.Edit as JSON, whose File is a
// file of the library (relative to the module root, under internal/backend/codegen/typescript/lib). The
// library reaches generated code embedded in the generator, which the go command's overlay does not
// change, so the tests that run generated TypeScript apply the patch to the code they generate
// (PatchTSLib).
const TSLibPatchEnv = "SXIR_TS_LIB_PATCH"

// MutantOptions returns o for the parsers of a run with a library mutant (TSLibPatchEnv set): without
// the narrowing of the library to the features a parser uses (codegen.UsedFeatures), so that a mutant
// finds the library code it changes even where the grammar does not use it. Without a mutant it
// returns o, and the parsers are the pruned ones that users get.
func MutantOptions(o common.GenOptions) common.GenOptions {
	if os.Getenv(TSLibPatchEnv) != "" {
		o.NoOpt = append(slices.Clip(o.NoOpt), codegen.UsedFeatures)
	}
	return o
}

// PatchTSLib returns the generated TypeScript code src, which holds the library once, changed as
// TSLibPatchEnv says if it is set. It fails t unless Old occurs in src as many times as the edit says
// (mutanttest.Edit.Copies).
func PatchTSLib(t testing.TB, src []byte) []byte {
	t.Helper()
	spec := os.Getenv(TSLibPatchEnv)
	if spec == "" {
		return src
	}
	var m mutanttest.Edit
	if err := json.Unmarshal([]byte(spec), &m); err != nil {
		t.Fatalf("%s: %v", TSLibPatchEnv, err)
	}
	if !strings.HasPrefix(m.File, "internal/backend/codegen/typescript/lib/") {
		t.Fatalf("%s: %s is not a file of the TypeScript library", TSLibPatchEnv, m.File)
	}
	out, err := m.Apply(string(src))
	if err != nil {
		t.Fatalf("%s: in the generated code: %v", TSLibPatchEnv, err)
	}
	return []byte(out)
}

// TSCBatchFiles is the number of files that RunTSC checks in one tsc run. One tsc program over a
// whole corpus needs more heap than Node's default limit (the run dies with "JavaScript heap out
// of memory"), while each file is checked the same in a batch: the files are modules, and tsc
// follows the imports a batch cuts across.
const TSCBatchFiles = 100

// RunTSC runs tsc with flags over files in dir and fails t for each tsc run that fails. The files
// are cut into ceil(len(files)/TSCBatchFiles) batches, the same tsc runs as one batch after another
// would make, and the batches run tscParallel at a time. A batch is the unit of parallelism, so the
// number of tsc processes is the number of batches, however many cores there are. Every batch runs,
// so one failure does not hide the others, and the failures are reported in the order of the files.
// labels names the case of each file, which the failure then names beside the file (nil names none).
func RunTSC(t *testing.T, tsc, dir string, flags, files []string, labels map[string]string) {
	t.Helper()
	var batches [][]string
	for start := 0; start < len(files); start += TSCBatchFiles {
		batches = append(batches, files[start:min(start+TSCBatchFiles, len(files))])
	}
	msgs := make([]string, len(batches))
	sem := make(chan struct{}, tscParallel)
	var wg sync.WaitGroup
	for i, batch := range batches {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			cmd := childexec.Command(tsc, append(append([]string{}, flags...), batch...)...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				msgs[i] = fmt.Sprintf("tsc (%s to %s): %v\n%s", batch[0], batch[len(batch)-1], err, withCases(out, dir, batch, labels))
			}
		}()
	}
	wg.Wait()
	for _, msg := range msgs {
		if msg != "" {
			t.Error(msg)
		}
	}
}

// withCases returns the output of tsc over batch with the case of each file of the batch after its
// path, so that a failure names the case it comes from. tsc runs in dir and prints the paths of the
// files relative to it, so both the absolute and the relative path of a file are replaced.
func withCases(out []byte, dir string, batch []string, labels map[string]string) string {
	var pairs []string
	for _, f := range batch {
		name, ok := labels[f]
		if !ok {
			continue
		}
		label := " (" + name + ")"
		pairs = append(pairs, f, f+label)
		if rel, err := filepath.Rel(dir, f); err == nil {
			pairs = append(pairs, rel, rel+label)
		}
	}
	return strings.NewReplacer(pairs...).Replace(string(out))
}

// tscParallel is the number of tsc runs that RunTSC runs at a time: at most tscMaxParallel, and at
// most the shards that run at a time. A tsc run holds its whole program in memory, so the bound is
// separate from the shard limit: several packages can run their tsc batches at once under go test -p.
var tscParallel = min(shardMax, tscMaxParallel)

// tscMaxParallel is the cap on tsc runs at a time, whatever the number of cores (see tscParallel).
const tscMaxParallel = 4
