//go:build sxir_long

package print_test

import (
	"encoding/json"
	"fmt"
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

// deepParityBuilds are the builds that TestGeneratedDeepFormsParity compares: the default threshold of
// the resumable forms, under which the corpus samples run in the plain forms, and the test builds that
// run every call (sxir_deep_at0) and every call past the first level (sxir_deep_at1) in the resumable
// forms.
var deepParityBuilds = []string{"", "sxir_deep_at0", "sxir_deep_at1"}

// TestGeneratedDeepFormsParity parses the samples of the grammars of testdata/grammars, whole and cut at a
// few points, with the generated Go Node and typed parsers of each grammar, in each build of
// deepParityBuilds and each form of the fixtures, and requires every build to print what the default
// build prints: the tree or the value, the error, with its expectations and missing tokens, and, when the
// fixtures have limit controls, the compute units. The resumable forms perform the operations of the plain
// forms in the same order.
func TestGeneratedDeepFormsParity(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedDeepFormsParity)
}

const deepParityMain = `package main

import (
	"encoding/json"
	"fmt"
	"os"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
IMPORTS)

var entries = []struct {
	name  string
	parse func(string, ...sxirruntime.ParseOption) (string, error)
}{
ENTRIES}

// controls reports whether the parsers have limit controls, without which they refuse WithComputeReport.
const controls = CONTROLS

func main() {
	var inputs [][]string
	data, _ := os.ReadFile(os.Args[1])
	if err := json.Unmarshal(data, &inputs); err != nil {
		panic(err)
	}
	for i, e := range entries {
		for j, s := range inputs[i] {
			for _, c := range []int{len(s), len(s) / 2, len(s) / 3, 2 * len(s) / 3} {
				for c > 0 && c < len(s) && s[c]&0xC0 == 0x80 {
					c--
				}
				var units uint64
				opts := []sxirruntime.ParseOption{sxirruntime.WithMissingTokens(3), sxirruntime.WithExpectations()}
				if controls {
					opts = append(opts, sxirruntime.WithComputeReport(&units))
				}
				out, err := e.parse(s[:c], opts...)
				fmt.Printf("%s sample %d cut %d units=%d err=%v\n%s\n", e.name, j, c, units, err, out)
			}
		}
	}
}

func show(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v, err)
	}
	return string(b)
}
`

func testGeneratedDeepFormsParity(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "..", "..", "..", "testdata", "grammars", "*", "*.sxir"))
	if err != nil || len(paths) == 0 {
		t.Fatalf("corpus grammars: %v (%d found)", err, len(paths))
	}
	dir := t.TempDir()
	write := func(name string, content []byte) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", []byte(codegentest.GoModAt("deepparity", codegentest.PatchedLib(t))))
	// The typed list grammar of typedLoweringCases joins the corpus: its rules return typed values that a
	// resumed call reads back from the frame (design record 094), which the samples check by value.
	type source struct {
		name, src string
		texts     []string
		opt       map[string]int
	}
	var sources []source
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		samples, err := filepath.Glob(filepath.Join(filepath.Dir(path), "*.txt"))
		if err != nil {
			t.Fatal(err)
		}
		var texts []string
		for _, s := range samples {
			b, err := os.ReadFile(s)
			if err != nil {
				t.Fatal(err)
			}
			texts = append(texts, string(b))
		}
		sources = append(sources, source{name: filepath.Base(filepath.Dir(path)), src: string(src), texts: texts})
	}
	for _, c := range typedLoweringCases {
		if c.Name == "static nested list rules on a stack" {
			sources = append(sources, source{name: "typed nested lists", src: c.Src, texts: c.Inputs, opt: typedLoweringOn})
		}
	}
	var imports, entries strings.Builder
	var inputs [][]string
	var entryNames []string
	for i, sc := range sources {
		name := sc.name
		g, err := parseTest(sc.src)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, typed := range []bool{false, true} {
			pkg := fmt.Sprintf("n%d", i)
			api, show := "Parse", "fmt.Sprint(v)"
			if typed {
				pkg, api, show = fmt.Sprintf("t%d", i), "ParseValue", "show(v)"
			}
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Types: typed, Expectations: true, Opt: sc.opt})
			if err != nil {
				t.Fatalf("%s (typed %v): %v", name, typed, err)
			}
			write(pkg+"/parser.go", []byte(code))
			fmt.Fprintf(&imports, "\t%s \"deepparity/%s\"\n", pkg, pkg)
			entry := fmt.Sprintf("%s %s", name, api)
			entryNames = append(entryNames, entry)
			fmt.Fprintf(&entries, "\t{%q, func(s string, o ...sxirruntime.ParseOption) (string, error) { v, err := %s.%s(s, o...); return %s, err }},\n",
				entry, pkg, api, show)
			inputs = append(inputs, sc.texts)
		}
	}
	controls := codegentest.FixtureBudgetControls(t)
	write("main/main.go", []byte(strings.NewReplacer("IMPORTS", imports.String(), "ENTRIES", entries.String(),
		"CONTROLS", fmt.Sprint(controls)).Replace(deepParityMain)))
	data, _ := json.Marshal(inputs)
	write("inputs.json", data)
	goCmd := filepath.Join(runtime.GOROOT(), "bin", "go")
	outs := map[string]string{}
	for _, tag := range deepParityBuilds {
		bin := filepath.Join(dir, "parity"+tag)
		// The -tags flag replaces the tags of GOFLAGS, so it names the witness tag of the generated
		// parsers (codegentest.WitnessTags) with the tag of the build.
		build := childexec.Command(goCmd, "build", codegentest.WithWitnessTag("-tags="+tag), "-o", bin, "./main")
		build.Dir = dir
		build.Env = append(os.Environ(), "GOTOOLCHAIN=local")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build %q: %v\n%s", tag, err, out)
		}
		run := childexec.Command(bin, "inputs.json")
		run.Dir = dir
		out, err := run.CombinedOutput()
		if err != nil {
			t.Fatalf("run %q: %v\n%s", tag, err, out)
		}
		outs[tag] = string(out)
	}
	want := outs[""]
	if strings.Count(want, "\n") < 2*len(sources) {
		t.Fatalf("the default build printed %d lines for %d grammars", strings.Count(want, "\n"), len(sources))
	}
	// Each parser must parse some input: one that refuses every parse, as a parser without limit controls
	// refuses WithComputeReport, prints the same error in every build and would compare nothing.
	for _, name := range entryNames {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + ` sample \d+ cut \d+ units=\d+ err=<nil>$`).MatchString(want) {
			t.Errorf("%s parsed no input in the default build", name)
		}
	}
	for _, tag := range deepParityBuilds[1:] {
		if got := outs[tag]; got != want {
			a, b := strings.Split(want, "\n"), strings.Split(got, "\n")
			for k := range min(len(a), len(b)) {
				if a[k] != b[k] {
					t.Errorf("build %s differs from the default build at line %d:\n%.400s\n%.400s", tag, k+1, a[k], b[k])
					break
				}
			}
			if len(a) != len(b) {
				t.Errorf("build %s prints %d lines, the default build %d", tag, len(b), len(a))
			}
		}
	}
	t.Logf("%d grammars, %d lines per build", len(sources), strings.Count(want, "\n"))
}
