package common_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/frontend/parser"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/grammar/ast"
)

// framePeakCases are grammars whose rules open capture frames of several sizes, nested, for repetition
// elements with captures of their own, and with captures that backtracking undoes, each with an item
// that the input repeats. The peaks grow with the input where frames stay open by design: a frame for
// each element of a repetition with element captures, open until the call that holds them ends, and
// the frames of nested calls.
var framePeakCases = []struct {
	name, src, item string
	grows           bool // the peaks grow with the input
}{
	{"no captures", "@start\nrule main = item* !.\nrule item = [a-z] \" \"", "a ", false},
	{"one capture", "@start\nrule main = item* !.\nrule item = k:[a-z] \" \"", "a ", false},
	{"two captures", "@start\nrule main = item* !.\nrule item = k:[a-z] j:\" \"", "a ", false},
	{"capture of a group", "@start\nrule main = item* !.\nrule item = k:([a-z] \" \")", "a ", false},
	{"capture of a rule", "@start\nrule main = item* !.\nrule item = k:w\nrule w = [a-z] \" \"", "a ", false},
	{"element captures", "@start\nrule main = (k:[a-z] \" \")* !.", "a ", true},
	{"undone captures", "@start\nrule main = item* !.\nrule item = k:[a-z] \"!\" / j:[a-z] \" \"", "a ", false},
	{"nested frames", "@start\nrule main = p:pair+ $$\nrule pair = a:item b:box\nrule item = \"x\" (y:sub)? => $y\nrule box = x:\"x\" s:sub? => $x\nrule sub = p:\"p\" q:\"q\"? => $p", "xpqxp", false},
	{"deep nesting", "@start\nrule main = e !.\nrule e = l:\"(\" x:e r:\")\" / v:[a-z]", "", true},
}

// framePeakInputs returns the inputs of a case: n and 2n items, or, without an item, nested
// parentheses n and 2n deep.
func framePeakInputs(item string) []string {
	if item == "" {
		return []string{strings.Repeat("(", 20) + "a" + strings.Repeat(")", 20), strings.Repeat("(", 40) + "a" + strings.Repeat(")", 40)}
	}
	return []string{strings.Repeat(item, 20), strings.Repeat(item, 40)}
}

// TestCaptureFramePeaksAcrossTargets requires the generated Go and TypeScript parsers of a grammar to
// hold the same working storage of captures: the same most capture frames, frame slots and trail
// entries at once, which their memory counts hold by these peaks (spec/runtime/parsing.md, Memory
// Limit) at their own sizes. The Go peaks come from the library's poisoning build, whose frames are
// each taken and given back as in the default build (codegentest.LibFramePoison).
func TestCaptureFramePeaksAcrossTargets(t *testing.T) {
	t.Parallel()
	codegentest.PinOrdinary(t)
	if testing.Short() {
		t.Skip("builds a generated Go program")
	}
	if strings.Contains(codegentest.GoFlags, "sxir_reference_node_frames") {
		t.Skip("the reference build takes capture frames from a slab of each parse, with no stack to compare")
	}
	lib := codegentest.LibFramePoison(t, nil)
	for _, c := range framePeakCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g, err := parser.Parse(c.src)
			if err != nil {
				t.Fatal(err)
			}
			inputs := framePeakInputs(c.item)
			goOut, tsOut := framePeaksGo(t, g, lib, inputs), framePeaksTS(t, g, inputs)
			if goOut != tsOut {
				t.Fatalf("frames, slots and trail entries at most, per input:\nGo:\n%sTypeScript:\n%s", goOut, tsOut)
			}
			lines := strings.Split(strings.TrimSpace(goOut), "\n")
			if len(lines) != 2 || (lines[0] != lines[1]) != c.grows {
				t.Fatalf("the peaks at n and 2n items, which grow only where the case says so (%v):\n%s", c.grows, goOut)
			}
			t.Logf("peaks: %s", lines)
		})
	}
}

// framePeaksGo returns the peaks of the generated Go parser of g on each input, a line each, built
// against the library lib.
func framePeaksGo(t *testing.T, g *ast.Grammar, lib string, inputs []string) string {
	t.Helper()
	code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "fixture", Start: "main"})
	if err != nil {
		t.Fatal(err)
	}
	quoted := make([]string, len(inputs))
	for i, s := range inputs {
		quoted[i] = strconv.Quote(s)
	}
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod":       codegentest.GoModAt("fixture", lib),
		"parser.go":    string(code),
		"main/main.go": strings.Replace(framePeaksMain, "INPUTS", strings.Join(quoted, ", "), 1),
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command("go", "run", "./main")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	return string(out)
}

// framePeaksMain parses each input with a parser of its own and prints the peaks of the parse.
const framePeaksMain = `package main

import (
	"fmt"

	p "fixture"

	"syntaxir.dev/sxir/pkg/runtime/libgo"
)

func main() {
	for _, s := range []string{INPUTS} {
		libgo.FramePeaks()
		if _, err := p.Parse(s); err != nil {
			panic(err)
		}
		frames, slots, trail := libgo.FramePeaks()
		fmt.Println(frames, slots, trail)
	}
}
`

// framePeaksTS returns the peaks of the generated TypeScript parser of g on each input, a line each,
// read from the library's parser of the parse.
func framePeaksTS(t *testing.T, g *ast.Grammar, inputs []string) string {
	t.Helper()
	const ctor = "    this.g = g;\n    this.sourceInfo = g.sourceInfo;\n"
	bundle := func(g *ast.Grammar, opts common.GenOptions) ([]byte, error) {
		code, err := codegentest.GenerateTSBundle(g, opts)
		if err != nil {
			return nil, err
		}
		if strings.Count(string(code), ctor) != 1 {
			return nil, fmt.Errorf("the library's parser has no constructor beginning %q", ctor)
		}
		// The module keeps the parser of the latest parse, for the script to read its peaks.
		return []byte(strings.Replace(string(code), ctor, ctor+"    sxirParsers.push(this);\n", 1) + "\nexport const sxirParsers: any[] = [];\n"), nil
	}
	quoted := make([]string, len(inputs))
	for i, s := range inputs {
		quoted[i] = strconv.Quote(s)
	}
	script := `import * as p from "./parser.ts";
for (const s of [` + strings.Join(quoted, ", ") + `]) {
  const r = p.parseWithOptions(s, {});
  if (r.error !== null) throw r.error;
  const q = p.sxirParsers[p.sxirParsers.length - 1];
  console.log(q.framesPeak, q.slotsPeak, q.trailPeak);
}
`
	return codegentest.RunTSGrammarScriptBundle(t, g, script, common.GenOptions{Start: "main"}, bundle)
}
