package action

import (
	"fmt"
	"slices"

	"syntaxir.dev/sxir/internal/ir/code"
)

// The sites of an Action module.
//
// The Action module of a table (code.ActionStage) holds one function for each action site of the
// table's Core IR, in the order of the sites (core.ActionSites): the action of a rule, the action of
// a line of an Operators Rule, a predicate and the value of a binding. Each function has the
// attributes Site. A function evaluates its action expression and returns its value and its failure,
// with the signature of the callable type Action, or, in place of a rule's action or of the action of
// an operand line of an Operators Rule (Site.Result), it
// assigns the value to a local of its own and raises a failure (action.raise). The module also
// declares the compositions that the functions call, which have no attributes.

// SiteKind is the kind of an action site.
type SiteKind uint8

const (
	SiteRule SiteKind = iota // the action of a rule
	SiteLine                 // the action of a line of an Operators Rule
	SitePred                 // a predicate
	SiteBind                 // the value of a binding
)

var siteKindNames = [...]string{SiteRule: "rule", SiteLine: "line", SitePred: "predicate", SiteBind: "binding"}

func (k SiteKind) String() string {
	if int(k) < len(siteKindNames) {
		return siteKindNames[k]
	}
	return fmt.Sprintf("SiteKind(%d)", k)
}

// Site is the attributes of a function of an Action module: the site whose action expression it
// evaluates, and the facts that the lowering records for the Action passes, which the step
// action-finish drops.
type Site struct {
	// Site is the number of the site among the action sites of the table's Core IR.
	Site int
	Kind SiteKind
	// Rule is the ID of the rule of the site.
	Rule int
	// Operand says of a line site that its line is an operand line of the Operators Rule, whose
	// action a table may evaluate in place; the action of an operator line is applied to the
	// operands that the rule holds, never in place.
	Operand bool
	// Result, if not empty, names the local of the function that its body assigns the value to last,
	// in place of a rule's action or of the action of an operand line: the function has no results
	// and a failure ends the parse by action.raise. Otherwise the function returns the value and the
	// failure.
	Result string
	// Membership, if not nil, says that the action expression compares the text of one capture or
	// local with string literals, text($x) == "a" || ..., as the lowering wrote it.
	Membership *Membership
	// Static is the static value type of the rule of the action (code.StaticType) if it has one and
	// the function may return its value so. In a typed function (Typed) it is the type of Result.
	Static string
	// List is the name of the type of the value if that is a list type of the module (core.Rule.List). A
	// function of lists of such a site gives the range of the elements in place of the value, and its Static is
	// the list type.
	List string
	// Typed marks the function in place of a rule's action that gives the value as a value of the static
	// type Static (package tval), from captures held in registers of the types it reads them in.
	Typed bool
	// Lists marks a typed function that takes the elements of lists from the scratch stacks on which its
	// caller put them (tval.part), beside the typed function of the site that takes every capture as a value.
	Lists bool
	// Structs are the struct literals that the lowering made of their fields (action.struct), in the
	// order of their statements.
	Structs []StructLit
}

// Membership is the fact of an action expression text($x) == "a" || ...: the read of the capture or
// local and the distinct literals, in the order written. Text says that the capture sets a text slot,
// whose text action.readText reads.
type Membership struct {
	Read Read
	Lits []string
	Text bool
}

// StructLit is the fact of a struct literal that the lowering made of its fields: the local that
// holds the struct (action.struct), the fields that its type declares, in order, and, for each field
// as written, the local that the lowering let its value to, or "" if the value is a local or a
// constant that it used as it is. The calls of action.setField and cover take the fields in the
// order written.
type StructLit struct {
	Node     string
	Declared []string
	Lets     []string
}

// SiteOf returns the attributes of the function f of an Action module, or nil for a composition.
func SiteOf(f *code.Func) *Site {
	s, _ := f.Attrs.(*Site)
	return s
}

// SiteFuncs indexes the functions of the sites of the Action module m by the number of their site:
// funcs holds those that return the value and the failure, inPlace those in place of a rule's action
// (Site.Result), and typed those in place that give a value of a static type (Site.Typed) from values
// (ListFuncs holds the others).
func SiteFuncs(m *code.Module) (funcs, inPlace, typed map[int]*code.Func) {
	funcs, inPlace, typed = map[int]*code.Func{}, map[int]*code.Func{}, map[int]*code.Func{}
	for _, f := range m.Funcs {
		if s := SiteOf(f); s != nil {
			switch {
			case s.Lists:
			case s.Typed:
				typed[s.Site] = f
			case s.Result == "":
				funcs[s.Site] = f
			default:
				inPlace[s.Site] = f
			}
		}
	}
	return funcs, inPlace, typed
}

// ListFuncs indexes the typed functions of the Action module m that take elements from scratch stacks
// (Site.Lists) by the number of their site.
func ListFuncs(m *code.Module) map[int]*code.Func {
	out := map[int]*code.Func{}
	for _, f := range m.Funcs {
		if s := SiteOf(f); s != nil && s.Lists {
			out[s.Site] = f
		}
	}
	return out
}

func init() { code.RegisterStageCheck[code.Action](verifySites) }

// verifySites checks the functions of an Action module beyond Verify: every function with attributes
// has those of Site, with the signature that its form needs, and no site has two functions of one
// form.
func verifySites(m *code.Module) error {
	type form struct {
		site                  int
		inPlace, typed, lists bool
	}
	seen := map[form]string{}
	act := m.HandleType(Action)
	for _, f := range m.Funcs {
		if f.Attrs == nil {
			continue
		}
		s := SiteOf(f)
		if s == nil {
			return fmt.Errorf("function %s: attributes of type %T, not of an action site", f.Name, f.Attrs)
		}
		if len(f.Params) != 1 || f.Params[0].Type != code.THandle(Act) {
			return fmt.Errorf("function %s: the function of a site takes the action context alone", f.Name)
		}
		if s.Result == "" {
			if act == nil || act.Callable == nil || !slices.Equal(f.Results, act.Callable.Results) {
				return fmt.Errorf("function %s: the function of a site returns the results of %s", f.Name, Action)
			}
		} else {
			if s.Kind != SiteRule && !(s.Kind == SiteLine && s.Operand) {
				return fmt.Errorf("function %s: a %s site evaluated in place", f.Name, s.Kind)
			}
			result := code.THandle(Datum)
			if s.Typed {
				result = code.TStatic(s.Static)
				if t := m.Static(s.Static); s.Lists && t != nil && t.IsList() {
					result = code.TRange(s.Static)
				}
			}
			if len(f.Results) != 0 || !slices.Contains(f.Locals, code.P(s.Result, result)) {
				return fmt.Errorf("function %s: a function in place has no results and declares its local %s", f.Name, s.Result)
			}
		}
		if s.Operand && s.Kind != SiteLine {
			return fmt.Errorf("function %s: a %s site of an operand line", f.Name, s.Kind)
		}
		if s.Typed && s.Result == "" {
			return fmt.Errorf("function %s: a typed function that is not in place", f.Name)
		}
		if s.Lists && !s.Typed {
			return fmt.Errorf("function %s: a function of lists that is not typed", f.Name)
		}
		k := form{s.Site, s.Result != "", s.Typed, s.Lists}
		if prev, ok := seen[k]; ok {
			return fmt.Errorf("functions %s and %s: two functions of site %d of one form", prev, f.Name, s.Site)
		}
		seen[k] = f.Name
	}
	return nil
}
