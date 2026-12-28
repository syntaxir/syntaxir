package core

// Node is an expression of Core IR.
type Node interface {
	// Attrs returns the node's attributes.
	Attrs() *Attrs
}

// Attrs are the attributes of a node. ID, Want and Shape are set when the node is built;
// Analyze computes the others.
type Attrs struct {
	// ID identifies the node in its module (Number). A copy of the module (Module.Clone) keeps it,
	// and a node that a pass puts in the place of another takes the ID of the node it replaces, so
	// what is known about a node by its ID, such as the grammar expression it was built from,
	// holds across passes. It is 0 for a node that is not part of a module's rules, such as the
	// operand of a Flow operation.
	ID NodeID
	// Want reports that the node's value is used. A node with want false builds no value.
	Want bool
	// Shape is the static shape of the node's value, which the enclosing node converts where the
	// node takes one element. A node that builds no value has the shape of its expression too: its
	// value is nil, converted like any other.
	Shape Shape
	// Nullable reports that the node can succeed without consuming input when no token is
	// inserted.
	Nullable bool
	// NullableIns reports that the node can succeed without consuming input when token insertion
	// is enabled: as Nullable, except that a Missing literal can be inserted.
	NullableIns bool
	// First is the terminal the node must begin with, if it has one (see First).
	First *First
	// Eff summarizes the node's effects.
	Eff Effects
	// Own reports that a node that the expression makes as its value is the value of the rule or of the
	// operand line whose body the expression is in, unless the rule or the line makes a tuple around it:
	// the maker marks it (valueimpl.FlagFresh), and the end of the rule or line, which alone may name
	// or convert it in place, clears the mark. No other node of a parse is ever marked.
	Own bool
}

// NodeID identifies a node of a module (Attrs.ID); 0 identifies none.
type NodeID int32

// base holds the attributes of a node.
type base struct{ attrs Attrs }

// Attrs returns the attributes of the node.
func (b *base) Attrs() *Attrs { return &b.attrs }

// First is the terminal a node must match first: if the next character is not the first code
// point of a literal (Lit) or a member of Class, the node fails at once, recording only Exp at
// the current position, after entering Depth calls of recursive rules on the way.
type First struct {
	// Lit reports a literal, whose first code point is Rune; otherwise Class is the class.
	Lit  bool
	Rune rune
	// Fold reports that the literal is case-insensitive and Rune an ASCII lower-case letter: the
	// first character is Rune or its upper-case form.
	Fold  bool
	Class *Class
	// Exp is the expectation the node records when the next character cannot begin it: that of
	// the literal or the class.
	Exp   ExpID
	Depth int
}

// Effect is one kind of effect a node may have.
type Effect uint16

const (
	// EffConsume: may advance the position.
	EffConsume Effect = 1 << iota
	// EffFail: may fail.
	EffFail
	// EffExpect: may record expectations.
	EffExpect
	// EffCapture: may write capture slots of the enclosing scope (Effects.Slots).
	EffCapture
	// EffBind: may bind a variable.
	EffBind
	// EffRecover: may append recovered errors.
	EffRecover
	// EffCut: may set the cut flag of the enclosing choice, option or repetition.
	EffCut
	// EffRaise: may end the parse with an error.
	EffRaise
	// EffCall: calls rules or enters a Nest.
	EffCall
	// EffCommit: may deliver stream elements.
	EffCommit
)

// Effects is an effect summary.
type Effects struct {
	Set Effect
	// Slots holds the capture slots of the enclosing scope the node may write, in the order they
	// are first written.
	Slots []int
}

// Lit matches a literal.
type Lit struct {
	base
	Text string
	// Fold makes the literal case-insensitive: each ASCII letter of the input matches either case
	// of the same letter in Text, which is written as the grammar wrote it.
	Fold bool
	// Exp is the expectation the literal records on failure.
	Exp ExpID
}

// ClassNode matches one character of a class.
type ClassNode struct {
	base
	Class *Class
}

// Any matches any one character, recording the expectation of any character on failure.
type Any struct{ base }

// AnchorKind is the kind of an anchor.
type AnchorKind uint8

const (
	BeginInput AnchorKind = iota
	EndInput
	BeginLine
	EndLine
)

// Anchor matches a position: the beginning or end of the input or of a line, recording the
// anchor's expectation on failure.
type Anchor struct {
	base
	Kind AnchorKind
}

// Seq matches its items in turn.
type Seq struct {
	base
	Items []Node
}

// Choice matches the first of its alternatives that matches.
type Choice struct {
	base
	Alts []*Alt
}

// Alt is an alternative of a choice.
type Alt struct {
	Body Node
	// Guard, if not nil, is the first terminal of Body: the alternative is skipped, recording
	// Guard.Exp, when the next character is not in Guard.Class and the nesting limit allows
	// Guard.Depth more levels.
	Guard *First
	// GuardedClass reports that Body begins with the guard's class (Body is the class, or a
	// sequence whose first item is), so that a guard that read the character can consume it. The
	// guard has already tested the class: the alternative runs only if the character is a member
	// (a guard of depth 0 also requires p.Depth <= p.MaxDepth, which holds wherever generated code
	// runs), so reading and testing it again is redundant. Where reading and testing charge no
	// budget, the guard keeps the size of the character it read and the class only consumes it; the
	// class cannot fail there, so the expectation it would record is never recorded in either form.
	// Only the first expression after the alternative itself may be that class: any other class
	// of the alternative is matched as written.
	GuardedClass bool
	// Trivia, if not nil, is the guard of an alternative without Guard whose way to its first
	// terminal ends in the call of a scan rule (TriviaGuardOf): the alternative is skipped, making
	// what its evaluation would, where the terminal cannot begin after the run of the scan's class
	// and the nesting limit allows the calls of the recursive rules on the way.
	Trivia *TriviaGuard
}

// Opt matches its body or nothing.
type Opt struct {
	base
	Body Node
}

// Repeat matches its body between Min and Max times (Max < 0 is unbounded).
type Repeat struct {
	base
	Min, Max int
	Body     Node
	// Scope, if not nil, holds the capture slots of the element's own scope: each iteration has
	// fresh captures, which the element's value carries.
	Scope []Slot
	// FreshFrame reports that each element opens a frame of its own although its scope has no
	// slots, instead of the shared empty frame (the setting empty-scopes off at the repetition).
	FreshFrame bool
	// Project, if not "", is the capture of the element whose values the repetition gathers
	// (a projected repetition); the element builds no value.
	Project string
	// Site, if not 0, is the number of the skip-run site the repetition is (corepass.ComputeSites): its
	// walks record where the rest of them from each position ends, and reuse the records.
	Site int
	// ScanSite, if not 0, is the number of the scan site the repetition is (corepass.ComputeSites), a
	// repetition of one character without a maximum: a walk that matches ScanHotSpan characters takes
	// the rest from the record of its start or records itself. A walk that builds a value uses the
	// number after it, whose records hold the elements.
	ScanSite int
	// Run, if not 0, is the number of the run site the repetition is (corepass.ComputeSites): its walks
	// that span RunHotSpan characters or more record the rest of them. A repetition that delivers
	// stream elements is none.
	Run int
	// RunEnvFree reports that the run site Run is free of the environment (frontend.Result.EnvFree):
	// its records are kept by position alone. The records of any other run site are keyed by the
	// values of the variables of its run key (program.RunKey).
	RunEnvFree bool
	// Resume, if not 0, numbers the repetition among those of the module that an engine Document
	// can resume: a later parse reuses the elements that an edit leaves intact. Shiftable reports
	// that no rule the element calls reads positions, so that reused elements may move with an
	// edit. Seeded reports that an element may read the current result of a growth of left
	// recursion that is open where the element starts (corepass.Facts.SeededRepeats): a Document
	// then records a run only if no call in it read the result of a growth.
	Resume    int
	Shiftable bool
	Seeded    bool
}

// Look is a lookahead: a silent scope that restores the position.
type Look struct {
	base
	Body Node
	Neg  bool
	// Captures reports that the grammar writes a capture in the body outside its nested repetitions
	// (check.HasCaptures). The body of a positive lookahead then builds the values that the place of the
	// lookahead asks for; without such a capture, the lookahead is value-free.
	Captures bool
	// Site numbers the lookahead from 1 among the lookaheads of the module: an observation of its
	// outcome in a left-recursion context is recorded by it (Parser.LookBegin). It is 0 for a
	// lookahead that records no observation (check.LookKeepsState).
	Site int
}

// Cut commits the enclosing choice, option or repetition.
type Cut struct{ base }

// Succeed matches the empty input.
type Succeed struct{ base }

// FailNode never matches.
type FailNode struct{ base }

// Call calls a rule through the runtime.
type Call struct {
	base
	Rule int
	// Left reports the left call of the leader at the start of the body of one of its step rules
	// (Policy.Step): outside Documents, observed parses and token insertion, it is answered from the
	// growth of the leader in progress at the position, without the lookup of the call protocol.
	Left bool
	// Level is the minimum binding level of a call of an Operators Rule: the call applies only
	// the operators whose Operator.Level is greater, those of the level the reference names and
	// of the tighter levels after it. It is 0, every operator, for a call that names no level.
	Level int
}

// Nest is an inlined call of Rule with the scope of a rule call, without memoization: a cut
// barrier and a variable scope with the captures of Rule's scope, which on failure removes the
// errors recovered inside it and counts one nesting level.
type Nest struct {
	base
	Rule int
	Body Node
}

// OperatorsRule is the body of an Operators Rule: the runtime's loop over its lines.
type OperatorsRule struct {
	base
	// Skip is the skip line, if any.
	Skip     *OpLine
	Operands []*OpLine
	Ops      []*Operator
	// PrefixTable and LedTable, if not nil, are the dispatch tables of the prefix operators and of
	// the infix and postfix operators (the pass operator-dispatch): the longest match of the list
	// runs the operators of the row of the next character and passes over the others. A table is
	// that of the lines as they are (NewOpTable): a pass that changes an operator line sets it again.
	PrefixTable, LedTable *OpTable
}

// OpLine is a line of an Operators Rule: a body with a scope of its own and an optional action.
type OpLine struct {
	Body  Node
	Scope []Slot
	// FreshFrame reports that each match of the line opens a frame of its own although its scope
	// has no slots, instead of the shared empty frame (the setting empty-scopes off at the line).
	FreshFrame bool
	Action     ActionExpr
	// Shape is the shape from which the value of the line is made: that of the body, or, for an operand
	// line whose body gives the tuple of the operand in its parts, that of a sequence (Shape.Element).
	Shape Shape
	// Want reports that the line's body builds its value: false for the skip line, for the lines of
	// a value-free rule, for an operand line whose action reads only captures, and for a span-valued
	// operator line (Span).
	Want bool
	// Span reports that the line is an operator line whose operator's value is the string node of
	// its match, a function of the match's range alone (the setting operator-terminals): the line
	// runs without its value, and the application builds the node from the range of the attempt.
	// The node is the one that the line's expression would build: its text is the input of the range.
	Span bool
	// OpUnused reports that the action of a span-valued line does not read $op: nothing reads the
	// operator's node, and the application does not build it.
	OpUnused bool
}

// Operator is an operator line.
type Operator struct {
	ID          int
	Kind, Assoc string
	// Level counts from 1, the loosest.
	Level int
	Line  *OpLine
}

// Text matches its body and has the matched text as its value.
type Text struct {
	base
	Body Node
}

// Drop matches its body and has no value.
type Drop struct {
	base
	Body Node
}

// Capture matches its body and stores its value in a capture slot.
type Capture struct {
	base
	Slot int
	Name string
	Body Node
	// Project, if not "", is the field of the elements of Body, a repetition, gathered instead of
	// its values.
	Project string
	// Text marks a text capture (spec/runtime/parsing.md, Evaluations of Rules): the rule reads the
	// capture only as its text, and Body is a call of the value-free twin of the rule Of, whose value
	// is a string node of exactly its match. The capture's value is the value of Of, which the
	// capture builds from the match of the twin: the string node of the match, converted to Of's
	// node type. A function may hold the range of the match instead (Slot.Text), whose text text
	// reads as it reads the node's.
	Text bool
	// Of is the rule whose value a text capture builds (Text).
	Of int
}

// Pred is a Predicate Action: it fails unless the action expression is true.
type Pred struct {
	base
	Action ActionExpr
}

// BindNode binds a variable to the value of an action expression.
type BindNode struct {
	base
	Var    string
	Action ActionExpr
}

// Label is @error or @diagnostic: on failure, the expectations recorded inside are replaced by
// the message Exp (@error) or renamed to Exp (@diagnostic).
type Label struct {
	base
	Body       Node
	Exp        ExpID
	Diagnostic bool
	// MissingScope reports an @error whose message labels the tokens inserted inside it
	// (#missing), set in a module whose grammar uses #missing.
	MissingScope bool
}

// Recover is #recover: on failure it records the error, skips with Skip and succeeds.
type Recover struct {
	base
	Body, Skip Node
}

// Missing is #missing: matches the literal or, while missing-token insertion is active, inserts
// it.
type Missing struct {
	base
	// Lit is the literal inserted; Body matches it: the literal itself, or the literal under the
	// attributes written before #missing, such as @error.
	Lit  *Lit
	Body Node
	// Site numbers the #missing attribute from 1 among those of the module: an insertion at a
	// position is made once per site.
	Site int
}

// Stream is the #stream repetition at the top of a rule body: in a stream parse, the invocation
// of the start rule that starts the parse delivers each element as it completes (EffCommit, in a
// start rule). Elsewhere, and in every rule that is not a start rule, it is its repetition.
type Stream struct {
	base
	Repeat *Repeat
}

// Scan is a value-free repetition of one character of a class (any character if Class is nil).
type Scan struct {
	base
	Class    *Class
	Min, Max int
	// Site, if not 0, is the number of the scan site the repetition is (Repeat.ScanSite).
	Site int
}

// ClassRun is a value-free sequence of single characters of classes.
type ClassRun struct {
	base
	Classes []*Class
}

// Terminal is a value-free terminal region (literals, classes, sequences, choices, options and
// negative lookaheads) that a target may run as a table.
type Terminal struct {
	base
	Body Node
}

// Children returns the direct subexpressions of n, in order. The skip expression of a Recover
// follows its body; the lines of an Operators Rule are not children.
func Children(n Node) []Node {
	switch n := n.(type) {
	case *Seq:
		return n.Items
	case *Choice:
		xs := make([]Node, len(n.Alts))
		for i, a := range n.Alts {
			xs[i] = a.Body
		}
		return xs
	case *Opt:
		return []Node{n.Body}
	case *Repeat:
		return []Node{n.Body}
	case *Look:
		return []Node{n.Body}
	case *Nest:
		return []Node{n.Body}
	case *Text:
		return []Node{n.Body}
	case *Drop:
		return []Node{n.Body}
	case *Capture:
		return []Node{n.Body}
	case *Label:
		return []Node{n.Body}
	case *Recover:
		return []Node{n.Body, n.Skip}
	case *Missing:
		return []Node{n.Body}
	case *Stream:
		return []Node{n.Repeat}
	case *Terminal:
		return []Node{n.Body}
	}
	return nil
}

// Walk calls f for n and its subexpressions in preorder, including the lines of Operators Rules.
func Walk(n Node, f func(Node)) {
	if n == nil {
		return
	}
	f(n)
	if o, ok := n.(*OperatorsRule); ok {
		for _, l := range o.Lines() {
			Walk(l.Body, f)
		}
		return
	}
	eachChild(n, func(c Node) { Walk(c, f) })
}

// eachChild calls f for each node that Children returns for n, in the same order, without making
// the list.
func eachChild(n Node, f func(Node)) {
	switch n := n.(type) {
	case *Seq:
		for _, x := range n.Items {
			f(x)
		}
	case *Choice:
		for _, a := range n.Alts {
			f(a.Body)
		}
	case *Opt:
		f(n.Body)
	case *Repeat:
		f(n.Body)
	case *Look:
		f(n.Body)
	case *Nest:
		f(n.Body)
	case *Text:
		f(n.Body)
	case *Drop:
		f(n.Body)
	case *Capture:
		f(n.Body)
	case *Label:
		f(n.Body)
	case *Recover:
		f(n.Body)
		f(n.Skip)
	case *Missing:
		f(n.Body)
	case *Stream:
		f(n.Repeat)
	case *Terminal:
		f(n.Body)
	}
}

// Lines returns the lines of the Operators Rule: the skip line, the operands and the operators.
func (o *OperatorsRule) Lines() []*OpLine {
	var ls []*OpLine
	if o.Skip != nil {
		ls = append(ls, o.Skip)
	}
	ls = append(ls, o.Operands...)
	for _, op := range o.Ops {
		ls = append(ls, op.Line)
	}
	return ls
}

// Rewrite replaces each subexpression of n, bottom up, by what f returns for it, and returns
// the result for n. f sees nodes whose children are already rewritten. A Stream keeps its
// repetition where f replaces it by a node that is not a Repeat.
func Rewrite(n Node, f func(Node) Node) Node {
	if n == nil {
		return nil
	}
	switch x := n.(type) {
	case *Seq:
		for i, it := range x.Items {
			x.Items[i] = Rewrite(it, f)
		}
	case *Choice:
		for _, a := range x.Alts {
			a.Body = Rewrite(a.Body, f)
		}
	case *Opt:
		x.Body = Rewrite(x.Body, f)
	case *Repeat:
		x.Body = Rewrite(x.Body, f)
	case *Look:
		x.Body = Rewrite(x.Body, f)
	case *Nest:
		x.Body = Rewrite(x.Body, f)
	case *Text:
		x.Body = Rewrite(x.Body, f)
	case *Drop:
		x.Body = Rewrite(x.Body, f)
	case *Capture:
		x.Body = Rewrite(x.Body, f)
	case *Label:
		x.Body = Rewrite(x.Body, f)
	case *Recover:
		x.Body = Rewrite(x.Body, f)
		x.Skip = Rewrite(x.Skip, f)
	case *Missing:
		x.Body = Rewrite(x.Body, f)
	case *Stream:
		if r, ok := Rewrite(x.Repeat, f).(*Repeat); ok {
			x.Repeat = r
		}
	case *Terminal:
		x.Body = Rewrite(x.Body, f)
	case *OperatorsRule:
		for _, l := range x.Lines() {
			l.Body = Rewrite(l.Body, f)
		}
	}
	return f(n)
}
