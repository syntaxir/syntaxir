package codegentest

// StackSide is a grammar whose start rule drops the values of the calls of a rule that follow one
// another, and the text of one call.
type StackSide struct{ Grammar, Unit string }

// StackSequenceCase is a case of the memory tests that hold, on every backend, that a working stack counts
// at the most it holds at once (spec/runtime/parsing.md#memory-limit): a call of Deep holds more in each of
// Stacks at once than a call of Shallow, and any number of calls of Shallow that follow one another hold
// what one does.
type StackSequenceCase struct {
	Name          string
	Shallow, Deep StackSide
	// Stacks are the names of the stacks, as the engine names their high-water marks.
	Stacks []string
	// MissingTokens reports that the parses insert missing tokens, which they need to succeed.
	MissingTokens bool
}

const sequenceStart = "@start\nrule main = (-u)* !.\n"

func sequenceSide(rules, unit string) StackSide { return StackSide{sequenceStart + rules, unit} }

// sequenceOperators has two operators that begin alike, the postfix one and the same with a "!" after it, so that a
// parse tries both at each: the frame that the second saves replaces that of the first.
func sequenceOperators(postfix, unit string) StackSide {
	return sequenceSide("rule u = e \";\"\nrule e = #operators {\n  operand n\n  level {\n    "+postfix+" => $lhs\n    "+postfix+" \"!\" => $lhs\n  }\n}\nrule n = d:[0-9] => $d\n", unit)
}

// StackSequenceCases returns the StackSequenceCase table.
func StackSequenceCases() []StackSequenceCase {
	const nested = "rule u = e \";\"\nrule e = c \"+\" n / c \"-\" n / n\nrule c = &(la) e\nrule la = e\nrule n = \"(\" e \")\" / [0-9]\n"
	const lookaheads = "rule u = e \";\"\nrule e = c \"+\" n / c \"-\" n / n\nrule c = &(la) e\nrule n = [0-9]\n"
	const num = "type Num = { V node[string] }\ntype Pair = { A Num; B Num }\ntype Tri = { A Pair; B Num }\n"
	structs := func(action, unit string) StackSide {
		return StackSide{num + sequenceStart + "rule u = e \";\"\nrule e = d:num => " + action + "\nrule num = [0-9]\n", unit}
	}
	return []StackSequenceCase{
		{
			Name:    "saved frames and trail",
			Shallow: sequenceOperators("postfix \".\" f:[a-z]", "1.a;"),
			Deep:    sequenceOperators("postfix \":\" a:[a-z] b:[a-z] c:[a-z] d:[a-z] f:[a-z] g:[a-z] h:[a-z] i:[a-z]", "1:abcdefgh;"),
			Stacks:  []string{"saved", "trail"},
		},
		{
			Name:    "growths and context tables",
			Shallow: sequenceSide(nested, "1+1;"),
			Deep:    sequenceSide(nested, "((1+1)+1)+1;"),
			Stacks:  []string{"gamma", "ctxs"},
		},
		{
			Name:    "dependencies of lookaheads",
			Shallow: sequenceSide(lookaheads+"rule la = e\n", "1+1;"),
			Deep:    sequenceSide(lookaheads+"rule la = &(lb) e \"?\" / e\nrule lb = &(e) e\n", "1+1;"),
			Stacks:  []string{"frames", "deps", "looks", "obsGuard"},
		},
		{
			Name:    "structs that an action makes",
			Shallow: structs("Pair{A: Num{V: $d}, B: Num{V: $d}}", "1;"),
			Deep:    structs("Tri{A: Pair{A: Num{V: $d}, B: Num{V: $d}}, B: Num{V: $d}}", "1;"),
			Stacks:  []string{"created"},
		},
		{
			Name:          "insertion path and recovered errors",
			Shallow:       sequenceSide("rule u = (\"a\" \"x\" #missing \"!\") \";\" / \"a\" \";\"\n", "a;"),
			Deep:          sequenceSide("rule u = (\"a\" \"x\" #missing \"y\" #missing \"z\" #missing \"!\") \";\" / \"a\" \";\"\n", "a;"),
			Stacks:        []string{"path", "recovered"},
			MissingTokens: true,
		},
	}
}

// The grammars of the cases of StackSameCases: an Operators Rule with an infix operator, which pushes the
// trail; a left recursion, which grows; and a recovery inside an optional that fails, which isolates the
// errors and drops them.
const (
	stackInfix     = sequenceStart + "rule u = e \";\"\nrule e = #operators {\n  operand n\n  level { infix left \"+\" => $lhs }\n}\nrule n = d:[0-9]+ => $d\n"
	stackRecursion = sequenceStart + "rule u = e \";\"\nrule e = e \"+\" n / f\nrule f = e \"-\" n / n\nrule n = [0-9]\n"
	stackRecovery  = sequenceStart + "rule u = (r \"?\") \";\" / \"a\" \"x\" \";\"\nrule r = (\"a\" \"b\") #recover(skip=[^;]*)\n"
)

// StackSameCases returns the cases without a deeper side: any number of calls of Shallow that follow one
// another hold what one does.
func StackSameCases() []StackSequenceCase {
	side := func(name, grammar, unit string, stacks ...string) StackSequenceCase {
		return StackSequenceCase{Name: name, Shallow: StackSide{grammar, unit}, Stacks: stacks}
	}
	return []StackSequenceCase{
		side("trail", stackInfix, "1+1+1;", "trail"),
		side("expectations and growths", stackRecursion, "1+1-1;", "exp", "gamma"),
		side("recovered", stackRecovery, "ax;", "recovered"),
	}
}

// StackStreamGrammar is the grammar of the tests that hold the memory count of a stream apart from the
// chunks of its input: a left recursion in each element of a #stream repetition.
const StackStreamGrammar = "@start\nrule main = (-row)* #stream !.\nrule row = e \";\"\nrule e = e \"+\" n / n\nrule n = [0-9]\n"

// StackStreamChunks are the sizes of the chunks that those tests read the input in, 0 for the whole input.
var StackStreamChunks = []int{1, 3, 7, 61, 0}
