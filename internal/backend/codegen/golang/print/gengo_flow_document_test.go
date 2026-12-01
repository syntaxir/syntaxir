package print_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// documentProbeMain is the consumer of the generated packages with the prefix PREFIX. For each input it creates a
// Document, applies the edits of a generator seeded by the input, parses after each edit twice (the second parse
// reuses everything) and prints the number of steps, the hash of everything observed, and the number of results
// that differ from the parse from scratch.
const documentProbeMain = `package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	sxirvalue "syntaxir.dev/sxir/pkg/runtime/value"
IMPORTS)

type doc struct {
	parse func() (*sxirvalue.Node, error)
	edit  func(int, int, string) error
	text  func() string
	stats func() sxirruntime.ParseStats
}

type entry struct {
	newDoc func(string) (*doc, error)
	parse  func(string) (*sxirvalue.Node, error)
}

var entries = []entry{
ENTRIES}

type input struct {
	Text  string
	Edits int
	Alpha string
}

func main() {
	var inputs [][]input
	data, _ := os.ReadFile(os.Args[1])
	json.Unmarshal(data, &inputs)
	for i := range inputs {
		for j, in := range inputs[i] {
			fmt.Println(run(fmt.Sprintf("%d/%d", i, j), entries[i], in))
		}
	}
}

func run(id string, e entry, in input) string {
	h := sha256.New()
	steps, bad, firstBad, reused := 0, 0, -1, 0
	alpha := []rune(in.Alpha)
	state := uint64(len(in.Text))*2654435761 + 12345
	next := func(n int) int {
		state = state*6364136223846793005 + 1442695040888963407
		return int((state >> 33) % uint64(n))
	}
	d, err := e.newDoc(in.Text)
	if err != nil {
		return fmt.Sprintf("%s steps=0 digest=%q bad=0 first=-1 reused=0", id, err.Error())
	}
	observe := func() {
		for k := 0; k < 2; k++ {
			n, err := d.parse()
			st := d.stats()
			if k == 0 && steps > 0 && st.Reused > 0 {
				reused++
			}
			fresh, ferr := e.parse(d.text())
			a, _ := json.Marshal(n)
			b, _ := json.Marshal(fresh)
			same := string(a) == string(b) && fmt.Sprint(err) == fmt.Sprint(ferr)
			if !same {
				bad++
				if firstBad < 0 {
					firstBad = steps
				}
			}
			fmt.Fprintf(h, "%s|%v|%d|%d|%v;", a, err, st.Evaluated, st.Reused, same)
		}
		steps++
	}
	observe()
	for k := 0; k < in.Edits; k++ {
		n := utf8.RuneCountInString(d.text())
		var s, t int
		var repl string
		pick := func(max int) string {
			var b strings.Builder
			for m := next(max) + 1; m > 0; m-- {
				b.WriteRune(alpha[next(len(alpha))])
			}
			return b.String()
		}
		switch next(3) {
		case 0:
			s = next(n + 1)
			t, repl = s, pick(3)
		case 1:
			if n == 0 {
				continue
			}
			s = next(n)
			t = s + next(minInt(3, n-s)) + 1
		default:
			if n == 0 {
				continue
			}
			s = next(n)
			t = s + next(minInt(3, n-s)) + 1
			repl = pick(2)
		}
		err := d.edit(s, t, repl)
		fmt.Fprintf(h, "edit %d %d %q %v;", s, t, repl, err)
		if err != nil {
			continue
		}
		observe()
	}
	return fmt.Sprintf("%s steps=%d digest=%x bad=%d first=%d reused=%d", id, steps, h.Sum(nil)[:8], bad, firstBad, reused)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
`

var documentLine = regexp.MustCompile(`^(\S+) steps=(\d+) digest=(\S+) bad=(\d+) first=(-?\d+) reused=(\d+)$`)

type documentInput struct {
	Text  string
	Edits int
	Alpha string
}

// documentCase is a grammar with the inputs of its Documents and the number of edits applied to each.
type documentCase struct {
	codegentest.Case
	edits int
}

func documentInputs(c documentCase) []documentInput {
	seen := map[rune]bool{}
	var alpha []rune
	add := func(r rune) {
		if !seen[r] {
			seen[r] = true
			alpha = append(alpha, r)
		}
	}
	for _, in := range c.Inputs {
		for _, r := range in {
			if len(alpha) < 48 {
				add(r)
			}
		}
	}
	for _, r := range " \n;,()+-x1" {
		add(r)
	}
	var out []documentInput
	for _, in := range append([]string{""}, c.Inputs...) {
		out = append(out, documentInput{in, c.edits, string(alpha)})
	}
	return out
}

// runDocumentProbes builds the cases as the packages f0..fN with Documents (mutated by mutate if not nil) and
// returns the report line of the consumer for each input of each; the lines are nil if the consumer fails and
// mutate is set.
func runDocumentProbes(t *testing.T, cases []documentCase, start string, mutate func([]byte) []byte) []string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod("docprobe"))
	var inputs [][]documentInput
	var imports, entries strings.Builder
	for i, c := range cases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: fmt.Sprintf("f%d", i), Start: start, Recognize: true, Document: true})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if mutate != nil {
			code = mutate(code)
		}
		write(fmt.Sprintf("f%d/parser.go", i), string(code))
		inputs = append(inputs, documentInputs(c))
		fmt.Fprintf(&imports, "\tf%d \"docprobe/f%d\"\n", i, i)
		fmt.Fprintf(&entries, `	{newDoc: func(s string) (*doc, error) {
		d, err := f%[1]d.NewDocument(s)
		if err != nil {
			return nil, err
		}
		return &doc{func() (*sxirvalue.Node, error) { return d.Parse() }, d.Edit, d.Text, d.Stats}, nil
	}, parse: func(s string) (*sxirvalue.Node, error) { return f%[1]d.Parse(s) }},
`, i)
	}
	write("main.go", strings.NewReplacer("IMPORTS", imports.String(), "ENTRIES", entries.String()).Replace(documentProbeMain))
	data, _ := json.Marshal(inputs)
	write("inputs.json", string(data))
	cmd := childexec.Command(filepath.Join(runtime.GOROOT(), "bin", "go"), "run", ".", "inputs.json")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if mutate != nil {
			return nil
		}
		t.Fatalf("go run: %v\n%s", err, stderr.String())
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimSuffix(string(out), "\n"), "\n") {
		if !documentLine.MatchString(l) {
			t.Fatalf("go run: malformed probe line %q", l)
		}
		lines = append(lines, l)
	}
	return lines
}

const documentGolden = "testdata/document.golden"

const documentGoldenHeader = "# Digests of the Document parses of the generated Node parsers (results, errors, evaluation and reuse counts after\n" +
	"# every edit of a seeded sequence), by group, mode and case (see gengo_flow_document_test.go).\n" +
	"# Rewrite with: go test ./internal/backend/codegen/golang/print -run Document -update\n" + codegentest.GoldenRules

var documentGoldenFile = codegentest.GoldenFile{Path: documentGolden, Header: documentGoldenHeader}

// documentDigests returns, for each case, the hash of its report lines, keyed by group/mode/name.
func documentDigests(t testing.TB, group string, cases []documentCase, lines []string) map[string]string {
	hashes := make([]hash.Hash, len(cases))
	for i := range hashes {
		hashes[i] = sha256.New()
	}
	for _, l := range lines {
		var i int
		fmt.Sscanf(l, "%d/", &i)
		_, rest, _ := strings.Cut(l, "/") // the case number is not part of the digest
		io.WriteString(hashes[i], rest+"\n")
	}
	out := map[string]string{}
	for i, c := range cases {
		out[fmt.Sprintf("%s/%s/%s", group, codegentest.FixtureForm(t), c.Name)] = fmt.Sprintf("%x", hashes[i].Sum(nil)[:12])
	}
	return out
}

// checkDocumentReports checks the invariants of the reports (every Document result is a parse from scratch's,
// parses after edits reuse results and the edits run) and returns their
// digests.
func checkDocumentReports(t *testing.T, group string, cases []documentCase, lines []string) {
	t.Helper()
	if len(lines) == 0 {
		t.Fatal("no reports")
	}
	steps, reused := 0, 0
	for _, l := range lines {
		m := documentLine.FindStringSubmatch(l)
		var n, r int
		fmt.Sscanf(m[2], "%d", &n)
		fmt.Sscanf(m[6], "%d", &r)
		steps += n
		reused += r
		if m[4] != "0" {
			t.Errorf("a Document differs from a parse from scratch: %s", l)
		}
	}
	if steps < len(lines)*2 {
		t.Fatalf("only %d steps in %d reports: the edits do not run", steps, len(lines))
	}
	if reused == 0 {
		t.Fatal("no parse after an edit reuses a result")
	}
	documentGoldenFile.CheckSampled(t, group+"/"+codegentest.FixtureForm(t)+"/", documentDigests(t, group, cases, lines))
}

// documentShapes examine the input beyond the end of the result of their rule, which a Document must record to
// know when an edit invalidates the result: a lookahead over several characters, a negative lookahead and a
// lookahead over a class. The corpus grammars rarely look further than one character past a result.
var documentShapes = []codegentest.Case{
	{Name: "positive lookahead", Src: "rule main = item* $$\nrule item = \"a\" &\"bcd\" x / \"a\" y / \"b\" / \"c\" / \"d\"\nrule x = \"\"\nrule y = \"\"\n",
		Inputs: []string{"abcd", "abcdabce", "abcabcd"}},
	{Name: "negative lookahead", Src: "rule main = item* $$\nrule item = \"a\" !\"bc\" x / \"a\" y / [b-e]\nrule x = \"\"\nrule y = \"\"\n",
		Inputs: []string{"abcd", "abdabce", "aab"}},
	{Name: "sequence lookahead", Src: "rule main = item* $$\nrule item = \"a\" &(\"b\" [c-d] \"e\") x / \"a\" y / [b-e]\nrule x = \"\"\nrule y = \"\"\n",
		Inputs: []string{"abce", "abdeabce", "abcf"}},
	{Name: "any-character lookahead", Src: "rule main = item* $$\nrule item = \"a\" &(. . .) x / \"a\" y / [b-e] / \" \"\nrule x = \"\"\nrule y = \"\"\n",
		Inputs: []string{"abcd", "ab cdab", "a  "}},
	{Name: "class lookahead", Src: "rule main = item* $$\nrule item = [a-c] &[0-9] [0-9]+ / [a-c] / [0-9] / \" \"\n",
		Inputs: []string{"a1 b c2 3", "a b1", "c33a"}},
	// A line start examines the character before the result, which an edit that ends there changes; a
	// result that holds a position cannot move with an edit before it.
	{Name: "line start", Src: "rule main = item* $$\nrule item = ^ \"a\" x / \"a\" y / \"\\n\" / \"b\"\nrule x = \"\"\nrule y = \"\"\n",
		Inputs: []string{"a\na", "ba\nab\na", "\n\naa"}},
	// A line start inside a left recursion: in the seed of an indirect leader, in a member of a cycle,
	// and in an alternative of a leader that another leader reads. A result that a context keeps
	// was made inside the growth that owns the context, so it needs no line start of its own recorded:
	// removing the touch of the unit before it (its reuse in the calls, growMemoStep) changes the counts of reuse of
	// these Documents, not their results.
	{Name: "line start in a leader", Src: "rule main = item* $$\nrule item = expr \";\" / \";\" / \"\\n\"\nrule expr = add / term\nrule add = expr \"+\" term\nrule term = ^ \"a\" / \"a\"\n",
		Inputs: []string{"a+a;", "a\na+a;a", "\n\na+a+a;\n"}},
	{Name: "line start in a member", Src: "rule main = item* $$\nrule item = a \";\" / \";\" / \"\\n\"\nrule a = b \"x\" / \"p\"\nrule b = a \"y\" / ^ \"q\" / \"r\"\n",
		Inputs: []string{"qxyx;", "p\nqx;qxyx;", "pxyxyx;\nrx;"}},
	{Name: "line start in nested leaders", Src: "rule main = item* $$\nrule item = s \";\" / \";\" / \"\\n\"\nrule s = s \"q\" / r \"s\" / ^ \"y\" / \"y\"\nrule r = r \"r\" / s \"t\"\n",
		Inputs: []string{"yts;", "y\nytsqts;", "ytrrs;\nyq;"}},
	{Name: "positions in values", Src: "rule main = item* $$\nrule item = n:[a-c] => $n.Start\n",
		Inputs: []string{"abc", "aabbcc", "c"}},
	// Over multi-byte text an edit moves the offsets that the memo and the runs hold and the positions
	// that values hold by different amounts, or one of them alone (an ASCII character replaced by a
	// multi-byte one); the repetition is long enough for a run.
	{Name: "positions in values over multi-byte text", Src: "rule main = item* $$\nrule item = char / \",\"\nrule char = n:[aé日] => $n.Start\n",
		Inputs: []string{"aé日", "é,日a,aé", strings.Repeat("a,é日,", 12)}},
}

// documentCorpus returns the generated-corpus grammars and the shape grammars with the edits of each input.
func documentCorpus(t *testing.T) []documentCase {
	var cases []documentCase
	for _, c := range append(append(codegentest.Representative(codegentest.GenCorpus(t)), observeShapes...), documentShapes...) {
		cases = append(cases, documentCase{c, 300})
	}
	return cases
}

// TestFlowNodeDocumentsReuseAndMatchScratch checks the Documents of the generated corpus.
func TestFlowNodeDocumentsReuseAndMatchScratch(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds generated consumers")
	}
	codegentest.EachMode(t, func(t *testing.T) {
		cases := documentCorpus(t)
		checkDocumentReports(t, "corpus", cases, runDocumentProbes(t, cases, "main", nil))
	})
}

// TestFlowNodeDocumentsOnGrammars checks the Documents of the checked-in grammars on their testdata and
// operator inputs, with the default start rule.
func TestFlowNodeDocumentsOnGrammars(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("builds the large parsers")
	}
	codegentest.EachMode(t, func(t *testing.T) {
		var cases []documentCase
		for _, c := range codegentest.RepresentativeGrammars(codegentest.GrammarCases(t)) {
			cases = append(cases, documentCase{c, 60})
		}
		checkDocumentReports(t, "grammars", cases, runDocumentProbes(t, cases, "", nil))
	})
}

var guardedRead = regexp.MustCompile(`p\.Document == nil && `)
