package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/middleend/flowpass"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/enginetest"
)

// scanChunksGrammar scans a class at the start of the input, which the parse then must end.
const scanChunksGrammar = "@start\nrule main = [a-zé]* $$\n"

// scanChunksConsumer parses each input with the parsers good and bad, and then the long input with each under
// a small compute limit, printing the result of each parse as enginetest.SpanLines does and the units that
// each limit error reports.
const scanChunksConsumer = `package main

import (
	"errors"
	"fmt"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"scanchunks/good"
	"scanchunks/bad"
)

func show(start, end int, err error) {
	if err != nil {
		fmt.Printf("error %s\n", err)
		return
	}
	fmt.Printf("ok %d %d\n", start, end)
}

func used(err error) uint64 {
	var le *sxirruntime.LimitError
	if !errors.As(err, &le) {
		panic(fmt.Sprintf("no limit error: %v", err))
	}
	return le.Used
}

func main() {
	for _, in := range []string{INPUTS} {
		n, err := good.Parse(in)
		if err != nil {
			show(0, 0, err)
		} else {
			show(n.Start(), n.End(), nil)
		}
	}
	fmt.Println("--")
	for _, in := range []string{INPUTS} {
		n, err := bad.Parse(in)
		if err != nil {
			show(0, 0, err)
		} else {
			show(n.Start(), n.End(), nil)
		}
	}
	fmt.Println("--")
	in := strings.Repeat("a", LONG)
	o := sxirruntime.WithLimits(sxirruntime.Limits{Compute: LIMIT})
	_, err := good.Parse(in, o)
	fmt.Println(used(err))
	_, err = bad.Parse(in, o)
	fmt.Println(used(err))
}
`

// scanChunkInputs end the first chunk of the scan (flowpass.ScanCheckSpan bytes) at an ASCII character, past
// it, inside and at the end of a two-byte one, and at the character that ends the scan.
func scanChunkInputs() []string {
	span := flowpass.ScanCheckSpan
	a := func(n int) string { return strings.Repeat("a", n) }
	return []string{
		a(span - 1), a(span), a(span + 1), a(2*span + 5),
		a(span-1) + "é" + a(10), a(span-2) + "é" + a(10), a(span-2) + "éé",
		a(span) + "!", a(span-1) + "!", a(span+1) + "!", "", "!",
	}
}

// TestScanChunksBoundary checks a parser generated with scan-chunks against the engine on inputs whose scan
// ends a chunk at each kind of character, with and without block units. Its mutant, which leaves the scan
// where a chunk ends rather than going on to the next one, rejects the scans longer than a chunk, and its
// other mutant, whose chunks are ten times as long, stops a parse past the compute limit beyond the
// overshoot: the parse checks the counter only after each chunk of the scan, so a chunk longer than B
// lets the count run on past K + B (Checks and Interruptions, spec/runtime/parsing.md).
func TestScanChunksBoundary(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	g, err := parseTest(scanChunksGrammar)
	if err != nil {
		t.Fatal(err)
	}
	const (
		long  = 20000 // the parse counts a unit for each character, and one for the call of main
		limit = 1000
		// bound is the limit with its overshoot, K + B: K is 4096 for this grammar and B is 4096.
		bound = limit + 4096 + 4096
	)
	inputs := scanChunkInputs()
	want := enginetest.SpanLines(t, scanChunksGrammar, inputs)
	quoted := make([]string, len(inputs))
	for i, in := range inputs {
		quoted[i] = strconv.Quote(in)
	}
	main := strings.NewReplacer("INPUTS", strings.Join(quoted, ", "), "LONG", strconv.Itoa(long), "LIMIT", strconv.Itoa(limit)).Replace(scanChunksConsumer)
	chunk := fmt.Sprintf("p.Pos + %d\n", flowpass.ScanCheckSpan)
	leave := regexp.MustCompile(`if p\.Pos < (x\d+) \{\n(\t*)break\n`)
	for _, c := range []struct {
		name string
		opt  map[string]int
	}{{"per event", map[string]int{flowpass.PassScanChunks: 1}}, {"block units", map[string]int{flowpass.PassScanChunks: 1, print.BlockUnits: 1}}} {
		for _, m := range []struct {
			name   string
			mutate func(string) string
		}{
			{"a scan that ends where a chunk ends", func(src string) string { return leave.ReplaceAllString(src, "if p.Pos <= $1 {\n${2}break\n") }},
			{"chunks ten times as long", func(src string) string {
				return strings.ReplaceAll(src, chunk, fmt.Sprintf("p.Pos + %d\n", 10*flowpass.ScanCheckSpan))
			}},
		} {
			t.Run(c.name+"/"+m.name, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				opts := common.GenOptions{Start: "main", Opt: c.opt}
				parser := codegentest.GeneratePackageIn(t, dir, "scanchunks", "good", g, opts)
				if !strings.Contains(parser, chunk) || !leave.MatchString(parser) {
					t.Fatalf("the parser prints no chunk of a scan (%q)", chunk)
				}
				codegentest.GeneratePackageIn(t, dir, "scanchunks", "bad", g, opts)
				src, err := os.ReadFile(filepath.Join(dir, "bad", "parser.go"))
				if err != nil {
					t.Fatal(err)
				}
				bad := m.mutate(string(src))
				if bad == string(src) {
					t.Fatal("the mutant changes nothing")
				}
				for name, content := range map[string]string{
					"go.mod":        codegentest.GoModAt("scanchunks", codegentest.LibCopy()),
					"main.go":       main,
					"bad/parser.go": bad,
				} {
					if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				cmd := childexec.Command(goBin, "run", ".")
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("go run: %v\n%s", err, out)
				}
				parts := strings.Split(string(out), "--\n")
				if len(parts) != 3 {
					t.Fatalf("output %q", out)
				}
				if parts[0] != want {
					t.Errorf("got\n%s\nwant\n%s", parts[0], want)
				}
				f := strings.Fields(parts[2])
				if len(f) != 2 {
					t.Fatalf("output %q", out)
				}
				good, _ := strconv.ParseUint(f[0], 10, 64)
				broken, _ := strconv.ParseUint(f[1], 10, 64)
				if good <= limit || good > bound {
					t.Errorf("the parse stopped at %d units, want past the limit %d and within %d", good, limit, bound)
				}
				if parts[1] == want && broken <= bound {
					t.Errorf("the mutant (%s) parses as the engine does and stops at %d units, within the bound %d: the test does not see it", m.name, broken, bound)
				}
			})
		}
	}
}
