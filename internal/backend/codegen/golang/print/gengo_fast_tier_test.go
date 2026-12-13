package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// fastTierGrammar has a hot scan site (w, restarted by its alternatives), a run site (a, a repetition
// of calls restarted by an alternative) and memoized calls, so that the units of a parse depend on the
// records of both sites and on the memo.
const fastTierGrammar = `rule main = (a "y" / "q" a / w "!" / w "?" / [xz ])* $$
rule a = x+
rule x = "x"
rule w = [ab]*
`

// fastTierInputs are the inputs of fastTierGrammar: long walks that the alternatives restart, which
// make the sites hot, and inputs that fail at their start, in a run and at their end.
func fastTierInputs() []string {
	in := []string{"", "x", "q", "y", "!", "ab!", "xxy", "qxx", "ab?ab!z x"}
	for _, n := range []int{15, 16, 17, 40, 150} {
		xs, ab := strings.Repeat("x", n), strings.Repeat("ab", n)
		in = append(in, xs+"y", "q"+xs, xs, ab+"!", ab+"?", ab, ab+"?"+ab+"!"+xs+"y q"+xs, xs+"q", ab+"x"+ab+"!", ab+"c")
	}
	return in
}

// TestFastTierParity checks the fast tier of Recognize (go-fast-tier, design record 092) against the
// exact tier on a grammar with a hot scan site, a run site and memoized calls: in both position units,
// each input gives the same error and the same compute units, the fast tier itself completes every
// input that the exact tier accepts and none that it rejects, and at the units of an accepted input
// and one below them, both tiers decide the compute limit alike and the fast tier reports the
// interruption itself. A finite Memory limit selects the exact tier, and both parsers decide it alike.
func TestFastTierParity(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	runFastTierFixture(t, []fastTierCase{{fastTierGrammar, fastTierInputs(), true}})
}

// fastTierCase is a grammar of a fast-tier fixture with its inputs. With accepts set, the fixture
// fails when the grammar accepts none of the inputs, which would leave the checks of the fast tier on
// accepted inputs void.
type fastTierCase struct {
	src     string
	inputs  []string
	accepts bool
}

// runFastTierFixture generates, for each case, a recognizer with the fast tier and one without, and
// runs the checks of TestFastTierParity on the inputs of the case.
func runFastTierFixture(t *testing.T, cases []fastTierCase) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, source string) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	entry := regexp.MustCompile(`RunFast\(recRules\[(\d+)\]`)
	for i, c := range cases {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatal(err)
		}
		fast, exact := fmt.Sprintf("f%d", i), fmt.Sprintf("e%d", i)
		var start string
		for pkg, opt := range map[string]map[string]int{fast: {print.FastTier: 1}, exact: nil} {
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", RecognizeOnly: true, Lib: common.LibImport, Opt: opt})
			if err != nil {
				t.Fatal(err)
			}
			if pkg == fast {
				m := entry.FindSubmatch(code)
				if m == nil {
					t.Fatalf("case %d: the parser with go-fast-tier does not run the fast tier", i)
				}
				start = string(m[1])
			} else if strings.Contains(string(code), "RunFast") {
				t.Fatalf("case %d: the parser without go-fast-tier runs the fast tier", i)
			}
			write(pkg+"/parser.go", string(code))
		}
		var inputs strings.Builder
		for _, in := range c.inputs {
			fmt.Fprintf(&inputs, "\t%q,\n", in)
		}
		write(fast+"/fast_test.go", strings.NewReplacer("PKG", fast, "EXACT", exact, "START", start, "ACCEPTS", fmt.Sprint(c.accepts), "INPUTS", inputs.String()).Replace(fixtureFastTier))
	}
	write("go.mod", codegentest.GoMod("fixture"))
	cmd := childexec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fast tier fixture: %v\n%s", err, out)
	}
}

const fixtureFastTier = `package PKG

import (
	"errors"
	"fmt"
	"testing"

	"fixture/EXACT"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirinput "syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/libgo"
)

var inputs = []string{
INPUTS}

func TestFastTier(t *testing.T) {
	completed := 0
	for _, in := range inputs {
		for _, unit := range []sxirinput.PositionUnit{sxirinput.CodePoints, sxirinput.Bytes} {
			u := sxirruntime.WithUnit(unit)
			var fu, eu uint64
			ferr := Recognize(in, u, sxirruntime.WithComputeReport(&fu))
			eerr := EXACT.Recognize(in, u, sxirruntime.WithComputeReport(&eu))
			if fmt.Sprint(ferr) != fmt.Sprint(eerr) || fu != eu {
				t.Errorf("%q %v: fast %v (%d units), exact %v (%d units)", in, unit, ferr, fu, eerr, eu)
			}
			err, done := libgo.RunFast(recRules[START], in, []sxirruntime.ParseOption{u})
			switch {
			case eerr == nil && (!done || err != nil):
				t.Errorf("%q %v: the fast tier did not complete an accepted input: %v, done %v", in, unit, err, done)
			case eerr != nil && done:
				t.Errorf("%q %v: the fast tier completed a rejected input: %v", in, unit, err)
			}
			if eerr != nil || eu == 0 {
				continue
			}
			completed++
			for _, limit := range []uint64{eu, eu - 1} {
				l := sxirruntime.WithLimits(sxirruntime.Limits{Compute: limit})
				ferr, eerr := Recognize(in, u, l), EXACT.Recognize(in, u, l)
				if errors.Is(ferr, sxirruntime.ErrLimit) != errors.Is(eerr, sxirruntime.ErrLimit) || (limit < eu) != errors.Is(ferr, sxirruntime.ErrLimit) {
					t.Errorf("%q %v, compute limit %d of %d units: fast %v, exact %v", in, unit, limit, eu, ferr, eerr)
				}
				if err, done := libgo.RunFast(recRules[START], in, []sxirruntime.ParseOption{u, l}); !done || (limit < eu) != errors.Is(err, sxirruntime.ErrLimit) {
					t.Errorf("%q %v, compute limit %d of %d units: the fast tier reported %v, done %v", in, unit, limit, eu, err, done)
				}
			}
			for _, memory := range []uint64{1, 1 << 30} {
				l := sxirruntime.WithLimits(sxirruntime.Limits{Memory: memory})
				if _, done := libgo.RunFast(recRules[START], in, []sxirruntime.ParseOption{u, l}); done {
					t.Errorf("%q %v: the fast tier ran under the Memory limit %d", in, unit, memory)
				}
				if ferr, eerr := Recognize(in, u, l), EXACT.Recognize(in, u, l); fmt.Sprint(ferr) != fmt.Sprint(eerr) {
					t.Errorf("%q %v, Memory limit %d: fast %v, exact %v", in, unit, memory, ferr, eerr)
				}
			}
		}
	}
	if ACCEPTS && completed == 0 {
		t.Fatal("no input was accepted: the checks of the fast tier are void")
	}
}
`
