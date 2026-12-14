package libgo

// The skips of the guards (record 095): where a guard rejects the next character, the alternative or
// line it guards is not evaluated, and the printed skipFail makes the events that the
// evaluation would have made, from the failure summary of the evaluation.

// The kinds of the steps of a summary.
const (
	// summaryExp is an expectation recorded at the position.
	summaryExp = 0
	// summaryFrame is a capture frame taken by a repetition element with a scope of its own.
	summaryFrame = 1
	// summaryCall is a call of a rule, whose body fails with a summary of its own.
	summaryCall = 2
)

// summary is a failure summary of a grammar: the events, in order, that the evaluation of an
// expression makes at a position where the next character cannot begin it, and the input that its
// terminals examine there: the decoded character where one of them decodes it (Decodes), and
// otherwise the bytes that the literals beginning with Lits compare (MatchChar).
type summary struct {
	Steps   []summaryStep
	Decodes bool
	Lits    []rune
}

// summaryStep is a step of a summary: an expectation (Exp), a capture frame of Slots slots, a frame of
// its own although it has none if Fresh, or a call of Rule whose body fails with Body.
type summaryStep struct {
	Kind  uint8
	Exp   ExpID
	Rule  *Rule
	Body  *summary
	Slots int
	Fresh bool
}

// tsummary is summary for the typed library, whose calls name typed rules.
type tsummary struct {
	Steps   []tsummaryStep
	Decodes bool
	Lits    []rune
}

// tsummaryStep is summaryStep for the typed library.
type tsummaryStep struct {
	Kind  uint8
	Exp   ExpID
	Rule  *TRule
	Body  *tsummary
	Slots int
	Fresh bool
}

// failExamined returns the end of the input that the terminals of a summary examine at the position
// (fail.examined): the end of the decoded character if decodes, and otherwise the furthest end that
// comparing the first character of each literal in lits examines, as MatchChar compares it. It
// records nothing: the caller records the end.
func (p *Parser) failExamined(decodes bool, lits []rune) int {
	if decodes {
		_, _, end, _ := p.decodeChar()
		return end
	}
	end := p.Pos
	for _, r := range lits {
		_, e, _ := p.compareChar(r, false)
		end = max(end, e)
	}
	return end
}
