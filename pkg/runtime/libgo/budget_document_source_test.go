package libgo

import (
	"strings"
	"testing"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
)

// The preparation of the input is free (spec/runtime/parsing.md, Compute Units): taking the source of a
// Document, or of a batch parse, counts no unit under any compute limit, and reads it in place.
func TestSourcePreparationCountsNoUnits(t *testing.T) {
	long := strings.Repeat("abcdefghij", 300)
	for _, s := range []string{"", "abc", "é", "日本語", "a\xffb", "\xe6\x97", long, long + "é日" + long, long[:100] + "\xff\xfe" + long[:100]} {
		for _, document := range []bool{false, true} {
			p := &Parser{}
			if document {
				p.Document = &documentState{}
			}
			p.startUnits(prepareOptions(parseOptions{controls: true, limits: sxirruntime.Limits{Compute: 1}}, 0, false))
			p.setSource(s, sxirinput.CodePoints)
			if p.Units != 0 {
				t.Fatalf("%q document=%t: preparation counted %d units", s, document, p.Units)
			}
			if p.Src != s || len(p.In) != 0 {
				t.Fatalf("%q document=%t: the input is not read in place", s, document)
			}
		}
	}
}
