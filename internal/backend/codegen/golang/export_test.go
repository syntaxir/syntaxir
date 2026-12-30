package golang

import (
	"syntaxir.dev/sxir/internal/ir/code/exec/compose"
	"syntaxir.dev/sxir/internal/ir/core"
)

// ReplaceLineLacks makes judge, which is given the judgement of the line, the judgement of the lines of
// the Operators Rules, and returns the function that takes it back. No other test may generate a parser
// in between.
func ReplaceLineLacks(judge func(l *core.OpLine, lacks compose.LineState) compose.LineState) (restore func()) {
	old := lineLacks
	lineLacks = func(l *core.OpLine) compose.LineState { return judge(l, old(l)) }
	return func() { lineLacks = old }
}
