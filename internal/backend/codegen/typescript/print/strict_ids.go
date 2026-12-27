package print

import (
	"slices"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
)

// strictPrograms returns, for each table of p that a recovery pass runs, the program whose table the
// strict pass before it runs: the strict program or its recognizer, or, for a parser without them, the
// parser's own program or recognizer. A recognize-only parser recognizes with its one table.
func (p *Parser) strictPrograms() map[string]*common.Program {
	node, rec := p.Prog, p.Rec
	if rec == nil {
		rec = p.Prog
	}
	if p.Strict != nil {
		node = p.Strict
	}
	if p.StrictRec != nil {
		rec = p.StrictRec
	}
	out := map[string]*common.Program{"rules": node, "recRules": rec, "insRules": node, "insRecRules": rec}
	if p.Opts.RecognizeOnly {
		out["rules"] = rec
	}
	return out
}

// strictIDs returns the Rule.strictId of each rule of rules, the printed rules of the table being
// generated, that has one: the ID of the rule of the same name and value form in the table that the
// strict pass runs, when both are pass-independent in the recovery pass that runs the table, as
// state.LinkStrict links the rules of the engine. The IDs of the two tables differ where a value-free
// twin is in only one of them. Only the recovery pass of a Document reads them, so any other parser has
// none, nor has a table that no recovery pass runs.
func (g *Generator) strictIDs(rules []*common.Rule) map[*common.Rule]int {
	strict := g.strictOf[g.Table]
	inserts := g.insertionTable()
	dependent := func(r *common.Rule) bool { return !r.PassIndependent(inserts) }
	if !g.Document || strict == nil || !slices.ContainsFunc(rules, dependent) {
		return nil
	}
	type form struct {
		name    string
		novalue bool
	}
	ids := map[form]int{}
	for _, s := range slices.Concat(strict.RuleList, strict.Twins) {
		if s.PassIndependent(inserts) {
			ids[form{s.Name, s.Novalue}] = s.ID
		}
	}
	out := map[*common.Rule]int{}
	for _, r := range rules {
		if id, ok := ids[form{r.Name, r.Novalue}]; ok && r.PassIndependent(inserts) {
			out[r] = id
		}
	}
	return out
}
