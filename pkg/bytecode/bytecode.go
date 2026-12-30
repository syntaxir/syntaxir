// Package bytecode defines the module that a SyntaxIR grammar compiles to, which the bytecode VM
// runs, and its compiled-file format: the tables of a module (Module and the Info types), Flow
// bodies (Flow) and their instruction set (FlowOp, FlowInstr), action code (Action), the encoding of the
// compiled-file format (Encoder, Decoder, WriteModule, ReadModule, FileMagic) and the load-time
// validation of a module (ValidateModule). spec/bytecode/README.md specifies all of them; the
// instruction set changes with its version, ISAVersion.
//
// Package compiler makes modules (compiler.Marshal writes one as a compiled grammar file) and package
// runtime/vm loads and runs them; most programs use those packages and not this one. Like all of
// the module API at v0.x, this package may change in any release.
package bytecode

// Module is a grammar compiled to bytecode. It is the only thing the VM runs.
// The instruction set and its semantics are specified in spec/bytecode/README.md.
type Module struct {
	Strings []string   // string table
	Classes []Class    // character class table
	Types   []TypeInfo // type table (struct fields and named node types)
	Scopes  [][]int    // scopes of repetition elements (lists of capture names)
	// FreshScopes holds, in increasing order, the scope table indices of the empty scopes whose
	// frames are each their own rather than the one frame of no slots that the others share.
	FreshScopes []int
	Vars        []VarInfo  // variable table
	Rules       []RuleInfo // rule table
	// Starts holds the rule table indices of the start rules, the rules where parsing may begin,
	// in declaration order, and DefaultStart that of the default one.
	Starts         []int
	DefaultStart   int
	OperatorsRules []OperatorsRuleInfo
	// Actions holds the action code of the actions, predicates and bindings.
	Actions []Action
	// SourceInfo reports that the values record source information (compiler.WithSourceInfo).
	SourceInfo bool
	// DefaultValue reports that value actions were dropped for default values
	// (compiler.WithDefaultValue).
	DefaultValue bool
	// Document reports that the module is lowered for the parses that observe or memoize every rule
	// call, Documents and traced or profiled parses: its bodies record how far each call examines
	// the input, and the repetitions that a Document resumes run with the operations of their runs
	// (FlowResumeOn and the others of a run). Those parses run only a module that has it; the other
	// parses run a module with or without it.
	Document bool
	// RunKeys holds the keys of the run sites that are not free of the environment, by increasing
	// site.
	RunKeys []RunKeyInfo
	// Flows holds the bodies of the rules, selected from Flow IR, by rule index. Every rule has one
	// but a rule whose body is the expression of its Operators Rule (RuleInfo.OperatorsRule).
	Flows map[int]*Flow
	// Streams holds the stream bodies of the rules whose body has a #stream repetition, by rule
	// index: the body that a stream parse runs at the top call of its start rule
	// (FlowStreamOn), whose repetition delivers its elements to the callback instead of collecting
	// them.
	Streams map[int]*Flow
}

// RunKeyInfo is the key of the records of a run site that is not free of the environment: the
// variables that its element reads, directly or in the rules it calls, and those it binds (Vars),
// and those it binds (Bind), as string table indices sorted by name. A walk that takes a record
// binds the variables of Bind to the values the walk of the record left in them.
type RunKeyInfo struct {
	Site       int
	Vars, Bind []int
}

// RuleStreams reports whether rule i can start a stream parse: whether it has a stream body
// (Module.Streams).
func (m *Module) RuleStreams(i int) bool { return m.Streams[i] != nil }

// InstructionSetVersion is the instruction set of every module: the value model's.
func (m *Module) InstructionSetVersion() int { return ISAVersion }

// Class is a character class. Ranges is a list of lower and upper bound pairs.
type Class struct {
	Ranges      []rune
	Negated     bool
	Expectation int // the expectation that a failure to match records (string table index)
}

// Has reports whether the character ch is in the class.
func (cl *Class) Has(ch rune) bool {
	for k := 0; k < len(cl.Ranges); k += 2 {
		if cl.Ranges[k] <= ch && ch <= cl.Ranges[k+1] {
			return !cl.Negated
		}
	}
	return cl.Negated
}

// TypeInfo describes a type: a struct type, or a named node type.
type TypeInfo struct {
	Name   int   // string table index
	Fields []int // struct field names (string table indices)
	// Zeros holds the zero descriptor of each field (string table indices, parallel to Fields): how
	// a field that a constructor left unset reads.
	Zeros []int
	// Node is, for a named node type, the underlying node type (string table index of its text,
	// written as the type texts of casts are), and -1 for a struct type.
	Node int
}

// Variable types
const (
	VarInt = iota
	VarString
	VarBool
)

// VarInfo describes a variable. Every parse starts with the variable bound to its initial value.
type VarInfo struct {
	Name int // string table index
	Type int // VarInt, VarString or VarBool
	// Int is the initial value of an int variable, and 0 or 1 for a bool variable.
	Int int
	// Str is the string table index of the initial value of a string variable, and -1 for
	// the other types.
	Str int
}

// RuleInfo describes a rule.
type RuleInfo struct {
	Name   int // string table index
	Scope  []int
	Action int // action expression of the action (index of Actions, -1 if none)
	// NodeType is the named node type the rule's value is converted to (string table index, -1 if
	// none).
	NodeType int
	Memo     bool
	Leader   bool
	// Member reports that the rule belongs to a left-recursion cycle and is not its leader.
	Member bool
	// Cycle numbers the left-recursion cycle of a leader or member from 1, and is 0 for any other
	// rule.
	Cycle int
	// PositionDependent reports that the results of the rule may depend on positions: an action or
	// predicate of the rule, or of a rule it calls, reads positions.
	PositionDependent bool
	OperatorsRule     int // OperatorsRule table index (-1 if none)
	// ValueFreeTwin reports that this is a value-free twin, called from places where the value is
	// discarded (its value is always nil). It has the same name as the original rule and is placed
	// after all the original rules in the rule table.
	ValueFreeTwin bool
	// Transient reports that the rule is not memoized in ordinary parses (even if Memo is set). In
	// incremental parsing, Memo applies.
	Transient bool
	// Rec reports that the rule is on a cycle of calls (or calls itself): its entries count
	// against the nesting limit, those of other rules do not.
	Rec bool
	// Where is the text that names the rule in the message of a failed action (string table index),
	// or -1 for the name of the rule. The hidden rule of an inline action names the rule that
	// holds it.
	Where int
	// Splice reports that the rule makes no node of its own: the elements of its value are the
	// elements of the sequence that calls it (a hidden rule without an action).
	Splice bool
	// Missing reports that the rule or a rule it calls contains #missing: while missing tokens
	// are inserted, its results depend on the insertions made before it, so they are not memoized
	// and its memo keys carry the insertion state.
	Missing bool
	// Recovers reports that the rule or a rule it calls, through the calls of skips too, has a
	// #recover whose expression can fail (a fallible #recover), lookaheads included: a parse from the
	// rule may recover, so its strict pass, in which every #recover is inert, can differ from its
	// recovery pass, and a parse from it as a start rule has recovery enabled. It is the fact of the
	// parses that the module is for: an insertion module marks the rules by the analysis with
	// insertion, which may prove less, as insertion can close left-recursion cycles of its own.
	Recovers bool
	// Adoptable reports that a recovery pass of a batch parse or a stream may take the strict pass's
	// result of the rule in place of an evaluation: the rule is pass-independent and memoized, and
	// its evaluation makes no call of a memoized rule and, in a module without insertion, holds no
	// repetition, so that it leaves nothing behind but its own entry. In a grammar with left
	// recursion the same holds in the strict program too. Like Recovers, it is the fact of the
	// parses that the module is for.
	Adoptable bool
	// AnswersDeferred reports that the recovery pass of a batch parse may take the strict pass's
	// result for a call of the rule that it evaluates without storing the result too: the rule is
	// Adoptable, and it is a value-free twin or the grammar has no left-recursion cycle in the parses
	// that the module is for.
	AnswersDeferred bool
	// Plain reports that the calls of the rule take the plain route: they leave out the call
	// protocol and run the body unmemoized, as the call protocol runs a rule that is never memoized
	// outside Documents and has no captures. Only such a rule may be plain: not a leader, not
	// memoized unless transient, and with an empty scope. A rule that may be plain and is not runs
	// every call through the call protocol, with the same results and units.
	Plain bool
	// FreshFrame reports that each call of the rule opens a frame of its own although its scope is
	// empty, rather than the one frame of no slots that the others share. Only a rule with an empty
	// scope that is not plain may have it.
	FreshFrame bool
	// Step reports that the rule is a step rule of a direct left recursion (design record 083,
	// Mechanism C): it is called only from the body of its leader, and its body begins with the
	// left call of the leader, which the immediate of that CALL marks (FlowCallOf.Left). A parse
	// that observes no rule call and inserts no tokens may call it without the call protocol, as the
	// protocol calls a rule that is not memoized and not a leader. Only a rule that is not a leader,
	// not memoized unless transient and not plain may be a step rule. A rule that is not marked runs
	// every call through the call protocol, with the same results and units.
	Step bool
	// Value is the shape of the value that the rule makes from the value of its body, as
	// FlowScopeValue makes it with the start of the call, before the captures are attached; nil if
	// the value of the body is the rule's value: a rule with an action, a splice, an Operators Rule
	// or a rule without a value. The Flow bodies of a rule leave this step to the call.
	Value *FlowShapeOf
	// Vars are the variables the rule or its callees read (string table indices, sorted by name).
	// The rule's memo entries are keyed by their values at the call.
	Vars []int
}

// PassIndependent reports whether the rule is pass-independent in a parse that inserts missing
// tokens or not, as inserts says: no fallible #recover is reachable from it through calls, the calls
// of skips included (it is not marked Recovers), and, when the parse inserts, no #missing either (it
// is not marked Missing). A call of such a rule has the same outcome in the strict pass and in the
// recovery pass of the parse, so the recovery pass may answer it from an entry of the strict pass's
// memo. Read it in the module of the recovery pass: the insertion module when the parse inserts.
func (r *RuleInfo) PassIndependent(inserts bool) bool { return !r.Recovers && !(inserts && r.Missing) }

// OperatorsRuleInfo is an entry of the Operators Rule table.
type OperatorsRuleInfo struct {
	// SkipFlow is the Flow body of the skip, or nil for an Operators Rule without one.
	SkipFlow     *Flow
	Operands     []LineInfo
	Prefix       []OperatorInfo
	InfixPostfix []OperatorInfo // infix and postfix operators
}

// LineInfo is an Operators Rule operand line or operator line.
type LineInfo struct {
	Scope  []int
	Action int // action expression of the action (index of Actions, -1 if none)
	// Flow is the Flow body of the line. It returns the value
	// of the line's expression, which Shape makes the value of the line as SCOPEVALUE and
	// SHAPESINGLE do: the scope value of an operand line, and the single of an operator line.
	Flow  *Flow
	Shape FlowShapeOf
	// FreshFrame reports that each match of the line opens a frame of its own although its scope is
	// empty, as RuleInfo.FreshFrame does for a rule.
	FreshFrame bool
	// Span reports that the line is a span-valued operator line: its Flow body builds no value, and
	// the operator's value is the string node of the input of its match, built when the operator
	// is applied.
	Span bool
	// OpUnused reports that the action of a span-valued line does not read the operator's value:
	// the application builds no operator node.
	OpUnused bool
}

// OperatorInfo is an Operators Rule operator.
type OperatorInfo struct {
	ID    int
	Kind  int // OperatorPrefix, OperatorPostfix or OperatorInfix
	Assoc int // AssocLeft, AssocRight or AssocNone
	Level int
	Line  LineInfo
	// Dispatch, if not nil, lets the longest match pass over the operator by the next character.
	Dispatch *OperatorDispatch
}

// OperatorDispatch says where the longest match of an Operators Rule runs an operator, and what it
// records where it passes over it. The line of the operator must match one of a few terminals first,
// so it fails at once where the next character can begin none of them, recording only their
// expectations. The longest match runs the operator where the next character is an ASCII character
// of the set, and at every character that is not ASCII; at any other ASCII character and at the end
// of the input it passes over the operator and records Skip at the position.
//
// Only an operator of a list of OperatorDispatchMax operators at most has an entry.
type OperatorDispatch struct {
	// ASCII is the set of the ASCII characters at which the operator runs: bit c%64 of word c/64.
	ASCII [2]uint64
	// Skip holds the expectations that the line records when it fails at its first terminals, in the
	// order it records them, as FlowExpectOf.Exp counts them. It is not empty.
	Skip []int
}

// OperatorDispatchMax is the most operators of a list, the prefix operators or the infix and postfix
// operators of an Operators Rule, whose operators have dispatch entries.
const OperatorDispatchMax = 64

// Operators Rule operator kinds and associativity
const (
	OperatorPrefix = iota
	OperatorPostfix
	OperatorInfix
)

const (
	AssocLeft = iota
	AssocRight
	AssocNone
)

// ISAVersion is the instruction set of the value model, the only one supported. Earlier
// versions built the previous syntax trees, so their files are not loaded and need to be
// compiled again.
const ISAVersion = 64
