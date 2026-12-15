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
