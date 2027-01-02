package check

import (
	"syntaxir.dev/sxir/internal/cancel"
	"syntaxir.dev/sxir/internal/frontend/astinspect"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// Value-less lexical rules.
//
// Ordinary parses do not memoize a transient rule; a Document memoizes it all the same. Its value-free
// twin is a value-less lexical rule when the twin builds no value and reads nothing but the text
// (spec/runtime/parsing.md#evaluations-of-rules): an entry of it holds no value, and the callers that a
// Document memoizes reuse the short ones, so a Document stores only its evaluations that go far
// (spec/runtime/documents.md#reuse-model). Every backend reads the class from the twin's Lexical,
// which markLexicalTwins sets here, once for all of them.

// markLexicalTwins sets Lexical on the value-free twins of the program that are value-less lexical
// rules: the twin of a transient rule that reads no variable and cannot insert a token, whose body,
// and the body of every rule that it reaches, has no capture, predicate (and so no binding), inline
// action, #recover, #stream or #missing, and calls only rules that have a twin, without a level
// restriction. Such a twin builds no value, since a twin builds one only inside a capture, and its
// result is a function of the text alone: no rule of a left-recursive cycle has a twin.
func (c *Compiler) markLexicalTwins(control *cancel.Control) {
	prog := c.Model
	for _, t := range prog.Twins {
		control.Poll()
		t.Lexical = t.Novalue && t.Memo && t.Transient && !t.Leader && !t.Missing && len(t.Vars) == 0 &&
			c.lexical[prog.ByName[t.Name]]
	}
}

// lexicalRules returns the rules whose body, and the body of every rule that they reach, holds only
// the expressions that markLexicalTwins admits: the greatest set of rules that can have a twin
// (TwinOK, as the rules' flags set it, before a program that builds no tree clears it) whose own
// body admits them and whose callees are all in the set.
func (c *Compiler) lexicalRules(control *cancel.Control) map[*Rule]bool {
	prog := c.Model
	in := map[*Rule]bool{}
	callees := map[*Rule][]*Rule{}
	for _, r := range prog.RuleList {
		control.Poll()
		if !r.TwinOK || r.Missing || len(r.Vars) > 0 {
			continue
		}
		ok := true
		astinspect.WalkExprControlled(r.BodyExpr(), func(x ast.Expr) {
			switch x := x.(type) {
			case *ast.Capture, *ast.Predicate, *ast.InlineAction, *ast.Recovery, *ast.Stream, *ast.OperatorsRule:
				ok = false
			case *ast.Attributed:
				for _, a := range x.Attrs {
					if a.Name == "missing" || a.Name == "recover" || a.Name == "stream" {
						ok = false
					}
				}
			case *ast.Ref:
				k := prog.ByName[x.Name]
				if x.Level != "" || k == nil {
					ok = false
				}
				callees[r] = append(callees[r], k)
			}
		}, control)
		in[r] = ok
	}
	for changed := true; changed; {
		changed = false
		for _, r := range prog.RuleList {
			control.Poll()
			if !in[r] {
				continue
			}
			for _, k := range callees[r] {
				if !in[k] {
					in[r], changed = false, true
					break
				}
			}
		}
	}
	return in
}
