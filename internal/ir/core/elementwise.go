package core

import "fmt"

// ElementWise is the mark of an element-wise occurrence of map or filter (Builtin.ElementWise): one whose result on
// a list is the concatenation of its results on the elements, each computed from that element alone, so that a
// Document parse can reuse its result on a span of the list that an edit left intact (design record 081,
// Element-Wise Actions). The zero value marks none.
type ElementWise struct {
	// Occurrence numbers the occurrence from 1 among the element-wise occurrences of the action of its rule, in the
	// order the action evaluates them: the arguments of a call before the call, from left to right.
	Occurrence int
	// ReadsPositions reports that the lambda reads a position (.Start or .End of a value), so that its result on an
	// element that an edit moved is not the result recorded for it.
	ReadsPositions bool
	// ReadsBuildRange reports that the values the lambda builds for an element take the build range in effect where
	// the call is made, so that its result is not the recorded one when that range differs: a map whose lambda's
	// parameter type admits an int, a string, a bool or nil. A filter never reads it.
	ReadsBuildRange bool
}

// elementWiseBuiltins are the built-ins that a lambda of an element-wise occurrence may call: those that the
// language defines on values.
var elementWiseBuiltins = map[string]bool{
	"list": true, "concat": true, "map": true, "filter": true, "foldl": true, "foldr": true, "len": true, "text": true,
}

// ElementWiseMarks returns the marks that the rules of element-wise occurrences give the action of the rule r, by
// occurrence. Only the action of a rule (FinishAction) that is not an Operators Rule has element-wise occurrences,
// and only those outside every lambda body: an occurrence in a lambda is evaluated once for each call of the lambda.
// A call map(L, f) or filter(L, f) there is element-wise when
//
//  1. L is span-tracked: a capture slot of the rule's scope that exactly one capture writes, whose body is a
//     repetition that a Document can resume (Repeat.Resume) and which is in no repetition, element scope or Nest
//     of the body; or an element-wise occurrence of the same action;
//  2. f is a lambda of one parameter whose body reads nothing but that parameter, constants and the parameters of
//     lambdas nested in it: no capture slot, Operators Rule local or variable;
//  3. every built-in that the body of f calls is one of elementWiseBuiltins.
//
// The occurrence reads positions when the body of f reads the member Start or End of a value. A map reads the build
// range unless the type of the parameter of f is known to admit no int, string, bool or nil (Lambda.ParamNoScalar);
// a filter never does.
func ElementWiseMarks(r *Rule) map[*Builtin]ElementWise {
	if r.Finish.Kind != FinishAction || r.Finish.Action == nil {
		return nil
	}
	if _, ok := r.Body.(*OperatorsRule); ok {
		return nil
	}
	a := &elementWiseAnalysis{tracked: spanTrackedSlots(r.Body), marks: map[*Builtin]ElementWise{}}
	a.walk(r.Finish.Action)
	return a.marks
}

// MarkElementWise sets the marks of the element-wise occurrences of every rule of m (ElementWiseMarks) and clears
// the mark of every other built-in call.
func MarkElementWise(m *Module) {
	for _, r := range m.Rules {
		if r == nil {
			continue
		}
		marks := ElementWiseMarks(r)
		EachActionExpr(r, func(t ActionExpr) {
			WalkActionExpr(t, func(x ActionExpr) {
				if b, ok := x.(*Builtin); ok {
					b.ElementWise = marks[b]
				}
			})
		})
	}
}

// verifyElementWise reports the first built-in call of the rule r whose mark is not the one that ElementWiseMarks
// gives it: a mark that the rules do not give, a mark they give that is missing, or another number or bit.
func verifyElementWise(r *Rule) error {
	marks := ElementWiseMarks(r)
	var err error
	EachActionExpr(r, func(t ActionExpr) {
		WalkActionExpr(t, func(x ActionExpr) {
			if b, ok := x.(*Builtin); ok && err == nil && b.ElementWise != marks[b] {
				err = fmt.Errorf("%s: element-wise mark %s, want %s", ActionExprString(b), elementWiseString(b.ElementWise), elementWiseString(marks[b]))
			}
		})
	})
	return err
}

func elementWiseString(e ElementWise) string {
	if e == (ElementWise{}) {
		return "none"
	}
	s := fmt.Sprintf("#%d", e.Occurrence)
	if e.ReadsPositions {
		s += "+pos"
	}
	if e.ReadsBuildRange {
		s += "+range"
	}
	return s
}

type elementWiseAnalysis struct {
	tracked map[int]bool
	marks   map[*Builtin]ElementWise
	n       int
}

// walk marks the element-wise occurrences of t outside lambda bodies, those of the arguments of a call before
// the call.
func (a *elementWiseAnalysis) walk(t ActionExpr) {
	switch t := t.(type) {
	case nil, *Lambda:
		return
	case *Builtin:
		for _, x := range t.Args {
			a.walk(x)
		}
		if (t.Func != "map" && t.Func != "filter") || len(t.Args) != 2 || !a.spanTracked(t.Args[0]) {
			return
		}
		f, ok := t.Args[1].(*Lambda)
		if !ok || len(f.Params) != 1 {
			return
		}
		if pure, pos := elementWiseLambda(f); pure {
			a.n++
			a.marks[t] = ElementWise{Occurrence: a.n, ReadsPositions: pos, ReadsBuildRange: t.Func == "map" && !f.ParamNoScalar}
		}
		return
	}
	for _, c := range ActionExprChildren(t) {
		a.walk(c)
	}
}

// spanTracked reports whether the list x is span-tracked: a tracked capture slot or an element-wise occurrence.
func (a *elementWiseAnalysis) spanTracked(x ActionExpr) bool {
	switch x := x.(type) {
	case *SlotRef:
		return a.tracked[x.Slot]
	case *Builtin:
		return a.marks[x].Occurrence != 0
	}
	return false
}

// spanTrackedSlots returns the capture slots of the scope of the rule body n that are span-tracked: exactly one
// capture of the scope writes the slot, outside every repetition, and its body is a resumable repetition. The
// captures of an element scope or of a Nest write other scopes; one inside a repetition without an element scope
// writes the slot once per iteration, so the slot holds the value of the last one.
func spanTrackedSlots(n Node) map[int]bool {
	writers := map[int]int{}
	tracked := map[int]bool{}
	var walk func(n Node, inRepeat bool)
	walk = func(n Node, inRepeat bool) {
		switch x := n.(type) {
		case nil, *Nest:
			return
		case *Repeat:
			if x.Scope != nil {
				return
			}
			walk(x.Body, true)
			return
		case *Capture:
			writers[x.Slot]++
			rep, ok := x.Body.(*Repeat)
			tracked[x.Slot] = !inRepeat && ok && rep.Resume != 0
			walk(x.Body, inRepeat)
			return
		}
		eachChild(n, func(c Node) { walk(c, inRepeat) })
	}
	walk(n, false)
	for s, k := range writers {
		if k != 1 {
			tracked[s] = false
		}
	}
	return tracked
}

// elementWiseLambda reports whether the lambda f satisfies rules 2 and 3 of ElementWiseMarks, and whether its body
// reads a position.
func elementWiseLambda(f *Lambda) (pure, pos bool) {
	own := map[*Lambda]bool{f: true}
	pure = true
	WalkActionExpr(f.Body, func(t ActionExpr) {
		switch t := t.(type) {
		case *Lambda:
			own[t] = true
		case *Local:
			if t.Kind != LocalParam || !own[t.Lambda] {
				pure = false
			}
		case *SlotRef, *VarRef:
			pure = false
		case *Builtin:
			if !elementWiseBuiltins[t.Func] {
				pure = false
			}
		case *Member:
			if t.Field == "" && (t.Name == "Start" || t.Name == "End") {
				pos = true
			}
		case *Const, *New, *Convert, *Tuple, *Binary, *Unary, *Cast:
		default:
			pure = false
		}
	})
	return pure, pos
}
