package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedDocumentTwinCallsAgreeWithEngine holds a generated Go Document whose rule is reached
// with and without its value (codegentest.DocumentTwinEntriesGrammar) to the engine's Document over
// codegentest.DocumentTwinEntriesEdits: the calls of the rule's twin that no entry of the twin answers
// are answered by the entries of the rule.
func TestGeneratedDocumentTwinCallsAgreeWithEngine(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	edits := make([]contextEdit, len(codegentest.DocumentTwinEntriesEdits))
	for i, e := range codegentest.DocumentTwinEntriesEdits {
		edits[i] = contextEdit{e.Start, e.End, e.Text}
	}
	contextUnitsAgree(t, goBin, codegentest.DocumentTwinEntriesGrammar, codegentest.DocumentTwinEntriesText(20), edits)
}

// TestGeneratedTypedDocumentTwinCalls holds the typed parses (ParseValue) of a generated Go Document of
// the same grammar and edits to the engine's Document: each parse counts the same compute units, and
// evaluates and reuses as many results, so the calls of the twin are answered by the entries of its
// rule there too. Each parse gives the value or the error of a typed parse of its text from scratch.
func TestGeneratedTypedDocumentTwinCalls(t *testing.T) {
	t.Parallel()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	src, text, edits := codegentest.DocumentTwinEntriesGrammar, codegentest.DocumentTwinEntriesText(20), codegentest.DocumentTwinEntriesEdits
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoModAt("codegentest", codegentest.PatchedLib(t))), 0o644); err != nil {
		t.Fatal(err)
	}
	codegentest.GeneratePackage(t, dir, "g", mustParse(src), common.GenOptions{Start: "main", Lib: common.LibImport, Types: true, Document: true})
	var list strings.Builder
	for _, e := range edits {
		fmt.Fprintf(&list, "{%d, %d, %q}, ", e.Start, e.End, e.Text)
	}
	main := fmt.Sprintf(`package main

import (
	"encoding/json"
	"fmt"

	"codegentest/g"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func outcome(v any, err error) string {
	b, jerr := json.Marshal(v)
	if jerr != nil {
		panic(jerr)
	}
	return fmt.Sprintf("%%s | %%v", b, err)
}

func main() {
	text := %q
	d, err := g.NewDocument(text)
	if err != nil {
		panic(err)
	}
	parse := func() {
		var n uint64
		v, err := d.ParseValue(sxirruntime.WithComputeReport(&n))
		s := d.Stats()
		fmt.Printf("%%d %%v %%d %%d\n", n, err == nil, s.Evaluated, s.Reused)
		fv, ferr := g.ParseValue(text)
		if got, want := outcome(v, err), outcome(fv, ferr); got != want {
			fmt.Printf("DIFF of %%q: the Document gives %%s, a parse from scratch %%s\n", text, got, want)
		}
	}
	parse()
	for _, e := range []struct {
		start, end int
		text       string
	}{%s} {
		if err := d.Edit(e.start, e.end, e.text); err != nil {
			panic(err)
		}
		text = text[:e.start] + e.text + text[e.end:]
		parse()
	}
}
`, text, list.String())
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
	var got []string
	for _, line := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		if strings.HasPrefix(line, "DIFF ") {
			t.Error(line)
			continue
		}
		got = append(got, line)
	}
	if len(got) != len(edits)+1 {
		t.Fatalf("%d parses, want %d:\n%s", len(got), len(edits)+1, out)
	}
	d, err := mustCompile(t, src).NewDocumentWith("main", text, engine.ParseOptions{Expectations: true})
	if err != nil {
		t.Fatal(err)
	}
	for i := range got {
		if i > 0 {
			if e := edits[i-1]; d.Edit(e.Start, e.End, e.Text) != nil {
				t.Fatalf("edit %d is outside the text", i-1)
			}
		}
		var n uint64
		_, err := d.ParseWith(engine.ParseOptions{Expectations: true, ComputeReport: &n})
		s := d.Stats()
		if want := fmt.Sprintf("%d %v %d %d", n, err == nil, s.Evaluated, s.Reused); got[i] != want {
			t.Errorf("parse %d (units, success, evaluated, reused): typed %s, engine %s", i, got[i], want)
		}
	}
}
