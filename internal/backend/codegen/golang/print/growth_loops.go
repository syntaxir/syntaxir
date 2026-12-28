package print

import (
	"fmt"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/middleend/flowplan/plandata"
)

// growthLoop prints the growth-loop function of the leader r that the plan of the table holds
// (plandata.GrowthLoop, design record 103), and sets it as the Loop of r's row, which the calls of the
// library run in place of r's growth in the parses that take direct calls. A table whose plan has none
// for r prints nothing.
//
// The function is the growth as the library's call makes it after the entry of the call: the call has
// counted its unit and holds no nesting level, which each step takes for itself (flow.enterRule), so the
// method adds no unit, level or rollback around the function's body. A failure leaves the position
// where the call restores it. A framed function (lowerdata.FramedLoop) opens and ends the frames of the
// evaluations that it makes, so its method opens none either.
func (g *Generator) growthLoop(r *common.Rule) {
	if g.plan == nil || g.Traced {
		return
	}
	spec, ok := g.plan.Func(plandata.Key{Use: plandata.GrowthLoop, Rule: r.ID})
	if !ok {
		return
	}
	l := g.planned(spec.Key)
	g.Cur = r
	name := g.ruleFunc("g"+g.plainPrefix(), r.ID)
	m := &g.Methods
	head := fmt.Sprintf("// %s, growth loop\nfunc %s(p *%s) (%s, bool) {\n", r.Name, name, g.recv(), g.valType())
	row := fmt.Sprintf("\t%s[%d].Loop = %s\n", g.Table, r.ID, name)
	if prim.AttrsOf(l.Func).Frame {
		body := newPrimPrinter(g, true, l).execFramedBody(l)
		m.WriteString(head + body + "}\n\n")
		g.Init.WriteString(row)
		return
	}
	p := newPrimPrinter(g, false, l)
	var d *flatRule
	if g.typed() {
		d = g.execFlatRule(p, l)
	} else {
		d = g.execRecRule(p, l)
	}
	if d == nil {
		return
	}
	if d.static != "" || d.binds {
		g.Unprintable("the growth loop of rule " + r.Name)
		return
	}
	m.WriteString(head)
	var vs []dvar
	if d.start {
		vs = append(vs, dvar{"start", "int"})
	}
	if d.succeed {
		vs = append(vs, dvar{"v", g.valType()})
	}
	if d.ctx {
		vs = append(vs, dvar{"c", "*" + g.ctxType()})
	}
	m.WriteString(varLinesExcept(append(vs, d.vars...), d.dead, d.quiet))
	if d.start {
		m.WriteString("\tstart = p.Pos\n")
	}
	m.WriteString(d.body)
	if d.succeed {
		m.WriteString("\treturn v, true\n")
	}
	if d.fail {
		m.WriteString("fail:\n\treturn nil, false\n")
	}
	m.WriteString("}\n\n")
	g.Init.WriteString(row)
}
