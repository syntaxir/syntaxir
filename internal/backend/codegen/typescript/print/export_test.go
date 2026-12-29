package print

import (
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// BreakCallsResumable makes the printer call every rule in place, as a printer that never chose the resumable form would,
// until the returned function runs.
func BreakCallsResumable() (restore func()) {
	old := mutateCallsResumable
	mutateCallsResumable = func(bool) bool { return false }
	return func() { mutateCallsResumable = old }
}

// LibSwitchFlags returns the settings that turn texts of the library into their reference forms (libSwitches), each once.
func LibSwitchFlags() []string {
	var out []string
	for _, sw := range libSwitches {
		if !slices.Contains(out, sw.flag) {
			out = append(out, sw.flag)
		}
	}
	return out
}

// TsPrintRuns returns the code points that strconv.IsPrint accepts, for the library's quoteGo: the
// lengths of the alternating runs of code points that it rejects and accepts, from U+0000, in base
// 36 separated by commas (about 3 KB). Writing the table of the Go that generates the parser, rather
// than relying on the JavaScript library's Unicode properties, makes toString quote as the engine's
// Node.String does even where their Unicode versions differ.
var TsPrintRuns = sync.OnceValue(func() string {
	var b strings.Builder
	prev, start := false, 0
	for r := 0; r <= unicode.MaxRune; r++ {
		if p := strconv.IsPrint(rune(r)); p != prev {
			if b.Len() > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.FormatInt(int64(r-start), 36))
			prev, start = p, r
		}
	}
	return b.String()
})
