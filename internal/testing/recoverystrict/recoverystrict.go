// Package recoverystrict holds the strict differential of recovery: on the inputs that a recovering
// grammar accepts without recovering, the parse with recovery enabled and the parse with recovery
// off both give the value and errors that today's engine gives on the grammar G^k, and on the
// inputs that it rejects, the parse with recovery off gives the syntax error of G^k, which leads
// the errors of the parse with recovery enabled (the strict error). G^k is the grammar in
// which every skip s of a #recover is replaced by _|_ s, parsed without insertion. G^k keeps every
// call of G, skips included, so its memoization is that of the strict program where no left call
// in a skip is on a cycle, condition (L) of the proof of strict-first recovery; elsewhere the
// leaders of G^k are those of G and not those of the strict program. The compute units of the
// parses are those of the parse with recovery off, pinned beside; under (L) they are those of G^k
// less what G^k counts at the #recover expressions that fail, its skips _|_ s and their errors,
// which come to no unit. Inputs on which G^k stops at the nesting limit are no part of the
// differential.
//
// The goldens are in testdata/, one JSON object per line: a Header with the revision of the engine
// that gave the results, then a Record per input. hack/recovery-strict-goldens.sh pins the
// results from a revision of the engine before strict-first recovery, by running the generator
// genstrict in a worktree of that revision, and then the units of this checkout's parse with
// recovery off (go test -run TestStrictValid -update-units). EngineCommit is that revision. The
// files of this package other than its tests, and genstrict, use only what that revision has too, so
// that the generator builds there.
//
// The recovered differential (TestRecovered, goldens in testdata/recovered/) is for the inputs that
// G^k rejects: it pins the value, the recovered errors and the units that the same engine gave for
// the grammar as written, with expectations recorded and without, and compares the parse with
// recovery enabled with them.
package recoverystrict

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
	"syntaxir.dev/sxir/pkg/sample"
)

// EngineCommit is the commit whose engine gives the goldens: the last one before strict-first
// recovery. hack/recovery-strict-goldens.sh reads it from this line, and the tests refuse goldens of
// another engine.
const EngineCommit = "5c8e9e172b6a74799a9f177f169bf9d267e9f919"

// A Grammar is a recovering grammar of the differential, in the file at Path from the root of the
// repository, or with the source Src if Path is empty, parsed from the rule Start, or from its
// default start rule if Start is empty. Its candidate inputs are those of its test fixtures
// (Inputs) and Samples inputs generated from G^k. Rejected, if it is not nil, gives more inputs for
// the recovered differential. The other fields state facts of the grammar that the tests need and
// must not take from the engine under test.
type Grammar struct {
	Name, Path, Src, Start string
	Inputs, Rejected       func(root string) ([]string, error)
	Samples                int

	// Recovers is the least number of inputs that the goldens must hold on which the parse recovers.
	Recovers int
	// Infallible says that every #recover of the grammar is around an expression that always
	// succeeds, so that recovery is not enabled for its parses without insertion.
	Infallible bool
	// SkipCycle says that a left call in a skip is on a cycle: condition (L) does not hold.
	SkipCycle bool
	// Stream says that the start rule has a #stream repetition, whose recovery pass resumes after the
	// elements that the strict pass matched and spends no units on them again.
	Stream bool
	// Resumed are inputs whose result with insertion strict-first recovery changes on purpose: the
	// parse that recovers from its start takes another choice before the elements that the strict
	// pass matched.
	Resumed []string
}

// Header is the first line of the goldens of a grammar: the commit of the engine that gave their
// results, a revision before strict-first recovery.
type Header struct {
	Engine string `json:"engine"`
}

// Record is a golden line after the header: an input, with the result and the compute units of its
// parse by G^k (Brief), whether G^k rejects it with a syntax error, and the compute units that the parse of
// the grammar with recovery off spends on it.
type Record struct {
	Source
	Result       string `json:"result,omitempty"`
	ResultBase64 []byte `json:"result_base64,omitempty"` // instead of Result if that is invalid UTF-8
	Rejected     bool   `json:"rejected,omitempty"`
	KUnits       uint64 `json:"kunits"`
	Units        uint64 `json:"units,omitempty"`
}

// Source is the input of a golden line: Plain, or Base64 if it is invalid UTF-8, which a JSON string
// cannot hold. The empty input has neither.
type Source struct {
	Plain  string `json:"input,omitempty"`
	Base64 []byte `json:"input_base64,omitempty"`
}

// SourceOf returns the Source of input.
func SourceOf(input string) Source {
	plain, base64 := split(input)
	return Source{Plain: plain, Base64: base64}
}

// Input returns the input.
func (s Source) Input() string { return s.Plain + string(s.Base64) }

// split returns s as the text of a JSON string, or as bytes if it is invalid UTF-8.
func split(s string) (string, []byte) {
	if utf8.ValidString(s) {
		return s, nil
	}
	return "", []byte(s)
}

// briefLimit is the length of the longest text that Brief keeps.
const briefLimit = 1000

// Brief returns the text that the goldens hold for the rendered result s: s itself, or a digest of it
// if it is longer than briefLimit.
func Brief(s string) string {
	if len(s) <= briefLimit {
		return s
	}
	return digest(s)
}

// digest returns a text that names s: its length and the start of its hash.
func digest(s string) string {
	return fmt.Sprintf("%d bytes, sha256 %.16x", len(s), sha256.Sum256([]byte(s)))
}

// Grammars returns the grammars of the differential, those of the repository whose rules have a
// #recover or a #missing and whose tests give accepted inputs: the recovery corpora, minilang, the
// recovery benchmark, the typed fixtures, the recovery cases of the generated parsers and the
// grammar of SyntaxIR, then missingGrammars and shapeGrammars.
func Grammars(root string) ([]Grammar, error) {
	gs := []Grammar{
		{Name: "recovery-json", Path: "testdata/recovery/json.sxir", Inputs: corpusBases("testdata/recovery/json.txt"), Rejected: corpusMutants("testdata/recovery/json.txt"), Samples: 40},
		{Name: "recovery-cel", Path: "testdata/recovery/cel.sxir", Inputs: corpusBases("testdata/recovery/cel.txt"), Rejected: corpusMutants("testdata/recovery/cel.txt"), Samples: 40},
		{Name: "minilang", Path: "examples/minilang/minilang.sxir", Inputs: textFiles("examples/minilang/testdata/*.txt"), Samples: 40},
		{Name: "budget-recover", Path: "bench/grammars/budget_recover.sxir", Inputs: none, Samples: 40},
		{Name: "sxir", Path: "sxir.sxir", Inputs: sxirInputs, Rejected: sxirMutants, SkipCycle: true, Recovers: 10},
	}
	typed, err := filepath.Glob(filepath.Join(root, "internal/testing/codegentest/testdata/typed/*.sxir"))
	if err != nil {
		return nil, err
	}
	for _, path := range typed {
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if !strings.Contains(string(src), "#recover") && !strings.Contains(string(src), "#missing") {
			continue
		}
		rel, _ := filepath.Rel(root, path)
		name := strings.TrimSuffix(filepath.Base(path), ".sxir")
		gs = append(gs, Grammar{Name: "typed-" + name, Path: rel, Start: "main", Inputs: jsonList(strings.TrimSuffix(rel, ".sxir") + ".json"), Samples: 20,
			Infallible: name == "element_scope_recover"})
	}
	for _, c := range codegentest.TypedRecoveryCases {
		inputs := c.Inputs
		gs = append(gs, Grammar{Name: strings.ReplaceAll(c.Name, "/", "-"), Src: c.Src, Start: "main",
			Inputs: list(inputs...), Samples: 20, Infallible: c.Name == "typed/recovery_dead_skip"})
	}
	return append(append(gs, missingGrammars...), shapeGrammars...), nil
}

// missingGrammars are small grammars for what the grammars of the repository above do not reach:
// missing-token insertion, its limit, invalid UTF-8 in the matched and in the skipped text, and
// recoveries that are all made inside a lookahead.
var missingGrammars = []Grammar{
	{Name: "missing-statements", Start: "main", Src: `rule main = ws stmt* $$
rule stmt = "{" ws stmt* "}" #missing ws / "p" ws num ";" #missing ws
rule num = [0-9]+ ws
rule ws = " "*`,
		Inputs: list("", "p 1;", "{ p 1; }", "{{}}", "p 1", "p 1 p 2", "{ p 1 }", "{ p 1", "{{", "{{{", "{{{{{{{{", "{{{{{{{{{", "{{{{{{{{{ p 1", "p", "}", "{ p }")},
	{Name: "missing-recover", Start: "main", Src: `rule main = item* $$
rule item = ("a" "!" ";" #missing) #recover(skip=[^;]* ";")`,
		Inputs: list("", "a!;", "a!;a!;", "a!", "a!a!", "b;", "a;a!", "a!b;a!", "b", "a!;b")},
	{Name: "missing-left-recursion", Start: "main", Src: `rule main = e $$
rule e = e "+" e2 / e2
rule e2 = "(" e ")" #missing / "a"`,
		Inputs: list("a", "(a)", "a+(a+a)", "(a", "((a", "(a+a", "(a+(a", "a+", "(", "((((((((((a")},
	{Name: "missing-lookahead", Start: "main", Src: `rule main = &token . $$
rule token = ";" #missing`,
		Inputs: list(";", "x", "", ";;")},
	{Name: "invalid-utf8", Start: "main", Src: `rule main = item* $$
rule item = ("<" text ">" ";" #missing) #recover(skip=[^;]* ";")
rule text = [^<>;]*`,
		Inputs: list("<a>;", "<\xff>;", "<\xff>", "<\xffa>\xe2\x82;<a>;", "\xff;<a>", "<\xff;<\xff>", "<é\xc3>;<\xff\xff", "\xff")},
	{Name: "recover-lookahead", Start: "main", Src: `rule main = &token . $$
rule token = "a" #recover(skip="b")`,
		Inputs: list("a", "b", "c", "", "aa", "bb")},
}

func none(string) ([]string, error) { return nil, nil }

// list returns the given inputs.
func list(inputs ...string) func(string) ([]string, error) {
	return func(string) ([]string, error) { return inputs, nil }
}

// corpusBases returns the valid inputs from which a recovery-quality corpus was mutated.
func corpusBases(rel string) func(string) ([]string, error) {
	return func(root string) ([]string, error) {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return nil, err
		}
		var out []string
		for line := range strings.Lines(string(data)) {
			var c struct {
				Base string `json:"base"`
			}
			if err := json.Unmarshal([]byte(line), &c); err != nil {
				return nil, fmt.Errorf("%s: %w", rel, err)
			}
			out = append(out, c.Base)
		}
		return out, nil
	}
}

// textFiles returns the contents of the files that match the pattern, each an input.
func textFiles(pattern string) func(string) ([]string, error) {
	return func(root string) ([]string, error) {
		paths, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			return nil, err
		}
		var out []string
		for _, p := range paths {
			data, err := os.ReadFile(p)
			if err != nil {
				return nil, err
			}
			out = append(out, string(data))
		}
		return out, nil
	}
}

// jsonList returns the inputs of a typed fixture, a JSON list of strings.
func jsonList(rel string) func(string) ([]string, error) {
	return func(root string) ([]string, error) {
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return nil, err
		}
		var out []string
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("%s: %w", rel, err)
		}
		return out, nil
	}
}

// Tree returns the syntax tree of the grammar at root, as written. In a source without attributes, as
// those of the typed fixtures are, every rule is a start rule.
func (g Grammar) Tree(root string) (*ast.Grammar, error) {
	src := g.Src
	if g.Path != "" {
		data, err := os.ReadFile(filepath.Join(root, g.Path))
		if err != nil {
			return nil, err
		}
		src = string(data)
	}
	tree, err := enginetest.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", g.Name, err)
	}
	return tree, nil
}

// Compile compiles the grammar at root, as written when strict is false, and as G^k when it is true.
func (g Grammar) Compile(root string, strict bool) (*engine.Parser, error) {
	tree, err := g.Tree(root)
	if err != nil {
		return nil, err
	}
	if strict {
		Strict(tree, g.SkipCycle)
	}
	p, err := enginetest.Compile(tree, g.Start)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", g.Name, err)
	}
	return p.OnBackend(engine.Closure), nil
}

// Strict turns the grammar tree into G^k: it replaces the skip s of every #recover with _|_ s, which
// fails as _|_ does and keeps the calls of s, and so the memoization of the rules that s calls. With
// skipCycle, for a grammar in which the calls of a skip make leaders that the strict program does
// not have, it leaves out s, and with it those leaders; the results are those of the strict program
// and the units need not be.
func Strict(tree *ast.Grammar, skipCycle bool) {
	visit(tree, func(v any) {
		if r, ok := v.(*ast.Recovery); ok {
			skip := r.Skip
			if skipCycle {
				skip = &ast.Any{SourceInfo: r.SourceInfo}
			}
			r.Skip = &ast.Seq{SourceInfo: r.SourceInfo, Items: []ast.Expr{&ast.Bottom{SourceInfo: r.SourceInfo}, skip}}
		}
	})
}

// Enabled reports whether recovery is enabled for the parses of the grammar at root without insertion
// and for those with it, as its source and Infallible say. Every #recover and #missing of the
// grammars is reached from their start rules.
func (g Grammar) Enabled(root string) (recovery, insertion bool, err error) {
	tree, err := g.Tree(root)
	if err != nil {
		return false, false, err
	}
	visit(tree, func(v any) {
		switch v := v.(type) {
		case *ast.Recovery:
			recovery = !g.Infallible
		case *ast.Attribute:
			insertion = insertion || v.Name == "missing"
		}
	})
	return recovery, insertion || recovery, nil
}

// visit calls f for every pointer that the grammar tree reaches through exported fields, once and
// before what the pointer leads to.
func visit(tree *ast.Grammar, f func(any)) {
	seen := map[uintptr]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() || seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
			f(v.Interface())
			walk(v.Elem())
		case reflect.Interface:
			if !v.IsNil() {
				walk(v.Elem())
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		case reflect.Slice, reflect.Array:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		case reflect.Map:
			for it := v.MapRange(); it.Next(); {
				walk(it.Value())
			}
		}
	}
	walk(reflect.ValueOf(tree))
}

// Parse parses input with p and the options opts, and returns the result and the units spent.
func Parse(p *engine.Parser, input string, opts ...engine.ParseOption) (string, uint64, error) {
	n, units, err := ParseNode(p, input, opts...)
	return ResultText(input, n, err), units, err
}

// ResultText renders the result n and err of a parse of input: as codegentest.ResultJSON does, or,
// if input is invalid UTF-8, whose bytes JSON replaces, as codegentest.NodeViews, the positions of
// the nodes and the text of the error.
func ResultText(input string, n value.Node, err error) string {
	if utf8.ValidString(input) {
		return codegentest.ResultJSON(n, err)
	}
	return fmt.Sprintf("%s at%s err=%v", codegentest.NodeViews(n), spans(n), err)
}

// spans returns the start and end of every node of the tree n, in the order of value.Walk.
func spans(n value.Node) string {
	if !n.IsValid() {
		return ""
	}
	seen := map[value.Node]bool{}
	var b strings.Builder
	err := value.Walk(n, func(v value.WalkVisit) (value.WalkAction, error) {
		if !v.Node.IsValid() || v.Node.Kind() == value.KindValue {
			return value.WalkContinue, nil
		}
		if seen[v.Node] {
			return value.WalkSkip, nil
		}
		seen[v.Node] = true
		fmt.Fprintf(&b, " %d-%d", v.Node.Start(), v.Node.End())
		return value.WalkContinue, nil
	})
	if err != nil {
		b.WriteString(err.Error())
	}
	return b.String()
}

// ParseNode parses input with p and the options opts, and returns its node and the units spent.
func ParseNode(p *engine.Parser, input string, opts ...engine.ParseOption) (value.Node, uint64, error) {
	var units uint64
	n, err := p.Parse(input, append(opts[:len(opts):len(opts)], engine.Use(runtime.WithComputeReport(&units)))...)
	return n, units, err
}

// Oracle returns the golden records of the grammar: the candidate inputs, in order and without
// repeats, with the results and units of G^k and none of the grammar. An input on which G^k stops
// at the nesting limit is left out (Kept).
func (g Grammar) Oracle(root string) ([]Record, error) {
	strict, err := g.Compile(root, true)
	if err != nil {
		return nil, err
	}
	inputs, err := g.candidates(root, strict)
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, in := range inputs {
		result, units, err := Parse(strict, in)
		if !Kept(err) {
			continue
		}
		r := Record{Source: SourceOf(in), Rejected: err != nil, KUnits: units}
		r.Result, r.ResultBase64 = split(Brief(result))
		out = append(out, r)
	}
	return out, nil
}

// candidates returns the candidate inputs of the grammar, whose G^k is strict, in order and without
// repeats. The first of them are also there with invalid UTF-8 added, a byte that starts no
// character in the middle and a cut character at the end.
func (g Grammar) candidates(root string, strict *engine.Parser) ([]string, error) {
	inputs, err := g.Inputs(root)
	if err != nil {
		return nil, err
	}
	if g.Samples > 0 {
		samples, err := sample.Generate(engine.Reference(strict), g.Samples, sample.WithSeed(1), sample.WithMaxLen(200), sample.WithMaxDepth(6))
		if err != nil {
			return nil, fmt.Errorf("%s: samples: %w", g.Name, err)
		}
		inputs = append(slices.Clip(inputs), samples...)
	}
	for _, in := range inputs[:min(len(inputs), 12)] {
		mid := len(in) / 2
		inputs = append(inputs[:len(inputs):len(inputs)], in[:mid]+"\xff"+in[mid:], in+"\xe2\x82")
	}
	seen := map[string]bool{}
	var out []string
	for _, in := range inputs {
		if !seen[in] {
			seen[in] = true
			out = append(out, in)
		}
	}
	return out, nil
}

// Kept reports whether the differential keeps an input on which G^k returns err: every input but
// one on which it stops at the nesting limit, which the differential leaves out.
func Kept(err error) bool {
	var le *runtime.LimitError
	return !errors.As(err, &le) || le.Kind != runtime.LimitDepth
}

// GoldenPath returns the path of the goldens of the grammar in dir.
func (g Grammar) GoldenPath(dir string) string { return filepath.Join(dir, g.Name+".jsonl") }

// WriteRecords writes the header and the records to path, one JSON object per line.
func WriteRecords[R Record | RecoveredRecord](path string, h Header, recs []R) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(h); err != nil {
		return err
	}
	for _, r := range recs {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}
