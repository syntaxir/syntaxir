// Command playground is the WebAssembly half of the SyntaxIR web playground.
//
// Built with GOOS=js GOARCH=wasm, it installs a global object sxir whose methods take a request
// encoded as JSON and return a response encoded as JSON:
//
//	sxir.compile(req)  -> grammar info and diagnostics          (req: {grammar})
//	sxir.parse(req)    -> tree as JSON and S-expression, errors (req: parseRequest)
//	sxir.format(req)   -> formatted grammar                     (req: {grammar})
//	sxir.generate(req) -> generated Go or TypeScript code       (req: generateRequest)
//	sxir.version(req)  -> versions of Go and of this module
//
// Requests and responses are plain JSON so that the API is easy to call from a Web Worker and from
// Node, and so that it can be tested natively. Everything is implemented with the public sxir and
// grammar packages only; see site/ for the page that uses it.
package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/diagnostic"
	"syntaxir.dev/sxir/internal/driver/entry"
	gensrc "syntaxir.dev/sxir/internal/driver/generate"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/runtime/engine"
	syntaxfmt "syntaxir.dev/sxir/internal/syntax/fmt"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/instrument"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// diagnostic is an error in a grammar. Line and Col are 1-based (Col counts code points) and are 0
// when the error has no position.
type diagnostic struct {
	Line    int    `json:"line"`
	Col     int    `json:"col"`
	Message string `json:"message"`
}

type ruleInfo struct {
	Name string `json:"name"`
	Type string `json:"type,omitempty"` // the declared type, if any
	// Start reports that the rule is marked @start, so parsing may begin at it.
	Start bool `json:"start,omitempty"`
	Line  int  `json:"line"`
	Col   int  `json:"col"`
}

type typeInfo struct {
	Name string `json:"name"`
	Kind string `json:"kind"` // struct, alias or terminal
	Spec string `json:"spec"` // the right-hand side of the definition
	Line int    `json:"line"`
	Col  int    `json:"col"`
}

type compileResult struct {
	OK          bool         `json:"ok"`
	Package     string       `json:"package,omitempty"`
	Rules       []ruleInfo   `json:"rules"`
	Types       []typeInfo   `json:"types"`
	Start       string       `json:"start,omitempty"` // the start rule used when none is requested
	Diagnostics []diagnostic `json:"diagnostics"`
}

type grammarRequest struct {
	Grammar string `json:"grammar"`
}

type parseRequest struct {
	Grammar   string `json:"grammar"`
	Input     string `json:"input"`
	Start     string `json:"start"`     // start rule; empty selects the grammar's default start rule
	Unit      string `json:"unit"`      // codepoints (default) or bytes
	Backend   string `json:"backend"`   // closure, bytecode, bytecode-iterative, or empty for bytecode
	Recognize bool   `json:"recognize"` // check the input without building a tree
	// MissingTokens is the number of missing #missing literals that the parse may insert in an
	// invalid input, as sxir parse -missing-tokens does; 0 inserts nothing.
	MissingTokens int `json:"missingTokens,omitempty"`
	// NoRecovery parses with recovery off, as sxir parse -no-recovery does, whatever MissingTokens says.
	NoRecovery bool `json:"noRecovery,omitempty"`
	// SourceInfo adds the rule of each node and the names of captures to the tree, as
	// sxir parse -source-info does.
	SourceInfo bool `json:"sourceInfo,omitempty"`
	// DefaultValue drops value actions and declared rule types, so the tree is the default node
	// tree, as sxir parse -default-value does. Predicates still run.
	DefaultValue bool `json:"defaultValue,omitempty"`
	// MaxDepth limits the nesting of recursive rule calls (runtime.Limits.Depth); 0 selects the
	// playground's limit, maxDepth, for the backends that nest rule calls on the stack.
	MaxDepth int `json:"maxDepth,omitempty"`
	// Runs is the number of times the parse is timed (Micros is then the median); 0 or 1 parses once.
	// It is limited to maxParseRuns.
	Runs int `json:"runs,omitempty"`
}

// syntaxError mirrors value.SyntaxError. Pos is in the unit of the parse; Message is the description
// without the position, as printed by the sxir command.
type syntaxError struct {
	Pos      int      `json:"pos"`
	Line     int      `json:"line"`
	Col      int      `json:"col"`
	Expected []string `json:"expected,omitempty"`
	Messages []string `json:"messages,omitempty"`
	Message  string   `json:"message"`
	// Repeats reports that the error is of the mistake of the first one (diagnostic.Repeats), so that
	// the page shows one error for the two.
	Repeats bool `json:"repeats,omitempty"`
}

type parseResult struct {
	Compile compileResult `json:"compile"`
	Start   string        `json:"start,omitempty"` // the start rule used; empty if the requested one is not defined
	// Matched reports that the input matched, possibly after recovering from errors.
	Matched bool `json:"matched"`
	// JSON is the tree exactly as sxir parse prints it, and SExpr as sxir parse -f sexpr prints it
	// (without the final newline). Both are empty in recognition mode and when the input does not match.
	JSON  string `json:"json,omitempty"`
	SExpr string `json:"sexpr,omitempty"`
	Nodes int    `json:"nodes,omitempty"` // number of nodes in the tree
	Depth int    `json:"depth,omitempty"` // how deeply the nodes are nested
	// Errors are the syntax errors: the one that stopped the parse, or those recovered from with
	// #recover (Recovered is then true and the tree is still returned).
	Errors    []syntaxError `json:"errors,omitempty"`
	Recovered bool          `json:"recovered,omitempty"`
	// Pass is "recovery" if a recovery pass ran, after the strict pass failed with a syntax error: the
	// first error is then the strict pass's and those that follow it are the recovery pass's. It is
	// empty otherwise.
	Pass string `json:"pass,omitempty"`
	// Error is any other error, such as a runtime error in an action or an invalid option.
	Error string `json:"error,omitempty"`
	// Micros is the time the parse took, in microseconds: the median of the Runs timed parses.
	Micros int64 `json:"micros"`
	// Runs is the number of parses that Micros is measured over.
	Runs int `json:"runs,omitempty"`
}

// maxParseRuns bounds the parses that one request times, so that a comparison stays responsive.
const maxParseRuns = 100

type formatResult struct {
	Formatted   string       `json:"formatted,omitempty"`
	Diagnostics []diagnostic `json:"diagnostics"`
}

type generateRequest struct {
	Language  string `json:"language,omitempty"` // go (default) or typescript
	Grammar   string `json:"grammar"`
	Package   string `json:"package"`
	Start     string `json:"start"`
	Types     bool   `json:"types"`
	Recognize bool   `json:"recognize"`
}

type generateResult struct {
	// Code is the generated files one after another, each under a banner when there are several,
	// for display. Files holds them separately, to be saved under their names.
	Code        string          `json:"code,omitempty"`
	Files       []generatedFile `json:"files,omitempty"`
	Diagnostics []diagnostic    `json:"diagnostics"`
}

type generatedFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type versionResult struct {
	Go       string `json:"go"`
	Module   string `json:"module"`
	Revision string `json:"revision,omitempty"`
	Modified bool   `json:"modified,omitempty"`
	// RecoveryOptions reports that parse takes missingTokens and noRecovery. The page offers them only
	// with a binary that says so, since an older one ignores them.
	RecoveryOptions bool `json:"recoveryOptions"`
}

// handle runs the method with the JSON request req and returns the JSON response. A panic is turned
// into an error response so that a bug in a parse does not stop the WebAssembly program.
func handle(method string, req []byte) (resp []byte) {
	defer func() {
		if r := recover(); r != nil {
			resp = errorResponse(fmt.Errorf("internal error: %v", r))
		}
	}()
	var v any
	var err error
	switch method {
	case "compile":
		var r grammarRequest
		if err = decode(req, &r); err == nil {
			v = compileInfo(r.Grammar)
		}
	case "parse":
		var r parseRequest
		if err = decode(req, &r); err == nil {
			v = runParse(r)
		}
	case "format":
		var r grammarRequest
		if err = decode(req, &r); err == nil {
			v = format(r.Grammar)
		}
	case "generate":
		var r generateRequest
		if err = decode(req, &r); err == nil {
			v = generate(r)
		}
	case "version":
		v = version()
	default:
		err = fmt.Errorf("unknown method %q", method)
	}
	if err != nil {
		return errorResponse(err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return errorResponse(err)
	}
	return b
}

func decode(req []byte, v any) error {
	if len(bytes.TrimSpace(req)) == 0 {
		return nil
	}
	if err := json.Unmarshal(req, v); err != nil {
		return fmt.Errorf("invalid request: %w", err)
	}
	return nil
}

func errorResponse(err error) []byte {
	b, _ := json.Marshal(map[string]string{"error": err.Error()})
	return b
}

// Limits that keep a parse and the display of its result within the stack. Natively, the defaults
// of the engine apply, and the limit on trees bounds the size of the indented JSON, which grows with
// the square of the depth. main_js.go lowers both for WebAssembly.
var (
	maxDepth     uint64 = 0    // nesting of recursive rule calls (runtime.Limits.Depth); 0 is the engine's default
	maxTreeDepth        = 4000 // nesting of nodes in a tree that is encoded and displayed
)

// Limits on the size of a tree that is encoded and displayed, which the depth does not bound: a
// value that an action uses twice is written twice, so the output can double with each level. A tab
// in WebKit received a tree of 200,000 nodes, or 42 MB of JSON, in under 2 seconds.
var (
	maxValues    = 200_000  // nodes and values written
	maxJSONBytes = 32 << 20 // bytes of the indented JSON
)

// compiled is the result of compiling one grammar source. The last one is kept, so that typing in the
// input does not compile the grammar again.
type compiled struct {
	src    string
	g      *ast.Grammar
	info   compileResult
	parser *engine.Parser // nil if the grammar has errors
	// variants are the parsers compiled with options, compiled when first requested.
	variants map[compileVariant]*engine.Parser
}

// compileVariant is the set of compile options a parse request can ask for.
type compileVariant struct{ sourceInfo, defaultValue bool }

// variantParser returns the parser of c compiled with the options of v.
func (c *compiled) variantParser(v compileVariant) (*engine.Parser, error) {
	if p := c.variants[v]; p != nil {
		return p, nil
	}
	var opts entry.Options
	if v.sourceInfo {
		opts.Compile.SourceInfo = true
	}
	if v.defaultValue {
		opts.Compile.DefaultValue = true
	}
	p, err := entry.CompileParser(c.g, c.info.Start, opts)
	if err != nil {
		return nil, err
	}
	if c.variants == nil {
		c.variants = map[compileVariant]*engine.Parser{}
	}
	c.variants[v] = p
	return p, nil
}

var last *compiled

func compileSource(src string) *compiled {
	if last != nil && last.src == src {
		return last
	}
	c := &compiled{src: src}
	c.info.Rules, c.info.Types, c.info.Diagnostics = []ruleInfo{}, []typeInfo{}, []diagnostic{}
	g, err := parser.Parse(src)
	if err != nil {
		c.info.Diagnostics = diagnostics(err)
		last = c
		return c
	}
	c.g = g
	c.info.Package = g.File.Pkg.Name
	for _, r := range g.Rules() {
		pos := r.Diagnostic()
		ri := ruleInfo{Name: r.Name, Line: pos.Line, Col: pos.Col, Start: markedStart(r)}
		if r.Type != nil {
			ri.Type = syntaxfmt.FormatType(r.Type)
		}
		c.info.Rules = append(c.info.Rules, ri)
	}
	for _, t := range g.Types() {
		c.info.Types = append(c.info.Types, describeType(t))
	}
	p, err := entry.CompileParser(g, "", entry.Options{})
	if err != nil {
		c.info.Diagnostics = diagnostics(err)
	} else {
		c.parser = p
		c.info.Start = p.Start()
		c.info.OK = true
	}
	last = c
	return c
}

func compileInfo(src string) compileResult { return compileSource(src).info }

// markedStart reports whether the rule is marked @start. In a grammar that compiles, these are
// its start rules.
func markedStart(r *ast.RuleDef) bool {
	return slices.ContainsFunc(r.Attrs, func(a *ast.Attribute) bool { return !a.Pragma && a.Name == "start" })
}

func describeType(t ast.TypeDecl) typeInfo {
	pos := t.Diagnostic()
	ti := typeInfo{Name: t.DeclName(), Line: pos.Line, Col: pos.Col}
	switch s := t.(type) {
	case *ast.TypeDef:
		if s.Struct() == nil {
			ti.Kind = "node"
			ti.Spec = syntaxfmt.FormatType(s.Type)
			break
		}
		ti.Kind = "struct"
		fields := make([]string, len(s.Fields()))
		for i, f := range s.Fields() {
			fields[i] = f.Name + " " + syntaxfmt.FormatType(f.Type)
		}
		ti.Spec = "{ " + strings.Join(fields, "; ") + " }"
		if len(fields) == 0 {
			ti.Spec = "{}"
		}
	case *ast.TypeAlias:
		ti.Kind = "alias"
		ti.Spec = syntaxfmt.FormatType(s.Type)
	}
	return ti
}

// posPrefix matches the position that grammar and compile errors start with.
var posPrefix = regexp.MustCompile(`^(\d+):(\d+): `)

// backendNamed returns the backend a request names. The playground's default is bytecode, not the
// engine's closure backend: the stack that a rule call takes does not grow with the nesting of the
// rule's expressions, so the playground's nesting limit holds for every grammar (see main_js.go).
func backendNamed(name string) (engine.Backend, bool) {
	switch name {
	case "", "bytecode":
		return engine.Bytecode, true
	case "closure":
		return engine.Closure, true
	case "bytecode-iterative":
		return engine.BytecodeIterative, true
	}
	return 0, false
}

// parseOptions returns the options that the request req parses with.
func parseOptions(req parseRequest) ([]engine.ParseOption, error) {
	// The playground shows what a syntax error expected.
	opts := []engine.ParseOption{engine.WithExpectations()}
	switch req.Unit {
	case "", "codepoints":
	case "bytes":
		opts = append(opts, engine.WithUnit(input.Bytes))
	default:
		return nil, fmt.Errorf("unknown unit %q", req.Unit)
	}
	backend, ok := backendNamed(req.Backend)
	if !ok {
		return nil, fmt.Errorf("unknown backend %q", req.Backend)
	}
	opts = append(opts, engine.WithBackend(backend))
	if req.Recognize {
		opts = append(opts, engine.WithRecognize())
	}
	opts = append(opts, engine.WithMissingTokens(req.MissingTokens))
	if req.NoRecovery {
		opts = append(opts, engine.WithoutRecovery())
	}
	// The iterative backend keeps rule calls on its own stack, so only the others need maxDepth.
	if d := req.MaxDepth; d > 0 {
		opts = append(opts, engine.WithLimits(sxirruntime.Limits{Depth: uint64(d)}))
	} else if maxDepth > 0 && req.Backend != "bytecode-iterative" {
		opts = append(opts, engine.WithLimits(sxirruntime.Limits{Depth: maxDepth}))
	}
	return opts, nil
}

// diagnostics splits a grammar or compile error into one diagnostic per line. The sxir package reports
// several errors as lines of the form "line:col: message" (or "message" without a position).
func diagnostics(err error) []diagnostic {
	var ds []diagnostic
	for l := range strings.SplitSeq(err.Error(), "\n") {
		if l == "" {
			continue
		}
		d := diagnostic{Message: l}
		if m := posPrefix.FindStringSubmatch(l); m != nil {
			d.Line, _ = strconv.Atoi(m[1])
			d.Col, _ = strconv.Atoi(m[2])
			d.Message = l[len(m[0]):]
		}
		ds = append(ds, d)
	}
	return ds
}

func runParse(req parseRequest) parseResult {
	c := compileSource(req.Grammar)
	res := parseResult{Compile: c.info}
	if c.parser == nil {
		return res
	}
	opts, err := parseOptions(req)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	p := c.parser
	if req.SourceInfo || req.DefaultValue {
		var err error
		if p, err = c.variantParser(compileVariant{req.SourceInfo, req.DefaultValue}); err != nil {
			res.Error = err.Error()
			return res
		}
	}
	if req.Start != "" && req.Start != p.Start() {
		var err error
		if p, err = p.WithStart(req.Start); err != nil {
			res.Error = err.Error() // rule X is not a start rule, or is not defined
			return res
		}
	}
	res.Start = p.Start()

	var report sxirruntime.ComputeReport
	opts = append(opts, engine.Use(sxirruntime.WithComputeReport(&report)))

	// The first run provides the result; the others only add timings.
	runs := min(max(req.Runs, 1), maxParseRuns)
	t0 := time.Now()
	node, err := p.Parse(req.Input, opts...)
	times := []int64{time.Since(t0).Microseconds()}
	for range runs - 1 {
		t0 := time.Now()
		_, _ = p.Parse(req.Input, opts...)
		times = append(times, time.Since(t0).Microseconds())
	}
	res.Micros = medianMicros(times)
	res.Runs = len(times)

	// A recovery pass can stop before it counts a unit, so a stop says its pass itself.
	var stop *sxirruntime.LimitError
	if report.RecoveryUnits > 0 || errors.As(err, &stop) && stop.Pass == instrument.PassRecovery {
		res.Pass = instrument.PassRecovery.String()
	}

	// The input matched if the parse succeeded, possibly after recovering from errors. A start rule
	// that produces no value (a discarded match) returns a nil node and no error.
	res.Matched = !isFailure(err)
	if node.IsValid() {
		nodes, depth, ok := measureTree(node)
		if ok {
			res.Nodes, res.Depth = nodes, depth
		} else {
			res.Error = fmt.Sprintf("output too large: more than %d values", maxValues)
			node = value.Node{}
		}
	}
	if node.IsValid() && res.Depth > maxTreeDepth {
		// The indented JSON and the page's view of the tree grow with the depth.
		res.Error = fmt.Sprintf("the tree is nested %d levels deep, more than the %d levels the playground can show", res.Depth, maxTreeDepth)
		node = value.Node{}
	}
	if node.IsValid() {
		// A tree too large to write still leaves the syntax errors of the parse to report.
		if text, err := treeJSON(node); err != nil {
			res.Error = err.Error()
		} else {
			res.JSON = text
			res.SExpr = node.String()
		}
	}
	if err != nil {
		var list value.SyntaxErrors
		var one *value.SyntaxError
		switch {
		case errors.As(err, &list):
			for i, e := range list {
				res.Errors = append(res.Errors, convertError(e))
				res.Errors[i].Repeats = i > 0 && diagnostic.Repeats(list[0], e)
			}
			res.Recovered = res.Matched
		case errors.As(err, &one):
			res.Errors = []syntaxError{convertError(one)}
		default:
			res.Error = err.Error()
		}
	}
	return res
}

// medianMicros returns the median of the non-empty list of durations, the lower one of the two middle
// values when the count is even.
func medianMicros(times []int64) int64 {
	sorted := slices.Clone(times)
	slices.Sort(sorted)
	return sorted[(len(sorted)-1)/2]
}

// isFailure reports whether err means that the input did not match. A parse that recovered from
// errors returns SyntaxErrors and still matches.
func isFailure(err error) bool {
	if err == nil {
		return false
	}
	var list value.SyntaxErrors
	return !errors.As(err, &list)
}

func convertError(e *value.SyntaxError) syntaxError {
	return syntaxError{
		Pos: e.Pos, Line: e.Line, Col: e.Col,
		Expected: e.Expected, Messages: e.Messages, Message: e.Message(),
	}
}

// measureTree returns the number of nodes of the tree n and how deeply they are nested (1 for a
// single node), as its encodings write it. It does not recurse, so that it works on trees of any depth.
// It gives up, and ok is false, once the encodings would write more than maxValues nodes and values:
// shared values make their number exponential in the size of the tree.
func measureTree(n value.Node) (count, depth int, ok bool) {
	type item struct {
		n     value.Node
		depth int
	}
	stack := []item{{n, 1}}
	values := 0
	for len(stack) > 0 {
		if values+len(stack) > maxValues {
			return 0, 0, false
		}
		it := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		count++
		values++
		depth = max(depth, it.depth)
		for _, c := range it.n.Elems() {
			if c.IsValid() {
				stack = append(stack, item{c, it.depth + 1})
			} else {
				values++ // a missing element is written too
			}
		}
		var elements map[value.Node]bool
		for _, c := range it.n.Fields() {
			if !c.IsValid() {
				values++ // so is a missing field
				continue
			}
			// A scalar or a list in a field is part of its node, not a node of the tree.
			if c.Kind() == value.KindValue {
				if values += countItems(c.Value(), maxValues-values); values > maxValues {
					return 0, 0, false
				}
				continue
			}
			// With source information, the fields of a node other than a struct are its captures. A
			// capture of an element is written as the path to it, not as a second copy of the element.
			if it.n.Kind() != value.KindStruct {
				if elements == nil {
					elements = capturedElements(it.n)
				}
				if elements[c] {
					continue
				}
			}
			stack = append(stack, item{c, it.depth + 1})
		}
	}
	return count, depth, values <= maxValues
}

// countItems returns the number of values that the scalar or []any v is written as: 1, and the items
// of a list and of the lists in it. It stops counting past most.
func countItems(v any, most int) int {
	count := 0
	stack := []any{v}
	for len(stack) > 0 && count+len(stack) <= most {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		count++
		if list, ok := v.([]any); ok {
			stack = append(stack, list...)
		}
	}
	return count + len(stack)
}

// capturedElements returns the nodes that a capture of n names by a path: the elements of n and of
// the tuples without a rule that are nested in it.
func capturedElements(n value.Node) map[value.Node]bool {
	out := map[value.Node]bool{}
	tuples := []value.Node{n}
	for len(tuples) > 0 {
		t := tuples[len(tuples)-1]
		tuples = tuples[:len(tuples)-1]
		for _, c := range t.Elems() {
			if !c.IsValid() {
				continue
			}
			out[c] = true
			if c.Kind() == value.KindTuple && c.Rule() == "" {
				tuples = append(tuples, c)
			}
		}
	}
	return out
}

func format(src string) formatResult {
	res := formatResult{Diagnostics: []diagnostic{}}
	g, err := parser.Parse(src)
	if err != nil {
		res.Diagnostics = diagnostics(err)
		return res
	}
	res.Formatted = syntaxfmt.Format(g)
	return res
}

func generate(req generateRequest) generateResult {
	res := generateResult{Diagnostics: []diagnostic{}}
	c := compileSource(req.Grammar)
	if c.g == nil {
		res.Diagnostics = c.info.Diagnostics
		return res
	}
	pkg := req.Package
	if pkg == "" {
		pkg = "parser"
	}
	start := req.Start // empty selects the default start rule
	var files []common.GeneratedFile
	var err error
	switch req.Language {
	case "", "go":
		// The runtime is imported, so the files shown are the generated package without a copy of it.
		files, err = gensrc.Go(c.g, common.GenOptions{Module: "example.com/" + pkg, Package: pkg, Start: start, Lib: common.LibImport, Types: req.Types, Recognize: req.Recognize})
	case "typescript":
		files, err = gensrc.TypeScript(c.g, common.GenOptions{Start: start, Types: req.Types, Recognize: req.Recognize})
	default:
		res.Diagnostics = []diagnostic{{Message: fmt.Sprintf("unknown generation language %q", req.Language)}}
		return res
	}
	if err != nil {
		res.Diagnostics = diagnostics(err)
		return res
	}
	var code strings.Builder
	for _, f := range files {
		res.Files = append(res.Files, generatedFile{f.Path, string(f.Content)})
	}
	// The runtime is long and the same for every grammar: display it after the files of the grammar.
	shown := slices.Clone(files)
	slices.SortStableFunc(shown, func(a, b common.GeneratedFile) int {
		return cmp.Compare(btoi(a.Path == "lib.ts"), btoi(b.Path == "lib.ts"))
	})
	for i, f := range shown {
		if len(shown) > 1 {
			if i > 0 {
				code.WriteString("\n")
			}
			fmt.Fprintf(&code, "// ===== %s =====\n\n", f.Path)
		}
		code.Write(f.Content)
	}
	res.Code = code.String()
	return res
}

func version() versionResult {
	v := versionResult{Go: runtime.Version(), Module: "(devel)", RecoveryOptions: true}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return v
	}
	if info.Main.Version != "" {
		v.Module = info.Main.Version
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			v.Revision = s.Value
		case "vcs.modified":
			v.Modified = s.Value == "true"
		}
	}
	return v
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}
