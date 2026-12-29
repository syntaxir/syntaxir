package recoverystrict_test

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"slices"
	"testing"

	"syntaxir.dev/sxir/internal/frontend"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/frontend/desugar"
	"syntaxir.dev/sxir/internal/middleend/checkfacts"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/recoverystrict"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/value"
)

const root = "../../.."

var updateUnits = flag.Bool("update-units", false, "pin the units of the parse with recovery off in the goldens")

// TestStrictValid checks the strict differential. On every input of the goldens, the parse with
// recovery off gives the oracle's result and the units pinned from it. On every input that G^k
// accepts, so do the parses of the grammar with recovery enabled, without insertion and with it.
// On every input that G^k rejects, the errors of those parses start with the oracle's syntax error,
// the strict error, and their strict passes spend the pinned units. With -update-units it pins
// those units and checks nothing. Where no left call in a skip is on a cycle, (L), the pinned units are those of
// G^k. The goldens of each grammar hold accepted inputs, and those of all of them rejected ones.
func TestStrictValid(t *testing.T) {
	gs, err := recoverystrict.Grammars(root)
	if err != nil {
		t.Fatal(err)
	}
	off := []engine.ParseOption{engine.Use(runtime.WithoutRecovery())}
	modes := []struct {
		name string
		opts []engine.ParseOption
	}{
		{"recovery", nil},
		{"insertion", []engine.ParseOption{engine.WithMissingTokens(8)}},
		{"no recovery", off},
	}
	total := 0
	for _, g := range gs {
		if _, recs, err := readLines[recoverystrict.Record](g.GoldenPath("testdata")); err == nil {
			total += rejected(recs)
		}
	}
	if total == 0 {
		t.Error("the goldens hold no rejected input")
	}
	for _, g := range gs {
		t.Run(g.Name, func(t *testing.T) {
			if !*updateUnits {
				t.Parallel()
			}
			path := g.GoldenPath("testdata")
			header, recs, err := readLines[recoverystrict.Record](path)
			if err != nil {
				t.Fatalf("%v: run hack/recovery-strict-goldens.sh", err)
			}
			checkEngine(t, path, header)
			if rejected(recs) == len(recs) {
				t.Fatalf("no accepted inputs in %s", path)
			}
			p, err := g.Compile(root, false)
			if err != nil {
				t.Fatal(err)
			}
			l, err := holdsL(g)
			if err != nil {
				t.Fatal(err)
			}
			if l == g.SkipCycle {
				t.Errorf("no left call in a skip is on a cycle: %t, but SkipCycle says %t", l, g.SkipCycle)
			}
			if *updateUnits {
				for i := range recs {
					_, recs[i].Units, _ = recoverystrict.Parse(p, recs[i].Input(), off...)
				}
				if err := recoverystrict.WriteRecords(path, header, recs); err != nil {
					t.Fatal(err)
				}
				return
			}
			for _, r := range recs {
				// Under (L) the strict pass makes the evaluations of G^k on the same program and counts
				// the same units, apart from the skips _|_ s of the #recover expressions that fail, which
				// count none (Lemmas 1 and 3 of the proof).
				if l && r.Units != r.KUnits {
					t.Errorf("input %q: the parse with recovery off spends %d units, G^k %d", r.Input(), r.Units, r.KUnits)
				}
				for _, m := range modes {
					if !r.Rejected || m.name == "no recovery" {
						result, units, _ := recoverystrict.Parse(p, r.Input(), m.opts...)
						if result = recoverystrict.Brief(result); result != r.Result+string(r.ResultBase64) || units != r.Units {
							t.Errorf("%s, input %q:\ngot  %s (%d units)\nwant %s (%d units)", m.name, r.Input(), result, units, r.Result+string(r.ResultBase64), r.Units)
						}
						continue
					}
					strictUnits := uint64(0)
					tuned := p.WithTuning(state.Tuning{PassEnd: func(q *state.Parser, _ error) {
						if strictUnits == 0 && q.Control != nil {
							strictUnits = q.Control.Used - q.Control.Doc
						}
					}})
					_, strictErr := strictParse(p, r.Input())
					_, err := tuned.Parse(r.Input(), m.opts...)
					if first := firstSyntaxError(err); first == nil || strictErr == nil || first.Error() != strictErr.Error() || strictUnits != r.Units {
						t.Errorf("%s, input %q: %v, strict pass %d units; want the strict error %v first, %d units", m.name, r.Input(), err, strictUnits, strictErr, r.Units)
					}
				}
			}
		})
	}
}

// checkEngine fails the test unless the goldens at path, whose header is h, come from the engine
// before strict-first recovery.
func checkEngine(t *testing.T, path string, h recoverystrict.Header) {
	t.Helper()
	if h.Engine != recoverystrict.EngineCommit {
		t.Fatalf("%s comes from the engine of %q, not of %s: run hack/recovery-strict-goldens.sh", path, h.Engine, recoverystrict.EngineCommit)
	}
}

// holdsL reports whether the strict analysis of the grammar of g has the cycles and leaders of the
// grammar, as it has where no left call in a skip is on a cycle, condition (L): then the strict
// program has the rule flags of the grammar's, apart from the numbers of the cycles.
func holdsL(g recoverystrict.Grammar) (bool, error) {
	tree, err := g.Tree(root)
	if err != nil {
		return false, err
	}
	res, err := frontend.Check(tree, check.Options{}, nil, desugar.InlineNames{}, checkfacts.Source{}, nil)
	if err != nil {
		return false, err
	}
	return res.StrictFlags == nil || slices.Equal(renumbered(res.StrictFlags), renumbered(res.Flags())), nil
}

// renumbered returns flags with the cycles numbered from 1 in the order of their first rules. The
// analyses number them among all components of the call graph, which a call in a skip can reorder
// without changing a cycle.
func renumbered(flags []check.RuleFlags) []check.RuleFlags {
	out, ids := slices.Clone(flags), map[int]int{0: 0}
	for i := range out {
		id, ok := ids[out[i].Cycle]
		if !ok {
			id = len(ids)
			ids[out[i].Cycle] = id
		}
		out[i].Cycle = id
	}
	return out
}

// rejected returns the number of the records whose inputs G^k rejects.
func rejected(recs []recoverystrict.Record) int {
	n := 0
	for _, r := range recs {
		if r.Rejected {
			n++
		}
	}
	return n
}

// firstSyntaxError returns the first syntax error that err reports, or nil if it reports none: a
// parse whose recovery is not enabled for its options returns its error alone.
func firstSyntaxError(err error) *value.SyntaxError {
	var errs value.SyntaxErrors
	if errors.As(err, &errs) && len(errs) > 0 {
		return errs[0]
	}
	var one *value.SyntaxError
	if errors.As(err, &one) {
		return one
	}
	return nil
}

// strictParse parses in with p and recovery off.
func strictParse(p *engine.Parser, in string) (value.Node, error) {
	return p.Parse(in, engine.Use(runtime.WithoutRecovery()))
}

// TestKept checks that the differential keeps the inputs that G^k rejects with a syntax error,
// whose error and strict units it compares, and leaves out only the stops at the nesting limit.
func TestKept(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{nil, true},
		{&value.SyntaxError{}, true},
		{value.SyntaxErrors{&value.SyntaxError{}}, true},
		{&runtime.LimitError{Kind: runtime.LimitCompute}, true},
		{&runtime.LimitError{Kind: runtime.LimitDepth}, false},
	} {
		if got := recoverystrict.Kept(c.err); got != c.want {
			t.Errorf("Kept(%#v) = %v, want %v", c.err, got, c.want)
		}
	}
}

// readLines returns the header and the records of the goldens at path.
func readLines[R any](path string) (h recoverystrict.Header, recs []R, err error) {
	f, err := os.Open(path)
	if err != nil {
		return h, nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<24)
	if sc.Scan() {
		if err := json.Unmarshal(sc.Bytes(), &h); err != nil {
			return h, nil, err
		}
	}
	for sc.Scan() {
		var r R
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return h, nil, err
		}
		recs = append(recs, r)
	}
	return h, recs, sc.Err()
}
