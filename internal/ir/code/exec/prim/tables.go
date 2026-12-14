package prim

import (
	"fmt"

	"syntaxir.dev/sxir/internal/ir/code"
)

// Tables are the module attributes of grammar code (code.Module.Attrs) at the Flow and the Exec
// stage: the tables that the immediates of its operations index, one per module, as a Core module has
// one of each. The lowering from Core IR fills them in the order of the Core module, so that an
// index is the same number in both IRs.
type Tables struct {
	// Exps holds the expectations by ExpID.
	Exps []string
	// Classes holds the character classes by ClassID.
	Classes []Class
	// Summaries holds the failure summaries by SummaryID, a body shared by the calls of a rule once.
	Summaries []Summary
}

// SummaryID identifies a failure summary of the module (Tables.Summaries).
type SummaryID int

// Summary is a failure summary (core.Fail, design record 095): the events, in order, that the
// evaluation of an expression makes at a position where the next character cannot begin it, and the
// input that its terminals examine there: the decoded character where one of them decodes it
// (Decodes), and otherwise the bytes that comparing the first characters Lits of its literals
// examines.
type Summary struct {
	Steps   []SummaryStep
	Decodes bool
	Lits    []rune
}

// SummaryStep is a step of a Summary: an expectation recorded (SummaryExp), a capture frame of Slots
// slots taken, a frame of its own although it has none if Fresh (SummaryFrame), or a call of the rule
// of the index Rule of the Core module, whose body fails with the summary Body (SummaryCall).
type SummaryStep struct {
	Kind  SummaryKind
	Exp   ExpID
	Rule  int
	Body  SummaryID
	Slots int
	Fresh bool
}

// SummaryKind is the kind of a SummaryStep, the number that the operation fail.kind of the Exec
// stage returns.
type SummaryKind uint8

// The kinds of SummaryKind.
const (
	SummaryExp SummaryKind = iota
	SummaryFrame
	SummaryCall
)

// Chain returns the rules that the summary s calls and its expectation, where s is the failure of one
// terminal reached through calls (core.Fail.IsChain): each level one call, the innermost one
// expectation. It reports false for any other summary.
func (t *Tables) Chain(s SummaryID) (rules []int, exp ExpID, ok bool) {
	for {
		f := t.Summaries[s]
		if len(f.Steps) != 1 {
			return nil, 0, false
		}
		switch st := f.Steps[0]; st.Kind {
		case SummaryExp:
			return rules, st.Exp, true
		case SummaryCall:
			rules, s = append(rules, st.Rule), st.Body
		default:
			return nil, 0, false
		}
	}
}

// ExpID identifies an expectation of the module (Tables.Exps).
type ExpID int

// ClassID identifies a character class of the module (Tables.Classes): the immediate of matchClass
// and inClass.
type ClassID int

// Class is a character class: its inclusive ranges of code points, whether it is negated, and the
// expectation it records on failure.
type Class struct {
	Ranges  []Range
	Negated bool
	Exp     ExpID
}

// Range is an inclusive range of code points.
type Range struct{ Lo, Hi rune }

// ClassRun is the immediate of skipClasses: the classes it matches in turn.
type ClassRun []ClassID

// Demand is the immediate of inputDemand: the input that a read needs past the position. The Lit form
// demands the bytes of a literal, in the position units. The Char form demands one complete character at the
// position: one code point in code points, and in bytes enough bytes to decode one UTF-8 character, or the
// final flag. The runtime resolves each form in its unit, so no backend guesses the amount.
type Demand struct {
	Lit  Lit
	Char bool
}

// Lit is the immediate of hasLit, advanceLit and matchLit: the text of a literal, whether it is
// case-insensitive (each ASCII letter of the input matches either case of the same letter in Text),
// and the expectation it records on failure, which the empty literal, which cannot fail, has none
// of.
type Lit struct {
	Text string
	Fold bool
	Exp  ExpID
}

// Insertion is the immediate of insertMissing, newMissingNode and missingValue: a #missing site, numbered from 1
// among those of the module, and the literal that it inserts.
type Insertion struct {
	Site int
	Lit  Lit
}

// Guard is the immediate of guardFails and guardLitFails: what the next character must be for an
// alternative to begin. Lit reports a literal, whose first code point is Rune (Fold: Rune is an ASCII
// lower-case letter, and its upper-case form matches too); otherwise Class is the class. Exp is the
// expectation of the literal or the class, and Depth the depth of the alternative's first terminal.
type Guard struct {
	Lit   bool
	Rune  rune
	Fold  bool
	Class ClassID
	Exp   ExpID
	Depth int
}

// TriviaGuard is the immediate of triviaSkips: the guard through trivia of an alternative
// (core.TriviaGuard). Calls is the number of calls on the way to the trivia, Scan the class of the
// run of the trivia, whose expectation the skip records where the run stops, Site the scan site
// whose walk the skip makes (0 if the run is not one), and Terms the guards of the first characters
// of the terminal after the run, in order, each with the depth of the calls on the way.
type TriviaGuard struct {
	Calls int
	Scan  ClassID
	Site  int
	Terms []Guard
}

// Anchor is the immediate of atAnchor: the anchor a position is tested for.
type Anchor uint8

// The anchors, in the order of the anchor expectations of a module.
const (
	BeginInput Anchor = iota
	EndInput
	BeginLine
	EndLine
)

// Shape is the immediate of shapeSingle, shapeCapture and scopeValue: the static shape of a value
// (the runtime's Shaper). Elems reports that the value is the tuple node of its elements, K is the
// number of valued elements, Mode how the value where it takes one element is made, Tuple that the
// value of a scope with this body is the tuple node, and Shared that the tuple node is shared
// through a splice rule's memo entry.
type Shape struct {
	Elems bool
	K     int
	Mode  SingleMode
	Tuple bool
	// Shared reports that the tuple node is shared through a splice rule's memo entry.
	Shared bool
}

// SingleMode is how the value of an expression is made where it takes one element.
type SingleMode uint8

// The modes of SingleMode.
const (
	// SingleNone: no value.
	SingleNone SingleMode = iota
	// SinglePass: the value of the element itself.
	SinglePass
	// SingleTuple: the tuple node of the elements.
	SingleTuple
)

// TablesOf returns the tables of the module m, or nil if it has none.
func TablesOf(m *code.Module) *Tables {
	t, _ := m.Attrs.(*Tables)
	return t
}

// Exp returns the expectation e.
func (t *Tables) Exp(e ExpID) string { return t.Exps[e] }

// Class returns the class c.
func (t *Tables) Class(c ClassID) Class { return t.Classes[c] }

// verifyTables checks that every immediate of a call in m that indexes the tables of m indexes an
// entry of them: the check of the tables at both stages.
func verifyTables(m *code.Module) error {
	t := TablesOf(m)
	if t == nil {
		if m.Attrs != nil {
			return fmt.Errorf("module attributes of the type %T, not %T", m.Attrs, t)
		}
		t = &Tables{}
	}
	for _, c := range t.Classes {
		if err := t.exp(c.Exp); err != nil {
			return fmt.Errorf("class: %w", err)
		}
	}
	for i, f := range t.Summaries {
		if err := t.steps(f); err != nil {
			return fmt.Errorf("summary %d: %w", i, err)
		}
	}
	for _, fn := range m.Funcs {
		var err error
		code.Walk(fn.Body, nil, func(e code.Expr) {
			if c, ok := e.(*code.Call); ok && err == nil && c.Imm != nil {
				if err = t.imm(c.Imm); err != nil {
					err = fmt.Errorf("%s: %s: %w", fn.Name, c.Callee, err)
				}
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// imm checks that the immediate x indexes entries of t.
func (t *Tables) imm(x any) error {
	switch x := x.(type) {
	case ExpID:
		return t.exp(x)
	case Expectation:
		return t.exp(x.Exp)
	case SkippedCalls:
		if err := t.summary(x.Summary); err != nil {
			return err
		}
		if _, _, ok := t.Chain(x.Summary); !ok {
			return fmt.Errorf("summary %d is not the failure of one terminal reached through calls", x.Summary)
		}
	case Lit:
		if x.Text == "" {
			return nil
		}
		return t.exp(x.Exp)
	case ClassID:
		return t.class(x)
	case ClassRun:
		for _, c := range x {
			if err := t.class(c); err != nil {
				return err
			}
		}
	case TerminalProgram:
		for _, e := range x.Exps {
			if e != TerminalEmptyLit {
				if err := t.exp(e); err != nil {
					return err
				}
			}
		}
	case Guard:
		if !x.Lit {
			if err := t.class(x.Class); err != nil {
				return err
			}
		}
		return t.exp(x.Exp)
	}
	return nil
}

func (t *Tables) exp(e ExpID) error {
	if e < 0 || int(e) >= len(t.Exps) {
		return fmt.Errorf("expectation %d of %d", e, len(t.Exps))
	}
	return nil
}

// steps checks that the steps of f are of a kind and index entries of t.
func (t *Tables) steps(f Summary) error {
	for _, st := range f.Steps {
		switch st.Kind {
		case SummaryExp:
			if err := t.exp(st.Exp); err != nil {
				return err
			}
		case SummaryFrame:
			if st.Slots < 0 {
				return fmt.Errorf("a frame of %d slots", st.Slots)
			}
		case SummaryCall:
			if st.Rule < 0 {
				return fmt.Errorf("rule %d", st.Rule)
			}
			if err := t.summary(st.Body); err != nil {
				return err
			}
		default:
			return fmt.Errorf("a step of the kind %d", st.Kind)
		}
	}
	return nil
}

func (t *Tables) summary(s SummaryID) error {
	if s < 0 || int(s) >= len(t.Summaries) {
		return fmt.Errorf("summary %d of %d", s, len(t.Summaries))
	}
	return nil
}

func (t *Tables) class(c ClassID) error {
	if c < 0 || int(c) >= len(t.Classes) {
		return fmt.Errorf("class %d of %d", c, len(t.Classes))
	}
	return nil
}

// VerifyTables checks the tables of m and the immediates that index them (verifyTables), for the
// verifier of the Flow stage, whose package cannot register a check of its own on prim's behalf.
func VerifyTables(m *code.Module) error { return verifyTables(m) }
