package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// documentEditWorkScript measures the work of an edit and the parse after it on Documents of the same
// statements repeated 1, 2 and 4 times, in each position unit: the code points that the library turns into
// strings (String.fromCodePoint) and the elements of the typed arrays that it allocates by length. Both
// are wrapped before any Document is made and restored at the end, as the worker that runs the script keeps
// its globals. Each Document is parsed, takes one insertion, which may grow its
// buffer, and is parsed again; then four edits near its start (a replacement, an insertion, a deletion and
// a replacement), each followed by a parse, are measured. It prints the work of each scale.
const documentEditWorkScript = `
{
  let work = 0;
  const g = globalThis as unknown as Record<string, unknown>;
  const fromCodePoint = String.fromCodePoint;
  String.fromCodePoint = (...cps: number[]): string => {
    work += cps.length;
    return fromCodePoint(...cps);
  };
  const typed = ["Uint8Array", "Int32Array"].map(name => [name, g[name]] as const);
  for (const [name, original] of typed) {
    const Base = original as new (...args: unknown[]) => object;
    g[name] = class extends Base {
      constructor(...args: unknown[]) {
        if (typeof args[0] === "number") work += args[0];
        super(...args);
      }
    };
  }
  const out: string[] = [];
  try {
    for (const unit of [CodePoints, Bytes]) {
      for (const scale of [1, 2, 4]) {
        const { document: d, error } = createDocument("é = 1;\n".repeat(2000 * scale), { unit });
        if (d === null) throw error;
        const parse = () => {
          const r = d.parse();
          if (r.error !== null) throw r.error;
        };
        // line is the start of line k before the warm-up edit, and e the length of its "é" in the unit.
        const line = (k: number) => k * (unit === Bytes ? 8 : 7);
        const e = unit === Bytes ? 2 : 1;
        const edit = (start: number, end: number, text: string) => {
          const err = d.edit(start, end, text);
          if (err !== null) throw err;
          parse();
        };
        parse();
        edit(line(10) + e + 3, line(10) + e + 3, "2");
        work = 0;
        edit(line(3) + e + 3, line(3) + e + 4, "7");
        edit(line(5), line(5), "x");
        edit(line(7) + 1 + e, line(7) + 2 + e, "");
        edit(line(9) + e + 3, line(9) + e + 4, "8");
        out.push(String(work));
      }
    }
  } finally {
    String.fromCodePoint = fromCodePoint;
    for (const [name, original] of typed) g[name] = original;
  }
  console.log(out.join(" "));
}
`

// TestTSDocumentEditWorkIndependentOfLength checks that the work of an edit of a TypeScript Document and
// of the parse after it does not grow with the length of its text: neither decodes the whole text again,
// joins it into a string or copies it, in either position unit (spec/runtime/documents.md, Work of a
// Document Parse). The four measured edits and parses make the same work on texts of 1, 2 and 4 times the
// length. As negative controls, a library whose Document parse joins the text into a string, as a parse
// from scratch does, and one whose edit copies the text must fail.
func TestTSDocumentEditWorkIndependentOfLength(t *testing.T) {
	g, err := parseTest(`rule main = stmt*
rule stmt = [a-zé]+ " "* "=" " "* [0-9]+ ";" "\n"*`)
	if err != nil {
		t.Fatal(err)
	}
	node := tooltest.RequireNode(t)
	code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", Document: true})
	if err != nil {
		t.Fatal(err)
	}
	run := func(src string) []string {
		dir := t.TempDir()
		for name, content := range map[string]string{"package.json": `{"type": "module"}`, "parser.ts": src + documentEditWorkScript, "main.ts": `import "./parser.ts";` + "\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, err := tooltest.NodeCombinedOutput(t, node, dir, "main.ts")
		if err != nil {
			t.Fatalf("node: %v\n%s", err, codegentest.Clip(string(out), 0))
		}
		return strings.Fields(string(out))
	}
	// independent reports whether each unit's three scales made the same work.
	independent := func(work []string) bool {
		if len(work) != 6 {
			t.Fatalf("work of the scales %q, want six numbers", work)
		}
		return work[0] == work[1] && work[1] == work[2] && work[3] == work[4] && work[4] == work[5]
	}
	if work := run(string(code)); !independent(work) {
		t.Fatalf("work of the edits and parses at 1x, 2x and 4x the text, in CodePoints then Bytes: %v, want the same at every scale", work)
	}
	mutate := func(hit, add string) string {
		src := string(code)
		if !strings.Contains(src, hit) {
			t.Fatalf("the library has no %q", hit)
		}
		return strings.Replace(src, hit, hit+add, 1)
	}
	if work := run(mutate("      this.n = units.length;\n", "      this.src = unit === Bytes ? documentText(this.bs, Bytes) : codePointsString(this.cps);\n")); independent(work) {
		t.Errorf("the library whose Document parse joins the text into a string passes: %v", work)
	}
	if work := run(mutate("    t.replace(start, end, units);\n", "    t.replace(0, t.length, t.units().slice());\n")); independent(work) {
		t.Errorf("the library whose edit copies the text passes: %v", work)
	}
}
