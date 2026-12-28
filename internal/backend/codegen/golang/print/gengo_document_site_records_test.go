package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedDocumentSiteRecordsAgreeWithEngine holds generated Go Documents that take site records
// to the engine's Documents over edits that change the length of the text across recorded segments
// (codegentest.SiteRecordCases): each parse counts the same compute units, succeeds or fails alike,
// evaluates and reuses as many results, and returns the same tree. Which runs a parse records, and
// which input their elements examined, decide what the parses after it reuse.
func TestGeneratedDocumentSiteRecordsAgreeWithEngine(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	for _, c := range codegentest.SiteRecordCases {
		if err := c.CheckEdits(); err != nil {
			t.Fatalf("case data: %v", err)
		}
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			edits := make([]contextEdit, len(c.Edits))
			for i, e := range c.Edits {
				edits[i] = contextEdit{e.Start, e.End, e.Text}
			}
			contextUnitsAgree(t, goBin, c.Grammar, c.Text, edits)
		})
	}
}

// TestGeneratedTypedDocumentSiteRecords holds the typed parses (ParseValue) of generated Go Documents
// that take site records to typed parses of their text from scratch, over the first parse and the edits
// of codegentest.SiteRecordCases: each gives the same value or error and counts at most the units of
// the parse from scratch. The typed runtime keeps the values of a walk apart from its iterations, so a
// take must find one value for each iteration, the last one that matched the empty string included.
func TestGeneratedTypedDocumentSiteRecords(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoModAt("codegentest", codegentest.PatchedLib(t))), 0o644); err != nil {
		t.Fatal(err)
	}
	var imports, cases strings.Builder
	parses := 0
	for i, c := range codegentest.SiteRecordCases {
		if err := c.CheckEdits(); err != nil {
			t.Fatalf("case data: %v", err)
		}
		codegentest.GeneratePackage(t, dir, fmt.Sprintf("g%d", i), mustParse(c.Grammar), common.GenOptions{Start: "main", Lib: common.LibImport, Types: true, Document: true})
		fmt.Fprintf(&imports, "\tg%d \"codegentest/g%d\"\n", i, i)
		var edits strings.Builder
		for _, e := range c.Edits {
			fmt.Fprintf(&edits, "{%d, %d, %q}, ", e.Start, e.End, e.Text)
		}
		fmt.Fprintf(&cases, `	{
		d, err := g%[1]d.NewDocument(%[3]q)
		if err != nil {
			panic(err)
		}
		check(%[2]q, %[3]q, []edit{%[4]s}, d.Edit,
			func(n *uint64) (any, error) { return d.ParseValue(sxirruntime.WithComputeReport(n)) },
			func(s string, n *uint64) (any, error) { return g%[1]d.ParseValue(s, sxirruntime.WithComputeReport(n)) })
	}
`, i, c.Name, c.Text, edits.String())
		parses += len(c.Edits) + 1
	}
	main := `package main

import (
	"encoding/json"
	"fmt"

` + imports.String() + `	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

type edit struct {
	start, end int
	text       string
}

var parses int

func check(name, text string, edits []edit, apply func(int, int, string) error, doc func(*uint64) (any, error), fresh func(string, *uint64) (any, error)) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Printf("DIFF %s: panic: %v\n", name, r)
		}
	}()
	outcome := func(v any, err error) string {
		b, jerr := json.Marshal(v)
		if jerr != nil {
			panic(jerr)
		}
		return fmt.Sprintf("%s | %v", b, err)
	}
	for i := 0; i <= len(edits); i++ {
		if i > 0 {
			e := edits[i-1]
			if err := apply(e.start, e.end, e.text); err != nil {
				panic(err)
			}
			text = text[:e.start] + e.text + text[e.end:]
		}
		var nd, nf uint64
		got, want := outcome(doc(&nd)), outcome(fresh(text, &nf))
		parses++
		if got != want {
			fmt.Printf("DIFF %s, parse %d: the Document gives %q, a parse from scratch %q\n", name, i, got, want)
		}
		if nd > nf {
			fmt.Printf("DIFF %s, parse %d: the Document counts %d units, a parse from scratch %d\n", name, i, nd, nf)
		}
	}
}

func main() {
` + cases.String() + `	fmt.Printf("parses %d\n", parses)
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "DIFF ") {
			t.Error(line)
		}
	}
	if want := fmt.Sprintf("parses %d\n", parses); !t.Failed() && !strings.HasSuffix(string(out), want) {
		t.Errorf("output does not end with %q:\n%s", want, out)
	}
}

// TestGeneratedDocumentFirstParseUnitsAgreeWithEngine holds the first parse of generated Go Documents
// to the engine's on the cases where a Document stores results that a parse from scratch does not
// (codegentest.FirstParseUnitsCases and codegentest.WalkKeyUnitsCases), which the engine holds to the units of the parse from scratch.
func TestGeneratedDocumentFirstParseUnitsAgreeWithEngine(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	for _, c := range append(append([]codegentest.FirstParseUnitsCase(nil), codegentest.FirstParseUnitsCases...), codegentest.WalkKeyUnitsCases...) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			contextUnitsAgree(t, goBin, c.Grammar, c.Text, nil)
		})
	}
}

// TestGeneratedDocumentBelowMinimumAgreesWithEngine holds generated Go Documents whose walks reach
// records before they have their minimum to the engine's Documents, which take them there
// (codegentest.BelowMinimumCases). The engine holds the cases to the results and the units of the parse
// from scratch.
func TestGeneratedDocumentBelowMinimumAgreesWithEngine(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	for _, c := range append(codegentest.BelowMinimumCases(), codegentest.BelowMinimumEvery(5),
		codegentest.BelowMinimumLag(1, 50), codegentest.BelowMinimumLag(2, 50)) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			rounds := make([][]contextEdit, len(c.Rounds))
			for i, r := range c.Rounds {
				for _, e := range r {
					rounds[i] = append(rounds[i], contextEdit{e.Start, e.End, e.Text})
				}
			}
			contextRoundsAgree(t, goBin, c.Grammar, c.Text, rounds)
		})
	}
}

// TestGeneratedDocumentLookaheadEntriesAgreeWithEngine holds generated Go Documents whose memoized
// rules are called inside lookaheads to the engine's Documents, which store for such a call an entry
// that answers the calls outside the lookahead too: over the edits after which an entry that lagged is
// dropped and the rule is evaluated again inside a lookahead (codegentest.LookaheadEntryCases), and on
// the first parse (codegentest.LookaheadFirstParseCases and the grammars of
// codegentest.LookaheadReplayCases). The engine holds them to the units of the parse from scratch.
func TestGeneratedDocumentLookaheadEntriesAgreeWithEngine(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	for _, c := range codegentest.LookaheadEntryCases {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			edits := make([]contextEdit, len(c.Edits))
			for i, e := range c.Edits {
				edits[i] = contextEdit{e.Start, e.End, e.Text}
			}
			contextUnitsAgree(t, goBin, c.Grammar, c.Text, edits)
		})
	}
	first := append([]codegentest.FirstParseUnitsCase(nil), codegentest.LookaheadFirstParseCases...)
	for _, c := range codegentest.LookaheadReplayCases {
		for _, text := range c.Texts {
			first = append(first, codegentest.FirstParseUnitsCase{Name: c.Name + " " + text, Grammar: c.Grammar, Text: text})
		}
	}
	for _, c := range first {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			contextUnitsAgree(t, goBin, c.Grammar, c.Text, nil)
		})
	}
}
