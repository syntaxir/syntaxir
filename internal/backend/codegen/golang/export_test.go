package golang

import (
	"syntaxir.dev/sxir/internal/ir/code/exec/compose"
	"syntaxir.dev/sxir/internal/ir/core"
	"syntaxir.dev/sxir/internal/middleend/corepass"
)

// ReplaceLineLacks makes judge, which is given the judgement of the line, the judgement of the lines of
// the Operators Rules, and returns the function that takes it back. No other test may generate a parser
// in between.
func ReplaceLineLacks(judge func(l *core.OpLine, lacks compose.LineState) compose.LineState) (restore func()) {
	old := lineLacks
	lineLacks = func(l *core.OpLine) compose.LineState { return judge(l, old(l)) }
	return func() { lineLacks = old }
}

// ReturnAllOutcomes makes the levels of every Operators Rule return their outcomes where the setting
// ReturnedOperators is on, also in a rule that returnsOutcomes refuses, and returns the function that takes it
// back. refused is called for each such rule. No other test may generate a parser in between.
func ReturnAllOutcomes(refused func()) (restore func()) {
	old := returnable
	returnable = func(facts *corepass.Facts, o *core.OperatorsRule) bool {
		if !old(facts, o) {
			refused()
		}
		return true
	}
	return func() { returnable = old }
}
