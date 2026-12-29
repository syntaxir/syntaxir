package codegentest

import (
	"fmt"
	"strings"
)

// ReadSizesStream is a stream whose elements take the text of their keys, so that it copies text out
// of its window, with keys of ASCII letters and of é, a character of two bytes: the grammar of the
// tests that a Memory decision does not depend on how much each read of a reader delivers.
const ReadSizesStream = `type Rec = { K string; V string }
rule main = ^^ header items:record* #stream $$
rule header = "#records\n"
rule record = ^ k:[a-zé]+ #atomic "=" v:[0-9]+ #atomic "\n" => Rec{K: text($k) + "!", V: text($v)}`

// ReadSizesWhole is ReadSizesStream without the streaming repetition, for a reader parse, which keeps
// its input whole.
const ReadSizesWhole = `type Rec = { K string; V string }
rule main = header items:record* $$
rule header = "#records\n"
rule record = k:[a-zé]+ #atomic "=" v:[0-9]+ #atomic "\n" => Rec{K: text($k) + "!", V: text($v)}`

// ReadSizesGrowth is a stream whose memory count falls inside an element: the step results of a growth
// of left recursion in the context of another, which a table holds while the growth is in progress and
// drops with it. The most that an element counts then lies between two deliveries, at the end of its
// growth, so reads that observed the count would find it by how the reader splits the input. In ReadSizesStream
// each delivery observes the most of its element, whatever the reads observe.
const ReadSizesGrowth = `@start
rule main = item* #stream !.
rule item = a ";"
rule a = b "x" / a "y" / "z"
rule b = a "w" / b "v" / "u"
`

// ReadSizesGrowthInput is the input of ReadSizesGrowth: short elements around one whose growth has
// 3,000 steps, many times the units between two observations.
var ReadSizesGrowthInput = strings.Repeat("zyy;uvx;zwx;", 50) + "z" + strings.Repeat("y", 3000) + ";" + strings.Repeat("zyy;uvx;zwx;", 50)

// ReadSizesInput returns the input of n records of ReadSizesStream and ReadSizesWhole.
func ReadSizesInput(n int) string {
	var b strings.Builder
	b.WriteString("#records\n")
	for i := range n {
		key := strings.Repeat(string(rune('a'+i%26)), 1+i%3)
		if i%4 == 1 {
			key += "é"
		}
		fmt.Fprintf(&b, "%s=%d\n", key, i)
	}
	return b.String()
}
