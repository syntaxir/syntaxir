package actionlower

import (
	"fmt"
	"slices"
	"strconv"

	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/action"
	ir "syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/pass/pipe"
)

// The Action module of a table.
//
// The step actionlower (Lowering) lowers the action expressions of a table once, into its Action
// module (code.ActionStage): one function for each action site of the table's Core IR, in the order
// of the sites (ir.ActionSites), which the Flow operations of the table name by their number. Each
// function returns the value of its action expression and its failure, with the projections of its
// rule (Options.Proj) and, if the table counts logical compute units, the visits of the elements that
// its loops visit (Options.Visits). The forms that a target chooses are the passes that follow it in
// the Action segment of the target's pipeline.

// PassLower is the name of the step actionlower.
const PassLower = "actionlower"

// CounterSites is the counter of actionlower: the action sites that it lowered.
const CounterSites = "sites"

// ConcatFusion is the parameter of actionlower that fuses a concat call whose arguments are all calls
// of list, map or concat that can themselves be fused: the elements of its arguments are pushed as
// they are made, without the lists of the arguments. Each concat call that can be fused is one site of
// it, a ConcatSite; one that is part of a fused concat is fused with it and is no site.
const ConcatFusion = "concat-fusion"

// ConcatSite is a site of ConcatFusion: the k-th concat call that can be fused in the action
// expression of the action site Site, of the rule named Rule.
type ConcatSite struct {
	Rule    string
	Site, K int
}

// SiteLabel names the rule, the function of the action site and the concat call.
func (s ConcatSite) SiteLabel() string {
	return s.Rule + "/" + SiteFunc(s.Site) + "/concat" + strconv.Itoa(s.K)
}

func init() {
	pass.Register(pass.Flag{Name: ConcatFusion, Kind: pass.KindActionPass, Default: 1,
		Doc:       "push the elements of the list, map and concat arguments of a concat call as they are made, without their lists",
		Tradeoff:  "Fewer lists built and copied by actions, and smaller parsers; no measured cost",
		Mechanism: "E060", Record: 159, Backends: pass.Engines | pass.Generated,
		Witnesses: []string{"concat fusion"}})
}

// Lowering is the step actionlower: it lowers the action expressions of the table to its Action module.
var Lowering = pipe.New(pipe.Def[*plandata.TableIR, code.At[code.Action]]{
	Decl: pipe.Decl{Name: PassLower, Required: true, Counters: []string{CounterSites},
		Params: []string{ConcatFusion}, Patterns: []string{ConcatFusion},
		Obligation: "Each function evaluates the action expression of its site as Core IR defines it."},
	In: plandata.TableCoreIR, Out: code.ActionStage,
	Run: func(c *pipe.Ctx[*plandata.TableIR], t *plandata.TableIR) (code.At[code.Action], pass.PreservedSet, error) {
		on := c.Value(ConcatFusion) != 0
		fuse := func(s ConcatSite) bool { return on && c.Allow(ConcatFusion, s) }
		u, n, err := lowerTable(t.M, t.Opts.Logical, t.Opts.TextRange, fuse, t.Opts.Uncopied, cancel.New(c.Context()))
		if err != nil {
			return code.At[code.Action]{}, pass.PreserveNone(), err
		}
		if !t.Opts.Node {
			u.Module().Statics = statics(t.M)
		}
		c.Count(CounterSites, n)
		return u, pass.PreserveNone(), nil
	},
})

// statics returns the static value types of the Core module m (ir.Module.Statics) as an Action module
// declares them. A field or an element without a static type takes a value of the runtime, which its store converts.
func statics(m *ir.Module) []*code.StaticType {
	named := func(static string) code.Type {
		if static != "" {
			return code.TStatic(static)
		}
		return code.THandle(action.Datum)
	}
	var out []*code.StaticType
	for _, s := range m.Statics {
		t := &code.StaticType{Name: s.Name, Members: slices.Clone(s.Members), String: s.String, Source: s.Type}
		for _, f := range s.Fields {
			t.Fields = append(t.Fields, code.P(f.Name, named(f.Static)))
		}
		if s.List {
			t.Elem = named(s.Elem)
		}
		out = append(out, t)
	}
	return out
}

// SiteFunc returns the name of the function of the site i in an Action module.
func SiteFunc(i int) string { return "site" + strconv.Itoa(i) }

// lowerTable lowers the action expressions of the sites of the Core module m into a new Action
// module, counting the visits of loop elements if visits (Options.Visits), reading as ranges the
// slots of the rules that ranges names (lowerdata.Options.TextRange, Options.Texts) and fusing the concat calls that fuse fuses
// (ConcatFusion), making the recorded concat calls of one list without a copy if uncopied (lowerdata.Options.Uncopied),
// and returns it with the number of sites. It polls control, which may be nil, for
// each site and each action expression.
func lowerTable(m *ir.Module, visits bool, ranges func(ir.Slot) bool, fuse func(ConcatSite) bool, uncopied bool, control *cancel.Control) (code.At[code.Action], int, error) {
	mod, err := actionModule()
	if err != nil {
		return code.At[code.Action]{}, 0, err
	}
	mod.Dialects = dialects(mod)
	sites := ir.ActionSitesOf(m)
	proj := map[int]map[string]string{}
	for i, s := range sites.Sites {
		control.Poll()
		p, ok := proj[s.Rule]
		if !ok {
			p = projections(m.Rules[s.Rule].Body)
			proj[s.Rule] = p
		}
		rule, site := m.Rules[s.Rule].Name, i
		ts := textSlots(m.Rules[s.Rule], ranges)
		o := Options{Visits: visits, Proj: p, Texts: ts, Control: control, Fuse: func(k int) bool { return fuse(ConcatSite{rule, site, k}) }}
		if uncopied {
			o.Same, o.Shared = m.Rules[s.Rule].Direct.Same, m.Rules[s.Rule].Direct.Shared
		}
		f, l, err := lowerFunc(mod, SiteFunc(i), s.Action, o)
		if err != nil {
			return code.At[code.Action]{}, 0, fmt.Errorf("rule %s: %w", m.Rules[s.Rule].Name, err)
		}
		at := &action.Site{Site: i, Kind: siteKind(s.Kind), Rule: s.Rule, Membership: l.membership, Structs: l.structs}
		switch at.Kind {
		case action.SiteRule:
			at.Static, at.List = m.Rules[s.Rule].Static, m.Rules[s.Rule].List
		case action.SiteLine:
			// The value of a line of an Operators Rule is a value of the rule.
			at.Static = m.Rules[s.Rule].Static
		}
		f.Attrs = at
	}
	return code.EnterAction(mod), len(sites.Sites), nil
}

// siteKind returns the kind of an Action function of a site of the kind k.
func siteKind(k ir.ActionSiteKind) action.SiteKind {
	switch k {
	case ir.SiteRule:
		return action.SiteRule
	case ir.SiteLine:
		return action.SiteLine
	case ir.SitePred:
		return action.SitePred
	case ir.SiteBind:
		return action.SiteBind
	}
	panic(fmt.Sprintf("actionlower: action site kind %d", k))
}

// dialects returns the dialects of the operations that m declares, which are legal in an Action
// module, with that of the operations that the Action passes add (action.NewOp).
func dialects(m *code.Module) []string {
	out := []string{action.Dialect}
	for _, o := range m.Ops {
		if !slices.Contains(out, o.Dialect) {
			out = append(out, o.Dialect)
		}
	}
	slices.Sort(out)
	return out
}

// textSlots returns the names of the slots of the rule r that ranges names, or nil if there are none.
func textSlots(r *ir.Rule, ranges func(ir.Slot) bool) map[string]bool {
	var out map[string]bool
	for _, s := range r.Scope {
		if ranges(s) {
			if out == nil {
				out = map[string]bool{}
			}
			out[s.Name] = true
		}
	}
	return out
}

// projections returns the projected captures of a rule body, mapped to the field each gathers
// (ir.Capture.Project): an action expression of the rule reads the list of such a capture as the
// values of that field (Options.Proj).
func projections(body ir.Node) map[string]string {
	var proj map[string]string
	ir.Walk(body, func(n ir.Node) {
		if c, ok := n.(*ir.Capture); ok && c.Project != "" {
			if proj == nil {
				proj = map[string]string{}
			}
			proj[c.Name] = c.Project
		}
	})
	return proj
}
