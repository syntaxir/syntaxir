package print_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// documentCheckpointCase is a grammar with a #stream repetition in its start rule and the texts that
// a Document takes one after another.
type documentCheckpointCase struct {
	name, grammar string
	texts         []string
}

// documentCheckpointCases returns the cases: edits keep the commit point, move it back and forward
// and remove it, and the strict pass takes the elements before it from the run of the parse before.
func documentCheckpointCases() []documentCheckpointCase {
	ax := func(n int) string { return strings.Repeat("ax", n) }
	broken := ax(40) + "b" + ax(40)
	texts := []string{
		broken, broken + "ax", broken, ax(40) + "bcz;" + ax(39), "ax" + broken, ax(20) + "b;" + ax(21) + "b" + ax(40),
		ax(80), broken, "b" + broken, broken, ax(39) + "ab" + ax(40), ax(40) + "q", ax(40) + "q", ax(41), ax(40) + "cz;", "axb", "b;",
		// The edit is behind all that the call of the start rule read, so its result stays valid, and the
		// recovery pass matches the text only from the commit point.
		ax(40) + "bb;b;", ax(40) + "bb;b;b;",
	}
	const items = `
rule item = "a" ";" #missing / "a" "x" / "b" ";" #missing / ("c" ";") #recover(skip=[^;]* ";")`
	return []documentCheckpointCase{
		{"whole", checkpointGrammar, texts},
		// The call of the start rule succeeds before the end of the text in a strict pass that fails.
		{"prefix", "@start\nrule main = xs:item* #stream" + items, texts},
		{"path", "@start\nrule main = h:(\"h\" / \"g\") \"(\" w:(xs:item* #stream) \")\" $$" + items,
			[]string{"h(axb)", "g(axb)", "h()", "h(b)", "h(" + ax(40) + "b)", "g(" + ax(40) + "b)", "h(" + ax(39) + "b)", "h(" + ax(40), "hq", "h(" + ax(40) + ")"}},
		{"bounded", "@start\nrule main = xs:item#repeat(2,30) #stream \"z\" $$" + items,
			[]string{"axz", "axbz", ax(30) + "z", ax(30) + "b", ax(29) + "bz", ax(29) + "bbz", ax(30) + "cz", ax(31) + "z", ax(28) + "bz", ax(28) + "z"}},
		{"empty", "@start\nrule main = xs:item* #stream \"z\" #missing $$\nrule item = \"a\" \";\" #missing / \"a\" \"x\" / \"b\"?",
			[]string{"axz", "ax", ax(30) + "z", ax(30), ax(29) + "a", ax(29) + "q", "z", ""}},
		{"recursive", "@start\nrule main = xs:item* #stream $$\nrule item = \"(\" main1:main \")\" / \"a\" \";\" #missing / \"a\" \"x\" / \"b\" \";\" #missing",
			[]string{"axb", ax(20) + "b", ax(21) + "b"}},
	}
}

// TestGeneratedDocumentResumesAtCheckpoint checks that the recovery pass of a generated Document
// whose start rule has a #stream repetition resumes from the last commit point of its strict pass, as
// a batch parse does, whether the strict pass evaluated the elements before it, took them from the
// run of the parse before, or would have found the result of the start rule in its memo: Parse and
// ParseValue return what a batch parse of the text returns, after every edit. Mutants must differ: a
// Node or a typed recovery pass that starts over, and a strict pass that reuses a failure of its
// start rule or a success that ends before the end of the text.
func TestGeneratedDocumentResumesAtCheckpoint(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedDocumentResumesAtCheckpoint)
}

func testGeneratedDocumentResumesAtCheckpoint(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	for _, m := range documentCheckpointMismatches(t, goBin, codegentest.LibCopy()) {
		t.Error(m)
	}
	const evaluates = "!(ok && int(end) == p.n)"
	for _, mut := range []struct{ name, file, old, new, kind string }{
		{"node restarts", "document.go", "\t\tp.ckpt = resume\n", "\t\t_ = resume\n", " Parse of"},
		{"typed restarts", "typed_document.go", "\t\tp.ckpt = resume\n", "\t\t_ = resume\n", " ParseValue of"},
		{"failure reused", "stream_checkpoint.go", evaluates, "ok && int(end) != p.n", "whole: "},
		{"short success reused", "stream_checkpoint.go", evaluates, "!ok", "prefix: "},
	} {
		lib := codegentest.LibCopyWith(t, func(name, src string) string {
			if name != mut.file {
				return src
			}
			if !strings.Contains(src, mut.old) {
				t.Fatalf("%s: %s does not contain %q", mut.name, name, mut.old)
			}
			return strings.Replace(src, mut.old, mut.new, 1)
		}, nil)
		caught := false
		for _, m := range documentCheckpointMismatches(t, goBin, lib) {
			caught = caught || strings.Contains(m, mut.kind)
		}
		if !caught {
			t.Errorf("mutant %q not caught", mut.name)
		}
	}
}

// documentCheckpointMismatches generates the parsers of documentCheckpointCases with Documents
// against the library copy lib, and describes each parse of a Document that differs from the batch
// parse of its text.
func documentCheckpointMismatches(t *testing.T, goBin, lib string) []string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("checkpoints", lib))
	var imports, runs strings.Builder
	for i, c := range documentCheckpointCases() {
		g, err := parseTest(c.grammar)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		pkg := fmt.Sprintf("g%d", i)
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Document: true, Types: true, SourceInfo: true})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		write(pkg+"/parser.go", string(code))
		fmt.Fprintf(&imports, "\t\"checkpoints/%s\"\n", pkg)
		runs.WriteString(strings.NewReplacer("PKG", pkg, "NAME", c.name, "TEXTS", fmt.Sprintf("%#v", c.texts)).Replace(`
	{
		texts := TEXTS
		node, err := PKG.NewDocument(texts[0], opts...)
		check(err)
		typed, err := PKG.NewDocument(texts[0], opts...)
		check(err)
		for i, text := range texts {
			if i > 0 {
				start, end, with := edit(texts[i-1], text)
				check(node.Edit(start, end, with))
				check(typed.Edit(start, end, with))
			}
			n, err := node.Parse()
			w, werr := PKG.Parse(text, opts...)
			compare("NAME: Parse", i, show(n, err), show(w, werr))
			v, err := typed.ParseValue()
			x, xerr := PKG.ParseValue(text, opts...)
			compare("NAME: ParseValue", i, show(v, err), show(x, xerr))
		}
	}`))
	}
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"

`+imports.String()+`)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func show(v any, err error) string {
	b, jerr := json.Marshal(v)
	check(jerr)
	return fmt.Sprintf("%s error %v", b, err)
}

// edit returns the edit of old that gives text: what is between their common prefix and suffix.
func edit(old, text string) (start, end int, with string) {
	for start < len(old) && start < len(text) && old[start] == text[start] {
		start++
	}
	n := 0
	for n < len(old)-start && n < len(text)-start && old[len(old)-1-n] == text[len(text)-1-n] {
		n++
	}
	return start, len(old) - n, text[start : len(text)-n]
}

var mismatches = []string{}

func compare(entry string, i int, got, want string) {
	if got != want {
		mismatches = append(mismatches, fmt.Sprintf("%s of text %d:\n document %s\n batch    %s", entry, i, got, want))
	}
}

func main() {
	opts := []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(8), sxirruntime.WithExpectations()}
`+runs.String()+`
	b, err := json.Marshal(mismatches)
	check(err)
	fmt.Println(string(b))
}
`)
	cmd := childexec.Command(goBin, "run", codegentest.CorpusGCFlags, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	var mismatches []string
	if err := json.Unmarshal(out, &mismatches); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return mismatches
}
