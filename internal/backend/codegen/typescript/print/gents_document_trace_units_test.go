package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/bench/inputs"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// documentTraceScript parses a Document of TEXT, then after each edit of EDITS, and reports for each
// parse its compute units, whether it succeeded, and its memo hits and resumed elements.
const documentTraceScript = `
{
  const { document } = createDocument(TEXT);
  const out: string[] = [];
  const parse = () => {
    const r = { units: 0 };
    const res = document!.parse({ computeReport: r });
    const s = document!.stats();
    out.push(r.units + " " + (res.error === null) + " " + s.memoHits + " " + s.resumedElements);
  };
  parse();
  for (const [start, end, text] of EDITS as [number, number, string][]) {
    const err = document!.edit(start, end, text);
    if (err !== null) throw err;
    parse();
  }
  console.log(out.join("\n"));
}
`

// TestTSDocumentEditTraceAgreesWithEngine holds TypeScript Documents of Minilang, CSV and the texts of
// codegentest.LexicalEditedDocuments to the engine's Documents over seeded edit traces: which results a
// Document reuses is normative and the same on every backend, the evaluations of value-less lexical
// twins that it stores included (spec/runtime/documents.md, Reuse), so each parse counts the same compute units, memo hits and
// resumed elements, and succeeds or fails alike. bench/document_lexical_twins_test.go holds the Go
// backends to each other on the same traces.
func TestTSDocumentEditTraceAgreesWithEngine(t *testing.T) {
	node := tooltest.RequireNode(t)
	read := func(path string) string {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(src)
	}
	for _, c := range append([]codegentest.EditedDocument{
		{Name: "minilang", Src: read("../../../../../examples/minilang/minilang.sxir"), Text: inputs.MinilangInput(12, 0), Pieces: codegentest.MinilangEditPieces},
		{Name: "csv", Src: read("../../../../../testdata/grammars/csv/csv.sxir"), Text: inputs.CSVInput(60), Pieces: codegentest.CSVEditPieces},
	}, codegentest.LexicalEditedDocuments()...) {
		t.Run(c.Name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.Src)
			if err != nil {
				t.Fatal(err)
			}
			edits := c.Trace(200, 0x5eed)
			prog := mustCompile(t, c.Src)
			d, err := prog.NewDocumentWith("main", c.Text, engine.ParseOptions{})
			if err != nil {
				t.Fatal(err)
			}
			var want []string
			for i := 0; i <= len(edits); i++ {
				if i > 0 {
					e := edits[i-1]
					if err := d.Edit(e.Start, e.End, e.Text); err != nil {
						t.Fatal(err)
					}
				}
				var units uint64
				o := d.ParseDefaults()
				o.ComputeReport = &units
				_, err := d.ParseWith(o)
				s := d.Stats()
				want = append(want, fmt.Sprintf("%d %v %d %d", units, err == nil, s.MemoHits, s.ResumedElements))
			}
			text, err := json.Marshal(c.Text)
			if err != nil {
				t.Fatal(err)
			}
			var wire []any
			for _, e := range edits {
				wire = append(wire, []any{e.Start, e.End, e.Text})
			}
			quoted, err := json.Marshal(wire)
			if err != nil {
				t.Fatal(err)
			}
			script := strings.NewReplacer("TEXT", string(text), "EDITS", string(quoted)).Replace(documentTraceScript)
			code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", Document: true})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			for name, content := range map[string]string{"package.json": `{"type": "module"}`, "parser.ts": string(code) + script, "main.ts": `import "./parser.ts";` + "\n"} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			out, _ := tooltest.NodeCombinedOutput(t, node, dir, "main.ts")
			got := strings.Split(strings.TrimSpace(string(out)), "\n")
			if len(got) != len(want) {
				t.Fatalf("%d parses reported, want %d:\n%s", len(got), len(want), codegentest.Clip(string(out), 0))
			}
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("parse after edit %d: %s, want the engine's %s", i, got[i], want[i])
				}
			}
			t.Logf("%d parses agree; first %s, last %s", len(want), want[0], want[len(want)-1])
		})
	}
}
