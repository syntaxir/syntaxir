//go:build sxir_long

package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// storageGoConsumer prints, for each input, the storage counts of the generated Node parse
// (valueimpl.StorageCounts) and whether it succeeded.
const storageGoConsumer = `package PKG

import (
	"fmt"
	"testing"

	sxirlib "syntaxir.dev/sxir/pkg/runtime/libgo"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

var inputs = INPUTS

func TestStorage(t *testing.T) {
	var c valueimpl.StorageCounts
	sxirlib.SetStorageReport(&c)
	defer sxirlib.SetStorageReport(nil)
	for i, in := range inputs {
		c = valueimpl.StorageCounts{}
		_, err := Parse(in)
		fmt.Printf("STORAGE %d %d %d %d %d %d %t\n", i, c.SideRecords, c.BoxCells, c.FieldGrowth, c.ValuesConverted, c.FieldMemory, err == nil)
	}
}
`

// storageLine is the line of storageGoConsumer for counts c of a parse that succeeded if ok.
func storageLine(i int, c valueimpl.StorageCounts, ok bool) string {
	return fmt.Sprintf("STORAGE %d %d %d %d %d %d %t", i, c.SideRecords, c.BoxCells, c.FieldGrowth, c.ValuesConverted, c.FieldMemory, ok)
}

// TestStorageCountsCorpus parses the samples of the testdata grammars, and prefixes of them, on the
// engine's backends and with the generated Go parsers. Every parse keeps every struct it builds as
// values in its literal's layout, so none converts one to pairs (design record 091, stage 4), and
// the generated parsers and every engine backend count the same side records, box cells, field
// growths and conversions for each input (record 091, Memory Accounting).
//
// It reads the counts through the process-wide report hooks of the parser state and the library,
// so it runs no parse beside it: it is not parallel.
func TestStorageCountsCorpus(t *testing.T) {
	paths, err := filepath.Glob("../../../testdata/grammars/*/*.sxir")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no grammars: %v", err)
	}
	type corpusCase struct {
		name, src string
		inputs    []string
		want      []string // the lines of the closure backend
	}
	var cases []corpusCase
	var c valueimpl.StorageCounts
	state.SetStorageReport(&c)
	defer state.SetStorageReport(nil)
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		k := corpusCase{name: filepath.Base(filepath.Dir(path)), src: string(src), inputs: grammarCorpus(t, path)}
		prog := mustCompile(t, k.src)
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			for i, in := range k.inputs {
				c = valueimpl.StorageCounts{SideRecords: -1}
				_, err := prog.ParseWith("", in, ParseOptions{Backend: b})
				if c.SideRecords < 0 {
					t.Fatalf("%s %v input %d: the parse reported no counts", k.name, b, i)
				}
				if c.ValuesConverted != 0 {
					t.Errorf("%s %v input %d (%d bytes): %d structs converted from values to pairs", k.name, b, i, len(in), c.ValuesConverted)
				}
				line := storageLine(i, c, err == nil)
				if b == Closure {
					k.want = append(k.want, line)
				} else if line != k.want[i] {
					t.Errorf("%s input %d (%d bytes): %v %q, closure %q", k.name, i, len(in), b, line, k.want[i])
				}
			}
		}
		cases = append(cases, k)
	}
	state.SetStorageReport(nil)

	// A parser with budget controls evaluates as the engine does and counts the same. The ordinary
	// form has no Compute to keep equal and can evaluate more, building more nodes (the cue grammar's
	// operators do), so only its conversions and outcomes are pinned.
	codegentest.EachMode(t, func(t *testing.T) {
		ordinary := codegentest.FixtureForm(t) == "1"
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoModAt("fixture", codegentest.LibCopy())), 0o644); err != nil {
			t.Fatal(err)
		}
		for j, k := range cases {
			g, err := parseTest(k.src)
			if err != nil {
				t.Fatal(err)
			}
			pkg := fmt.Sprintf("p%d", j)
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: pkg, Start: "main"})
			if err != nil {
				t.Fatalf("%s: %v", k.name, err)
			}
			var in []string
			for _, s := range k.inputs {
				in = append(in, fmt.Sprintf("%q", s))
			}
			consumer := strings.NewReplacer("PKG", pkg, "INPUTS", "[]string{"+strings.Join(in, ",")+"}").Replace(storageGoConsumer)
			if err := os.MkdirAll(filepath.Join(dir, pkg), 0o755); err != nil {
				t.Fatal(err)
			}
			for name, src := range map[string]string{"parser.go": string(code), "storage_test.go": consumer} {
				if err := os.WriteFile(filepath.Join(dir, pkg, name), []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		outs := make([]string, len(cases))
		errs := make([]error, len(cases))
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for j := range cases {
			wg.Go(func() {
				sem <- struct{}{}
				defer func() { <-sem }()
				cmd := childexec.Command("go", "test", "-count=1", "-run", "TestStorage", "-v", "./"+fmt.Sprintf("p%d", j))
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				outs[j], errs[j] = string(out), err
			})
		}
		wg.Wait()
		for j, k := range cases {
			if errs[j] != nil {
				t.Fatalf("%s: %v\n%s", k.name, errs[j], codegentest.Clip(outs[j], 0))
			}
			var got []string
			for _, l := range strings.Split(outs[j], "\n") {
				if strings.HasPrefix(l, "STORAGE ") {
					got = append(got, l)
				}
			}
			if len(got) != len(k.inputs) {
				t.Fatalf("%s: %d reports for %d inputs\n%s", k.name, len(got), len(k.inputs), codegentest.Clip(outs[j], 0))
			}
			for i := range got {
				if ordinary {
					g, w := strings.Fields(got[i]), strings.Fields(k.want[i])
					if g[5] != "0" || g[7] != w[7] {
						t.Errorf("%s input %d (%d bytes): generated Go (ordinary) %q, closure %q", k.name, i, len(k.inputs[i]), got[i], k.want[i])
					}
				} else if got[i] != k.want[i] {
					t.Errorf("%s input %d (%d bytes): generated Go %q, closure %q", k.name, i, len(k.inputs[i]), got[i], k.want[i])
				}
			}
		}
	})
}
