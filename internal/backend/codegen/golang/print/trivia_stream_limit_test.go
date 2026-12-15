package print_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestTriviaGuardsAtTheStreamLimitGenerated checks the guards whose skips have events to count before
// the guard reads (codegentest.StreamLimitCases) in generated Go streams under the default limit,
// which rises with each read, as TestTriviaGuardsAtTheStreamLimit of the engines does: the skip checks
// the counter before each read with the units its evaluation has counted by then (flow.skipCheck), so
// the parser of the default build ends each stream of each case, read one byte at a time and at once,
// in both position units, as the parser without the guards does, and the stream that crosses the
// position whose default passes the floor ends the parse with LimitCompute.
func TestTriviaGuardsAtTheStreamLimitGenerated(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated standalone stream consumers")
	}
	for _, c := range codegentest.StreamLimitCases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.Grammar)
			if err != nil {
				t.Fatal(err)
			}
			var runs [2]string
			for k, o := range []common.GenOptions{{}, {NoOpt: []string{c.Guards}}} {
				o.Package, o.Start, o.Stream = "fixture", "main", true
				code, err := codegentest.GenerateCode(t, g, o)
				if err != nil {
					t.Fatal(err)
				}
				if has, want := strings.Contains(string(code), "SkipRunCheck("), k == 0; has != want {
					t.Fatalf("the parser of %v calls SkipRunCheck: %t, want %t", o.NoOpt, has, want)
				}
				dir := t.TempDir()
				main := strings.NewReplacer("RUNS", strings.Trim(c.RunsJSON(), "[]"), "CROSSING", strconv.Itoa(c.Crossing),
					"PREFIX", strconv.Quote(c.Prefix), "REPEAT", strconv.Quote(c.Repeat), "SUFFIX", strconv.Quote(c.Suffix)).Replace(triviaStreamLimitConsumer)
				for name, source := range map[string]string{
					"go.mod":       codegentest.GoMod("fixture"),
					"parser.go":    string(code),
					"main/main.go": main,
				} {
					path := filepath.Join(dir, name)
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				cmd := childexec.Command("go", "run", "./main")
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%v\n%s", err, out)
				}
				runs[k] = string(out)
			}
			if !strings.Contains(runs[1], "crossing ends with the compute limit") {
				t.Errorf("the stream that crosses the position whose default passes the floor does not end the parse without the guards:\n%s", runs[1])
			}
			if runs[0] != runs[1] {
				t.Errorf("the parser differs from the parser without the guards at the stream limit\n on  %s\n off %s", runs[0], runs[1])
			}
		})
	}
}

const triviaStreamLimitConsumer = `package main

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing/iotest"

	"fixture"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func main() {
	for _, n := range []int{RUNS} {
		in := PREFIX + strings.Repeat(REPEAT, n) + SUFFIX
		for _, unit := range []fixture.PositionUnit{fixture.CodePoints, fixture.Bytes} {
			for _, oneByte := range []bool{true, false} {
				var r io.Reader = strings.NewReader(in)
				if oneByte {
					r = iotest.OneByteReader(r)
				}
				elements := 0
				err := fixture.ParseStream(r, func(fixture.Node) error { elements++; return nil }, fixture.WithUnit(unit))
				res := fmt.Sprint(err)
				var le *sxirruntime.LimitError
				if errors.As(err, &le) {
					res = fmt.Sprintf("%v limit %d used %d", le.Kind, le.Limit, le.Used)
				}
				fmt.Printf("%d unit %d one byte %t: %d elements, %s\n", n, unit, oneByte, elements, res)
				if n == CROSSING && le != nil && le.Kind == sxirruntime.LimitCompute {
					fmt.Println("crossing ends with the compute limit")
				}
			}
		}
	}
}
`
