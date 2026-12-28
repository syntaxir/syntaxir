package print_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedTypedSharedDAG checks that ParseValue converts a value that several fields hold once,
// so that the result shares it, where the parser builds its typed values directly and where it
// converts its Node result. Each step of the fold holds the value of the step before it twice, so a
// conversion of each place would take 2^n steps.
func TestGeneratedTypedSharedDAG(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedTypedSharedDAG)
}

func testGeneratedTypedSharedDAG(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated typed consumers")
	}
	grammar, err := parseTest(codegentest.TSTypedDAGTypes + `rule main Tree = first:leaf rest:leaf* => foldl($first, $rest, (acc, i) => Branch{Left: acc, Right: acc})`)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		convert bool
	}{{"direct", false}, {"converted", true}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			code, err := codegentest.GenerateCode(t, grammar, common.GenOptions{Package: "p", Start: "main", Types: true, NoOpt: codegentest.ConvertIf(c.convert)})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			for name, data := range map[string]string{
				"go.mod":      codegentest.GoMod("shareddag"),
				"p/parser.go": string(code),
				"dag_test.go": `package shareddag

import (
	"strings"
	"testing"

	"shareddag/p"
)

func TestDAG(t *testing.T) {
	const size = 200
	v, err := p.ParseValue(strings.Repeat("x", size))
	if err != nil {
		t.Fatal(err)
	}
	count := 1
	for {
		b, ok := v.(*p.Branch)
		if !ok {
			break
		}
		if b.Left == nil || b.Left != b.Right {
			t.Fatalf("level %d: Left %p and Right %p are not one value", count, b.Left, b.Right)
		}
		v = b.Left
		count++
	}
	if _, ok := v.(*p.Leaf); !ok || count != size {
		t.Fatalf("%d levels end in %T, want %d and a leaf", count, v, size)
	}
}
`,
			} {
				path := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			cmd := childexec.Command("go", "test", "-count=1", ".")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("typed DAG consumer: %v\n%s", err, output)
			}
		})
	}
}
