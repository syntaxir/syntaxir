package flowlower

import (
	"fmt"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/flow"
	"syntaxir.dev/sxir/internal/ir/core"
)

// The operations of commit points (lowerdata.Options.Commits). A commit site commits at the end of each
// iteration (a scan at the end of each chunk of ScanCommitSpan characters and at its end; chunkCommit),
// after the test of a scan site at ScanHotSpan characters (flow.scanReach), under the guard
// of flow.minReached over the counts of the repetitions with a minimum of 2 or more on its path and, at
// a scan site, the count of the walk against its threshold (flow.scanHot). A committed call carries
// the guard of its own path. Each expression on a committed path begins with flow.anchor and, where
// it matches, ends with flow.unanchor; where it fails, the expression around it that goes on (an
// optional, a repetition or a choice) or the call of the frame releases its anchor with its own, so the
// anchors recorded at any time are bounded by the depth of the committed paths. Every operation but
// flow.minReached, a pure comparison, does nothing in a frame that is not committed.

// commitsOn reports whether the lowering emits the operations of commit points.
func (l *lowerer) commitsOn() bool { return l.opts.Commits != nil }

// countOf records count as the variable of the count of the repetition n, which the guards of the
// commit sites and committed calls below it read.
func (l *lowerer) countOf(n *core.Repeat, count string) {
	if !l.commitsOn() {
		return
	}
	if l.counts == nil {
		l.counts = map[*core.Repeat]string{}
	}
	l.counts[n] = count
}

// commitGuard returns the guard of a commit point or a committed call with the repetitions guards on
// its path and the pairs of a count and its least value extra (flow.minReached), or nil when there is
// nothing to compare. The repetitions are lowered in the same function: a node that holds an anchor is
// never outlined (outlines).
func (l *lowerer) commitGuard(guards []*core.Repeat, extra ...code.Expr) code.Expr {
	var args []code.Expr
	for _, q := range guards {
		c, ok := l.counts[q]
		if !ok {
			panic(fmt.Sprintf("flow: the count of the repetition %d that guards a commit is not a variable of %s", q.Attrs().ID, l.fn.Name))
		}
		args = append(args, use(c), num(q.Min))
	}
	args = append(args, extra...)
	if len(args) == 0 {
		return nil
	}
	g := l.decl("x", prim.TypeBool)
	l.set(g, call(flow.OpMinReached, nil, args...))
	return use(g)
}

// commit emits the commit point at the end of an iteration of the repetition or scan n, if n is a
// commit site, with the pairs extra that the site compares besides its guards.
func (l *lowerer) commit(n core.Node, extra ...code.Expr) {
	if !l.commitsOn() || l.dead {
		return
	}
	site, ok := l.opts.Commits.Sites[n]
	if !ok {
		return
	}
	var args []code.Expr
	if g := l.commitGuard(site.Guards, extra...); g != nil {
		args = []code.Expr{g}
	}
	l.emit(do(flow.OpCommit, nil, args...))
}

// chunkCommit emits the commit point of the scan n, a commit site, at the end of a chunk: after an
// iteration whose count has reached next, where the chunk ends, as well as the pairs least and the
// guards of the site, it commits and the next chunk ends ScanCommitSpan characters further. The scan
// commits again at its end, where its last chunk ends.
func (l *lowerer) chunkCommit(n core.Node, count, next string, least []code.Expr) {
	if l.dead {
		return
	}
	extra := append(slices.Clip(least), use(count), use(next))
	g := l.commitGuard(l.opts.Commits.Sites[n].Guards, extra...)
	l.emit(do(flow.OpCommit, nil, g))
	l.emit(&code.If{Cond: use(g.(*code.Local).Name), Then: &code.Block{Stmts: []code.Stmt{
		code.Assign(next, code.Bin("+", use(count), num(flow.ScanCommitSpan))),
	}}})
}

// commitSite reports whether n is a commit site of the lowering.
func (l *lowerer) commitSite(n core.Node) bool {
	if !l.commitsOn() {
		return false
	}
	_, ok := l.opts.Commits.Sites[n]
	return ok
}

// scanThreshold emits the threshold of the walk of the scan site, numbered site, that begins at the
// position, if the walk of n is a commit site, and returns its variable, or "".
func (l *lowerer) scanThreshold(n core.Node, site int) string {
	if !l.commitSite(n) {
		return ""
	}
	t := l.decl("x", prim.TypeInt)
	l.set(t, call(flow.OpScanHot, prim.Site(site)))
	return t
}

// ruleCall returns the call of the rule that n calls, committed if n is a committed call, with its guard.
func (l *lowerer) ruleCall(n *core.Call) code.Expr {
	return l.committedCall(n, prim.RuleCall{Rule: n.Rule, Level: n.Level, Left: n.Left})
}

// committedCall returns the call imm of the rule that n calls, committed if n is a committed call,
// with its guard, and marks it if it reads a growing result (prim.RuleCall.Growing).
func (l *lowerer) committedCall(n *core.Call, imm prim.RuleCall) code.Expr {
	imm.Growing = l.tab.growing[n]
	if !l.commitsOn() {
		return call(flow.OpCallRule, imm)
	}
	cc, ok := l.opts.Commits.Calls[n]
	if !ok {
		return call(flow.OpCallRule, imm)
	}
	imm.Commit = true
	if g := l.commitGuard(cc.Guards); g != nil {
		return call(flow.OpCallRule, imm, g)
	}
	return call(flow.OpCallRule, imm)
}

// anchors reports whether n begins with an anchor.
func (l *lowerer) anchors(n core.Node) bool {
	return l.commitsOn() && l.opts.Commits.Anchors[n] && l.anchoring != n
}

// anchored lowers n between flow.anchor at its start and flow.unanchor where it matches.
func (l *lowerer) anchored(n core.Node, s *scope, build bool, fail string) code.Expr {
	var keep prim.Keep
	if ch, ok := n.(*core.Choice); ok {
		k := l.opts.Commits.Choices[ch]
		keep = prim.Keep{UTF8: k.KeepUTF8, UTF16: k.KeepUTF16}
	}
	a := l.decl("x", prim.TypeInt)
	l.set(a, call(flow.OpAnchor, keep, pos()))
	prev := l.anchoring
	l.anchoring = n
	v := l.node(n, s, build, fail)
	l.anchoring = prev
	if !l.dead {
		l.emit(do(flow.OpUnanchor, nil, use(a)))
	}
	return v
}

// holdsAnchor reports whether n or a node in it begins with an anchor or is a committed call, which
// keeps n in the function of its frame.
func (l *lowerer) holdsAnchor(n core.Node) bool {
	if !l.commitsOn() {
		return false
	}
	found := false
	core.Walk(n, func(x core.Node) {
		if l.opts.Commits.Anchors[x] {
			found = true
		}
		if c, ok := x.(*core.Call); ok {
			if _, ok := l.opts.Commits.Calls[c]; ok {
				found = true
			}
		}
	})
	return found
}
