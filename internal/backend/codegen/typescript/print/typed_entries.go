package print

import (
	"sort"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/types"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// TypedTable and InsTypedTable are the typed table of a parser with typed output and the typed table
// of its insertion program, which the typed parses with missing-token insertion enabled run.
const (
	TypedTable    = "typed"
	InsTypedTable = "insTyped"
)

// TypedEntries decides the typed entry points of the parser p (see typedTS): parseValue and the case
// of parseRuleValue of each start rule build the values of the rule directly with the typed library
// (typed.ts) if every value of the rule has a typed form of its own (common.TypedDirect.DirectOK) and
// direct allows it, which is asked once for each such rule; every other one converts the Node result
// of its rule. It returns the IDs of the rules whose entry points build their values directly,
// whether an entry point runs the typed table (typed), and whether one converts the Node result of a
// rule, which needs the Node rule bodies (nodes). A Document and a stream convert the Node results
// that they keep, so a parser with either needs the Node rule bodies.
func TypedEntries(p *Parser, direct func(*common.Rule) bool) (rules map[int]bool, typed, nodes bool, err error) {
	t, err := newTypedGen(p.Prog)
	if err != nil {
		return nil, false, false, err
	}
	d := t.direct(p.Prog)
	rules = map[int]bool{}
	decided := map[int]bool{}
	isDirect := func(r *common.Rule) bool {
		if v, ok := decided[r.ID]; ok {
			return v
		}
		v := d.DirectOK(t.RuleRef(r.Name)) && direct(r)
		decided[r.ID] = v
		if v {
			rules[r.ID] = true
		}
		return v
	}
	for _, r := range append([]*common.Rule{p.Start}, startRules(p.Prog)...) {
		if isDirect(r) {
			typed = true
		} else {
			nodes = true
		}
	}
	if p.Opts.Document || p.Opts.Stream {
		nodes = true
	}
	return rules, typed, nodes, nil
}

// startRules returns the start rules of the program prog, which parseRuleValue can name.
func startRules(prog *common.Program) []*common.Rule {
	rs := make([]*common.Rule, len(prog.StartRules))
	for i, name := range prog.StartRules {
		rs[i] = prog.ByName[name]
	}
	return rs
}

// direct returns what decides which rules of the program prog the typed library can build the values
// of directly: an optional value of an int, a string or a bool is null where it is absent, which a
// struct field holds as it is (optKind).
func (t *tsTypedGen) direct(prog *common.Program) *common.TypedDirect {
	var structs []string
	for name, spec := range prog.Types {
		if td, ok := spec.(*ast.TypeDef); ok && td.Struct() != nil {
			structs = append(structs, name)
		}
	}
	sort.Strings(structs)
	return &common.TypedDirect{Prog: prog, Info: t.info, Structs: structs, OptScalar: func(elem types.Ty) bool {
		k := optKind(t.conversionKey(elem))
		return k != "" && k != "tuple"
	}}
}
