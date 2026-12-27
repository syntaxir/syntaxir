package strictfirst_test

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"text/tabwriter"

	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// unitsOut names a file to which TestUnits writes its table, beside its log.
var unitsOut = flag.String("units", "", "write the table of compute units of TestUnits to this file")

// unitsSet is a grammar with inputs whose compute units TestUnits measures.
type unitsSet struct {
	name    string
	p       *engine.Parser
	opts    []engine.ParseOption
	inputs  []string
	resumes map[string]bool // inputs whose recovery pass resumes at a commit point
}

// unitsSets returns the corpus grammars with their inputs, and the recovering grammars of
// testdata/recovery with the invalid inputs of their corpora and the valid inputs these were made from.
func unitsSets(t *testing.T) []unitsSet {
	t.Helper()
	var sets []unitsSet
	for _, g := range loadCorpus(t) {
		s := unitsSet{name: g.name, p: compileGrammar(t, g), resumes: map[string]bool{}}
		if g.suite.MissingTokens > 0 {
			s.opts = append(s.opts, engine.WithMissingTokens(g.suite.MissingTokens))
		}
		for _, c := range g.suite.Cases {
			s.inputs = append(s.inputs, c.Input)
			s.resumes[c.Input] = s.resumes[c.Input] || c.Resumes
		}
		sets = append(sets, s)
	}
	for _, name := range []string{"json", "cel"} {
		dir := "../../../testdata/recovery"
		src, err := os.ReadFile(filepath.Join(dir, name+".sxir"))
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, name+".txt"))
		if err != nil {
			t.Fatal(err)
		}
		p, err := enginetest.CompileSource(string(src), "main")
		if err != nil {
			t.Fatal(name, err)
		}
		s := unitsSet{name: "recovery/" + name, p: p}
		for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
			var in struct{ Input, Base string }
			if err := json.Unmarshal([]byte(line), &in); err != nil {
				t.Fatal(err)
			}
			s.inputs = append(s.inputs, in.Base, in.Input)
		}
		sets = append(sets, s)
	}
	return sets
}

// unitsRow sums the units of one grammar, entry point and backend.
type unitsRow struct {
	valid, invalid int
	// validOn and validStrict are the units of the valid inputs with recovery enabled and strict-only.
	validOn, validStrict uint64
	// strict, alone and on are the units of the invalid inputs: of the strict pass, of the single
	// recovering parse that the passes replace and of the parse with recovery enabled.
	strict, alone, on uint64
	// maxOverAlone is the largest ratio of on to alone over the invalid inputs.
	maxOverAlone float64
}

// TestUnits measures the compute units of the passes, a deterministic count that needs no timing
// run, over the corpus and the recovery corpora on every entry point and backend, and checks the
// bounds of record 107: a valid input costs with recovery enabled what it costs strict-only, and an
// invalid input costs its strict pass and at most one recovering parse on top
// (U_s < U <= U_s + U_alone, at most two evaluations). The table goes to the log and, with -units,
// to a file: per grammar the valid inputs' units, and the invalid inputs' units of the strict pass,
// of the recovering parse alone and of the parse, with the overhead of the parse over the
// recovering parse alone.
func TestUnits(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(w, "grammar\tbackend\tentry\tvalid\tU valid\tinvalid\tU_s\tU_alone\tU\tU/U_alone\tmax U/U_alone\t")
	for _, s := range unitsSets(t) {
		for _, be := range backends {
			p := s.p.OnBackend(be.b)
			for _, e := range entries {
				var row unitsRow
				for _, in := range s.inputs {
					opts := s.opts
					r := run(p, e, in, opts)
					switch {
					case r.strict.err == nil:
						row.valid++
						row.validOn += r.on.units
						row.validStrict += r.strict.units
						if r.on.units != r.strict.units {
							t.Errorf("%s %s %s %q: a valid input costs %d units, strict-only %d", s.name, be.name, e.name, in, r.on.units, r.strict.units)
						}
					default:
						row.invalid++
						row.strict += r.strict.units
						row.alone += r.alone.units
						row.on += r.on.units
						if r.on.units <= r.strict.units || !s.resumes[in] && r.on.units > r.strict.units+r.alone.units {
							t.Errorf("%s %s %s %q: %d units, strict pass %d, recovering parse %d", s.name, be.name, e.name, in, r.on.units, r.strict.units, r.alone.units)
						}
						if r.alone.units > 0 {
							row.maxOverAlone = max(row.maxOverAlone, float64(r.on.units)/float64(r.alone.units))
						}
					}
				}
				over := 0.0
				if row.alone > 0 {
					over = float64(row.on) / float64(row.alone)
				}
				fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%.3f\t%.3f\t\n", s.name, be.name, e.name,
					row.valid, row.validOn, row.invalid, row.strict, row.alone, row.on, over, row.maxOverAlone)
			}
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + b.String())
	if *unitsOut != "" {
		if err := os.WriteFile(*unitsOut, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
