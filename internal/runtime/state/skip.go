package state

import (
	"unicode/utf8"

	"syntaxir.dev/sxir/pkg/runtime/input"
)

// The skips of the guards (record 095): where a guard rejects the next character, the alternative or
// line it guards is not evaluated, and the printed SkipFail makes the events that the evaluation would
// have made, from the failure summary of the evaluation.

// The kinds of the steps of a Summary.
const (
	// SummaryExp is an expectation recorded at the position.
	SummaryExp = 0
	// SummaryFrame is a capture frame taken by a repetition element with a scope of its own.
	SummaryFrame = 1
	// SummaryCall is a call of a rule, whose body fails with a summary of its own.
	SummaryCall = 2
)

// Summary is a failure summary of a grammar: the events, in order, that the evaluation of an
// expression makes at a position where the next character cannot begin it, and the input that its
// terminals examine there: the decoded character where one of them decodes it (Decodes), and
// otherwise the bytes that the literals beginning with Lits compare (MatchChar).
type Summary struct {
	Steps   []SummaryStep
	Decodes bool
	Lits    []rune
}

// SummaryStep is a step of a Summary: an expectation (Exp), a capture frame of Slots slots, a frame of
// its own although it has none if Fresh, or a call of Rule whose body fails with Body.
type SummaryStep struct {
	Kind  uint8
	Exp   ExpID
	Rule  *Rule
	Body  *Summary
	Slots int
	Fresh bool
}

// failExamined returns the end of the input that the terminals of a summary examine at the position
// (fail.examined): the end of the decoded character if decodes, and otherwise the furthest end that
// MatchChar examines comparing the first character of each literal in lits. It records nothing: the
// caller records the end.
func (p *Parser) failExamined(decodes bool, lits []rune) int {
	if decodes || p.Unit == input.CodePoints {
		_, _, examined, _ := p.Decode(p.Pos)
		return examined
	}
	end := p.Pos
	for _, want := range lits {
		if want == utf8.RuneError {
			_, _, examined, _ := p.Decode(p.Pos)
			end = max(end, examined)
			continue
		}
		var enc [utf8.UTFMax]byte
		n := utf8.EncodeRune(enc[:], want)
		for k := range n {
			b, ok := p.byteAt(p.Pos + k)
			end = max(end, p.Pos+k+1)
			if !ok || b != enc[k] {
				break
			}
		}
	}
	return end
}
