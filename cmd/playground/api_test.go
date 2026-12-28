package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	igen "syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func call[T any](t *testing.T, method string, req any) T {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var v T
	resp := handle(method, b)
	if err := json.Unmarshal(resp, &v); err != nil {
		t.Fatalf("%s: %v: %s", method, err, resp)
	}
	return v
}

const pairs = `type Pair = { Key node[string]; Value node[string] }

@start(default)
rule main = ws ps:pair+ $$ => $ps
rule pair Pair = k:key "=" v:value ";"? ws => Pair{Key: $k, Value: $v}
@start
rule key = [a-z]+ #atomic
rule value = [0-9]+ #atomic
rule ws = [ \t\n]*
`

func TestCompileInfo(t *testing.T) {
	c := call[compileResult](t, "compile", grammarRequest{Grammar: pairs})
	if !c.OK || len(c.Diagnostics) != 0 {
		t.Fatalf("compile failed: %+v", c)
	}
	var names []string
	for _, r := range c.Rules {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, " "); got != "main pair key value ws" {
		t.Errorf("rules = %s", got)
	}
	if c.Rules[1].Type != "Pair" || c.Rules[1].Line != 5 || c.Rules[1].Col != 1 {
		t.Errorf("pair = %+v", c.Rules[1])
	}
	// Only the rules marked @start can begin a parse.
	for i, want := range []bool{true, false, true, false, false} {
		if c.Rules[i].Start != want {
			t.Errorf("rule %s: start = %t, want %t", c.Rules[i].Name, c.Rules[i].Start, want)
		}
	}
	if len(c.Types) != 1 || c.Types[0].Kind != "struct" || c.Types[0].Spec != "{ Key node[string]; Value node[string] }" {
		t.Errorf("types = %+v", c.Types)
	}
	if c.Start != "main" {
		t.Errorf("start = %q", c.Start)
	}
}

func TestCompileDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		src        string
		line, col  int
		msgContain string
	}{
		{"rule main = (", 1, 14, "expected an expression, found end of file"},
		{"@start\nrule main = other", 2, 13, "undefined rule other"},
		{"rule main = \"a\"", 1, 1, "the grammar has no start rule"},
		{"", 0, 0, "the grammar has no start rule"},
	} {
		c := call[compileResult](t, "compile", grammarRequest{Grammar: tc.src})
		if c.OK || len(c.Diagnostics) == 0 {
			t.Errorf("%q: no diagnostics: %+v", tc.src, c)
			continue
		}
		d := c.Diagnostics[0]
		if d.Line != tc.line || d.Col != tc.col || !strings.Contains(d.Message, tc.msgContain) {
			t.Errorf("%q: diagnostic = %+v", tc.src, d)
		}
	}
}

// TestParseNamedNodeTypes checks that the S-expression names the type of a node of a named node
// type, as sxir parse -f sexpr does, and that a plain node[string] stays bare.
func TestParseNamedNodeTypes(t *testing.T) {
	const named = `type Ident = node[string]
type Out = { Id Ident; Plain node[string] }
@start
rule main Out = id:ident "," plain:digits $$ => Out{Id: $id, Plain: $plain}
rule ident Ident = [a-z]+ #atomic
rule digits = [0-9]+ #atomic
`
	r := call[parseResult](t, "parse", parseRequest{Grammar: named, Input: "ab,12"})
	if want := `Out{Id: Ident("ab"), Plain: "12"}`; !r.Matched || r.SExpr != want {
		t.Errorf("sexpr = %s, matched %t", r.SExpr, r.Matched)
	}
}

func TestParse(t *testing.T) {
	r := call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "abc=12; d=3"})
	if !r.Matched || len(r.Errors) != 0 || r.Error != "" {
		t.Fatalf("parse failed: %+v", r)
	}
	if want := `[Pair{Key: "abc", Value: "12"} Pair{Key: "d", Value: "3"}]`; r.SExpr != want {
		t.Errorf("sexpr = %s", r.SExpr)
	}
	if !strings.HasPrefix(r.JSON, "{\n  \"start\": 0,\n  \"end\": 11,\n  \"value\": [") || r.Nodes != 7 {
		t.Errorf("json = %s, nodes = %d", r.JSON, r.Nodes)
	}

	// Source information adds the rules and capture names, as sxir parse -source-info does.
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "abc=12; d=3", SourceInfo: true})
	if want := `[Pair{Key: "abc"@key, Value: "12"@value} Pair{Key: "d"@key, Value: "3"@value}]`; r.SExpr != want {
		t.Errorf("source info sexpr = %s", r.SExpr)
	}
	if !strings.Contains(r.JSON, `"rule": "key"`) {
		t.Errorf("source info json = %s", r.JSON)
	}

	// Default values drop the actions, so the tree is the default node tree.
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "abc=12; d=3", DefaultValue: true})
	if !r.Matched || r.Error != "" || r.SExpr == "" || strings.Contains(r.SExpr, "Pair{") {
		t.Errorf("default value: %+v", r)
	}
	again := call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "abc=12; d=3", DefaultValue: true, SourceInfo: true})
	if again.SExpr == "" || strings.Contains(again.SExpr, "Pair{") || again.SExpr == r.SExpr {
		t.Errorf("default value with source info: %s", again.SExpr)
	}

	// A syntax error.
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "abc=x"})
	if r.Matched || len(r.Errors) != 1 || r.JSON != "" {
		t.Fatalf("expected one error: %+v", r)
	}
	if e := r.Errors[0]; e.Pos != 4 || e.Line != 1 || e.Col != 5 || e.Message != "syntax error: expected [0-9]" {
		t.Errorf("error = %+v", e)
	}

	// Another start rule, recognition, byte positions and a backend.
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "あ", Start: "key", Recognize: true})
	if r.Start != "key" || r.Matched || len(r.Errors) != 1 {
		t.Errorf("recognize key: %+v", r)
	}
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "abc", Start: "key", Recognize: true, Backend: "bytecode-iterative"})
	if !r.Matched || r.JSON != "" || len(r.Errors) != 0 {
		t.Errorf("recognize ok: %+v", r)
	}
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "x=1;\nyy=", Unit: "bytes", Backend: "bytecode"})
	if len(r.Errors) != 1 || r.Errors[0].Pos != 8 || r.Errors[0].Line != 2 || r.Errors[0].Col != 4 {
		t.Errorf("bytes: %+v", r)
	}
	// An unknown start rule is an error, not a silent fallback to the default.
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "a=1", Start: "nope"})
	if r.Start != "" || r.Matched || r.Error != "rule nope is not defined" || !r.Compile.OK {
		t.Errorf("unknown start: %+v", r)
	}
	g := call[generateResult](t, "generate", generateRequest{Grammar: pairs, Start: "nope"})
	if g.Code != "" || len(g.Diagnostics) != 1 || g.Diagnostics[0].Message != "rule nope is not defined" {
		t.Errorf("generate with an unknown start: %+v", g)
	}
	// A rule that is not marked @start cannot begin a parse.
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "a=1", Start: "pair"})
	if r.Start != "" || r.Matched || r.Error != "rule pair is not a start rule; parsing can begin only at a rule marked @start" || !r.Compile.OK {
		t.Errorf("not a start rule: %+v", r)
	}
	g = call[generateResult](t, "generate", generateRequest{Grammar: pairs, Start: "pair"})
	if g.Code != "" || len(g.Diagnostics) != 1 || g.Diagnostics[0].Message != "rule pair is not a start rule; parsing can begin only at a rule marked @start" {
		t.Errorf("generate with a rule that is not a start rule: %+v", g)
	}
	// An empty start rule selects the rule marked @start(default), wherever it is.
	r = call[parseResult](t, "parse", parseRequest{Grammar: "@start\nrule a = \"x\"\n@start(default)\nrule b = \"y\"", Input: "y"})
	if r.Start != "b" || !r.Matched {
		t.Errorf("default start: %+v", r)
	}
	r = call[parseResult](t, "parse", parseRequest{Grammar: "@start\nrule a = \"x\"\nrule b = \"y\"", Input: "x"})
	if r.Start != "a" || !r.Matched {
		t.Errorf("only start: %+v", r)
	}
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "a=1", Backend: "nope"})
	if !strings.Contains(r.Error, "unknown backend") {
		t.Errorf("bad backend: %+v", r)
	}
}

func TestParseRecovered(t *testing.T) {
	src := `@start
rule main = stmt* $$
rule stmt = s:([a-z]+ ";") #recover(skip=[^;]+ ";") => $s
`
	r := call[parseResult](t, "parse", parseRequest{Grammar: src, Input: "ab;1;cd;"})
	// The errors are that of the strict pass, at which the repetition could also have ended, and
	// then the recovered one.
	if !r.Matched || !r.Recovered || len(r.Errors) != 2 || r.SExpr == "" {
		t.Fatalf("recovered: %+v", r)
	}
	if strict, recovered := r.Errors[0], r.Errors[1]; strict.Pos != 3 || recovered.Pos != 3 ||
		!slices.Contains(strict.Expected, "end of input") || slices.Contains(recovered.Expected, "end of input") {
		t.Errorf("errors = %+v", r.Errors)
	}
	// The recovered one expects nothing that the strict one does not, so it is of the same mistake.
	if r.Errors[0].Repeats || !r.Errors[1].Repeats {
		t.Errorf("repeats = %+v", r.Errors)
	}
	if r.Pass != "recovery" {
		t.Errorf("pass %q, want recovery", r.Pass)
	}
	for _, req := range []parseRequest{{Grammar: src, Input: "ab;cd;"}, {Grammar: src, Input: "ab;1;cd;", NoRecovery: true}} {
		if r := call[parseResult](t, "parse", req); r.Pass != "" {
			t.Errorf("%+v: pass %q without a recovery pass", req, r.Pass)
		}
	}
}

func TestFormatAndGenerate(t *testing.T) {
	f := call[formatResult](t, "format", grammarRequest{Grammar: "rule main = \"a\" // c\n"})
	if f.Formatted != "rule main = \"a\" // c\n" {
		t.Errorf("formatted = %q", f.Formatted)
	}
	f = call[formatResult](t, "format", grammarRequest{Grammar: "def ="})
	if len(f.Diagnostics) == 0 || f.Formatted != "" {
		t.Errorf("format error: %+v", f)
	}
	g := call[generateResult](t, "generate", generateRequest{Grammar: pairs, Package: "pairs", Types: true})
	if !strings.Contains(g.Code, "package pairs") || !strings.Contains(g.Code, "func ParseValue(") {
		t.Errorf("generated code lacks package or ParseValue: %.200s %+v", g.Code, g.Diagnostics)
	}
	// Each file is also given on its own, to be saved: the displayed text joins them under banners.
	if len(g.Files) != 3 || g.Files[0].Path != "parser.go" || g.Files[1].Path != "api.go" || g.Files[2].Path != "types/types.go" {
		t.Fatalf("generated files = %+v", g.Files)
	}
	for _, f := range g.Files {
		pkg := "package pairs\n"
		if f.Path == "types/types.go" {
			pkg = "package types\n"
		}
		if !strings.HasPrefix(f.Content, igen.HeaderPrefix) || !strings.Contains(f.Content, pkg) || strings.Contains(f.Content, "// =====") {
			t.Errorf("%s is not a source file of the package: %.200s", f.Path, f.Content)
		}
	}
	ts := call[generateResult](t, "generate", generateRequest{Grammar: pairs, Language: "typescript"})
	if len(ts.Files) != 2 || ts.Files[0].Path != "lib.ts" || ts.Files[1].Path != "parser.ts" {
		t.Fatalf("TypeScript files = %+v", ts.Files)
	}
	for _, f := range ts.Files {
		if !strings.HasPrefix(f.Content, igen.HeaderPrefix) || strings.Contains(f.Content, "// =====") || !strings.Contains(ts.Code, "// ===== "+f.Path+" =====") {
			t.Errorf("%s is not a source file of the parser: %.200s", f.Path, f.Content)
		}
	}
	if i, j := strings.Index(ts.Code, "// ===== parser.ts ====="), strings.Index(ts.Code, "// ===== lib.ts ====="); i < 0 || j < i {
		t.Errorf("the combined view must show parser.ts before lib.ts (%d, %d)", i, j)
	}
	typed := call[generateResult](t, "generate", generateRequest{Grammar: pairs, Language: "typescript", Types: true})
	if len(typed.Files) != 3 || typed.Files[2].Path != "types.ts" {
		t.Errorf("typed TypeScript files = %+v", typed.Files)
	}
}

func TestBadRequests(t *testing.T) {
	for _, tc := range []struct{ method, req string }{
		{"nope", "{}"},
		{"parse", "{"},
	} {
		var v map[string]any
		if err := json.Unmarshal(handle(tc.method, []byte(tc.req)), &v); err != nil || v["error"] == nil {
			t.Errorf("%s %s: %v %v", tc.method, tc.req, v, err)
		}
	}
	v := call[versionResult](t, "version", nil)
	if !strings.HasPrefix(v.Go, "go") {
		t.Errorf("version = %+v", v)
	}
}

// A request that names no backend runs on bytecode, whose use of the browser's stack does not grow
// with the nesting of a rule's expressions. The backends give the same results, so the test reads
// the rule calls that the parse makes, which differ: closure skips a rule that cannot match the
// next character without calling it.
func TestDefaultBackend(t *testing.T) {
	grammar, err := os.ReadFile("../../testdata/grammars/json/json.sxir")
	if err != nil {
		t.Fatal(err)
	}
	p := compileSource(string(grammar)).parser
	calls := func(backend string) string {
		opts, err := parseOptions(parseRequest{Backend: backend})
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		opts = append(opts, engine.WithTrace(func(e engine.TraceEvent) { fmt.Fprintln(&b, e.Kind, e.Rule, e.Pos) }))
		if _, err := p.Parse("[1]", opts...); err != nil {
			t.Fatal(err)
		}
		return b.String()
	}
	byDefault, bytecode, closure := calls(""), calls("bytecode"), calls("closure")
	if bytecode == closure {
		t.Fatal("the two backends make the same calls, so this test cannot tell them apart")
	}
	if byDefault != bytecode {
		t.Errorf("a request with no backend made these calls, not those of bytecode:\n%s", byDefault)
	}
}

// The tree is encoded without recursion, as the same bytes that sxir parse prints with an indented
// json.Encoder.
func TestTreeJSON(t *testing.T) {
	type source struct {
		grammar, input string
		fails          bool // an example of a failing parse, which may have no tree
	}
	read := func(path string) string {
		b, err := os.ReadFile(filepath.Join("../..", path))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	sources := []source{
		// Text that JSON escapes, and brackets and separators inside strings.
		{grammar: "@start\nrule main = .*\n", input: "<a href=\"x\">&amp;\\ {[,:]} \u2028\u2029\x00\x1f\t é 漢"},
		{grammar: "@start\nrule main = (\"\")* $$\n"},
		{grammar: "@start\nrule main = xs:\"a\"* => $xs\n"},
		{grammar: "type T = {}\n@start\nrule main T = \"a\" => T{}\n", input: "a"},
	}
	for line := range strings.Lines(read("cmd/playground/examples.txt")) {
		if f := strings.Fields(line); len(f) > 2 && !strings.HasPrefix(f[0], "#") {
			sources = append(sources, source{read(f[1]), read(f[2]), strings.HasSuffix(f[0], "-error")})
		}
	}
	for _, src := range sources {
		c := compileSource(src.grammar)
		if c.parser == nil {
			t.Fatalf("%q: %+v", src.grammar, c.info.Diagnostics)
		}
		for _, sourceInfo := range []bool{false, true} {
			p := c.parser
			if sourceInfo {
				var err error
				if p, err = c.variantParser(compileVariant{sourceInfo: true}); err != nil {
					t.Fatal(err)
				}
			}
			node, err := p.Parse(src.input)
			if !node.IsValid() {
				if src.fails {
					continue
				}
				t.Fatalf("%q: no tree: %v", src.grammar, err)
			}
			var want bytes.Buffer
			enc := json.NewEncoder(&want)
			enc.SetIndent("", "  ")
			if err := enc.Encode(node); err != nil {
				t.Fatal(err)
			}
			got, err := treeJSON(node)
			if err != nil || got+"\n" != want.String() {
				t.Errorf("%q on %q: %v\ngot  %s\nwant %s", src.grammar, src.input, err, got, want.String())
			}
		}
	}
}

// A tree is encoded as JSON and as an S-expression without recursion: in the browser, the stack
// cannot hold a call for each level. The test encodes deep trees on a goroutine whose stack cannot
// hold them either, so an encoding that recurses stops the test binary with a stack overflow.
func TestEncodingDoesNotRecurse(t *testing.T) {
	const levels = 1000
	var nodes []value.Node
	for _, src := range []struct {
		grammar, input string
		sourceInfo     bool
	}{
		{grammar: "@start\nrule main = \"a\" main?\n", input: strings.Repeat("a", levels)},
		// A capture in a lookahead is written beside the elements of its node.
		{grammar: "@start\nrule top = &(x:main) .*\nrule main = \"a\" &(x:main) / \"b\"\n", input: strings.Repeat("a", levels) + "b", sourceInfo: true},
	} {
		p, err := compileSource(src.grammar).variantParser(compileVariant{sourceInfo: src.sourceInfo})
		if err != nil {
			t.Fatal(err)
		}
		node, err := p.Parse(src.input)
		if err != nil {
			t.Fatal(err)
		}
		// The size of the indented JSON grows with the nodes and the depth, so a tree much larger than
		// this one must not be encoded.
		if count, depth, ok := measureTree(node); !ok || depth < levels || count > 8*levels {
			t.Fatalf("%q: %d nodes, %d levels deep, want a chain of %d levels", src.grammar, count, depth, levels)
		}
		nodes = append(nodes, node)
	}
	// A graph built by hand may hold lists in lists to any depth.
	var list any = "x"
	for range levels {
		list = []any{list}
	}
	box := new(valueimpl.Node)
	*box.D() = valueimpl.NewData(valueimpl.BoxKind, 0, 0, 0).WithBox(list)
	nodes = append(nodes, value.NodeOf(box))
	if want, got := strings.Repeat("[", levels)+`"x"`+strings.Repeat("]", levels), value.NodeOf(box).String(); got != want {
		t.Fatalf("nested lists print as %.100q", got)
	}
	// The indented JSON of these trees is larger than the playground writes.
	defer func(n int) { maxJSONBytes = n }(maxJSONBytes)
	maxJSONBytes = 1 << 30
	defer debug.SetMaxStack(debug.SetMaxStack(128 << 10))
	done := make(chan error)
	go func() {
		var errs []error
		for _, node := range nodes {
			_, err := treeJSON(node)
			errs = append(errs, err)
			_ = node.String()
		}
		done <- errors.Join(errs...)
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// With source information, a capture of an element names it by its path, so the element is one node
// of the tree. Captures do not change the count, the depth or, therefore, what the limit refuses.
func TestMeasureTreeWithCaptures(t *testing.T) {
	input := strings.Repeat("a", 20)
	measure := func(grammar string) (int, int) {
		r := call[parseResult](t, "parse", parseRequest{Grammar: grammar, Input: input, SourceInfo: true})
		if !r.Matched || r.Error != "" {
			t.Fatalf("%q: %+v", grammar, r)
		}
		return r.Nodes, r.Depth
	}
	for _, g := range []struct{ plain, captured string }{
		{`"a" main?`, `"a" x:main?`},
		// An element of a tuple nested in the node's tuple.
		{`"a" ("" main)?`, `"a" ("" x:main)?`},
	} {
		nodes, depth := measure("@start\nrule main = " + g.plain + "\n")
		gotNodes, gotDepth := measure("@start\nrule main = " + g.captured + "\n")
		if gotNodes != nodes || gotDepth != depth {
			t.Errorf("%s: %d nodes %d levels, want those of %s: %d and %d", g.captured, gotNodes, gotDepth, g.plain, nodes, depth)
		}
	}
}

// The depth does not bound the size of the output: an action that uses a value twice has it written
// twice, so the output doubles with each level. The playground refuses a tree of too many values, or
// whose JSON is too large, instead of writing it.
func TestOutputLimits(t *testing.T) {
	for _, tc := range []struct{ name, grammar, input, want string }{
		{
			name:    "a node used twice",
			grammar: "type P = {A _; B _}\n@start\nrule main P = \"a\" x:main? => P{A: $x, B: $x}\n",
			input:   strings.Repeat("a", 60), // 2^60 copies, so the count has to stop at the limit
			want:    "output too large: more than 200000 values",
		},
		{
			name:    "a long string used twice at each level",
			grammar: "type P = {A _; B _; S string}\n@start\nrule main P = \"a\" s:blob x:main? => P{A: $x, B: $x, S: text($s)}\nrule blob = \"(\" [^)]* \")\"\n",
			input:   strings.Repeat("a("+strings.Repeat("y", 10_000)+")", 14),
			want:    "output too large: more than 33554432 bytes of JSON",
		},
	} {
		r := call[parseResult](t, "parse", parseRequest{Grammar: tc.grammar, Input: tc.input})
		if !r.Matched || r.JSON != "" || r.SExpr != "" || r.Error != tc.want {
			t.Errorf("%s: matched %v, %d bytes of JSON, error %q, want %q; diagnostics %v", tc.name, r.Matched, len(r.JSON), r.Error, tc.want, r.Compile.Diagnostics)
		}
	}
}

// A recovered parse keeps its syntax errors when its tree is too large to write.
func TestOutputLimitKeepsErrors(t *testing.T) {
	defer func(n int) { maxJSONBytes = n }(maxJSONBytes)
	maxJSONBytes = 16
	src := `@start
rule main = stmt* $$
rule stmt = s:([a-z]+ ";") #recover(skip=[^;]+ ";") => $s
`
	r := call[parseResult](t, "parse", parseRequest{Grammar: src, Input: "ab;1;cd;"})
	if !strings.HasPrefix(r.Error, "output too large") || r.JSON != "" || !r.Matched || !r.Recovered || len(r.Errors) != 1 {
		t.Fatalf("recovered: %+v", r)
	}
}

// Missing elements and fields are written, as null and nil, so they count toward the limit.
func TestMeasureTreeCountsMissing(t *testing.T) {
	elements := new(valueimpl.Node)
	*elements.D() = valueimpl.NewElems(valueimpl.ListValueKind, 0, 0, []*valueimpl.Node{nil, nil, nil}, 0)
	fields := new(valueimpl.Node)
	*fields.D() = valueimpl.NewData(valueimpl.KindOf("P", ""), 0, 0, 0).WithFields(valueimpl.Fields{
		{Name: "A", Value: (*valueimpl.Node)(nil)}, {Name: "B", Value: (*valueimpl.Node)(nil)}, {Name: "C", Value: (*valueimpl.Node)(nil)},
	})
	defer func(n int) { maxValues = n }(maxValues)
	for name, n := range map[string]*valueimpl.Node{"elements": elements, "fields": fields} {
		for most, want := range map[int]bool{3: false, 4: true} {
			maxValues = most
			if _, _, ok := measureTree(value.NodeOf(n)); ok != want {
				t.Errorf("%s, at most %d values: ok %v, want %v", name, most, ok, want)
			}
		}
	}
}

// The limit on the bytes of JSON applies while the compact JSON is written, not only to the indented
// text: writing stops before the value that follows, which JSON cannot encode.
func TestOutputLimitStopsWriting(t *testing.T) {
	box := new(valueimpl.Node)
	*box.D() = valueimpl.NewData(valueimpl.BoxKind, 0, 0, 0).WithBox([]any{strings.Repeat("y", 4096), math.NaN()})
	defer func(n int) { maxJSONBytes = n }(maxJSONBytes)
	maxJSONBytes = 1 << 10
	if _, err := treeJSON(value.NodeOf(box)); err == nil || !strings.HasPrefix(err.Error(), "output too large") {
		t.Errorf("error %v, want output too large", err)
	}
	// And to the indented text when the compact JSON fits: 21 bytes here, more than 50 indented.
	*box.D() = box.D().WithBox([]any{1, 1, 1, 1, 1, 1, 1, 1, 1, 1})
	maxJSONBytes = 32
	if _, err := treeJSON(value.NodeOf(box)); err == nil || !strings.HasPrefix(err.Error(), "output too large") {
		t.Errorf("indented: error %v, want output too large", err)
	}
}

func TestDepthLimits(t *testing.T) {
	defer func(d uint64, td int) { maxDepth, maxTreeDepth = d, td }(maxDepth, maxTreeDepth)
	maxDepth, maxTreeDepth = 50, 30
	src := `@start
rule main = value $$
rule value = list / "x"
rule list = "[" value* "]"
`
	nested := func(n int) string { return strings.Repeat("[", n) + "x" + strings.Repeat("]", n) }

	// Rule calls nest too deeply: an engine error, not a crash.
	for _, backend := range []string{"", "closure", "bytecode"} {
		r := call[parseResult](t, "parse", parseRequest{Grammar: src, Input: nested(40), Backend: backend})
		if r.Matched || r.Error != "nesting too deep: more than 50 nested recursive rule calls" {
			t.Errorf("backend %q: %+v", backend, r)
		}
	}
	// The iterative backend is not limited, but the tree is too deep to show.
	r := call[parseResult](t, "parse", parseRequest{Grammar: src, Input: nested(40), Backend: "bytecode-iterative"})
	if !r.Matched || r.JSON != "" || r.SExpr != "" || r.Depth != 82 || r.Nodes != 162 ||
		r.Error != "the tree is nested 82 levels deep, more than the 30 levels the playground can show" {
		t.Errorf("iterative: %+v", r)
	}
	// Within the limits, and with an explicit limit.
	r = call[parseResult](t, "parse", parseRequest{Grammar: src, Input: nested(10)})
	if !r.Matched || r.Error != "" || r.Depth != 22 || r.Nodes != 42 || r.JSON == "" {
		t.Errorf("within the limits: %+v", r)
	}
	r = call[parseResult](t, "parse", parseRequest{Grammar: src, Input: nested(10), MaxDepth: 5})
	if r.Matched || !strings.Contains(r.Error, "more than 5 nested recursive rule calls") {
		t.Errorf("explicit limit: %+v", r)
	}
}

func TestDeepTreeNatively(t *testing.T) {
	// A tree past the native limit is reported, not encoded.
	src := `@start
rule main = value $$
rule value = list / "x"
rule list = "[" value* "]"
`
	n := 3000
	r := call[parseResult](t, "parse", parseRequest{Grammar: src, Input: strings.Repeat("[", n) + "x" + strings.Repeat("]", n), Backend: "bytecode-iterative"})
	if !r.Matched || r.Depth != 2*n+2 || !strings.HasPrefix(r.Error, "the tree is nested 6002 levels deep") {
		t.Errorf("matched %v, depth %d, error %q", r.Matched, r.Depth, r.Error)
	}
}

func TestParseWithoutValue(t *testing.T) {
	// A start rule whose elements are all dropped matches with the node of the empty tuple, and
	// recognition matches without a tree.
	for _, recognize := range []bool{false, true} {
		r := call[parseResult](t, "parse", parseRequest{Grammar: "@start\nrule main = -\"a\"", Input: "a", Recognize: recognize})
		want := "()"
		if recognize {
			want = ""
		}
		if !r.Matched || len(r.Errors) != 0 || r.Error != "" || r.SExpr != want || (r.JSON == "") != recognize {
			t.Errorf("recognize=%v: %+v", recognize, r)
		}
	}
	// So does a recognition that recovered from errors, which reports them.
	src := `@start
rule main = stmt* $$
rule stmt = s:([a-z]+ ";") #recover(skip=[^;]+ ";") => $s
`
	r := call[parseResult](t, "parse", parseRequest{Grammar: src, Input: "ab;1;", Recognize: true})
	if !r.Matched || !r.Recovered || len(r.Errors) != 2 || r.JSON != "" {
		t.Errorf("recognize with recovery: %+v", r)
	}
	// A runtime error is not a match.
	r = call[parseResult](t, "parse", parseRequest{Grammar: "type T = { D int }\n@start\nrule main T = \"a\" => T{D: 1 / 0}", Input: "a"})
	if r.Matched || r.Error == "" {
		t.Errorf("runtime error: %+v", r)
	}
}

func TestParseRuns(t *testing.T) {
	// A request times one parse by default. Runs times that many parses, and the result comes from
	// the first of them, so the runs do not change the tree.
	r := call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "abc=12; d=3"})
	if r.Runs != 1 || r.Micros < 0 {
		t.Errorf("default runs = %d, micros = %d", r.Runs, r.Micros)
	}
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "abc=12; d=3", Runs: 3})
	if !r.Matched || r.Runs != 3 || r.Micros < 0 || r.SExpr != `[Pair{Key: "abc", Value: "12"} Pair{Key: "d", Value: "3"}]` {
		t.Errorf("runs = %+v", r)
	}
	// Runs beyond the limit are capped, and the count reports what was timed.
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "abc=12; d=3", Runs: maxParseRuns + 1})
	if r.Runs != maxParseRuns {
		t.Errorf("capped runs = %d, want %d", r.Runs, maxParseRuns)
	}
	// A failed match is timed too.
	r = call[parseResult](t, "parse", parseRequest{Grammar: pairs, Input: "abc=x", Runs: 2})
	if r.Matched || r.Runs != 2 || len(r.Errors) == 0 {
		t.Errorf("failed runs = %+v", r)
	}
	// The median is the middle value of the sorted durations, and the lower one for an even count.
	for _, tc := range []struct {
		times []int64
		want  int64
	}{
		{[]int64{7}, 7},
		{[]int64{5, 1, 3}, 3},
		{[]int64{9, 2, 4, 1}, 2},
	} {
		if got := medianMicros(tc.times); got != tc.want {
			t.Errorf("medianMicros(%v) = %d, want %d", tc.times, got, tc.want)
		}
	}
}

// The parse request chooses the mode of recovery, as the -missing-tokens and -no-recovery flags do.
func TestRecoveryOptions(t *testing.T) {
	const missing = "@start\nrule main = \"name\" \";\" #missing $$\n"
	const recovering = "@start\nrule main = stmt* $$\nrule stmt = (\"a\" \";\") #recover(skip=[^;]* \";\")\n"
	for _, tc := range []struct {
		name      string
		req       parseRequest
		recovered bool
	}{
		{"strict by default", parseRequest{Grammar: missing, Input: "name"}, false},
		{"insertion", parseRequest{Grammar: missing, Input: "name", MissingTokens: 1}, true},
		{"no recovery over insertion", parseRequest{Grammar: missing, Input: "name", MissingTokens: 1, NoRecovery: true}, false},
		{"recover", parseRequest{Grammar: recovering, Input: "a;b;a;"}, true},
		{"no recovery over recover", parseRequest{Grammar: recovering, Input: "a;b;a;", NoRecovery: true}, false},
	} {
		for _, recognize := range []bool{false, true} {
			tc.req.Recognize = recognize
			res := call[parseResult](t, "parse", tc.req)
			if res.Matched != tc.recovered || res.Recovered != tc.recovered || len(res.Errors) == 0 || res.Error != "" {
				t.Errorf("%s, recognize %t: matched %t, recovered %t, errors %v, error %q; want recovered %t",
					tc.name, recognize, res.Matched, res.Recovered, res.Errors, res.Error, tc.recovered)
			}
		}
	}
	res := call[parseResult](t, "parse", parseRequest{Grammar: missing, Input: "name", MissingTokens: -1})
	if res.Matched || res.Error == "" {
		t.Errorf("a negative limit: %+v", res)
	}
}

// TestVersionRecoveryOptions checks that version says that parse takes the recovery settings, which the
// page offers only with such a binary.
func TestVersionRecoveryOptions(t *testing.T) {
	if !version().RecoveryOptions {
		t.Error("version does not report the recovery settings")
	}
}
