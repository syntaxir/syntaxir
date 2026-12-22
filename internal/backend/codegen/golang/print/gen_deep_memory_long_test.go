//go:build sxir_long

package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// deepMemoryMain prints, for each parse of RUNS and each nesting of NESTINGS, the smallest memory limit under which
// the parse of that nesting succeeds, and then the bytes of a call of a level without a frame of the package
// (LevelBytes(1)).
const deepMemoryMain = `package main

import (
	"fmt"
	"strings"

	rt "syntaxir.dev/sxir/pkg/runtime/libgo"
IMPORTS)

func count(parse func(string, uint64) error, s string) uint64 {
	if err := parse(s, 0); err != nil {
		fmt.Println("FAIL without a memory limit:", err)
		return 0
	}
	lo, hi := uint64(1), uint64(1)<<34
	for lo < hi {
		mid := (lo + hi) / 2
		err := parse(s, mid)
		switch {
		case err == nil:
			hi = mid
		case strings.Contains(err.Error(), "memory limit"):
			lo = mid + 1
		default:
			fmt.Println("FAIL not a memory-limit failure:", err)
			return 0
		}
	}
	return lo
}

func run(name, open, base, close string, parse func(string, uint64) error) {
	for _, k := range NESTINGS {
		s := strings.Repeat(open, k) + base + strings.Repeat(close, k)
		fmt.Println(name, k, count(parse, s))
	}
}

func main() {
RUNS	fmt.Println("call", rt.LevelBytes(1))
}
`

// deepMemoryNestings are the nestings of deepMemoryMain: past the threshold of the default build, and far
// enough apart that the call stack of the levels between them outweighs what else the parses count.
var deepMemoryNestings = []int{200, 400}

// deepMemorySiblings is the number of calls that end one after another on the deepest level of the grammars
// "siblings" of TestGeneratedDeepMemory: more frames than a chunk of the frame stack holds, so that a call that
// kept its frames would raise the count.
const deepMemorySiblings = 600

// deepMemoryChain is the number of calls that a level of the grammar "chain" of TestGeneratedDeepMemory holds.
const deepMemoryChain = 5

// TestGeneratedDeepMemory checks that the memory limit of a generated Go parser counts its call stack by the
// deepest nesting whatever runs the levels: a parse counts the same in the default build and in the builds that
// run every level on the frame stacks (sxir_deep_at0), all past the first (sxir_deep_at1) and none
// (sxir_deep_off), for the Node and the typed parse, a recursive rule and an Operators Rule. A level counts the
// calls that a level of the grammar holds at most: a recursive rule whose operand goes through a chain of rules
// off every cycle before it matches counts the chain on every level. A guard that skips the calls of a failing
// terminal counts the nesting that they would reach: a parse counts the same with the guards and without them.
// Calls that end one after another past the threshold give their frames back as they do below it: a parse
// counts the same in every build.
func TestGeneratedDeepMemory(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	const guarded = "@start\nrule main = s $$\nrule s = \"(\" s \")\" / p / \"x\"\nrule p = \"[\" s \"]\"\n"
	cases := []struct {
		name, src, open, base, close string
		noOpt                        []string
	}{
		{"paren", "@start\nrule main = R $$\nrule R = \"(\" r:R \")\" / \"x\"\n", "(", "x", ")", nil},
		{"prefix operator", "@start\nrule main = E $$\nrule E = #operators {\n    operand \"x\"\n    level { prefix \"-\" }\n}\n", "-", "x", "", nil},
		{"chain", "@start\nrule main = s $$\nrule s = \"(\" v:s \")\" / t\nrule t = u\nrule u = v\nrule v = w\nrule w = \"x\"\n", "(", "x", ")", nil},
		{"guards", guarded, "(", "x", ")", nil},
		{"no guards", guarded, "(", "x", ")", []string{"guards", "trivia-guards"}},
		// Calls that end one after another on a level past the threshold: each takes a frame, which it gives
		// back at its end, so the frames open at once do not grow with the calls. In "siblings" the calls are
		// those of invoke, a frame each; in "plain siblings" those of invokePlain, whose bodies open the
		// frames of their repetition elements.
		{"siblings", "@start\nrule main = R $$\nrule R = \"(\" a:R* \")\" / \"x\"\n", "(", strings.Repeat("x", deepMemorySiblings), ")", nil},
		{"plain siblings", "@start\nrule main = P $$\nrule P = \"(\" (a:P)* \")\" / \"x\"\n", "(",
			strings.Repeat("("+strings.Repeat("x", deepMemorySiblings)+")", 2), ")", nil},
	}
	dir := t.TempDir()
	write := func(name, src string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoModAt("deepmemory", codegentest.PatchedLib(t)))
	var imports, runs strings.Builder
	for i, c := range cases {
		g, err := parseTest(c.src)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		pkg := fmt.Sprintf("g%d", i)
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", Types: true, NoOpt: c.noOpt})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		write(pkg+"/parser.go", string(code))
		fmt.Fprintf(&imports, "\t%s \"deepmemory/%s\"\n", pkg, pkg)
		for _, api := range []string{"Parse", "ParseValue"} {
			fmt.Fprintf(&runs, "\trun(%q, %q, %q, %q, func(s string, m uint64) error { _, err := %s.%s(s, %s.WithLimits(%s.Limits{Memory: m})); return err })\n",
				c.name+" "+api, c.open, c.base, c.close, pkg, api, pkg, pkg)
		}
	}
	ks := make([]string, len(deepMemoryNestings))
	for i, k := range deepMemoryNestings {
		ks[i] = strconv.Itoa(k)
	}
	write("main/main.go", strings.NewReplacer("IMPORTS", imports.String(), "RUNS", runs.String(), "NESTINGS", "[]int{"+strings.Join(ks, ", ")+"}").Replace(deepMemoryMain))
	// counts runs the program in the build with the tags and returns what it printed, by the name and nesting
	// of each line.
	counts := func(tags string) map[string]uint64 {
		args := []string{"run"}
		if tags != "" {
			args = append(args, "-tags", tags)
		}
		cmd := childexec.Command("go", append(args, "./main")...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
		out, err := cmd.CombinedOutput()
		if err != nil || strings.Contains(string(out), "FAIL") {
			t.Fatalf("go run (tags %q): %v\n%s", tags, err, out)
		}
		got := map[string]uint64{}
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			i := strings.LastIndexByte(line, ' ')
			n, err := strconv.ParseUint(line[i+1:], 10, 64)
			if i < 0 || err != nil {
				t.Fatalf("tags %q: the program printed %q", tags, line)
			}
			got[line[:i]] = n
		}
		return got
	}
	want := counts("")
	for _, tags := range []string{"sxir_deep_at0", "sxir_deep_at1", "sxir_deep_off"} {
		got := counts(tags)
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %d in the build %s, %d in the default build", k, got[k], tags, v)
			}
		}
	}
	call := want["call"]
	if call == 0 {
		t.Fatal("the program printed no bytes of a call")
	}
	lo, hi := deepMemoryNestings[0], deepMemoryNestings[1]
	for _, api := range []string{"Parse", "ParseValue"} {
		name := "chain " + api
		a, b := want[fmt.Sprintf("%s %d", name, lo)], want[fmt.Sprintf("%s %d", name, hi)]
		if need := uint64(hi-lo) * deepMemoryChain * call; b < a+need {
			t.Errorf("%s counts %d for %d levels and %d for %d: less than %d calls of %d bytes a level", name, a, lo, b, hi, deepMemoryChain, call)
		}
	}
	for k, v := range want {
		if strings.HasPrefix(k, "guards ") {
			if off := want["no "+k]; off != v {
				t.Errorf("%s: %d with the guards, %d without them", k, v, off)
			}
		}
	}
	t.Logf("%v", want)
}
