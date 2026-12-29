package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

const guardDemandsProgram = `package main

import (
	"errors"
	"fmt"
	"io"
	"testing/iotest"
	"strings"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
%s)

func run(name, in string, parse func(io.Reader, ...sxirruntime.ParseOption) error) {
	for k := 0; k <= len(in); k++ {
		reader := func() io.Reader {
			return iotest.OneByteReader(io.MultiReader(strings.NewReader(in[:k]), iotest.ErrReader(errors.New("boom"))))
		}
		var units uint64
		free := parse(reader(), sxirruntime.WithComputeReport(&units))
		// The least compute limit that lets the error of the reader through.
		least := uint64(1)
		for ; least < 1000; least++ {
			if err := parse(reader(), sxirruntime.WithLimits(sxirruntime.Limits{Compute: least})); fmt.Sprint(err) == fmt.Sprint(free) {
				break
			}
		}
		fmt.Printf("%%s: %%q, then an error: %%v at %%d units, needs Compute %%d\n", name, in[:k], free, units, least)
	}
}

func main() {
%s}
`

// TestGuardDemands checks that a parse that an error of the reader ends counts the units that the plain
// evaluation counts before the demand, where a guard skips alternatives, as a parser without guards does.
func TestGuardDemands(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", codegentest.GoMod("codegentest"))
	var imports, runs strings.Builder
	for i, c := range codegentest.GuardDemandCases() {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		for _, form := range []string{"ref", "opt", "lowered"} {
			o := common.GenOptions{Start: "main", Stream: true, Types: true, Recognize: true, Opt: map[string]int{"typed-lowering": 0}}
			switch form {
			case "ref":
				o.NoOpt = codegentest.NoGuards
			case "lowered":
				o.Opt["typed-lowering"] = 1
			}
			pkg := fmt.Sprintf("%s%d", form, i)
			codegentest.GeneratePackage(t, dir, pkg, g, o)
			fmt.Fprintf(&imports, "\t\"codegentest/%s\"\n", pkg)
			for _, in := range c.Inputs {
				fmt.Fprintf(&runs, `	run("%[1]s %[2]s ParseReader", %[3]q, func(r io.Reader, o ...sxirruntime.ParseOption) error { _, err := %[4]s.ParseReader(r, o...); return err })
	run("%[1]s %[2]s RecognizeReader", %[3]q, func(r io.Reader, o ...sxirruntime.ParseOption) error { return %[4]s.RecognizeReader(r, o...) })
	run("%[1]s %[2]s ParseStream", %[3]q, func(r io.Reader, o ...sxirruntime.ParseOption) error { return %[4]s.ParseStream(r, func(%[4]s.Node) error { return nil }, o...) })
	run("%[1]s %[2]s ParseValueReader", %[3]q, func(r io.Reader, o ...sxirruntime.ParseOption) error { _, err := %[4]s.ParseValueReader(r, o...); return err })
	run("%[1]s %[2]s ParseStreamValue", %[3]q, func(r io.Reader, o ...sxirruntime.ParseOption) error { return %[4]s.ParseStreamValue(r, func(%[4]s.StreamValue) error { return nil }, o...) })
`, form, c.Name, in, pkg)
			}
		}
	}
	write("main.go", fmt.Sprintf(guardDemandsProgram, imports.String(), runs.String()))
	cmd := childexec.Command("go", "run", codegentest.CorpusGCFlags, ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, stderr.String())
	}
	want := map[string]bool{}
	checked := 0
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		form, rest, _ := strings.Cut(l, " ")
		if form == "ref" {
			want[rest] = true
			continue
		}
		checked++
		if !want[rest] {
			for w := range want {
				if a, _, _ := strings.Cut(w, ", then"); strings.HasPrefix(rest, a+", then") {
					t.Errorf("%s %s\n  without guards %s", form, rest, w)
				}
			}
		}
	}
	if checked != 2*len(want) || checked == 0 {
		t.Errorf("%d runs with guards, %d without", checked, len(want))
	}
}
