package prim

import (
	"fmt"
	"strconv"
	"strings"
)

// Immediate operands of the primitives, which their Flow operations have too.

// Silence is the immediate of silent: the change Delta of the silent depth, and for a
// lookahead (Site is not 0) its site and, at its end, whether its body matched.
type Silence struct {
	Delta int
	Site  int
	Ok    bool
}

// Site is the immediate of the operations of skip-run and scan sites: the site's number.
type Site int

// RunWalk is the immediate of runBegin: the run site, whether its iterations have values
// (skipValue), which skipKids gathers in a list, and whether its records are keyed by the
// values of the variables of the site's run key (program.RunKey), which the printed parser holds; a
// site free of the environment (core.Repeat.RunEnvFree) is keyed by the position alone.
type RunWalk struct {
	Site          int
	Build, KeyEnv bool
}

// Resume is the immediate of resumeStart: the repetition that a Document parse resumes
// (core.Repeat.Resume), its bounds (Max < 0 is unbounded), whether the values of its elements
// contain no position values, so that reused elements may move with an edit (core.Repeat.Shiftable),
// whether an element may read the current result of a growth that is open where it starts
// (core.Repeat.Seeded), and whether the walk builds the list of its values (resumeList).
type Resume struct {
	Site, Min, Max           int
	Shiftable, Seeded, Build bool
}

// Slot is the immediate of frameVal: a capture slot of a frame.
type Slot int

// Captured is the immediate of setCapture: the capture slot, and the local that holds the position
// at which the match of the capture began, which the capture matched up to the position; empty
// where the value set is not the match of a capture there (the captures that a value carries, set
// in a frame of their own). The backends that build values store the value and leave Start out; the
// fast tier of generated Go parsers, which builds none, holds the slot as the range from Start to
// the position (design record 098).
type Captured struct {
	Slot  Slot
	Start string
}

// Expectation is the immediate of expect: the expectation, and whether it is the message of a
// failed @error.
type Expectation struct {
	Exp     ExpID
	Message bool
}

// SkippedCalls is the immediate of skippedCalls: the rules that the alternative a guard skips
// calls before it fails at its first terminal, outermost first (core.GuardCalls), and that terminal,
// the guard's: its expectation, whether it is a literal, and the first character of a literal, which
// with the input tells how far the terminal examines it to fail.
type SkippedCalls struct {
	Rules []int
	Exp   ExpID
	Lit   bool
	Rune  rune
}

// Want returns the first character of the terminal if it is a literal, and -1 if it is a class.
func (x SkippedCalls) Want() rune {
	if x.Lit {
		return x.Rune
	}
	return -1
}

// Spread is the immediate of append: whether the children of a tuple node are appended
// instead of the node.
type Spread bool

// RuleCall is the immediate of callRule: the rule and the Operators Rule level it is called
// from.
type RuleCall struct {
	Rule, Level int
	// Left reports the left call of a leader at the start of a step rule (core.Call.Left).
	Left bool
	// Growing reports the left call of a leader that reads the growing result of the growth in progress
	// at the position, in the body of a leader whose growth has the shape of core.GrowthShape, the
	// inline form included, or of one of its step rules. It is a fact of the call, whatever the setting
	// that Left depends on: the exact tiers leave it out, and the fast tier of generated Go parsers
	// answers the call from the result that its growth loop holds (design record 098).
	Growing bool
	// Commit reports a committed call: the callee's frame is committed when the caller's is and the
	// guard that the call is passed, if any, holds.
	Commit bool
	// Static is the name of the static value type (code.StaticType) that the rule returns its value
	// in, or empty where it returns a value of the runtime: only the typed rules of a Go parser
	// return static values (design record 102).
	Static string
}

// Keep is the immediate of anchor: the offsets from the start of a choice that its later
// alternatives read before they fail, in bytes and in UTF-16 units (corepass.CommitChoice); 0 for
// an anchor that is no choice's.
type Keep struct {
	UTF8, UTF16 int
}

// Outline is the immediate of callOutline: the outlined call, the slots of the capture scope of the
// current frame, and whether the call builds the node's value. Call numbers the distinct outlined
// calls (a node under a frame with these slots, building or not) that the lowering of the module
// makes, from 0 in the order it makes them; the plan of the module's table finds the function that
// runs it by the number.
type Outline struct {
	Call  int
	Slots []string
	Build bool
}

// ObservedSkip is the immediate of observeSkip: the rule call that the alternative a guard skips
// begins with, as the grammar writes it: the rule's name and the minimum binding level of the call, as
// RuleCall.Level and the Level of a trace event count it, 0 for a call that names no level.
type ObservedSkip struct {
	Rule  string
	Level int
}

// Chars is the immediate of literalText, str and setWhere: a string.
type Chars string

// Own is the immediate of newMatch, newTerminalNode, newErrorNode, errorValue and resumeList: whether the
// node is the value of its rule or operand line (core.Attrs.Own), which the end of the rule or line names
// or converts in place. The Go runtimes mark such a node and no other.
type Own bool

// Branch is the immediate of newNode and newBranchNode: whether the node is a list, and whether it is the
// value of its rule or operand line (Own).
type Branch struct{ List, Own bool }

// Room is the immediate of newVals: the room of the new list.
type Room int

// Attach is the immediate of attachCaptures and attachFrame: the slot names of the scope,
// whether the captures are the values of a frame (attachFrame) instead of variables, and whether the value
// is that of its rule (Own), which the end of the rule names.
type Attach struct {
	Names *Names
	Frame bool
	Own   bool
}

// StateMark is the immediate of markState: which parts of the state besides the position the
// code between the mark and its reset may change.
type StateMark struct{ Env, Trail, Rec, Missing bool }

// RuleOf is the immediate of textValue: the rule whose value it builds.
type RuleOf int

// Conversion is the immediate of convertResult: the rule, and whether the fresh node of the
// body is passed to convert in place.
type Conversion struct {
	Rule  int
	Owned bool
}

// Capture names the captures of an action expression: the slot names of the scope whose variables
// a call passes, or Frame when the expression reads the current frame and the call passes none.
type Capture struct {
	Names []string
	Frame bool
}

// Predicate is the immediate of pred: the number of the predicate's action site in the Core module
// of the function's table (core.ActionSites).
type Predicate struct {
	Action int
	Capture
}

// Binding is the immediate of bind: the variable the binding binds and the number of the binding's
// action site in the Core module of the function's table (core.ActionSites).
type Binding struct {
	Var    string
	Action int
	Capture
}

// Action is the immediate of eval: the number of the action site of the function's rule in the Core
// module of the function's table (core.ActionSites).
type Action struct {
	Action int
	Capture
}

// Names are the slot names of a capture scope, which printers declare once: the immediate of
// declareNames and newFrame.
type Names struct {
	List []string
	// Declared reports that a declareNames call declares them; otherwise their first use does.
	Declared bool
	// Fresh makes the frames that newFrame opens for the scope frames of their own although it has
	// no names, rather than the shared empty frame (core.Repeat.FreshFrame).
	Fresh bool
}

// ImmString returns the immediate imm of a primitive, or of its Flow operation, as listings print it
// (code.Op.FormatImm): its static data, without the addresses of the Core nodes it points to, so that
// a listing of the same function is the same in every run.
func ImmString(imm any) string {
	switch x := imm.(type) {
	case Silence:
		s := fmt.Sprintf("%+d", x.Delta)
		if x.Site != 0 {
			s += fmt.Sprintf(" site %d", x.Site)
		}
		if x.Ok {
			s += " ok"
		}
		return s
	case Site:
		return fmt.Sprintf("site %d", int(x))
	case Resume:
		s := fmt.Sprintf("resume %d min %d max %d", x.Site, x.Min, x.Max)
		if x.Shiftable {
			s += " shiftable"
		}
		if x.Seeded {
			s += " seeded"
		}
		if x.Build {
			s += " build"
		}
		return s
	case RunWalk:
		return fmt.Sprintf("site %d build=%t key-env=%t", x.Site, x.Build, x.KeyEnv)
	case Slot:
		return fmt.Sprintf("slot %d", int(x))
	case Captured:
		if x.Start != "" {
			return fmt.Sprintf("slot %d from %s", int(x.Slot), x.Start)
		}
		return fmt.Sprintf("slot %d", int(x.Slot))
	case Expectation:
		if x.Message {
			return fmt.Sprintf("exp %d message", x.Exp)
		}
		return fmt.Sprintf("exp %d", x.Exp)
	case SkippedCalls:
		s := fmt.Sprintf("rules %v exp %d", x.Rules, x.Exp)
		if x.Lit {
			s += fmt.Sprintf(" lit %q", x.Rune)
		}
		return s
	case Spread:
		if x {
			return "spread"
		}
		return "one"
	case RuleCall:
		s := fmt.Sprintf("rule %d level %d", x.Rule, x.Level)
		if x.Growing {
			s += " growing"
		}
		if x.Commit {
			s += " commit"
		}
		if x.Static != "" {
			s += " static " + strconv.Quote(x.Static)
		}
		return s
	case Keep:
		return fmt.Sprintf("keep %d utf16 %d", x.UTF8, x.UTF16)
	case Outline:
		s := fmt.Sprintf("call %d slots %v", x.Call, x.Slots)
		if x.Build {
			s += " build"
		}
		return s
	case ObservedSkip:
		if x.Level != 0 {
			return fmt.Sprintf("%s level %d", x.Rule, x.Level)
		}
		return x.Rule
	case Chars:
		return strconv.Quote(string(x))
	case Own:
		return strings.TrimSpace(own(bool(x)))
	case Branch:
		if x.List {
			return "list" + own(x.Own)
		}
		return "tuple" + own(x.Own)
	case Room:
		return fmt.Sprintf("room %d", int(x))
	case Attach:
		s := names(x.Names)
		if x.Frame {
			s += " frame"
		}
		return s
	case StateMark:
		var parts []string
		for _, p := range []struct {
			on   bool
			name string
		}{{x.Env, "env"}, {x.Trail, "trail"}, {x.Rec, "rec"}, {x.Missing, "missing"}} {
			if p.on {
				parts = append(parts, p.name)
			}
		}
		return "state " + strings.Join(append([]string{"pos"}, parts...), " ")
	case Conversion:
		if x.Owned {
			return fmt.Sprintf("rule %d owned", x.Rule)
		}
		return fmt.Sprintf("rule %d", x.Rule)
	case Predicate:
		return fmt.Sprintf("action %d", x.Action) + capture(x.Capture)
	case Binding:
		return fmt.Sprintf("%s = action %d", x.Var, x.Action) + capture(x.Capture)
	case Action:
		return fmt.Sprintf("action %d", x.Action) + capture(x.Capture)
	case *Names:
		s := names(x)
		if x.Declared {
			s += " declared"
		}
		if x.Fresh {
			s += " fresh"
		}
		return s
	case ExpID:
		return fmt.Sprintf("exp %d", x)
	case Insertion:
		return fmt.Sprintf("site %d %s", x.Site, ImmString(x.Lit)) + own(x.Own)
	case Lit:
		s := strconv.Quote(x.Text)
		if x.Fold {
			s += "i"
		}
		return s
	case ClassID:
		return fmt.Sprintf("class %d", x)
	case Guard:
		return fmt.Sprintf("guard exp %d depth %d", x.Exp, x.Depth)
	case Anchor:
		return [...]string{"begin input", "end input", "begin line", "end line"}[x]
	case TerminalProgram:
		return fmt.Sprintf("terminal %d words", len(x.Code))
	case ClassRun:
		return fmt.Sprintf("%d classes", len(x))
	case Shape:
		return fmt.Sprintf("%+v", x)
	}
	return fmt.Sprintf("%T", imm)
}

// own prints the mark of a node that its rule or operand line owns (Own).
func own(on bool) string {
	if on {
		return " own"
	}
	return ""
}

func names(n *Names) string {
	if n == nil {
		return "[]"
	}
	return fmt.Sprint(n.List)
}

// capture prints the slots of a capture, and where it reads them from the current frame.
func capture(c Capture) string {
	s := fmt.Sprintf(" slots %v", c.Names)
	if c.Frame {
		s += " frame"
	}
	return s
}
