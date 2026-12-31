package print

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/astinspect"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/pkg/grammar/ast"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// Typed values in generated parsers (GenOptions.Types).
//
// With Types, the generated package also defines a Go type for each type of the grammar and a
// function ParseValue that parses like Parse and converts the resulting tree into those types:
//
//   - a struct type T becomes a struct T with the same fields and an embedded Span (its range);
//   - a string node becomes a TNode[string] and an error value Error;
//   - a join type U = A | B becomes an interface U that A, B and Error implement (and TNode, if
//     the join has other node members);
//   - []T becomes a slice, *T a pointer (or the nil value of an interface), and int, string and
//     bool stay as they are;
//   - tuple and list nodes become TNode[any], whose Value is a []any of the
//     elements, and node and any become any (holding the converted value, with tuple
//     and list values as []any).
//
// An Error node (left by #recover) where a struct type is expected becomes nil; it is
// reported among the SyntaxErrors anyway.

// typedOutput is the Go source of the typed values of a generated parser: the part of the parser
// package, and the types package (types/types.go) that declares the types and the methods that make
// them values of the typed library.
type typedOutput struct {
	parser, types string
}

// typedEntries is what the typed entry points of a parser run, decided from the types of the start
// rules before anything is printed: whether an entry point builds the values of a start rule
// directly with the typed library, or converts the Node result of its Node rule.
type typedEntries struct {
	// direct reports that ParseValue builds the values of the parser's start rule directly.
	direct bool
	// starts are the start rules whose case of ParseRuleValue builds the values directly.
	starts map[int]bool
	// roots are the typed rules whose Entry an entry point runs, in the order of the entry points.
	roots []*common.Rule
	// needTyped reports that an entry point runs the typed table; needNodes that one converts the
	// Node result of a rule, which needs the Node rule bodies.
	needTyped, needNodes bool
	// rules holds the IDs of the rules whose entry points build the values directly.
	rules map[int]bool
}

// newTypedGen returns the writer of the typed values of the generator g, with the Go names of the
// grammar's types.
func (g *Generator) newTypedGen() (*TypedGen, error) {
	info := g.Prog.Typed
	if info == nil {
		return nil, fmt.Errorf("typed values need the grammar's types (type checking did not run)")
	}
	t := &TypedGen{G: g, Info: info, Joins: map[string]string{}, Anon: map[string]types.JoinTy{}, lists: map[string]string{}, tlists: map[string]string{}, elemLists: map[string]bool{}, elemCtors: map[string]map[uint64]bool{}, staticCtors: map[staticCtor]bool{}, stacks: map[string]bool{}, strs: map[string]bool{}, strLits: map[string]bool{}, strLists: map[string]string{}, joins: map[string]*heldJoin{}, joinUps: map[[2]string]bool{}, tupleSizes: map[int]bool{}}
	t.ValueResolver = common.NewValueResolver(g.Prog, func(x types.Ty) bool { _, ok := t.Joins[x.String()]; return ok })
	if err := t.Name(); err != nil {
		return nil, err
	}
	return t, nil
}

// typedEntries decides the typed entry points of a parser starting at rule start (see typedGo) and
// records them in g: the typed rules they enter (typedRoots, typedEntry) and whether an entry point
// converts Nodes (convertsNodes), as Materialize on the views of a Document does. The entry points of a rule run the typed library if every value of the rule has a
// Go type of its own (TypedGen.libOK) and direct allows it, which is asked once per such rule.
func (g *Generator) typedEntries(start *common.Rule, direct func(*common.Rule) bool) (typedEntries, error) {
	t, err := g.newTypedGen()
	if err != nil {
		return typedEntries{}, err
	}
	e := typedEntries{starts: map[int]bool{}, rules: map[int]bool{}}
	if g.params.SpanlessValues {
		g.rangeDemand = common.NewRangeDemand(g.Prog)
	}
	decided := map[int]bool{}
	isDirect := func(r *common.Rule) bool {
		if d, ok := decided[r.ID]; ok {
			return d
		}
		d := t.libOK(t.ruleType(r)) && direct(r)
		decided[r.ID] = d
		if d {
			e.rules[r.ID] = true
		}
		return d
	}
	enter := func(r *common.Rule) {
		e.needTyped = true
		e.roots = append(e.roots, r)
	}
	e.direct = isDirect(start)
	if e.direct {
		enter(start)
	} else {
		e.needNodes = true
	}
	if g.Document {
		// A Document returns typed views over its Node results, which Materialize converts.
		e.needNodes = true
	}
	if g.streamStart != nil {
		// The elements of a stream are converted from the committed Nodes.
		e.needNodes = true
	}
	for _, name := range g.Prog.StartRules {
		r := g.Prog.ByName[name]
		if isDirect(r) {
			e.starts[r.ID] = true
			enter(r)
		} else {
			e.needNodes = true
		}
	}
	g.convertsNodes = e.needNodes
	for _, r := range e.roots {
		g.typedRoots = append(g.typedRoots, ruleKey{Table: "trules", ID: r.ID, Wrapper: true})
		if g.typedEntry == nil {
			g.typedEntry = map[int]bool{}
		}
		g.typedEntry[r.ID] = true
	}
	return e, nil
}

// typedGo returns the Go source of the typed values for a parser starting at rule start, with the
// entry points e that typedEntries decided: an entry point that e marks direct runs the typed library
// (pkg/runtime/libgo/typed.go); every other one converts the result of Parse.
//
// The source of the types package refers to the library by its package name and to the types by
// their names; that of the parser package refers to the types of the grammar as types.Name, and the
// names that only the types package declares (Error, TNode, Unit, TupleN, SXIRHooks) unqualified,
// which qualifyLib resolves.
func (g *Generator) typedGo(start *common.Rule, e typedEntries) (typedOutput, error) {
	t, err := g.newTypedGen()
	if err != nil {
		return typedOutput{}, err
	}
	ruleType := t.ruleType
	var b, tb, entries, named strings.Builder
	// A parser that runs the typed library keeps the ranges of the lists and tuples that its structs hold in the
	// fields that actions read, which the declarations of the structs need to know.
	t.direct = e.direct
	t.reads = t.fieldReads()
	// The typed tables print after this too, traced for observability; they call the constructors that typedLib
	// declares here.
	g.typedGen = t
	t.rfuncs = map[string]string{}
	t.arfuncs = map[string]string{}
	t.inTypes = true
	t.decls(&tb)
	t.rangeHelpers(&tb)
	t.valueMethods(&tb)
	t.backNodeTypes(&tb)
	for helpers := 0; t.backHelpers(&tb, &helpers); {
	}
	t.inTypes = false
	doc := `// ParseValue parses the input like Parse and returns the result as typed values. If the parse recovered
// from errors, the result is returned together with SyntaxErrors; an Error node where a struct
// type is expected becomes nil.
`
	st := ruleType(start)
	if e.direct {
		result := t.dconv(st, "v", "a")
		fmt.Fprintf(&entries, `%s// It builds the values directly, without the nodes Parse returns.
func ParseValue(input string, opts ...ParseOption) (%s, error) {
	a := &tslabs{}
		return TParse(trules[%d], input, opts, a, func(v any) %s { a.result = true; return %s })
}

`, doc, t.goType(st), start.ID, t.goType(st), result)
		for _, f := range valueReaderForms {
			entries.WriteString(f.doc)
			fmt.Fprintf(&entries, `func %s(%s, opts ...ParseOption) (%s, error) {
	a := &tslabs{}
	return TParseSource(trules[%d], %s, opts, a, func(v any) %s { a.result = true; return %s })
}

`, f.name, f.params, t.goType(st), start.ID, f.source, t.goType(st), result)
		}
	} else {
		result := t.conv(st, "n")
		newConv := ""
		if strings.Contains(result, "a.") {
			newConv = t.newConv("\t\t")
		}
		returnResult := t.returnConverted("\t\t", "return %s", result)
		fmt.Fprintf(&entries, `%sfunc ParseValue(input string, opts ...ParseOption) (%s, error) {
 convert := func(n *StoredNode, c *BudgetControl, err error) %s {
%s%s }
 o, err := ResolveOptions(sxirGrammar, opts)
 if err != nil { return convert(nil, nil, err), err }
 return RunParseConverted(rules[%d], input, o, convert)
}

`, doc, t.goType(st), t.goType(st), newConv, returnResult, start.ID)
		for _, f := range valueReaderForms {
			entries.WriteString(f.doc)
			fmt.Fprintf(&entries, `func %s(%s, opts ...ParseOption) (%s, error) {
 convert := func(n *StoredNode, c *BudgetControl, err error) %s {
%s%s }
 o, err := ResolveOptions(sxirGrammar, opts)
 if err != nil { return convert(nil, nil, err), err }
 return RunParseSourceConverted(rules[%d], %s, o, convert)
}

`, f.name, f.params, t.goType(st), t.goType(st), newConv, returnResult, start.ID, f.source)
		}
	}
	if r := g.streamStart; r != nil {
		// Elements are converted from the committed nodes that ParseStream
		// emits, each with a converter of its own, so that typed values
		// share nothing with later elements.
		v, ok := common.StreamValue(g.Prog, r.Def)
		if !ok {
			return typedOutput{}, fmt.Errorf("internal error: no element type for the #stream repetition of %s", r.Name)
		}
		et := t.ResolveValue(v)
		result := t.conv(et, "n")
		newConv := ""
		if strings.Contains(result, "a.") {
			// The element's values are counted until they are handed over.
			newConv = t.newConv("\t\t\t")
		}
		fmt.Fprintf(&entries, `// StreamValue is the typed value of an element of the #stream repetition of the rule %[1]s.
type StreamValue = %[2]s

// ParseStreamValue parses the input read from r like ParseStream and passes each committed element of the
// #stream repetition of the rule %[1]s to emit as a typed value (the zero value if the element has no
// value). The values are independent of the parser and of later elements. Committed elements are final
// even if the parse fails later. A non-EOF error from r or an error returned by emit ends the parse and
// is returned unchanged. A nil emit collects the repetition instead.
func ParseStreamValue(r io.Reader, emit func(StreamValue) error, opts ...ParseOption) error {
	var e func(*StoredNode, *BudgetControl) error
	if emit != nil {
		e = func(n *StoredNode, c *BudgetControl) error {
			if n == nil {
				var zero StreamValue
				return emit(zero)
			}
%[3]s%[4]s		}
	}
	return RunParseStreamWithBudget(streamRule, r, e, opts)
}

// StreamValueIterator returns the typed elements of a stream one at a time, like StreamIterator.
type StreamValueIterator struct{ pull *StreamPull[StreamValue] }

// IterateValue returns an iterator over the typed elements that ParseStreamValue would pass to emit, parsing
// only as far as each call to Next needs. Options are validated before it returns; r is first read by Next.
func IterateValue(r io.Reader, opts ...ParseOption) (*StreamValueIterator, error) {
	pull, err := IterateStream(sxirGrammar, opts, func(emit func(StreamValue) error) error { return ParseStreamValue(r, emit, opts...) })
	if err != nil {
		return nil, err
	}
	return &StreamValueIterator{pull}, nil
}

// Next returns (value, true, nil) for each committed element, with the zero value for an element without
// a value. At the end of a clean stream it returns ok false and a nil error, and after a failure the error;
// later calls return the same result.
func (it *StreamValueIterator) Next() (StreamValue, bool, error) { return it.pull.Next() }

// Close abandons unfinished parsing, like StreamIterator.Close.
func (it *StreamValueIterator) Close() { it.pull.Close() }

`, r.Name, t.goType(et), newConv, t.handOver("\t\t\t", result))
	}
	// Only start rules are entries, so only they need a case and its converters.
	starts := make([]*common.Rule, len(g.Prog.StartRules))
	for i, name := range g.Prog.StartRules {
		starts[i] = g.Prog.ByName[name]
	}
	named.WriteString("// ParseRuleValue parses the whole input with the named start rule and returns its typed value; an empty\n// name selects the grammar's default start rule.\n")
	named.WriteString("// Recovered values accompany SyntaxErrors. Nil results and failed parses return the selected type's zero value.\n// Invalid options and names of rules that are not start rules return nil with an error. Start rule result types:\n")
	for _, r := range starts {
		fmt.Fprintf(&named, "//\t%s: %s\n", r.Name, t.goType(ruleType(r)))
	}
	named.WriteString(`func ParseRuleValue(name, input string, opts ...ParseOption) (any, error) {
	o, err := ResolveOptions(sxirGrammar, opts)
	if err != nil {
		return nil, err
	}
	switch name {
`)
	for _, r := range starts {
		x := ruleType(r)
		if r.Name == g.Prog.DefaultStartRule {
			// An empty name selects the default start rule.
			fmt.Fprintf(&named, "\tcase %q, \"\":\n", r.Name)
		} else {
			fmt.Fprintf(&named, "\tcase %q:\n", r.Name)
		}
		if e.starts[r.ID] {
			result := t.dconv(x, "v", "a")
			fmt.Fprintf(&named, "\t\ta := &tslabs{}\n\t\treturn TParseResolved(trules[%d], input, o, a, func(v any) %s { a.result = true; return %s })\n", r.ID, t.goType(x), result)
		} else {
			result := t.conv(x, "n")
			fmt.Fprintf(&named, "\t\treturn RunParseConverted(rules[%d], input, o, func(n *StoredNode, c *BudgetControl, err error) %s {\n", r.ID, t.goType(x))
			fmt.Fprintf(&named, "\t\t\tif n == nil { var zero %s; return zero }\n", t.goType(x))
			if strings.Contains(result, "a.") {
				named.WriteString(t.newConv("\t\t\t"))
			}
			fmt.Fprintf(&named, "%s\t\t})\n", t.returnConverted("\t\t\t", "return %s", result))
		}
	}
	named.WriteString("\tdefault:\n\t\treturn nil, sxirGrammar.StartError(name)\n\t}\n}\n")
	units := append([]shakeUnit(nil), astHelperUnits...)
	bootstrap := g.params.TypedOutputBootstrap
	// The default form of the chunk helpers is the library's (Chunk, Alloc, AllocSlice); only the
	// measurement references (separate allocation, no bootstrap, plain slabs, fixed slabs) print local
	// helpers.
	if g.chunksFromLib() {
		g.chunksInLib = true
		units = units[:0:0]
		for _, u := range astHelperUnits {
			if u.Name != "astChunk" {
				units = append(units, u)
			}
		}
	} else {
		for i, u := range units {
			switch {
			case u.Name != "astChunk":
			case !g.params.TypedObjectSlabs && !g.params.TypedListSlabs:
				units[i].Text = astNoChunkHelper
			case !g.params.TypedChunkGrowth:
				units[i].Text = astFixedChunkHelper
			}
		}
		switch {
		case !g.params.TypedObjectSlabs:
			units = append(units, shakeUnit{"astNew", astIndividualObjectHelper})
		case bootstrap:
			units = append(units, shakeUnit{"astNew", astBootstrapObjectHelper})
		default:
			units = append(units, shakeUnit{"astNew", astObjectSlabHelper})
		}
		switch {
		case !g.params.TypedListSlabs:
			units = append(units, shakeUnit{"astSlice", astIndividualListHelper})
		case bootstrap:
			units = append(units, shakeUnit{"astSlice", astBootstrapListHelper})
		default:
			units = append(units, shakeUnit{"astSlice", astListSlabHelper})
		}
	}
	if e.needTyped {
		// Emit the typed table if any public entry point can use it.
		g.Table = "trules"
		if err := g.useTable(); err != nil {
			return typedOutput{}, err
		}
		g.rules()
		if g.PrintErr != nil {
			return typedOutput{}, g.PrintErr
		}
		g.Exec = nil
		if g.ins != nil {
			// The typed table of the insertion program, which the typed parses with missing-token
			// insertion enabled run.
			prog := g.Prog
			g.Prog, g.Table = g.ins, "insTrules"
			if err := g.useTable(); err != nil {
				return typedOutput{}, err
			}
			g.rules()
			g.Prog, g.Exec = prog, nil
			if g.PrintErr != nil {
				return typedOutput{}, g.PrintErr
			}
		}
		g.Table, g.typedTable = "rules", true
		t.typedLib(&b)
	}
	if g.Document {
		// Document.ParseValue returns the view of the root over the result of Document.Parse
		// (typed_views.go).
		rootType, rootView := t.views(&b, st)
		if err := t.checkViewNames(); err != nil {
			return typedOutput{}, err
		}
		fmt.Fprintf(&entries, `// ParseValue parses the Document like Parse and returns the typed view of the result: a read-only
// view over the Node that Parse returns, which reads the values and the positions of that result. It
// counts the units and the statistics of Parse. MaterializeValue returns the plain typed value.
func (d *Document) ParseValue(opts ...ParseOption) (%[1]s, error) {
	n, err := d.Parse(opts...)
	return %[2]s, err
}

`, rootType, rootView)
		// MaterializeValue converts the Node of the root view, which every root view but a scalar, a
		// Unit and a Node has; those are their own plain values or hold the Node itself.
		g := t.goType(st)
		var body string
		switch rootType {
		case "int", "string", "bool", "Unit":
			body = "\treturn v\n"
		default:
			node := "v.Node()"
			if rootType == viewNode {
				node = "v"
			}
			body = fmt.Sprintf("\tn := %s\n\tif !n.IsValid() {\n\t\tvar zero %s\n\t\treturn zero\n\t}\n%s", node, g, t.returnConv(t.conv(st, "ViewSlot(n)")))
		}
		fmt.Fprintf(&entries, `// MaterializeValue returns the plain typed value of the view v of a Document's result, converted
// from the Node of the view. The value shares nothing with the Document.
func MaterializeValue(v %s) %s {
%s}

`, rootType, g, body)
	}
	if e.needNodes {
		t.converters(&b)
	}
	if len(t.NodeTypes) > 0 {
		// Registered by tinit when the typed library is used; the value helpers compare with it.
		fmt.Fprintf(&tb, "// %[1]s holds the registered indexes of the named node types by their generated index; index 0\n// is no named node type. It is for generated parsers.\nvar %[1]s [%[2]d]uint16\n\n", nodeTypesName, len(t.NodeTypes)+1)
	}
	t.tupleDecls(&tb)
	b.WriteString(entries.String())
	b.WriteString(named.String())
	if err := t.checkTypesNames(); err != nil {
		return typedOutput{}, err
	}
	// The helpers come first; only those that the typed code names are kept.
	code := b.String()
	kept := keptUnits(units, code, g.Methods.String(), g.Init.String(), g.Vars.String())
	var parser strings.Builder
	for i, u := range units {
		if kept[i] {
			parser.WriteString(u.Text)
		}
	}
	parser.WriteString(code)
	return typedOutput{parser: parser.String(), types: tb.String()}, nil
}

// TypedGen writes the typed values of a generated Go parser for the generator G: the Go types of
// the grammar's types and rules, from the type information Info, and the converters and helpers
// that build typed values.
type TypedGen struct {
	G    *Generator
	Info *check.TypeInfo
	// inTypes is set while the source of the types package is written, where the types of the
	// grammar are named without a qualifier.
	inTypes bool
	// Joins maps the written form of a join type to the name of the alias that declares it, or to
	// the name that anonJoinName gives an undeclared join; anon holds the latter joins by name.
	Joins map[string]string
	Anon  map[string]types.JoinTy
	// lists maps the Go type of a list to the name of its converter (from nodes); tlists, to the
	// name of its converter from values of the typed library.
	lists      map[string]string
	listOrder  []listConv
	tlists     map[string]string
	tlistOrder []listConv
	// elemLists holds the converters of tlists that the constructors of elemCtors call with the elements of
	// a list, and elemCtors the masks of the fields given as elements (action.New.Elems) of the constructors
	// that take them, by struct type.
	elemLists map[string]bool
	elemCtors map[string]map[uint64]bool
	// staticCtors holds the constructors of struct types that return their static type (staticNew).
	staticCtors map[staticCtor]bool
	// elemsDeclared is set once typedLib has declared the constructors of elemCtors and staticCtors, and
	// listsDeclared once it has declared the converters of elemLists. lateCtors holds the declarations of the
	// constructors that only a table printed later (traced) calls (elemCtorsDecls).
	elemsDeclared, listsDeclared bool
	lateCtors                    strings.Builder
	// stacks holds the converters of tlists whose lists have a scratch stack (stackOf).
	stacks map[string]bool
	// strs holds the string node types whose values the tables printed hold as offsets (strNode), and joins the
	// held joins whose values they hold in the offsets form, by the names of their registers (joinReg).
	strs  map[string]bool
	joins map[string]*heldJoin
	// strLists holds the converters of tlists whose elements are of a string node type, with the name of the type:
	// their scratch stacks hold the elements without their nodes, which a take makes (strTake).
	strLists map[string]string
	// strLits holds the types of strs of which the tables printed hold matches of literals as offsets (strOffsets).
	strLits map[string]bool
	// joinUps holds the pairs of held joins, the join and the join that it holds, whose values the tables printed
	// convert (joinUp).
	joinUps map[[2]string]bool
	// fieldNames maps grammar field names to Go field names, which differ only for the names of
	// the methods and the embedded field of typed values (LibMethodNames).
	fieldNames  map[string]string
	structs     []string // struct type names, sorted
	NodeTypes   []string // named node type names, sorted
	aliases     []string // canonical node join names, sorted, then those of the undeclared joins
	typeAliases []string // other declared aliases, sorted
	// valueResolver selects the rules whose Go types come from their value types.
	common.ValueResolver
	tupleSizes map[int]bool // the sizes of the tuple types used
	unitUsed   bool
	// ruleTypes holds the Go types of the values of rules (ruleGoType).
	ruleTypes map[ruleTypeKey]*ruleType
	// ruleValues holds the rules decided by decideRules, and whether the typed library can build their values;
	// ruleLooks counts the rules it looked into, for the tests.
	ruleValues map[string]bool
	ruleLooks  int
	// nhelpers and dhelpers are the helpers converting value-model values from nodes and from
	// values of the typed library; bhelpers convert them back into values of the typed library (back).
	nhelpers, dhelpers, bhelpers vhelpers
	// direct is set when the typed library builds the values (ParseValue does not convert nodes); reads holds the
	// names of the fields that an action or a predicate reads. A struct of a direct parser keeps the ranges of
	// the lists and tuples that it holds in a field that is read (rangeKind), and rfuncs names the functions
	// that collect them from the values of the typed library.
	direct    bool
	reads     map[string]bool
	rfuncs    map[string]string
	rfuncList []listConv
	// arfuncs names the functions that collect the same ranges from the nodes that the converter
	// converts (astRangeFunc), so that a converted struct keeps what the typed library's would.
	arfuncs    map[string]string
	arfuncList []listConv
	// nesting and nodesNesting are the results of nestingTypes and nestingNodes once they were asked.
	nesting, nodesNesting map[string]bool
	// nest is the variable that holds the place of the value (TNest) where back is written, or "" where a conversion
	// starts.
	nest string
}

type listConv struct {
	name string
	elem types.Ty
}

// LibMethodNames are the names the generated structs have for the typed library: the methods
// of TVal and of the embedded Span (Range), the fields Start and End that the struct promotes from
// it, the name of the embedded Span, and the methods that keep the ranges of its fields (rangeMethods); a
// field of the same name gets a "_" suffix in Go.
var LibMethodNames = map[string]bool{
	"TName": true, "TText": true, "TKids": true, "TStruct": true, "TFresh": true, "TSetFresh": true,
	"TField": true, "TStrField": true, "TZeroField": true, "TSpan": true, "TSetSpan": true, "Range": true,
	"Span": true, "Start": true, "End": true, "TSetRanges": true, "TCopyRanges": true,
}

// hooksName is the name of the variable of the types package that makes the values of the types
// package from those the typed library builds, and back.
const hooksName = "SXIRHooks"

// nodeTypesName is the name of the variable of the types package that holds the registered indexes
// of the named node types.
const nodeTypesName = "SXIRNodeTypes"

// checkTypesNames rejects a type of the grammar that has the name of a type the types package
// declares for the typed values: TNode, the tuple types and Unit that the output uses, Missing and
// ErrorValue in a grammar with #missing, and the hooks variable. (Error is a reserved type name of the
// grammar language.)
func (t *TypedGen) checkTypesNames() error {
	declared := map[string]string{"TNode": "string nodes and nodes of other values", hooksName: "the typed library"}
	if len(t.NodeTypes) > 0 {
		declared[nodeTypesName] = "the named node types"
	}
	if t.missing() {
		declared["Missing"] = "the missing values"
		declared["ErrorValue"] = "the values of type error"
	}
	if t.unitUsed {
		declared["Unit"] = "the empty tuple"
	}
	for n := range t.tupleSizes {
		declared[fmt.Sprintf("Tuple%d", n)] = fmt.Sprintf("tuples of %d elements", n)
	}
	var names []string
	for name := range t.G.Prog.Types {
		if _, ok := declared[name]; ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) > 0 {
		return fmt.Errorf("the type %s has the name of a type that the generated types package declares for %s; rename the type", names[0], declared[names[0]])
	}
	return nil
}

// missing reports whether the type missing is among the types of the grammar's values
// (check.Model.MissingType): its values of type error are an Error or a Missing (ErrorValue), and
// its missing values are a Missing.
func (t *TypedGen) missing() bool { return t.G.Prog.MissingType }

// rangeLit returns the field of a composite literal of a node or a struct type that gives it the
// range r ("Span: r"), and nothing for a parser without ranges.
func (t *TypedGen) rangeLit(r string) string {
	if t.spanless() {
		return ""
	}
	return "Span: " + r
}

// spanless reports whether the typed values have no ranges: no Span on a struct and none on a node
// (Params.SpanlessValues). Error and Missing keep theirs.
func (t *TypedGen) spanless() bool { return t.G.params.SpanlessValues }

// ref returns the name of the type of the grammar (or the alias, or the struct of a join) with the
// Go name name, as the code being written refers to it.
func (t *TypedGen) ref(name string) string {
	if t.inTypes {
		return name
	}
	return TypesAlias + "." + name
}

// convName returns the name of the converter method for the type name. The prefix keeps the
// names apart from those of the converters of the nodes and values that the generator names
// itself (toNode, toMatch, toOpen, ...).
func convName(name string) string { return "toType" + name }

// fieldGo returns the Go name of the struct field with the grammar name name.
func (t *TypedGen) fieldGo(name string) string {
	if g, ok := t.fieldNames[name]; ok {
		return g
	}
	return name
}

// Name classifies the types of the grammar. They keep their names as Go type names: the types
// package declares no other names than checkTypesNames rejects. Field names stay, too, unless
// they are the name of a method or of the embedded field of a typed value.
func (t *TypedGen) Name() error {
	var all []string
	for name := range t.G.Prog.Types {
		all = append(all, name)
	}
	sort.Strings(all)
	for _, name := range all {
		switch spec := t.G.Prog.Types[name].(type) {
		case *ast.TypeDef:
			if spec.Struct() == nil {
				t.NodeTypes = append(t.NodeTypes, name)
				continue
			}
			t.structs = append(t.structs, name)
		case *ast.TypeAlias:
			if u, ok := t.Info.Aliases[name].(types.JoinTy); ok && common.NodeJoin(u) {
				if _, dup := t.Joins[u.String()]; !dup {
					t.Joins[u.String()] = name
					t.aliases = append(t.aliases, name)
					continue
				}
			}
			t.typeAliases = append(t.typeAliases, name)
		}
	}
	for _, j := range t.AnonJoins() {
		name := j.Alias
		if _, ok := t.Anon[name]; !ok && !slices.Contains(t.aliases, name) {
			name = anonJoinName(j.Members)
			if _, ok := t.G.Prog.Types[name]; ok {
				return fmt.Errorf("the join %s needs a generated interface named %s, which is also the name of a type of the grammar; rename the type", anonJoinText(j.Members), name)
			}
			if other, ok := t.Anon[name]; ok && other.String() != j.Members.String() {
				return fmt.Errorf("the joins %s and %s need generated interfaces with the same name %s", anonJoinText(other), anonJoinText(j.Members), name)
			}
			if _, ok := t.Anon[name]; !ok {
				t.Anon[name] = j.Members
				t.aliases = append(t.aliases, name)
			}
		}
		for _, s := range j.Spellings {
			if _, ok := t.Joins[s]; !ok {
				t.Joins[s] = name
			}
		}
		if _, ok := t.Joins[j.Members.String()]; !ok {
			t.Joins[j.Members.String()] = name
		}
	}
	t.fieldNames = map[string]string{}
	for _, name := range all {
		for _, f := range t.Info.Fields[name] {
			if _, ok := t.fieldNames[f.Name]; !ok {
				t.fieldNames[f.Name] = f.Name
			}
		}
	}
	for name := range t.fieldNames {
		goName := name
		for LibMethodNames[goName] || (goName != name && t.fieldNames[goName] != "") {
			goName += "_"
		}
		t.fieldNames[name] = goName
	}
	t.ruleTypes = nil // the names of the joins, which are complete now, are part of the types
	return nil
}

// joinOf returns the join that the interface name stands for: the alias that declares it, or the
// undeclared join that it is named after.
func (t *TypedGen) joinOf(name string) types.JoinTy {
	if u, ok := t.Anon[name]; ok {
		return u
	}
	return t.Info.Aliases[name].(types.JoinTy)
}

// optKind returns how an option of a type whose Go type is g is represented: "int", "string" or
// "bool" for a pointer to the scalar, "tuple" for a pointer to the tuple, and "" where g has nil and
// the option takes g itself. It decides by the Go type, not by the form the element is written in,
// so that a rule or a join that stands for a scalar or a tuple decides as that type, and an absent
// value is nil.
func optKind(g string) string {
	switch {
	case g == "int" || g == "string" || g == "bool":
		return g
	case g == "Unit" || tupleGoType.MatchString(g):
		return "tuple"
	}
	return ""
}

// tupleGoType matches the Go type of a tuple of elements; the names Unit and TupleN are reserved, so
// no grammar type has such a Go type.
var tupleGoType = regexp.MustCompile(`^Tuple[0-9]+\[`)

// ptrHelper returns the name of the library function converting a value to a pointer to the scalar k.
func ptrHelper(k string) string { return "astPtr" + strings.ToUpper(k[:1]) + k[1:] }

// goType returns the Go type of values of type x.
func (t *TypedGen) goType(x types.Ty) string {
	switch x := x.(type) {
	case types.BasicTy:
		switch x {
		case types.TyInt, types.TyString, types.TyBool:
			return string(x)
		case types.TyErr:
			if t.missing() {
				return "ErrorValue"
			}
			return "*Error"
		}
		return "any"
	case common.Vrule:
		return t.ruleGoType(x.Name)
	case types.TupleTy:
		return t.tupleType(x)
	case types.NodeTy:
		if x.Name != "" {
			return "*" + t.ref(x.Name)
		}
		if x.Value == types.TyTop || x.Value == types.TyAny {
			return "*TNode[any]"
		}
		return "*TNode[" + t.goType(x.Value) + "]"
	case types.NamedTy:
		if x.Kind == 'c' {
			return "*Missing"
		}
		return "*" + t.ref(x.Name)
	case types.ListTy:
		return "[]" + t.goType(x.Elem)
	case types.OptTy:
		g := t.goType(x.Elem)
		if optKind(g) != "" {
			return "*" + g
		}
		return g
	case types.JoinTy:
		if name, ok := t.Joins[x.String()]; ok {
			return t.ref(name)
		}
		if g, ok := t.joinGoType(x); ok {
			return g
		}
		return "any"
	case types.RecordTy:
		return "*TNode[any]"
	}
	return "any"
}

// readsConverter matches a conversion that calls a method of the converter a.
var readsConverter = regexp.MustCompile(`\ba\.`)

// returnConv returns the function body that returns the conversion conv. It declares the converter a
// only where conv reads it: a scalar, an optional scalar and the unit convert without it.
func (t *TypedGen) returnConv(conv string) string {
	newConv := ""
	if readsConverter.MatchString(conv) {
		newConv = "\ta := &astConv{}\n"
	}
	return newConv + t.returnConverted("\t", "return %s", conv)
}

// returnConverted returns the statements, indented by indent, that end with ret, a format of a return
// statement, on the conversion conv. A converter with a bounded stack (boundedConv) has fills to run before
// the value is complete.
func (t *TypedGen) returnConverted(indent, ret, conv string) string {
	if t.boundedConv() && readsConverter.MatchString(conv) {
		return indent + "out := " + conv + "\n" + indent + "a.finish()\n" + indent + fmt.Sprintf(ret, "out") + "\n"
	}
	return indent + fmt.Sprintf(ret, conv) + "\n"
}

// handOver returns the statements, indented by indent, that pass the element converted by conv to emit. The
// memory limit is checked with the element's values counted, and they are counted no longer once emit has
// them.
func (t *TypedGen) handOver(indent, conv string) string {
	if !readsConverter.MatchString(conv) {
		return t.returnConverted(indent, "return emit(%s)", conv)
	}
	s := indent + "out := " + conv + "\n"
	if t.boundedConv() {
		s += indent + "a.finish()\n"
	}
	return s + indent + "c.Check()\n" + indent + "c.CountStorage(nil)\n" + indent + "return emit(out)\n"
}

// boundedConv reports whether the converter needs a bounded stack: whether the grammar has types whose values nest
// without a bound (nestingTypes). A converter that recursed over such a value would overflow the goroutine stack,
// which ends the process. Past astConvDepth of these values, the converter returns one allocated and empty, and
// finish fills it from the start of the stack.
func (t *TypedGen) boundedConv() bool { return len(t.nestingTypes()) > 0 }

// fill returns the end of a converter method, which completes the value v of the Go type typ from the node n by
// the statements fields and returns it, and the method name that it needs for that. Where the values of the type
// kind nest (nestingTypes), name holds the statements, and past astConvDepth finish runs it. The conversion of a
// type that does not nest adds a depth that the grammar bounds.
func (t *TypedGen) fill(kind, name, v, typ, fields string) (end, method string) {
	if !t.nestingTypes()[kind] || !readsConverter.MatchString(fields) {
		return fields + "\treturn " + v + "\n", ""
	}
	end = fmt.Sprintf("\tif a.depth == astConvDepth {\n\t\ta.later = append(a.later, func() { a.%[1]s(n, %[2]s) })\n\t\ta.laterPeak = max(a.laterPeak, len(a.later))\n\t\treturn %[2]s\n\t}\n\ta.%[1]s(n, %[2]s)\n\treturn %[2]s\n", name, v)
	method = fmt.Sprintf("func (a *astConv) %s(n *StoredNode, %s %s) {\n\ta.depth++\n%s\ta.depth--\n}\n\n", name, v, typ, fields)
	return end, method
}

// chunksFromLib reports whether the typed values take their storage from the library's chunks rather than
// from local helpers, which the parser prints where an optimization of the chunks is off. Both count it
// (MemoryBytes).
func (g *Generator) chunksFromLib() bool {
	return g.params.TypedOutputBootstrap && g.params.TypedObjectSlabs && g.params.TypedListSlabs && g.params.TypedChunkGrowth
}

// newConv returns the statements, indented by indent, that make the converter a of a parse with the control
// c and let the memory limit count its storage.
func (t *TypedGen) newConv(indent string) string {
	return indent + "a := &astConv{control: c}\n" + indent + "c.CountStorage(a)\n"
}

// converterMemory writes the MemoryBytes method of the converter, whose storage the memory limit counts:
// the chunks, the values allocated on their own, the maps from nodes to values by their keys and values,
// and the pending fills at the most held at once.
func (t *TypedGen) converterMemory(b *strings.Builder) {
	terms := []string{"a.extra", "a.match.MemoryBytes()", "a.error.MemoryBytes()"}
	if t.missing() {
		terms = append(terms, "a.missing.MemoryBytes()")
	}
	for _, name := range t.structs {
		terms = append(terms, "a.t"+name+".MemoryBytes()")
	}
	for _, l := range t.listOrder {
		terms = append(terms, "a."+l.name+"Chunk.MemoryBytes()")
	}
	entries := func(name, value string) {
		terms = append(terms, fmt.Sprintf("uint64(len(a.%s))*uint64(unsafe.Sizeof(NodeRef{})+unsafe.Sizeof(%s))", name, value))
	}
	entries("values", "any(nil)")
	entries("texts", "(*TNode[string])(nil)")
	entries("nodes", "(*TNode[any])(nil)")
	for _, h := range t.nhelpers.order {
		if _, ok := h.x.(types.NodeTy); ok {
			entries(h.name+"Nodes", "("+t.goType(h.x)+")(nil)")
		}
	}
	if t.boundedConv() {
		terms = append(terms, "uint64(a.laterPeak)*uint64(unsafe.Sizeof(func() {}))")
	}
	fmt.Fprintf(b, "// MemoryBytes returns the bytes of the storage of the conversion, for the memory limit.\nfunc (a *astConv) MemoryBytes() uint64 {\n\treturn %s\n}\n\n", strings.Join(terms, " +\n\t\t"))
}

// conv returns a Go expression of type goType(x) converting the value v (an expression of
// type any or *StoredNode). Typed values are allocated by the converter a (astConv).
func (t *TypedGen) conv(x types.Ty, v string) string {
	switch x := x.(type) {
	case types.BasicTy:
		switch x {
		case types.TyInt:
			return "astInt(" + v + ")"
		case types.TyString:
			return "astString(" + v + ")"
		case types.TyBool:
			return "astBool(" + v + ")"
		case types.TyErr:
			if t.missing() {
				return "a.toErrorValue(astNode(" + v + "))"
			}
			return "a.toError(astNode(" + v + "))"
		}
		return "a.anyValue(" + v + ")"
	case common.Vrule:
		return "a." + t.vconvHelper(x) + "(" + v + ")"
	case types.TupleTy:
		if len(x.Elems) == 0 {
			t.goType(x)
			return "Unit{}"
		}
		return "a." + t.vconvHelper(x) + "(" + v + ")"
	case types.NodeTy:
		switch {
		case x.Name != "":
			return "a." + convName(x.Name) + "(astNode(" + v + "))"
		case x.Value == types.TyTop || x.Value == types.TyAny:
			return "a.toNode(astNode(" + v + "))"
		case x.Value == types.TyString && len(x.Caps) == 0:
			return "a.toMatch(astNode(" + v + "))"
		}
		return "a." + t.vconvHelper(x) + "(" + v + ")"
	case types.NamedTy:
		if x.Kind == 'c' {
			return "a.toMissing(astNode(" + v + "))"
		}
		return "a." + convName(x.Name) + "(astNode(" + v + "))"
	case types.ListTy:
		goType := t.goType(x)
		name, ok := t.lists[goType]
		if !ok {
			name = fmt.Sprintf("list%d", len(t.lists))
			t.lists[goType] = name
			t.listOrder = append(t.listOrder, listConv{name, x.Elem})
		}
		return "a." + name + "(astNode(" + v + "))"
	case types.OptTy:
		switch k := optKind(t.goType(x.Elem)); k {
		case "":
		case "tuple":
			return "a." + t.vconvHelper(x) + "(" + v + ")"
		default:
			return ptrHelper(k) + "(&a.extra, " + v + ")"
		}
		return t.conv(x.Elem, v)
	case types.JoinTy:
		if name, ok := t.Joins[x.String()]; ok {
			return "a." + convName(name) + "(astNode(" + v + "))"
		}
		if _, ok := t.joinGoType(x); ok {
			return t.conv(x.Alts[0], v)
		}
		return "a.anyValue(" + v + ")"
	case types.RecordTy:
		return "a.toNode(astNode(" + v + "))"
	}
	return "a.anyValue(" + v + ")"
}

// decls writes the type declarations.
func (t *TypedGen) decls(b *strings.Builder) {
	for _, name := range t.structs {
		fmt.Fprintf(b, "// %s is the struct type %s.\n", name, name)
		fmt.Fprintf(b, "type %s struct {\n", name)
		if !t.spanless() {
			fmt.Fprintf(b, "\t%s.Span\n", runtimeAliases["input"])
		}
		for _, f := range t.Info.Fields[name] {
			fmt.Fprintf(b, "\t%s %s\n", t.fieldGo(f.Name), t.goType(f.T))
		}
		t.rangeDecls(b, name)
		b.WriteString("}\n\n")
	}
	for _, name := range t.NodeTypes {
		n, _ := t.G.Prog.Check.NodeTypeOf(name)
		fmt.Fprintf(b, "// %s is the node type %s = %s.\n", name, name, n.Underlying())
		fmt.Fprintf(b, "type %s struct{ %s }\n\n", name, strings.TrimPrefix(t.goType(n.Underlying()), "*"))
	}
	for _, name := range t.typeAliases {
		fmt.Fprintf(b, "// %s is the alias type %s ~ %s.\n", name, name, t.Info.Aliases[name])
		fmt.Fprintf(b, "type %s = %s\n\n", name, t.goType(t.Info.Aliases[name]))
	}
	// Joins: an interface with a marker method that each member (and Error, and in a grammar with
	// #missing Missing) implements.
	impl := map[string][]string{} // Go type (without *) -> markers
	recovered := "Error (left by #recover) also implements it."
	if t.missing() {
		recovered = "Error and Missing (left by #recover and #missing) also implement it."
	}
	for _, name := range t.aliases {
		u := t.joinOf(name)
		goName := name
		if _, anon := t.Anon[name]; anon {
			fmt.Fprintf(b, "// %s is the join type %s. %s\n", goName, anonJoinText(u), recovered)
		} else {
			fmt.Fprintf(b, "// %s is the join type %s ~ %s. %s\n", goName, name, u, recovered)
		}
		fmt.Fprintf(b, "type %s interface{ is%s() }\n\n", goName, goName)
		// Every unnamed node member is a TNode[T], which one generic marker method covers.
		members := map[string]bool{"Error": true}
		if t.missing() {
			members["Missing"] = true
		}
		for _, a := range u.Alts {
			switch a := a.(type) {
			case types.NodeTy:
				if a.Name != "" {
					members[a.Name] = true
				} else {
					members["TNode"] = true
				}
			case types.NamedTy:
				if a.Kind != 'c' {
					members[a.Name] = true
				}
			}
		}
		for m := range members {
			impl[m] = append(impl[m], goName)
		}
	}
	var types []string
	for m := range impl {
		types = append(types, m)
	}
	sort.Strings(types)
	for _, m := range types {
		markers := impl[m]
		sort.Strings(markers)
		for _, u := range markers {
			if m == "TNode" {
				fmt.Fprintf(b, "func (*TNode[T]) is%s() {}\n", u)
				continue
			}
			fmt.Fprintf(b, "func (*%s) is%s() {}\n", m, u)
		}
	}
	b.WriteString("\n")
}

// joinKindCases writes the cases of a switch on the run-time type of a value of the node join u that
// convert a node of an unnamed node type, and one of a named node type that is no member, to the
// unnamed node member of its kind with conv. Without node[_], a node of a kind that no member takes
// converts to nil, as no member is its type; with it, such a node is left to the default.
func (t *TypedGen) joinKindCases(b *strings.Builder, u types.JoinTy, conv func(types.NodeTy) string) {
	kinds, open := common.JoinNodeMembers(u)
	if open {
		return // node[_] is the only unnamed node member, and the default
	}
	member := map[string]types.NodeTy{}
	for _, k := range kinds {
		member[k.Kind] = k.Member
	}
	named := map[string]bool{}
	for _, m := range u.Alts {
		if n, ok := m.(types.NodeTy); ok && n.Name != "" {
			named[n.Name] = true
		}
	}
	for _, name := range t.NodeTypes {
		n, _ := t.G.Prog.Check.NodeTypeOf(name)
		if k, ok := common.NamedNodeKind(n.Underlying()); ok && !named[name] {
			if m, ok := member[k]; ok {
				fmt.Fprintf(b, "\tcase %q:\n\t\treturn %s\n", name, conv(m))
			}
		}
	}
	for _, k := range []string{valueimpl.TypeString, valueimpl.TypeTuple, valueimpl.TypeList} {
		if m, ok := member[k]; ok {
			fmt.Fprintf(b, "\tcase %q:\n\t\treturn %s\n", k, conv(m))
		} else {
			fmt.Fprintf(b, "\tcase %q:\n\t\treturn nil\n", k)
		}
	}
}

// converters writes the converter type and its methods. The converter allocates typed values of
// each type, and the elements of lists, in chunks, as the parser does nodes.
func (t *TypedGen) converters(b *strings.Builder) {
	span := "Span"
	// nodeRange is the range of a node in a composite literal of TNode, which a parser without ranges leaves out.
	nodeRange := fmt.Sprintf("Span: %s{Start: int32(n.Start()), End: int32(n.End())}, ", span)
	if t.spanless() {
		nodeRange = ""
	}
	// notNode is the condition that a value of type error, in a grammar with #missing also a missing
	// value, is no node.
	notNode := ""
	if t.missing() {
		notNode = ` || n.Type() == "missing"`
	}
	elems, fillElems := t.fill(untyped, "fillElems", "out", "[]any", "\tfor i, c := range NodeElems(n) {\n\t\ta.step()\n\t\tout[i] = a.anyValue(c)\n\t}\n")
	fmt.Fprintf(b, `// toMatch converts a string node, also one of a named node type, which converts as the node it
// was converted from.
func (a *astConv) toMatch(n *StoredNode) *TNode[string] {
	a.step()
	if n == nil || KindOfNode(n) == nil || KindOfNode(n).Base != BaseString {
		return nil
	}
	if v, ok := a.texts[RefOf(n)]; ok { return v }
	v := astNew(&a.match)
	*v = TNode[string]{%[3]sValue: n.Text()}
	if a.texts == nil { a.texts = make(map[NodeRef]*TNode[string]) }
	a.texts[RefOf(n)] = v
	return v
}

// toNode converts a node of a statically unknown Value: its Value is the text of a string node,
// and a []any of the converted elements of a tuple or list node.
func (a *astConv) toNode(n *StoredNode) *TNode[any] {
	a.step()
	if n == nil || n.Type() == "error"%[2]s {
		return nil
	}
	if v, ok := a.nodes[RefOf(n)]; ok { return v }
	v := &TNode[any]{%[3]s}
	a.extra += uint64(unsafe.Sizeof(*v))
	if a.nodes == nil { a.nodes = make(map[NodeRef]*TNode[any]) }
	a.nodes[RefOf(n)] = v
	if n.IsTerminal() {
		a.extra += uint64(unsafe.Sizeof(""))
		v.Value = n.Text()
	} else {
		a.extra += uint64(unsafe.Sizeof([]any(nil)))
		v.Value = a.elems(n)
	}
	return v
}

// elems converts the elements of a tuple or list.
func (a *astConv) elems(n *StoredNode) []any {
	out := make([]any, n.Len())
	a.extra += uint64(len(out)) * uint64(unsafe.Sizeof(any(nil)))
%[4]s}

%[5]sfunc (a *astConv) toError(n *StoredNode) *Error {
	a.step()
	if n == nil || n.Type() != "error" {
		return nil
	}
	if v, ok := a.values[RefOf(n)]; ok { return v.(*Error) }
	msg, _ := a.field(n, "message").(string)
	v := astNew(&a.error)
	*v = Error{Span: %[1]s{Start: int32(n.Start()), End: int32(n.End())}, Message: msg}
	a.remember(n, v)
	return v
}

`, span, notNode, nodeRange, elems, fillElems)
	if t.missing() {
		fmt.Fprintf(b, `func (a *astConv) toMissing(n *StoredNode) *Missing {
	a.step()
	if n == nil || n.Type() != "missing" {
		return nil
	}
	if v, ok := a.values[RefOf(n)]; ok { return v.(*Missing) }
	expected, _ := a.field(n, "expected").(string)
	msg, _ := a.field(n, "message").(string)
	v := astNew(&a.missing)
	*v = Missing{Span: %[1]s{Start: int32(n.Start()), End: int32(n.End())}, Expected: expected, Message: msg}
	a.remember(n, v)
	return v
}

// toErrorValue converts a value of type error: an error node or a missing node.
func (a *astConv) toErrorValue(n *StoredNode) ErrorValue {
	if n != nil && n.Type() == "missing" {
		return a.toMissing(n)
	}
	if v := a.toError(n); v != nil {
		return v
	}
	return nil
}

`, span)
	}
	b.WriteString("// anyValue converts a value of a statically unknown type into the typed value of its type (tuple\n// and list nodes become TNode[any], and tuple and list values []any).\nfunc (a *astConv) anyValue(v any) any {\n\ta.step()\n\tn, ok := v.(*StoredNode)\n\tif !ok {\n\t\treturn v\n\t}\n\tif n == nil {\n\t\treturn nil\n\t}\n\tswitch n.Type() {\n")
	b.WriteString("\tcase \"string\":\n\t\treturn a.toMatch(n)\n\tcase \"error\":\n\t\treturn a.toError(n)\n\tcase \"tuple\", \"list\":\n\t\treturn a.toNode(n)\n\tcase \"(box)\":\n\t\treturn a.anyValue(UnboxNode(n))\n\tcase \"(tuple)\", \"(list)\":\n\t\ta.extra += uint64(unsafe.Sizeof([]any(nil)))\n\t\treturn a.elems(n)\n")
	if t.missing() {
		b.WriteString("\tcase \"missing\":\n\t\treturn a.toMissing(n)\n")
	}
	for _, name := range append(append([]string(nil), t.structs...), t.NodeTypes...) {
		fmt.Fprintf(b, "\tcase %q:\n\t\treturn a.%s(n)\n", name, convName(name))
	}
	b.WriteString("\t}\n\treturn n\n}\n\n")
	for _, name := range t.NodeTypes {
		// The value of a node of a named node type embeds the TNode of the node type that the name stands for. It is
		// made in place and not looked up as a node held by that type is: no field shares an embedded value.
		n, _ := t.G.Prog.Check.NodeTypeOf(name)
		goType := t.goType(n.Underlying())
		embedded := embeddedName(goType)
		fields := fmt.Sprintf("\tv.%[1]s = %[2]s{%[3]s}\n\tv.%[1]s.Value = %[4]s\n", embedded, goType[1:], t.rangeLit("Span{Start: int32(n.Start()), End: int32(n.End())}"), t.nodeValueConv(n))
		end, method := t.fill(name, "fillType"+name, "v", "*"+t.ref(name), fields)
		fmt.Fprintf(b, "func (a *astConv) %[3]s(n *StoredNode) *%[1]s {\n\ta.step()\n\tif n == nil || n.Type() != %[2]q {\n\t\treturn nil\n\t}\n\tif v, ok := a.values[RefOf(n)]; ok { return v.(*%[1]s) }\n\tv := &%[1]s{}\n\ta.extra += uint64(unsafe.Sizeof(*v))\n\ta.remember(n, v)\n%[4]s}\n\n%[5]s", t.ref(name), name, convName(name), end, method)
	}
	for _, name := range t.structs {
		structSpan := fmt.Sprintf("\tv.%[1]s = %[1]s{Start: int32(n.Start()), End: int32(n.End())}\n", span)
		if t.spanless() {
			structSpan = ""
		}
		fmt.Fprintf(b, "func (a *astConv) %[4]s(n *StoredNode) *%[1]s {\n\ta.step()\n\tif n == nil || n.Type() != %[2]q {\n\t\treturn nil\n\t}\n\tif v, ok := a.values[RefOf(n)]; ok { return v.(*%[1]s) }\n\tv := astNew(&a.t%[5]s)\n\ta.remember(n, v)\n%[6]s", t.ref(name), name, span, convName(name), name, structSpan)
		// Fields are set in the order the action set them; look each one up.
		var fields strings.Builder
		for _, f := range t.Info.Fields[name] {
			fmt.Fprintf(&fields, "\tv.%s = %s\n", t.fieldGo(f.Name), t.conv(f.T, fmt.Sprintf("a.field(n, %q)", f.Name)))
		}
		fields.WriteString(t.astRangeStatements(name, span))
		end, method := t.fill(name, "fillType"+name, "v", "*"+t.ref(name), fields.String())
		b.WriteString(end + "}\n\n" + method)
	}
	for _, name := range t.aliases {
		// A value converts to the member its node type names, or to the unnamed node member of its
		// kind (common.JoinNodeMembers); node[_] takes every other node.
		u := t.joinOf(name)
		fmt.Fprintf(b, "func (a *astConv) %s(n *StoredNode) %s {\n\ta.step()\n\tif n == nil {\n\t\treturn nil\n\t}\n\tswitch n.Type() {\n\tcase \"error\":\n\t\treturn a.toError(n)\n", convName(name), t.ref(name))
		if t.missing() {
			b.WriteString("\tcase \"missing\":\n\t\treturn a.toMissing(n)\n")
		}
		for _, m := range u.Alts {
			switch m := m.(type) {
			case types.NodeTy:
				if m.Name != "" {
					fmt.Fprintf(b, "\tcase %q:\n\t\treturn a.%s(n)\n", m.Name, convName(m.Name))
				}
			case types.NamedTy:
				if m.Kind != 'c' {
					fmt.Fprintf(b, "\tcase %q:\n\t\treturn a.%s(n)\n", m.Name, convName(m.Name))
				}
			}
		}
		t.joinKindCases(b, u, func(m types.NodeTy) string { return t.conv(m, "n") })
		if _, open := common.JoinNodeMembers(u); open {
			b.WriteString("\t}\n\treturn a.toNode(n)\n}\n\n")
		} else {
			b.WriteString("\t}\n\treturn nil\n}\n\n")
		}
	}
	// List converters and the helpers of value-model types (more may be added while writing them,
	// for lists of lists).
	b.WriteString("// nodeValue returns the Value of node n: its text, or its converted elements.\nfunc (a *astConv) nodeValue(n *StoredNode) any {\n\tif n.IsTerminal() {\n\t\ta.extra += uint64(unsafe.Sizeof(\"\"))\n\t\treturn n.Text()\n\t}\n\ta.extra += uint64(unsafe.Sizeof([]any(nil)))\n\treturn a.elems(n)\n}\n\n")
	helpers := 0
	for i := 0; ; {
		for ; i < len(t.listOrder); i++ {
			l := t.listOrder[i]
			elem := t.goType(l.elem)
			conv := t.conv(l.elem, "UnboxNode(c)")
			fmt.Fprintf(b, "func (a *astConv) %[1]s(n *StoredNode) []%[2]s {\n\ta.step()\n\tif n == nil {\n\t\treturn nil\n\t}\n\tout := astSlice(&a.%[1]sChunk, n.Len())\n\tfor i, c := range NodeElems(n) {\n\t\ta.step()\n\t\tout[i] = %[3]s\n\t}\n\treturn out\n}\n\n", l.name, elem, conv)
		}
		if !t.nodeHelpers(b, &helpers) && i == len(t.listOrder) {
			break
		}
	}
	t.astRangeFuncs(b, span)
	// The converter, written last because the list converters are known only now: a chunk of
	// values per type and of elements per list type.
	b.WriteString("// astConv converts nodes into typed values.\ntype astConv struct {\n\tcontrol *BudgetControl\n\tsteps uint64 // the steps of the conversion so far (step)\n\tvalues map[NodeRef]any // preserve aliases when one node appears in multiple fields or lists: the typed value of a node by its type\n\ttexts map[NodeRef]*TNode[string] // as values, for a node held as node[string]; a node may be held in several ways\n\tnodes map[NodeRef]*TNode[any] // as values, for a node held as node[_]\n\textra uint64 // the bytes of the values allocated each on its own (MemoryBytes)\n\tmatch astChunk[TNode[string]]\n\terror astChunk[Error]\n")
	if t.missing() {
		b.WriteString("\tmissing astChunk[Missing]\n")
	}
	for _, name := range t.structs {
		fmt.Fprintf(b, "\tt%s astChunk[%s]\n", name, t.ref(name))
	}
	for _, l := range t.listOrder {
		fmt.Fprintf(b, "\t%sChunk astChunk[%s]\n", l.name, t.goType(l.elem))
	}
	for _, h := range t.nhelpers.order {
		if _, ok := h.x.(types.NodeTy); ok {
			fmt.Fprintf(b, "\t%sNodes map[NodeRef]%s // as values, for a node held by this type\n", h.name, t.goType(h.x))
		}
	}
	if t.boundedConv() {
		b.WriteString("\tdepth int // the values being filled around the one being converted\n\tlater []func() // the fills of the values nested deeper than astConvDepth, which finish runs\n\tlaterPeak int // the most fills that later has held at once\n")
	}
	b.WriteString("}\n\n")
	t.converterMemory(b)
	if t.boundedConv() {
		b.WriteString(`// astConvDepth is the number of values that the converter nests on the stack.
const astConvDepth = 256

// finish fills the values that the conversion left empty because they are nested too deep. Each fill starts
// at the depth 0, so the stack stays bounded however deep the value is.
func (a *astConv) finish() {
 for len(a.later) > 0 {
  last := len(a.later) - 1
  fill := a.later[last]
  a.later[last] = nil
  a.later = a.later[:last]
  fill()
 }
}
`)
	}
	b.WriteString(`func (a *astConv) remember(n *StoredNode, v any) {
 if a.values == nil { a.values = make(map[NodeRef]any) }
 a.values[RefOf(n)] = v
}
// step counts one step of the conversion, which charges no compute units (the values a parse
// builds charge nothing in any representation), and observes cancellation and the memory limit
// every 256 steps.
func (a *astConv) step() {
 if a.control != nil {
  a.steps++
  if a.steps%256 == 0 { a.control.Check() }
 }
}
func (a *astConv) field(n *StoredNode, name string) any {
 return RawField(n, name)
}

`)
}

// libOK reports whether the typed library can build every value an entry point may return: the
// result type, the field types of every struct type and the types of the nodes of every named node type are
// representable. The named node types count wherever they occur, since a value without a static type may hold a
// node of any of them.
func (t *TypedGen) libOK(st types.Ty) bool {
	if !t.representable(st) || t.readsFields() {
		return false
	}
	for _, name := range t.structs {
		for _, f := range t.Info.Fields[name] {
			if !t.representable(f.T) {
				return false
			}
		}
	}
	for _, name := range t.NodeTypes {
		if n, ok := t.G.Prog.Check.NodeTypeOf(name); ok && !t.representable(n.Underlying()) {
			return false
		}
	}
	return true
}

// plainField reports whether a field of type x reads from a typed value as it reads from a node: an int,
// string or bool, an optional one, a struct, and a tuple or list of these. A node, a named node type, a
// join, an any or a record has a Go form that differs from its value in a node.
func (t *TypedGen) plainField(x types.Ty) bool {
	switch x := x.(type) {
	case types.BasicTy:
		return x == types.TyInt || x == types.TyString || x == types.TyBool
	case types.NamedTy:
		return x.Kind == 's'
	case types.OptTy:
		k := optKind(t.goType(x.Elem))
		return k != "" && k != "tuple"
	case types.TupleTy:
		for _, e := range x.Elems {
			if !t.plainField(e) {
				return false
			}
		}
		return true
	case types.ListTy:
		return t.plainField(x.Elem)
	}
	return false
}

// nodeMember reports whether the member access m reads only members of nodes and recovered values, never a
// struct field (check.TypeInfo.NodeMembers).
func (t *TypedGen) nodeMember(m *ast.FieldAccess) bool {
	return t.Info.NodeMembers[m]
}

// readsFields reports whether an action or predicate may read a field of a struct in a way the typed
// library cannot mirror: a member access whose name is a field of some struct type. A typed value keeps
// its fields converted to their Go types (a list as a slice, an Error where a struct is expected as nil),
// so reading them back would not give what the node's fields hold. Two kinds of reads give the same
// result anyway:
//
//   - A field of a plain type (see plainField) reads the same where every struct with a field of that
//     name declares it with the same plain type: a constructor that leaves it out gives the Go zero
//     value, a nil list or struct, which the typed library reads as the zero value of the type
//     (TZeroField).
//   - A transfer (transfers) only carries the value into a field of the same type, where it is
//     converted again; the conversion to a type gives the same value for a value that the conversion to
//     that type made, so the target field holds what the conversion of the node's field gives.
func (t *TypedGen) readsFields() bool {
	fields := map[string]bool{}
	// plain reports whether every struct with a field of that name declares it with the same plain type.
	plain := map[string]bool{}
	fieldType := map[string]string{}
	for _, name := range t.structs {
		for _, f := range t.Info.Fields[name] {
			if !fields[f.Name] {
				plain[f.Name] = true
				fieldType[f.Name] = f.T.String()
			}
			fields[f.Name] = true
			plain[f.Name] = plain[f.Name] && t.plainField(f.T) && f.T.String() == fieldType[f.Name]
		}
	}
	transfers := t.transfers()
	for _, m := range t.fieldReadMembers() {
		if !plain[m.Name] && !transfers[m] {
			return true
		}
	}
	return false
}

// fieldType returns the declared type of the field name of the struct type st, and whether st declares
// it.
func (t *TypedGen) fieldType(st, name string) (types.Ty, bool) {
	for _, f := range t.Info.Fields[st] {
		if f.Name == name {
			return f.T, true
		}
	}
	return nil, false
}

// transfers returns the member accesses of actions and predicates that only carry the value of a field
// into a field of the same type: x.F, where every value of x is of one struct type, written in a place
// that holds a value of the declared type of F:
//
//   - the value of a field of that type in a struct constructor;
//   - in such a place of a list type, an argument of concat (which appends the elements of its
//     arguments), an argument of list, or the body of the function of map, for an element.
//
// Each place converts the value it holds to its type and nothing else reads it.
func (t *TypedGen) transfers() map[*ast.FieldAccess]bool {
	rec := t.G.Prog.Check.ValueRecord()
	out := map[*ast.FieldAccess]bool{}
	if rec == nil {
		return out
	}
	var into func(x ast.ActionExpr, want types.Ty)
	into = func(x ast.ActionExpr, want types.Ty) {
		for {
			g, ok := x.(*ast.ActionGroup)
			if !ok {
				break
			}
			x = g.Action
		}
		switch x := x.(type) {
		case *ast.FieldAccess:
			st, ok := oneStruct(rec, rec.ActionExprs[x.X])
			if !ok {
				return
			}
			if ft, ok := t.fieldType(st, x.Name); ok && ft.String() == want.String() {
				out[x] = true
			}
		case *ast.Call:
			l, ok := want.(types.ListTy)
			if !ok {
				return
			}
			switch x.Func {
			case "concat":
				for _, a := range x.Args {
					into(a, want)
				}
			case "list":
				for _, a := range x.Args {
					into(a, l.Elem)
				}
			case "map":
				if len(x.Args) == 2 {
					if f, ok := x.Args[1].(*ast.Lambda); ok {
						into(f.Body, l.Elem)
					}
				}
			}
		}
	}
	for _, actionExpr := range t.actionExprs() {
		astinspect.WalkAction(actionExpr, func(y ast.ActionExpr) {
			n, ok := y.(*ast.Constructor)
			if !ok {
				return
			}
			st, def := t.G.Prog.Check.StructType(n.Type)
			if def == nil {
				return
			}
			for _, fi := range n.Fields {
				if ft, ok := t.fieldType(st, fi.Name); ok {
					into(fi.Value, ft)
				}
			}
		})
	}
	return out
}

// oneStruct returns the struct type of every value of type x, a rule's value standing for the value type
// of the rule, and whether there is one.
func oneStruct(rec *check.ValueRecord, x types.Ty) (string, bool) {
	name := ""
	seen := map[string]bool{}
	var walk func(x types.Ty) bool
	walk = func(x types.Ty) bool {
		switch x := x.(type) {
		case types.RuleTy:
			if seen[x.Name] {
				return true
			}
			seen[x.Name] = true
			v, ok := rec.Rules[x.Name]
			return ok && walk(v)
		case types.JoinTy:
			for _, a := range x.Alts {
				if !walk(a) {
					return false
				}
			}
			return len(x.Alts) > 0
		case types.NamedTy:
			if x.Kind != 's' || name != "" && name != x.Name {
				return false
			}
			name = x.Name
			return true
		}
		return false
	}
	return name, walk(x) && name != ""
}

// fieldReads returns the names of the fields of the struct types that an action or a predicate reads: those
// of a member access that is not a read of the range or the value of a node. A name that is also that of a
// capture is in it too.
func (t *TypedGen) fieldReads() map[string]bool {
	reads := map[string]bool{}
	for _, m := range t.fieldReadMembers() {
		reads[m.Name] = true
	}
	return reads
}

// fieldReadMembers returns the member accesses of actions and predicates whose name is that of a field of
// a struct type and that are not reads of the range or the value of a node.
func (t *TypedGen) fieldReadMembers() []*ast.FieldAccess {
	fields := map[string]bool{}
	for _, name := range t.structs {
		for _, f := range t.Info.Fields[name] {
			fields[f.Name] = true
		}
	}
	var out []*ast.FieldAccess
	for _, x := range t.actionExprs() {
		astinspect.WalkAction(x, func(y ast.ActionExpr) {
			if m, ok := y.(*ast.FieldAccess); ok && fields[m.Name] && !t.nodeMember(m) {
				out = append(out, m)
			}
		})
	}
	return out
}

// actionExprs returns the action expressions of the actions and predicates of the grammar.
func (t *TypedGen) actionExprs() []ast.ActionExpr {
	var actionExprs []ast.ActionExpr
	var expr func(e ast.Expr)
	expr = func(e ast.Expr) {
		astinspect.WalkExpr(e, func(x ast.Expr) {
			switch x := x.(type) {
			case *ast.Predicate:
				actionExprs = append(actionExprs, x.Action)
			case *ast.InlineAction:
				if x.Action != nil {
					actionExprs = append(actionExprs, x.Action)
				}
			case *ast.OperatorsRule:
				for _, o := range x.Operands {
					expr(o.Expr)
					if o.Action != nil {
						actionExprs = append(actionExprs, o.Action)
					}
				}
				for _, l := range x.Levels {
					for _, op := range l.Operators {
						expr(op.Expr)
						if op.Action != nil {
							actionExprs = append(actionExprs, op.Action)
						}
					}
				}
			}
		})
	}
	for _, r := range t.G.Prog.RuleList {
		expr(r.Def.Expr)
		if r.Def.Action != nil {
			actionExprs = append(actionExprs, r.Def.Action)
		}
	}
	return actionExprs
}

// valueMethods writes the methods that make the struct types values of the typed
// library (tval).
func (t *TypedGen) valueMethods(b *strings.Builder) {
	for _, name := range t.structs {
		g := name
		fmt.Fprintf(b, "func (v *%[1]s) TName() string { return %[2]q }\nfunc (v *%[1]s) TText() (string, bool) { return \"\", false }\n", g, name)
		if t.spanless() {
			fmt.Fprintf(b, "func (v *%[1]s) TSpan() (int, int) { return 0, 0 }\nfunc (v *%[1]s) TSetSpan(start, end int) {}\n", g)
		} else {
			fmt.Fprintf(b, "func (v *%[1]s) TSpan() (int, int) { return int(v.Start), int(v.End) }\nfunc (v *%[1]s) TSetSpan(start, end int) { v.Start, v.End = int32(start), int32(end) }\n", g)
		}
		fmt.Fprintf(b, "func (v *%[1]s) TKids() []any { return nil }\nfunc (v *%[1]s) TStruct() bool { return true }\n", g)
		fmt.Fprintf(b, "func (v *%[1]s) TFresh() bool { return false }\nfunc (v *%[1]s) TSetFresh(bool) {}\n", g)
		fmt.Fprintf(b, "func (v *%s) TField(name string) (any, bool) {\n\tswitch name {\n", g)
		for _, f := range t.Info.Fields[name] {
			if t.representable(f.T) {
				fmt.Fprintf(b, "\tcase %q:\n%s\t\treturn %s, true\n", f.Name, t.unsetField(f.Name, f.T), t.readField(f.Name, f.T, "v"))
			} else {
				fmt.Fprintf(b, "\tcase %q:\n\t\treturn nil, true\n", f.Name)
			}
		}
		b.WriteString("\t}\n\treturn nil, false\n}\n\n")
		var strs []string
		for _, f := range t.Info.Fields[name] {
			if f.T == types.TyString {
				strs = append(strs, f.Name)
			}
		}
		if len(strs) > 0 {
			fmt.Fprintf(b, "func (v *%s) TStrField(name string) (string, bool) {\n\tswitch name {\n", g)
			for _, f := range strs {
				fmt.Fprintf(b, "\tcase %q:\n\t\treturn v.%s, true\n", f, t.fieldGo(f))
			}
			b.WriteString("\t}\n\treturn \"\", false\n}\n\n")
		}
		fmt.Fprintf(b, "func (v *%s) TZeroField(c *"+libAlias+".TActCtx, name string) (any, bool) {\n\tswitch name {\n", g)
		for _, f := range t.Info.Fields[name] {
			if !t.representable(f.T) {
				continue
			}
			switch t.zeroKind(f.T) {
			case "list":
				fmt.Fprintf(b, "\tcase %q:\n\t\treturn c.NewList(nil), true\n", f.Name)
			case "struct":
				fmt.Fprintf(b, "\tcase %q:\n\t\treturn c.MadeOf(%s.TNewZero[%s](c)), true\n", f.Name, libAlias, t.ref(f.T.(types.NamedTy).Name))
			}
		}
		b.WriteString("\t}\n\treturn nil, false\n}\n\n")
		t.rangeMethods(b, name)
	}
}

// unsetField returns the statement that makes a read of a list or struct field report the field as not
// set while it is nil, which the library reads as the zero value of the field's type (TZeroField).
func (t *TypedGen) unsetField(name string, ty types.Ty) string {
	if t.zeroKind(ty) == "" {
		return ""
	}
	return fmt.Sprintf("\t\tif v.%s == nil {\n\t\t\treturn nil, false\n\t\t}\n", t.fieldGo(name))
}

// zeroKind returns "list" or "struct" for a field type whose Go type is nil when the field is unset and
// whose zero value is made on a read, and "" for any other.
func (t *TypedGen) zeroKind(ty types.Ty) string {
	switch x := ty.(type) {
	case types.ListTy:
		return "list"
	case types.NamedTy:
		if x.Kind == 's' {
			return "struct"
		}
	}
	return ""
}

// backNodeTypes writes an init function that completes SXIRHooks.Back with the named node types: a value of
// a named node type that an action reads back from a field of a join, node or any type becomes the
// string, tuple or list node of the typed library with the type's index, which converts to the same value
// again. It completes it with the unnamed node members of the joins, too: the library reads back
// TNode[string] and TNode[any] only, and a TNode of another value is the value of one member.
// The conversions read SXIRHooks, so they cannot be part of its initializer.
func (t *TypedGen) backNodeTypes(b *strings.Builder) {
	t.nest = "n"
	defer func() { t.nest = "" }()
	var cases strings.Builder
	for _, name := range t.NodeTypes {
		// A parser of a grammar with a type that is not representable converts from nodes (libOK) and reads none back.
		if n, ok := t.G.Prog.Check.NodeTypeOf(name); ok && t.representable(n) {
			fmt.Fprintf(&cases, "\t\tcase *%s:\n\t\t\treturn %s\n", name, t.back(n, "x"))
		}
	}
	seen := map[string]bool{"*TNode[string]": true, "*TNode[any]": true}
	for _, name := range t.aliases {
		for _, m := range t.joinOf(name).Alts {
			if n, ok := m.(types.NodeTy); ok && n.Name == "" && !seen[t.goType(n)] && t.representable(n) {
				seen[t.goType(n)] = true
				fmt.Fprintf(&cases, "\t\tcase %s:\n\t\t\treturn %s\n", t.goType(n), t.back(n, "x"))
			}
		}
	}
	if cases.Len() == 0 {
		return
	}
	if len(t.nestingNodes()) > 0 {
		fmt.Fprintf(b, "func init() {\n\t%[1]s.BackNested = func(v any, n rt.TNest) any {\n\t\tswitch x := v.(type) {\n%[2]s\t\t}\n\t\treturn %[1]s.Back(v)\n\t}\n}\n\n", hooksName, cases.String())
		return
	}
	fmt.Fprintf(b, "func init() {\n\tback := %[1]s.Back\n\t%[1]s.Back = func(v any) any {\n\t\tswitch x := v.(type) {\n%[2]s\t\t}\n\t\treturn back(v)\n\t}\n}\n\n", hooksName, cases.String())
}

// nestArg returns the argument that gives the place of a value (TNest) to a conversion of back, after a comma, or ""
// in a parser without nodes that nest (nestingNodes), whose conversions take none.
func (t *TypedGen) nestArg() string {
	switch {
	case len(t.nestingNodes()) == 0:
		return ""
	case t.nest == "":
		return ", " + libAlias + ".TNest{Hooks: " + hooksName + "}"
	}
	return ", " + t.nest
}

// back returns a Go expression converting x, an expression of the Go type of type ty, into a
// value of the typed library. It is written in the types package.
func (t *TypedGen) back(x types.Ty, v string) string {
	nest := t.nestArg()
	back := func(v string) string {
		if nest == "" {
			return libAlias + ".TBack(" + hooksName + ", " + v + ")"
		}
		return libAlias + ".TBackIn(" + v + nest + ")"
	}
	switch x := x.(type) {
	case types.BasicTy:
		if x == types.TyInt || x == types.TyString || x == types.TyBool {
			return "any(" + v + ")"
		}
		return back(v)
	case types.NamedTy:
		if x.Kind == 's' {
			return libAlias + ".TPtr(" + v + ")"
		}
		return back(v)
	case types.RecordTy, types.JoinTy:
		return back(v)
	case types.NodeTy:
		if x.Name != "" {
			return t.backHelper(x) + "(" + v + nest + ")"
		}
		if x.Value == types.TyString || x.Value == types.TyTop || x.Value == types.TyAny {
			return back(v)
		}
		return t.backHelper(x) + "(" + v + nest + ")"
	case types.TupleTy, common.Vrule:
		return t.backHelper(x) + "(" + v + nest + ")"
	case types.OptTy:
		switch optKind(t.goType(x.Elem)) {
		case "":
		case "tuple":
			return t.backHelper(x) + "(" + v + nest + ")"
		default:
			return libAlias + ".TDeref(" + v + ")"
		}
		return t.back(x.Elem, v)
	case types.ListTy:
		return fmt.Sprintf("func() any { if %[1]s == nil { return nil }; kids := make([]any, len(%[1]s)); for i, x := range %[1]s { kids[i] = %[2]s }; return %[3]s.TListOf(kids) }()", v, t.back(x.Elem, "x"), libAlias)
	}
	panic(fmt.Sprintf("gogen: a value of type %s in the typed library", x))
}

// dconv returns a Go expression of type goType(x) converting v, a value of the typed library,
// with the chunks a (a *tslabs).
func (t *TypedGen) dconv(x types.Ty, v, a string) string {
	switch x := x.(type) {
	case types.BasicTy:
		switch x {
		case types.TyInt:
			return "astInt(" + v + ")"
		case types.TyString:
			return "astString(" + v + ")"
		case types.TyBool:
			return "astBool(" + v + ")"
		case types.TyErr:
			if t.missing() {
				return "TAs[ErrorValue](" + t.tpub(v, a) + ")"
			}
			return "(*Error)(TPubError(" + v + "))"
		}
		return t.tpub(v, a)
	case common.Vrule:
		return t.vdconvHelper(x) + "(" + a + ", " + v + ")"
	case types.TupleTy:
		if len(x.Elems) == 0 {
			t.goType(x)
			return "Unit{}"
		}
		return t.vdconvHelper(x) + "(" + a + ", " + v + ")"
	case types.NodeTy:
		switch {
		case x.Name != "":
			// A node of a named node type, made from the chunks and remembered (typedHelpers).
		case x.Value == types.TyTop || x.Value == types.TyAny:
			return t.tpubNode(v, a)
		case x.Value == types.TyString && len(x.Caps) == 0:
			if t.spanless() {
				return "(*TNode[string])(TPubMatchV(" + hooksName + ", " + a + ", " + v + "))"
			}
			return "(*TNode[string])(TPubMatch(" + a + ", " + v + "))"
		}
		return t.vdconvHelper(x) + "(" + a + ", " + v + ")"
	case types.RecordTy:
		return t.tpubNode(v, a)
	case types.NamedTy:
		if x.Kind == 'c' {
			return "(*Missing)(TPubMissing(" + v + "))"
		}
		return "TAs[" + t.goType(x) + "](" + v + ")"
	case types.JoinTy:
		if _, ok := t.Joins[x.String()]; !ok {
			if _, ok := t.joinGoType(x); ok {
				return t.dconv(x.Alts[0], v, a)
			}
			return t.tpub(v, a)
		}
		if kinds, open := common.JoinNodeMembers(x); len(kinds) > 0 || open || joinDirect(x) {
			return t.vdconvHelper(x) + "(" + a + ", " + v + ")"
		}
		return "TAs[" + t.goType(x) + "](" + t.tpub(v, a) + ")"
	case types.OptTy:
		switch k := optKind(t.goType(x.Elem)); k {
		case "":
		case "tuple":
			return t.vdconvHelper(x) + "(" + a + ", " + v + ")"
		default:
			return ptrHelper(k) + "(&" + a + ".extra, " + v + ")"
		}
		return t.dconv(x.Elem, v, a)
	case types.ListTy:
		goType := t.goType(x)
		name, ok := t.tlists[goType]
		if !ok {
			name = fmt.Sprintf("%s%d", convListFuncs, len(t.tlists))
			t.tlists[goType] = name
			t.tlistOrder = append(t.tlistOrder, listConv{name, x.Elem})
		}
		return name + "(" + a + ", " + v + ")"
	}
	return "nil"
}

// tpub returns a Go expression converting v, a value of the typed library, into its public form
// (the library's tpub), with the chunks a: the published string nodes are made from them (TPubStore),
// and with named node types the public forms of their nodes are made from them and remembered there
// (tpubIn), so that a node converts to one value everywhere.
func (t *TypedGen) tpub(v, a string) string {
	return "TPubIn(" + hooksName + ", " + a + ", " + v + ")"
}

// tpubNode is tpub for the library's tpubNode.
func (t *TypedGen) tpubNode(v, a string) string {
	if t.spanless() {
		return "(*TNode[any])(TPubNodeVIn(" + hooksName + ", " + a + ", " + v + "))"
	}
	return "(*TNode[any])(TPubNodeIn(" + hooksName + ", " + a + ", " + v + "))"
}

// typedLib writes the constructors of the struct types and the list converters
// of the typed library, and the chunks they allocate from.
func (t *TypedGen) typedLib(b *strings.Builder) {
	span := "Span"
	var reg strings.Builder
	if len(t.NodeTypes) > 0 {
		// The public forms of the nodes of the named node types, and their registration
		// (nodeTypesName holds the registered indexes, nt, by the generated index).
		reg.WriteString("\ttnamedPub := func(a any, x TVal) any {\n\ts, _ := a.(*tslabs)\n\tif s == nil {\n\t\ts = &tslabs{}\n\t}\n\tswitch x.TName() {\n")
		for _, name := range t.NodeTypes {
			n, _ := t.G.Prog.Check.NodeTypeOf(name)
			fmt.Fprintf(&reg, "\tcase %q:\n\t\treturn %s\n", name, t.dconv(n, "x", "s"))
		}
		reg.WriteString("\t}\n\treturn nil\n\t}\n")
		fmt.Fprintf(&reg, "\tfor i, name := range %s {\n\t\t%s[i+1] = TRegisterNodeType(name, tnamedPub)\n\t}\n", goStrings(t.NodeTypes), nodeTypesName)
	}
	tables := []string{"trules"}
	if t.G.ins != nil {
		tables = append(tables, "insTrules")
	}
	for _, r := range append(append([]*common.Rule(nil), t.G.Prog.RuleList...), t.G.Prog.Twins...) {
		for _, table := range tables {
			if r.OpNodeType != "" {
				fmt.Fprintf(&reg, "\t%s[%d].OpNt = %s\n", table, r.ID, t.G.nodeTypeID(r.OpNodeType))
			}
			if r.NodeType != "" {
				fmt.Fprintf(&reg, "\t%s[%d].Nt = %s\n", table, r.ID, t.G.nodeTypeID(r.NodeType))
			}
		}
	}
	var cons strings.Builder
	for _, name := range t.structs {
		fields := t.Info.Fields[name]
		params := []string{"c *TActCtx", "final bool"}
		for i := range fields {
			params = append(params, fmt.Sprintf("f%d any", i))
		}
		fmt.Fprintf(&cons, "// tmk_%s makes a %s in an action (newStruct in the typed library).\nfunc tmk_%s(%s) any {\n\ta := c.P.Ext.(*tslabs)\n\tv := astNew(&a.t%s)\n", name, name, name, strings.Join(params, ", "), name)
		for i, f := range fields {
			fmt.Fprintf(&cons, "\tv.%s = %s\n", t.fieldGo(f.Name), t.dconv(f.T, fmt.Sprintf("f%d", i), "a"))
		}
		cons.WriteString(t.rangeStatements(name))
		if t.spanless() {
			cons.WriteString("\tif final {\n\t\treturn v\n\t}\n\treturn c.MadeOf(v")
		} else {
			fmt.Fprintf(&cons, "\tif final {\n\t\ts, e := c.Range()\n\t\tv.%[1]s = %[1]s{Start: int32(s), End: int32(e)}\n\t\treturn v\n\t}\n\treturn c.MadeOf(v", span)
		}
		for i := range fields {
			fmt.Fprintf(&cons, ", f%d", i)
		}
		cons.WriteString(")\n}\n\n")
	}
	t.elemCtorsDecls(&cons)
	t.staticCtorsDecls(&cons)
	t.strDecls(&cons)
	t.strListDecls(&cons)
	// List converters and the helpers of value-model types (more may be added while writing them,
	// for lists of lists).
	var convs strings.Builder
	helpers := 0
	for i := 0; ; {
		for ; i < len(t.tlistOrder); i++ {
			l := t.tlistOrder[i]
			elem := t.goType(l.elem)
			if t.elemLists[l.name] {
				// The converter from the elements of a list, which the constructors of elemCtorsDecls call too.
				fmt.Fprintf(&convs, "func %s(a *tslabs, v any) []%s {\n\ta.spend()\n\tif v == nil {\n\t\treturn nil\n\t}\n\tn, _ := v.(*TSeq)\n\tif n == nil {\n\t\treturn []%[2]s{} // another node (an Error), as conversion makes an empty list of it\n\t}\n\treturn %[1]se(a, n.Kids)\n}\n\n", l.name, elem)
				fmt.Fprintf(&convs, "func %[1]se(a *tslabs, kids []any) []%[2]s {\n\tout := astSlice(&a.%[1]sChunk, len(kids))\n\tfor i, c := range kids {\n\t\ta.spend()\n\t\tout[i] = %[3]s\n\t}\n\treturn out\n}\n\n", l.name, elem, t.dconv(l.elem, "c", "a"))
				continue
			}
			fmt.Fprintf(&convs, "func %s(a *tslabs, v any) []%s {\n\ta.spend()\n\tif v == nil {\n\t\treturn nil\n\t}\n\tn, _ := v.(*TSeq)\n\tif n == nil {\n\t\treturn []%[2]s{} // another node (an Error), as conversion makes an empty list of it\n\t}\n\tout := astSlice(&a.%sChunk, len(n.Kids))\n\tfor i, c := range n.Kids {\n\t\ta.spend()\n\t\tout[i] = %s\n\t}\n\treturn out\n}\n\n", l.name, elem, l.name, t.dconv(l.elem, "c", "a"))
		}
		if !t.typedHelpers(&convs, &helpers) && i == len(t.tlistOrder) {
			break
		}
	}
	t.listsDeclared = true
	t.rangeFuncs(&convs)
	b.WriteString("// tinit sets up the typed rules (called at the end of init, after the rule tables).\nfunc tinit() {\n" + reg.String() + "}\n\n")
	b.WriteString(cons.String())
	b.WriteString(convs.String())
	b.WriteString("// tslabs holds the chunks the typed values of a parse are allocated from.\ntype tslabs struct {\n\tcontrol *BudgetControl\n\t// result is set when the parse is over and its result is converted, which charges no compute\n\t// units (the values a parse builds charge nothing); steps counts the steps of that conversion.\n\tresult bool\n\tsteps  uint64\n\t// extra counts the bytes of the values allocated each on its own, and of the lists and nodes of\n\t// values without a static type (MemoryBytes).\n\textra uint64\n")
	for _, name := range t.structs {
		fmt.Fprintf(b, "\tt%s astChunk[%s]\n", name, t.ref(name))
	}
	// The string nodes that publication hands to the result (TPubStore): the match cells of the
	// parse are scratch of the parser, so the result holds these copies of their nodes. The nodes that
	// tval.str makes from offsets come from here too (strDecls).
	// They are the library's nodes: the types package's TNode is the library's TValue in a parser without
	// ranges.
	fmt.Fprintf(b, "\tpubMatch astChunk[%[1]s.TNode[string]]\n\tpubMatchV astChunk[%[1]s.TValue[string]]\n", libAlias)
	// The public forms of tuple and list nodes of named node types are made from chunks and
	// remembered by their values; string nodes are their own public forms (tmatchAs).
	var remembered []string
	for _, name := range t.NodeTypes {
		if n, _ := t.G.Prog.Check.NodeTypeOf(name); n.Value != types.TyString {
			remembered = append(remembered, name)
		}
	}
	nests := len(t.nestingNodes()) > 0
	if nests {
		b.WriteString("\t// walk bounds the stack of the conversion of nodes of named types inside each other.\n\twalk TWalk\n")
	}
	if len(remembered) > 0 {
		b.WriteString("\t// named holds the public forms of the tuple and list nodes of named node types by their values.\n\tnamed map[any]any\n")
		for _, name := range remembered {
			fmt.Fprintf(b, "\tt%s astChunk[%s]\n", name, t.ref(name))
		}
	}
	for _, l := range t.tlistOrder {
		fmt.Fprintf(b, "\t%sChunk astChunk[%s]\n", l.name, t.goType(l.elem))
	}
	if len(t.stacks) > 0 {
		b.WriteString("\ttstacks\n\t// kept is the holder in which the pooled parser keeps the scratch stacks.\n\tkept *tstacks\n")
	}
	b.WriteString("}\n\n")
	t.stacksDecl(b)
	if nests {
		fmt.Fprintf(b, "// The library shares the walk of the converters.\nfunc init() {\n\t%s.Walk = func(a any) *TWalk { return &a.(*tslabs).walk }\n}\n\n", hooksName)
	}
	b.WriteString("func (a *tslabs) SetBudgetControl(c *BudgetControl) { a.control = c }\n\n")
	fmt.Fprintf(b, "// tslabs is the storage of the string nodes that publication hands to the result.\nvar _ TPubStore = (*tslabs)(nil)\n\n// TAllocMatch and TAllocMatchValue allocate the published string nodes of the parse; a nil a allocates\n// each by itself. TCount counts what publication allocates for values without a static type, a step for each\n// element that the bytes are enough for, also during the parse.\nfunc (a *tslabs) TCount(n uint64) {\n\tif a != nil {\n\t\ta.extra += n\n\t\ta.observe(1 + n/16) // an element of a list takes 16 bytes\n\t}\n}\n\nfunc (a *tslabs) TAllocMatch() *%[1]s.TNode[string] {\n\tif a == nil {\n\t\treturn new(%[1]s.TNode[string])\n\t}\n\treturn astNew(&a.pubMatch)\n}\n\nfunc (a *tslabs) TAllocMatchValue() *%[1]s.TValue[string] {\n\tif a == nil {\n\t\treturn new(%[1]s.TValue[string])\n\t}\n\treturn astNew(&a.pubMatchV)\n}\n\n", libAlias)
	b.WriteString("// spend is a step of a conversion. A step during the parse is no event of logical units, whose checks\n// observe the memory limit; in the conversion of the result it observes the memory limit (observe).\nfunc (a *tslabs) spend() {\n\tif a.result {\n\t\ta.observe(1)\n\t}\n}\n\n// observe adds n steps, and observes the memory limit once for every 256 of them or more.\nfunc (a *tslabs) observe(n uint64) {\n\tif a.control == nil {\n\t\treturn\n\t}\n\ta.steps += n\n\tif a.steps >= 256 {\n\t\ta.steps = 0\n\t\ta.control.Observe()\n\t}\n}\n\n")
	// HeldBytes sums the working stacks for the memory limit: the scratch stacks, which are the library's
	// with every form of the chunks.
	if held := t.heldStacks(); t.G.countsMemory && len(held) > 0 {
		b.WriteString("// HeldBytes returns the bytes that the working stacks hold now.\nfunc (a *tslabs) HeldBytes() uint64 { return " + strings.Join(held, " + ") + " }\n\n")
	}
	// MemoryBytes sums the chunks for the memory limit, which reads it at its checks.
	chunks := []string{"a.extra", "a.pubMatch.MemoryBytes()", "a.pubMatchV.MemoryBytes()"}
	if nests {
		// The pending work of the conversion of nodes nested too deep for the stack.
		chunks = append(chunks, "a.walk.MemoryBytes()")
	}
	for _, name := range t.structs {
		chunks = append(chunks, "a.t"+name+".MemoryBytes()")
	}
	for _, name := range remembered {
		chunks = append(chunks, "a.t"+name+".MemoryBytes()")
	}
	if len(remembered) > 0 {
		// The map of the public forms by their values: a key and a value for each entry.
		chunks = append(chunks, "uint64(len(a.named))*uint64(unsafe.Sizeof([2]any{}))")
	}
	for _, l := range t.tlistOrder {
		chunks = append(chunks, "a."+l.name+"Chunk.MemoryBytes()")
	}
	b.WriteString("// MemoryBytes returns the bytes of the typed values allocated from the chunks.\nfunc (a *tslabs) MemoryBytes() uint64 { return " + strings.Join(chunks, " + ") + " }\n\n")
}

// heldStacks returns the expressions of the bytes that each working stack of the storage a holds.
func (t *TypedGen) heldStacks() []string {
	var held []string
	for _, l := range t.tlistOrder {
		if t.stacks[l.name] {
			held = append(held, "a."+l.name+"Stack.MemoryBytes()")
		}
	}
	return held
}

// chunkNames rewrites the names of the local chunk helpers (astChunk, astNew, astSlice) to those of the
// library (Chunk, Alloc, AllocSlice).
var chunkNames = chunkRename{regexp.MustCompile(`\bast(Chunk|New|Slice)\b`)}

type chunkRename struct{ re *regexp.Regexp }

// Replace returns src with the names of the local chunk helpers written as the library's.
func (c chunkRename) Replace(src string) string {
	return c.re.ReplaceAllStringFunc(src, func(m string) string {
		switch m {
		case "astChunk":
			return "Chunk"
		case "astNew":
			return "Alloc"
		}
		return "AllocSlice"
	})
}

// astHelperUnits are the conversion helpers of typed values; typedGo keeps those that the typed
// code names (shakeUnit). The object and list helpers that follow them are chosen by the options.
var astHelperUnits = []shakeUnit{
	{"astNode", `func astNode(v any) *StoredNode { n, _ := v.(*StoredNode); return n }

`},
	{"astIsNil", `func astIsNil(v any) bool  { n, ok := v.(*StoredNode); return v == nil || ok && n == nil }

`},
	{"astKid", `// astKid returns the value of element i of the tuple node n (nil if there is none).
func astKid(n *StoredNode, i int) any {
	if i < n.Len() {
		return UnboxNode(ElemNode(n, i))
	}
	return nil
}

`},
	{"astInt", `// astInt returns the int that the box of a rule value or a list element holds.
func astInt(v any) int       { i, _ := UnboxValue(v).(int); return i }

`},
	{"astString", `// astString returns the string that the box of a rule value or a list element holds.
func astString(v any) string { s, _ := UnboxValue(v).(string); return s }

`},
	{"astBool", `// astBool returns the bool that the box of a rule value or a list element holds.
func astBool(v any) bool     { x, _ := UnboxValue(v).(bool); return x }

`},
	{"astPtrInt", `// astPtrInt returns the int that v holds behind a pointer, counting it in n.
func astPtrInt(n *uint64, v any) *int {
	if i, ok := UnboxValue(v).(int); ok {
		*n += uint64(unsafe.Sizeof(i))
		return &i
	}
	return nil
}

`},
	{"astPtrString", `// astPtrString returns the string that v holds behind a pointer, counting it in n.
func astPtrString(n *uint64, v any) *string {
	if s, ok := UnboxValue(v).(string); ok {
		*n += uint64(unsafe.Sizeof(s))
		return &s
	}
	return nil
}

`},
	{"astPtrBool", `// astPtrBool returns the bool that v holds behind a pointer, counting it in n.
func astPtrBool(n *uint64, v any) *bool {
	if x, ok := UnboxValue(v).(bool); ok {
		*n += uint64(unsafe.Sizeof(x))
		return &x
	}
	return nil
}

`},
	{"astChunk", `// astChunk owns unused values and the next allocation size for one type.
// Handed-out values are never reused, even when a parse discards them.
type astChunk[T any] struct {
	free []T
	next int
	allocated int // the values allocated so far
}

// MemoryBytes returns the bytes of the values s has allocated.
func (s *astChunk[T]) MemoryBytes() uint64 {
	return uint64(s.allocated) * uint64(unsafe.Sizeof(*new(T)))
}

// astChunkRatio bounds a chunk by what its allocator has handed out: a chunk is at most the larger of its
// fixed limit and 1/astChunkRatio of the values allocated before it, so the chunks of a parse grow
// geometrically and their number is logarithmic in the output. The ratio is the library's chunkRatio.
const astChunkRatio = 32

// grow starts small and doubles up to the limit, or up to 1/astChunkRatio of the values allocated so far
// where that is more. The request is always satisfied.
func (s *astChunk[T]) grow(n, initial, limit int) {
	size := s.next
	if size == 0 {
		size = initial
	}
	for size < n {
		size *= 2
	}
	s.free = make([]T, size)
	s.allocated += size
	s.next = min(size*2, max(limit, s.allocated/astChunkRatio))
}

`},
}

// astFixedChunkHelper is astChunk without growth past the fixed limit, the form of the optimization
// typed-chunk-growth turned off.
const astFixedChunkHelper = `// astChunk owns unused values and the next allocation size for one type.
// Handed-out values are never reused, even when a parse discards them.
type astChunk[T any] struct {
	free []T
	next int
	allocated int // the values allocated so far
}

// MemoryBytes returns the bytes of the values s has allocated.
func (s *astChunk[T]) MemoryBytes() uint64 {
	return uint64(s.allocated) * uint64(unsafe.Sizeof(*new(T)))
}

// grow starts small and doubles up to limit. The request is always satisfied.
func (s *astChunk[T]) grow(n, initial, limit int) {
	size := s.next
	if size == 0 {
		size = initial
	}
	for size < n {
		size *= 2
	}
	s.free = make([]T, size)
	s.allocated += size
	s.next = min(size*2, limit)
}

`

// astNoChunkHelper is astChunk where every value and every list is allocated on its own: the storage of a parse
// then holds only their number for a type.
const astNoChunkHelper = `// astChunk counts the values of one type, each of which is allocated on its own.
type astChunk[T any] struct{ allocated int }

// MemoryBytes returns the bytes of the values s has allocated.
func (s *astChunk[T]) MemoryBytes() uint64 {
	return uint64(s.allocated) * uint64(unsafe.Sizeof(*new(T)))
}

`

const astObjectSlabHelper = `// astNew returns a new zero value from a chunk that grows from 8 values to at least 256 (astChunkRatio).
func astNew[T any](s *astChunk[T]) *T {
	if len(s.free) == 0 {
		s.grow(1, 8, 256)
	}
	v := &s.free[0]
	s.free = s.free[1:]
	return v
}

`

const astBootstrapObjectHelper = `// astNew allocates the first three values independently so a later
// published value cannot retain discarded early siblings through a chunk.
// Later values use the original chunk growth.
func astNew[T any](s *astChunk[T]) *T {
	if len(s.free) == 0 {
		if s.allocated < 3 {
			s.allocated++
			return new(T)
		}
		s.grow(1, 8, 256)
	}
	v := &s.free[0]
	s.free = s.free[1:]
	return v
}

`

const astListSlabHelper = `// astSlice returns n zero values with capacity n, so appending cannot overwrite
// another returned slice. Small-list chunks grow from 64 to at least 1,024 elements (astChunkRatio).
func astSlice[T any](s *astChunk[T], n int) []T {
	if n == 0 {
		return []T{} // an empty list, not nil
	}
	if n > 256 {
		s.allocated += n
		return make([]T, n)
	}
	if len(s.free) < n {
		s.grow(n, 64, 1024)
	}
	v := s.free[:n:n]
	s.free = s.free[n:]
	return v
}

`

const astBootstrapListHelper = `// astSlice allocates the first nonempty small list independently to keep
// its backing values separate from later published lists of the same type.
func astSlice[T any](s *astChunk[T], n int) []T {
	if n == 0 {
		return []T{} // an empty list, not nil
	}
	if n > 256 {
		s.allocated += n
		return make([]T, n)
	}
	if len(s.free) < n {
		if s.next == 0 {
			s.next = 64
			s.allocated += n
			return make([]T, n)
		}
		s.grow(n, 64, 1024)
	}
	v := s.free[:n:n]
	s.free = s.free[n:]
	return v
}

`

// Separate allocation is a same-generator reference for retained-heap and
// throughput measurements. Selecting it adds no generated library selector.
const astIndividualObjectHelper = `// astNew returns an independently allocated zero value.
func astNew[T any](s *astChunk[T]) *T {
	s.allocated += 1
	return new(T)
}

`

const astIndividualListHelper = `// astSlice returns an independent list with capacity n, including non-nil empties.
func astSlice[T any](s *astChunk[T], n int) []T {
	s.allocated += n
	return make([]T, n)
}

`

// tupleName reports whether name is that of a tuple type of typed values (Tuple1, Tuple2, ...).
func tupleName(name string) bool {
	digits := strings.TrimPrefix(name, "Tuple")
	if digits == name || digits == "" || digits[0] == '0' {
		return false
	}
	return strings.Trim(digits, "0123456789") == ""
}

// embeddedName returns the name of the field that embeds the Go type typ (such as *TNode[string] or
// *types.TNode[any]) in a struct: the type name without pointer, package and type arguments. The
// literal of the struct of a named node type is keyed by it, since go vet reports an unkeyed
// literal of a struct that another package declares.
func embeddedName(typ string) string {
	typ = strings.TrimPrefix(typ, "*")
	typ, _, _ = strings.Cut(typ, "[")
	if i := strings.LastIndexByte(typ, '.'); i >= 0 {
		typ = typ[i+1:]
	}
	return typ
}

// valueReaderForm is an entry point of ParseValue of the input of a reader.
type valueReaderForm struct {
	name, params, source, doc string
}

// valueReaderForms are ParseValueReader and ParseValueReaderAt.
var valueReaderForms = []valueReaderForm{
	{"ParseValueReader", "r io.Reader", "ReaderInput(r)", readerDoc("ParseValueReader", "ParseValue")},
	{"ParseValueReaderAt", "r io.ReaderAt, size int64", "ReaderAtInput(r, size)", readerAtDoc("ParseValueReaderAt", "ParseValue")},
}
