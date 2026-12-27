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
// twin is in only one of them. The recovery pass of a Document reads the entries of all these rules, and
// that of a batch parse or a stream those of the adoptable ones, so a parser without Documents has the
// IDs of these alone. A table that no recovery pass runs has none.
func (g *Generator) strictIDs(rules []*common.Rule) map[*common.Rule]int {
	strict := g.strictOf[g.Table]
	inserts := g.insertionTable()
	dependent := func(r *common.Rule) bool { return !r.PassIndependent(inserts) }
	if strict == nil || !slices.ContainsFunc(rules, dependent) {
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
		if !g.Document && !r.AdoptableIn(inserts) {
			continue
		}
		if id, ok := ids[form{r.Name, r.Novalue}]; ok && r.PassIndependent(inserts) {
			out[r] = id
		}
	}
	return out
}

// entryRules returns the rules of the table being generated that a pass can enter: the start rules, and
// the rule that the parser starts from. A recognizer is entered at that rule alone.
func (g *Generator) entryRules() []*common.Rule {
	names := []string{g.start.Name}
	if g.Table != "recRules" && g.Table != "insRecRules" {
		for _, name := range g.Prog.StartRules {
			if name != g.start.Name {
				names = append(names, name)
			}
		}
	}
	rules := make([]*common.Rule, len(names))
	for i, name := range names {
		rules[i] = g.Prog.ByName[name]
	}
	return rules
}
