package print_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestLazyInputCountDisabledParity checks the disabled form of the lazy input count: a parser that
// counts the code points of its input before the parse and one that counts them only when the
// units pass the budget of a lower bound of them decide every parse under the default budget alike,
// with the same units and the same limit error, and so does the parse of the input as a source with
// a size (ParseReaderAt), which counts it over the source. The grammar looks ahead to the end of the input from
// each character, quadratic work, and the inputs of two-byte characters end below the budget of the
// bound, between it and the exact budget, and past it.
func TestLazyInputCountDisabledParity(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds and runs generated parsers")
	}
	g, err := parseTest("rule main = (. &rest)* $$\nrule rest = . #repeat(0, 1000000)")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	write := func(name, source string) {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for pkg, noOpt := range map[string][]string{"lazy": nil, "eager": {print.LazyInputCount}} {
		code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main", NoOpt: noOpt})
		if err != nil {
			t.Fatal(err)
		}
		write(pkg+"/parser.go", string(code))
	}
	write("go.mod", codegentest.GoMod("fixture"))
	write("parity_test.go", fixtureLazyInputCount)
	cmd := childexec.Command("go", "test", "-count=1", "-v", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("lazy input count fixture: %v\n%s", err, out)
	} else {
		t.Logf("%s", out)
	}
}

const fixtureLazyInputCount = `package fixture

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"fixture/eager"
	"fixture/lazy"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func TestLazyInputCountParity(t *testing.T) {
	counted, exceeded := false, false
	for n := 300; n <= 4000; n += 100 {
		input := strings.Repeat("é", n)
		var lu, eu sxirruntime.ComputeReport
		_, lerr := lazy.Parse(input, sxirruntime.WithComputeReport(&lu))
		_, eerr := eager.Parse(input, sxirruntime.WithComputeReport(&eu))
		if fmt.Sprint(lerr) != fmt.Sprint(eerr) || lu.Units != eu.Units {
			t.Fatalf("%d characters: lazy %v (%d units), eager %v (%d units)", n, lerr, lu.Units, eerr, eu.Units)
		}
		// A source with a size decides as the string does, counting its code points over the source
		// when the units pass the budget of the bound.
		for name, parse := range map[string]func(*sxirruntime.ComputeReport) error{
			"lazy": func(u *sxirruntime.ComputeReport) error {
				_, err := lazy.ParseReaderAt(strings.NewReader(input), int64(len(input)), sxirruntime.WithComputeReport(u))
				return err
			},
			"eager": func(u *sxirruntime.ComputeReport) error {
				_, err := eager.ParseReaderAt(strings.NewReader(input), int64(len(input)), sxirruntime.WithComputeReport(u))
				return err
			},
		} {
			var ru sxirruntime.ComputeReport
			rerr := parse(&ru)
			if fmt.Sprint(rerr) != fmt.Sprint(lerr) || ru != lu {
				t.Fatalf("%d characters: %s ParseReaderAt %v (%d units), Parse %v (%d units)", n, name, rerr, ru.Units, lerr, lu.Units)
			}
		}
		// The budget of the lower bound of the length, a quarter of the bytes.
		bound := max(uint64(1)<<20, uint64((len(input)+3)/4)*1024)
		t.Logf("%d characters: %v, %d units, bound budget %d", n, lerr, lu.Units, bound)
		counted = counted || lerr == nil && lu.Units > bound
		exceeded = exceeded || errors.Is(lerr, sxirruntime.ErrLimit)
	}
	if !counted || !exceeded {
		t.Fatalf("the inputs do not reach the count (%v) and the limit (%v)", counted, exceeded)
	}
}
`
