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

// documentGapScript counts the slots that the memo of a Document moves (moveSlots) and the calls of
// Array.prototype.copyWithin while edits are applied: first four edits that keep the length of the
// text, at both of its ends, then an insertion near its start and the deletion of the inserted
// character, each followed by a parse. It prints the slots moved by the first edits, those moved by
// the last two, and the copyWithin calls on arrays that are not typed arrays. Both are wrapped before
// the Document is made and restored at the end, as the worker that runs the script keeps its globals.
const documentGapScript = `
{
  let moved = 0, arrayCopies = 0;
  const move = moveSlots;
  moveSlots = (dst, to, src, from, n) => {
    moved += n;
    move(dst, to, src, from, n);
  };
  const copyWithin = Array.prototype.copyWithin;
  Array.prototype.copyWithin = function (...args) {
    arrayCopies++;
    return copyWithin.apply(this, args);
  };
  try {
    const { document: d, error } = createDocument("e = 1;\n".repeat(4000));
    if (d === null) throw error;
    const edit = (start, end, text) => {
      const err = d.edit(start, end, text);
      if (err !== null) throw err;
      const r = d.parse();
      if (r.error !== null) throw r.error;
    };
    d.parse();
    // line is the start of line k, and the digit of a line is 4 after it.
    const line = (k) => k * 7;
    edit(line(3999) + 4, line(3999) + 5, "2");
    edit(line(2) + 4, line(2) + 5, "3");
    edit(line(3998) + 4, line(3998) + 5, "4");
    edit(line(1) + 4, line(1) + 5, "5");
    const same = moved;
    moved = 0;
    edit(line(3) + 4, line(3) + 4, "6");
    edit(line(3) + 4, line(3) + 5, "");
    console.log(same, moved, arrayCopies);
  } finally {
    moveSlots = move;
    Array.prototype.copyWithin = copyWithin;
  }
}
`

// TestTSDocumentMemoGapMoves checks how the memo of a TypeScript Document moves its slots on an edit: an
// edit that keeps the length of the text moves none, and an edit that changes the length moves them with an indexed loop rather than
// Array.prototype.copyWithin, whose generic path for arrays of objects costs about twenty times as much
// per slot. As negative controls, a library that moves the slots of such an edit and one that moves the slots with
// copyWithin must fail.
func TestTSDocumentMemoGapMoves(t *testing.T) {
	g, err := parseTest(`rule main = stmt*
rule stmt = [a-z]+ " "* "=" " "* [0-9]+ ";" "\n"*`)
	if err != nil {
		t.Fatal(err)
	}
	node := tooltest.RequireNode(t)
	code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", Document: true})
	if err != nil {
		t.Fatal(err)
	}
	// run returns the slots moved by the edits of the same length, those moved by the edits that change
	// it, and the calls of copyWithin on arrays.
	run := func(src string) []string {
		dir := t.TempDir()
		for name, content := range map[string]string{"package.json": `{"type": "module"}`, "parser.ts": src + documentGapScript, "main.ts": `import "./parser.ts";` + "\n"} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out, err := tooltest.NodeCombinedOutput(t, node, dir, "main.ts")
		if err != nil {
			t.Fatalf("node: %v\n%s", err, codegentest.Clip(string(out), 0))
		}
		f := strings.Fields(string(out))
		if len(f) != 3 {
			t.Fatalf("output %q, want three numbers", out)
		}
		return f
	}
	// ok reports whether the counts are those of a memo that moves no slot for an edit of the same
	// length, some for the edits that change it, and calls no copyWithin.
	ok := func(c []string) bool { return c[0] == "0" && c[1] != "0" && c[2] == "0" }
	c := run(string(code))
	t.Logf("slots moved by the edits of the same length, by those that change it, and copyWithin calls: %v", c)
	if !ok(c) {
		t.Fatalf("slots moved by the edits of the same length, slots moved by those that change it, and copyWithin calls: %v, want 0, more than 0 and 0", c)
	}
	mutate := func(old, new string, copies int) string {
		src := string(code)
		if n := strings.Count(src, old); n != copies {
			t.Fatalf("the library has %d copies of %q, want %d", n, old, copies)
		}
		return strings.ReplaceAll(src, old, new)
	}
	if c := run(mutate("    if (delta === 0) return;\n", "", 1)); ok(c) {
		t.Errorf("a library that moves the slots of an edit of the same length passes: %v", c)
	}
	const head = "function moveSlots(dst: MemoSlots, to: number, src: MemoSlots, from: number, n: number): void {\n"
	if c := run(mutate(head, head+"  if (dst === src) {\n    dst.copyWithin(to, from, from + n);\n    return;\n  }\n", 1)); ok(c) {
		t.Errorf("a library that moves the slots with copyWithin passes: %v", c)
	}
}
