package print_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/complexitytest"
)

// skipRunsGoBin returns the go command for the tests that build generated parsers, or skips.
func skipRunsGoBin(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds generated code")
	}
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		t.Skip("go command not found")
	}
	return goBin
}

// TestSkipRunsGeneratedMatchEngine checks that generated parsers, whose recovery skips record and
// reuse the walks of their skip-run sites, give the engine's results on the skip-run grammars:
// values, recovered errors and syntax errors with their expectations, from the Node and typed
// entry points.
func TestSkipRunsGeneratedMatchEngine(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testSkipRunsGeneratedMatchEngine)
}

func testSkipRunsGeneratedMatchEngine(t *testing.T) {
	goBin := skipRunsGoBin(t)
	cases := codegentest.SkipRunCases(60)
	codegentest.GeneratedParsersCorpus(t, goBin, cases, common.GenOptions{})
	codegentest.GeneratedTypesCorpus(t, goBin, cases, common.GenOptions{})
}

// TestSkipRunsGeneratedStream checks a generated stream whose elements recover with skip-run sites
// over input long enough for the stream to drop records at its commits.
func TestSkipRunsGeneratedStream(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testSkipRunsGeneratedStream)
}

func testSkipRunsGeneratedStream(t *testing.T) {
	goBin := skipRunsGoBin(t)
	// The walks before an "e" fail and those before a "d" recover.
	unit := strings.Repeat("a", 40) + "c" + strings.Repeat("a", 9) + "e" + strings.Repeat("a", 20) + "d"
	cases := []codegentest.Case{{Name: "skip runs", Src: `rule main = (x / [ace])* #stream $$
rule x = ("b" #recover(skip=[ac]+)) "d"`, Inputs: []string{strings.Repeat(unit, 50), strings.Repeat(unit, 50) + "b"}}}
	testGeneratedStreams(t, goBin, cases, common.GenOptions{})
}

// TestSkipRunsGeneratedDocuments checks generated Documents, which reuse results by the input they
// examined, against batch parses of the same package along random edits of the skip-run grammars
// whose elements look ahead or at the preceding character.
func TestSkipRunsGeneratedDocuments(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testSkipRunsGeneratedDocuments)
}

func testSkipRunsGeneratedDocuments(t *testing.T) {
	goBin := skipRunsGoBin(t)
	var grammars []struct{ Name, Src, Alphabet string }
	for _, c := range codegentest.SkipRunGrammars {
		switch c.Name {
		case "repeated recovery", "line starts in the element", "look-ahead past the end", "silent walks":
			grammars = append(grammars, c)
		}
	}
	generatedDocumentEdits(t, goBin, grammars, "!a?ad\n?baz\n!aa?ac\n", 0)
}

// generatedDocumentEdits checks generated Documents of the grammars against batch parses of the
// same package along random edits of text, with the walks of run sites turning hot at hotSpan (at
// the threshold of the library if 0).
func generatedDocumentEdits(t *testing.T, goBin string, grammars []struct{ Name, Src, Alphabet string }, text string, hotSpan int) {
	t.Helper()
	dir := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lib := codegentest.LibCopy()
	if hotSpan > 0 {
		lib = codegentest.LibRunHotSpan(t, hotSpan)
	}
	write("go.mod", codegentest.GoModAt("skipdoc", lib))
	var imports, checks strings.Builder
	n := 0
	for _, c := range grammars {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		codegentest.GeneratePackageIn(t, dir, "skipdoc", fmt.Sprintf("g%d", n), g, common.GenOptions{Start: "main", Types: true, Document: true})
		fmt.Fprintf(&imports, "\tg%d \"skipdoc/g%d\"\n", n, n)
		fmt.Fprintf(&checks, `	{%q, %q, func(text string, edits func(string) (int, int, string, bool)) string {
		d, err := g%[3]d.NewDocument(text)
		if err != nil {
			return err.Error()
		}
		for {
			n, err := d.Parse()
			bn, berr := g%[3]d.Parse(d.Text())
			if s := differ("Parse", d.Text(), n, err, bn, berr); s != "" {
				return s
			}
			v, err := d.ParseValue()
			bv, berr := g%[3]d.ParseValue(d.Text())
			if s := differ("ParseValue", d.Text(), v, err, bv, berr); s != "" {
				return s
			}
			start, end, ins, ok := edits(d.Text())
			if !ok {
				return ""
			}
			if err := d.Edit(start, end, ins); err != nil {
				return err.Error()
			}
		}
	}},
`, c.Name, c.Alphabet, n)
		n++
	}
	write("main.go", `package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"unicode/utf8"

`+imports.String()+`)

func differ(what, text string, got any, gotErr error, want any, wantErr error) string {
	g, err1 := json.Marshal(got)
	w, err2 := json.Marshal(want)
	if err1 != nil || err2 != nil || string(g) != string(w) || fmt.Sprint(gotErr) != fmt.Sprint(wantErr) {
		return fmt.Sprintf("%s %q: Document %s / %v; batch %s / %v", what, text, g, gotErr, w, wantErr)
	}
	return ""
}

var text = `+strconv.Quote(text)+`

var checks = []struct {
	name, alphabet string
	run            func(string, func(string) (int, int, string, bool)) string
}{
`+checks.String()+`}

func main() {
	failed := false
	for _, c := range checks {
		rng := rand.New(rand.NewSource(7))
		left := 30000 // fewer edits miss a record that leaves out its examined end
		edits := func(text string) (int, int, string, bool) {
			if left == 0 {
				return 0, 0, "", false
			}
			left--
			n := utf8.RuneCountInString(text)
			start := rng.Intn(n + 1)
			end := start + rng.Intn(min(3, n-start)+1)
			ins := ""
			for k := rng.Intn(3); k > 0; k-- {
				ins += string(c.alphabet[rng.Intn(len(c.alphabet))])
			}
			if n-(end-start)+len(ins) > 40 {
				ins = ""
			}
			return start, end, ins, true
		}
		if s := c.run(text, edits); s != "" {
			failed = true
			fmt.Printf("%s: %s\n", c.name, s)
		}
	}
	if failed {
		os.Exit(1)
	}
}
`)
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// skipRunMutations are the changes of the embedded library for the negative controls: walks that
// never record, and records stored when their iteration ends that the end of the walk leaves as
// they are.
var skipRunMutations = map[string][][2]string{
	"never record": {{
		"if !w.recording && w.slots.marked(p.Pos) && !p.skipMut(skipNeverRecord) {",
		"if false {",
	}},
	"early store": {{
		"if p.skipMut(skipEarlyStore) {\n\t\tp.putSkip(",
		"if true {\n\t\tp.putSkip(",
	}, {
		"if p.skipMut(skipEarlyStore) {\n\t\tw.visits = w.visits[:0]",
		"if true {\n\t\tw.visits = w.visits[:0]",
	}},
}

// skipRunSpends builds the E8 controls with the embedded library changed by mutation (none if "")
// and returns, for each control, the least budget of the parse of the input of each size, and the
// results of the parses of the nested inputs with the nested recovery grammar of the skip-run tests.
func skipRunSpends(t *testing.T, goBin string, controls []complexitytest.Control, sizes []int, nested []string, mutation string) (spends [][]uint64, results []string) {
	t.Helper()
	return libSpends(t, goBin, controls, sizes, nested, spendBuild{mutations: map[string][][2]string{"libgo/skip_walks.go": skipRunMutations[mutation]}})
}

// spendBuild is how libSpends builds the controls: the optimizations turned off, and each generated
// file whose path ends in a key of mutations (an embedded library file such as libgo/skip_walks.go, or
// the parser's parser.go) changed by its replacements, each of which must find its text and which
// together must leave no copy of it. With all set, each replacement replaces every occurrence of its
// text; otherwise the first.
type spendBuild struct {
	noOpt     []string
	mutations map[string][][2]string
	all       bool
}

// libSpends is skipRunSpends with the controls built as b says. Without nested inputs it builds the
// controls alone.
func libSpends(t *testing.T, goBin string, controls []complexitytest.Control, sizes []int, nested []string, b spendBuild) (spends [][]uint64, results []string) {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, content []byte) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte(codegentest.GoMod("skiplin")))
	var imports, entries strings.Builder
	sources := controls
	for _, g := range codegentest.SkipRunGrammars {
		if g.Name == "nested recovery" && len(nested) > 0 {
			sources = append(sources[:len(controls):len(controls)], complexitytest.Control{Name: g.Name, Source: g.Src, Input: func(int) string { return "" }})
		}
	}
	for i, c := range sources {
		g, err := parseTest(c.Source)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		pkg := fmt.Sprintf("g%d", i)
		files, err := codegentest.Generate(t, g, common.GenOptions{Module: "skiplin/" + pkg, Package: pkg, Start: "main", Lib: common.LibEmbed, NoOpt: b.noOpt})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		mutated := map[string]bool{}
		for _, f := range files {
			content := string(f.Content)
			for file, mutation := range b.mutations {
				if len(mutation) == 0 || !strings.HasSuffix(f.Path, file) {
					continue
				}
				mutated[file] = true
				for _, r := range mutation {
					if !strings.Contains(content, r[0]) {
						t.Fatalf("mutation: %q not in %s", r[0], f.Path)
					}
					n := 1
					if b.all {
						n = -1
					}
					content = strings.Replace(content, r[0], r[1], n)
				}
				// A copy of the code that the mutation leaves as it was would hide the mutant.
				for _, r := range mutation {
					if strings.Contains(content, r[0]) {
						t.Fatalf("mutation: %s has more copies of %q than the mutation replaces", f.Path, r[0])
					}
				}
			}
			write(pkg+"/"+f.Path, []byte(content))
		}
		for file, mutation := range b.mutations {
			if len(mutation) > 0 && !mutated[file] {
				t.Fatalf("%s: no %s to mutate", c.Name, file)
			}
		}
		var inputs []string // none for the nested recovery grammar, which only gives results
		if i < len(controls) {
			for _, n := range sizes {
				inputs = append(inputs, c.Input(n))
			}
		}
		fmt.Fprintf(&imports, "\t%q\n", "skiplin/"+pkg)
		fmt.Fprintf(&entries, `	{%#v, func(s string, budget uint64) (bool, string) {
		n, err := %[2]s.Parse(s, %[2]s.WithLimits(%[2]s.Limits{Compute: budget}))
		j, _ := json.Marshal(n)
		return errors.Is(err, %[2]s.ErrLimit), string(j) + " " + fmt.Sprint(err)
	}},
`, inputs, pkg)
	}
	write("main.go", []byte(`package main

import (
	"encoding/json"
	"errors"
	"fmt"

`+imports.String()+`)

var entries = []struct {
	inputs []string
	parse  func(string, uint64) (bool, string)
}{
`+entries.String()+`}

var nested = `+fmt.Sprintf("%#v", nested)+`

func main() {
	for _, e := range entries {
		for _, s := range e.inputs {
			lo, hi := uint64(1), uint64(1)
			for {
				if limited, _ := e.parse(s, hi); !limited {
					break
				}
				lo, hi = hi+1, hi*2
			}
			for lo < hi {
				mid := (lo + hi) / 2
				if limited, _ := e.parse(s, mid); limited {
					lo = mid + 1
				} else {
					hi = mid
				}
			}
			fmt.Print(lo, " ")
		}
		if len(e.inputs) > 0 {
			fmt.Println()
		}
	}
	for _, s := range nested {
		_, r := entries[len(entries)-1].parse(s, 1<<40)
		fmt.Println(r)
	}
}
`))
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	for _, l := range lines[:len(controls)] {
		var row []uint64
		for _, f := range strings.Fields(l) {
			v, err := strconv.ParseUint(f, 10, 64)
			if err != nil {
				t.Fatalf("malformed spend line %q", l)
			}
			row = append(row, v)
		}
		spends = append(spends, row)
	}
	return spends, lines[len(controls):]
}

// TestSkipRunsGeneratedLinear checks that the E8 controls (repeated, nested and alternating walks)
// spend a budget linear in the input in generated parsers, that walks that never record make them
// quadratic, and that records stored before the walk ends change the results of nested inputs.
func TestSkipRunsGeneratedLinear(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testSkipRunsGeneratedLinear)
}

func testSkipRunsGeneratedLinear(t *testing.T) {
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	var controls []complexitytest.Control
	for _, c := range complexitytest.Controls() {
		if c.Family == "E8" {
			controls = append(controls, c)
		}
	}
	if len(controls) != 4 || !strings.Contains(controls[2].Name, "nested") {
		t.Fatalf("unexpected E8 controls %v", controls)
	}
	sizes := []int{200, 400, 800}
	nested := []string{"((((((a(", "((((a", "((a((a(((a"}
	slopes := func(row []uint64) (lo, hi float64) {
		lo, hi = math.Inf(1), math.Inf(-1)
		for i := 1; i < len(row); i++ {
			s := math.Log2(float64(row[i]) / float64(row[i-1]))
			lo, hi = min(lo, s), max(hi, s)
		}
		return lo, hi
	}
	spends, results := skipRunSpends(t, goBin, controls, sizes, nested, "")
	t.Logf("spends at %v: %v", sizes, spends)
	for i, row := range spends {
		if _, hi := slopes(row); hi > 1.2 {
			t.Errorf("%s: spends %v grow faster than linearly", controls[i].Name, row)
		}
	}
	spends, _ = skipRunSpends(t, goBin, controls, sizes, nested, "never record")
	t.Logf("spends of walks that never record: %v", spends)
	for i, row := range spends {
		if lo, _ := slopes(row); lo < 1.7 {
			t.Errorf("%s, walks that never record: spends %v are not quadratic", controls[i].Name, row)
		}
	}
	_, early := skipRunSpends(t, goBin, controls, sizes, nested, "early store")
	differ := false
	for i := range results {
		differ = differ || results[i] != early[i]
	}
	if !differ {
		t.Errorf("records stored before the walk ends change no result of %q", nested)
	}
}
