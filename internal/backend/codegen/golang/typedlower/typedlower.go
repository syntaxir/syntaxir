// Package typedlower holds the passes of the typed values of a Go parser in registers of their own Go
// types (design record 102): typed-actions, which adds to the Action module of a typed table the
// functions that give a rule's value as a value of its static type, and typed-rules, which gives the
// rules of the table that end in one a result of that type and the registers that hold it.
package typedlower

import (
	"syntaxir.dev/sxir/internal/pass"
)

// TypedLowering is the parameter of both steps: the typed table holds the values of rules whose type
// is a struct type, a string node type, or a join of struct and string node types, in registers of
// that type, and a string node, also one that a capture makes, as the offsets of its match until it
// is stored. Each such rule is one site, a RuleSite.
const TypedLowering = "typed-lowering"

// RuleSite is a site of TypedLowering: the name of a rule that can return a value of its static type.
type RuleSite string

// SiteLabel names the site by its rule.
func (r RuleSite) SiteLabel() string { return string(r) }

func init() {
	pass.Register(pass.Flag{Name: TypedLowering, Kind: pass.KindBackend, Default: 0, Experiment: true,
		Doc:       "hold the values of struct types in registers of their Go types in the rules of the typed table, gather their lists on typed stacks, keep string nodes as the offsets of their matches until they are stored, and make structs without the context of an action where it is not read (typed Go)",
		Tradeoff:  "Fewer conversions through the value interface against a second form of the actions and an adapter for each memoized rule",
		Mechanism: "A360", Record: 227, Backends: pass.On(pass.BackendTypedGo),
		Witnesses: []string{"typed list fields"}})
}
