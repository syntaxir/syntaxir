package bench

import (
	"testing"

	"syntaxir.dev/sxir/internal/bench/inputs"
	gjson "syntaxir.dev/sxir/internal/bench/parsers/json"
	gxml "syntaxir.dev/sxir/internal/bench/parsers/xml"
	"syntaxir.dev/sxir/internal/runtime/engine"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

// TestGeneratedParsesMatchEngine pins the generated Go parsers of a scan-heavy grammar (JSON, whose
// strings are read by a character loop) and a guard-heavy grammar (XML, whose literal guards compare
// one character each) to the engine: the same parse result and the same logical units in both
// position units. The stretch scan and the inline guards of the printer change how the generated
// code reads, not what it parses or charges.
func TestGeneratedParsesMatchEngine(t *testing.T) {
	skipWithoutEngineControls(t)
	cases := []struct {
		name    string
		grammar string
		input   string
		gen     func(string, ...sxirruntime.ParseOption) (value.Node, error)
	}{
		{"JSON/scan-heavy", "../testdata/grammars/json/json.sxir", inputs.JSONInput(4 << 10), gjson.Parse},
		{"XML/guard-heavy", "../testdata/grammars/xml/xml.sxir", inputs.XMLInput(4 << 10), gxml.Parse},
	}
	for _, c := range cases {
		p := load(t, c.grammar)
		for un, unit := range logicalUnitsOf {
			var en sxirruntime.ComputeReport
			want, err := p.Parse(c.input, engine.Use(sxirruntime.WithUnit(unit), sxirruntime.WithComputeReport(&en)))
			if err != nil {
				t.Fatalf("%s %s: engine: %v", c.name, un, err)
			}
			var gn sxirruntime.ComputeReport
			got, err := c.gen(c.input, sxirruntime.WithUnit(unit), sxirruntime.WithComputeReport(&gn))
			if err != nil {
				t.Fatalf("%s %s: generated: %v", c.name, un, err)
			}
			if !sameJSON(t, got, want) {
				t.Errorf("%s %s: generated parse result differs from the engine's", c.name, un)
			}
			if en.Units == 0 || gn.Units != en.Units {
				t.Errorf("%s %s: generated parser %d units, engine %d", c.name, un, gn.Units, en.Units)
			}
		}
	}
}
