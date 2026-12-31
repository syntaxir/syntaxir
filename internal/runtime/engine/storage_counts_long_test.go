//go:build sxir_long

package engine

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/middleend/flowplan"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime/value/impl"
)

// storageGoConsumer prints, for each input, the storage counts of the generated Node parse
// (valueimpl.StorageCounts) and whether it succeeded.
const storageGoConsumer = `package storage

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

// compareStorage compares the line got of a generated parser with the line want of the engine for the same
// input. The lines agree if they are equal or, if fewer, if got has fewer side records and is equal otherwise.
// It reports whether they agree and whether got has fewer side records.
func compareStorage(got, want string, fewer bool) (agree, less bool) {
	if got == want {
		return true, false
	}
	const side = 2 // the field of the side records
	g, w := strings.Fields(got), strings.Fields(want)
	if len(g) != len(w) || len(g) <= side {
		return false, false
	}
	a, errA := strconv.Atoi(g[side])
	b, errB := strconv.Atoi(w[side])
	if errA != nil || errB != nil {
		return false, false
	}
	g[side] = w[side]
	return fewer && a < b && slices.Equal(g, w), a < b
}

// storageRuleEnd matches the first line of a function that ends a rule in a generated parser (rule-ends).
var storageRuleEnd = regexp.MustCompile(`(?m)^func \w+\(p \*rt\.Parser, r \*rt\.Rule, .*\{$`)

// TestStorageCountsCorpus parses the samples of the testdata grammars, and prefixes of them, on the
// engine's backends and with the generated Go parsers. Every parse keeps every struct it builds as
// values in its literal's layout, so none converts one to pairs (design record 091, stage 4), and
// every engine backend counts the same side records, box cells, field growths and conversions for each
// input (record 091, Memory Accounting).
//
// The generated parsers with budget controls count the same as the engine without rule-ends. With it, as by
// default, those of a grammar with an Operators Rule count at most as many side records, fewer on some input of
// the corpus, and the rest the same: the function of a line of the rule does not build the value of an operator
// that the action of the line does not read, and that value takes a side record where the operator has captures.
// Those of any other grammar count the same. The negative control is a parser whose rule ends take a side record
// more.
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

	// A parser with budget controls evaluates as the engine does and counts the same but for the side
	// records that rule-ends leaves out. The ordinary form has no Compute to keep equal and can evaluate
	// more, building more nodes (the cue grammar's operators do), so only its conversions and outcomes are
	// pinned.
	codegentest.EachMode(t, func(t *testing.T) {
		ordinary := codegentest.FixtureForm(t) == "1"
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(codegentest.GoModAt("fixture", codegentest.LibCopy())), 0o644); err != nil {
			t.Fatal(err)
		}
		type storageParser struct {
			corpusCase
			dir, form string
			fewer     bool // whether it may take fewer side records than the engine
			extra     bool // whether it is the negative control
		}
		var parsers []storageParser
		generate := func(k corpusCase, noOpt ...string) []byte {
			g, err := parseTest(k.src)
			if err != nil {
				t.Fatal(err)
			}
			code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "storage", Start: "main", NoOpt: noOpt})
			if err != nil {
				t.Fatalf("%s: %v", k.name, err)
			}
			return code
		}
		add := func(p storageParser, code []byte) {
			p.dir = fmt.Sprintf("p%d", len(parsers))
			var in []string
			for _, s := range p.inputs {
				in = append(in, fmt.Sprintf("%q", s))
			}
			consumer := strings.Replace(storageGoConsumer, "INPUTS", "[]string{"+strings.Join(in, ",")+"}", 1)
			if err := os.MkdirAll(filepath.Join(dir, p.dir), 0o755); err != nil {
				t.Fatal(err)
			}
			for name, src := range map[string]string{"parser.go": string(code), "storage_test.go": consumer} {
				if err := os.WriteFile(filepath.Join(dir, p.dir, name), []byte(src), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			parsers = append(parsers, p)
		}
		for _, k := range cases {
			code := generate(k)
			if ordinary {
				add(storageParser{corpusCase: k, form: "generated Go (ordinary)"}, code)
				continue
			}
			without := generate(k, flowplan.PassRuleEnds)
			add(storageParser{corpusCase: k, form: "generated Go without rule-ends"}, without)
			if bytes.Equal(code, without) {
				continue
			}
			// Only the lines of an Operators Rule leave a side record out.
			add(storageParser{corpusCase: k, form: "generated Go", fewer: strings.Contains(k.src, "#operators {")}, code)
			if k.name == "json" {
				if !storageRuleEnd.Match(code) {
					t.Fatal("json: no function ends a rule")
				}
				add(storageParser{corpusCase: k, form: "generated Go with a side record more", fewer: true, extra: true},
					storageRuleEnd.ReplaceAll(code, []byte("$0\n\tp.NewSide()")))
			}
		}
		outs := make([]string, len(parsers))
		errs := make([]error, len(parsers))
		sem := make(chan struct{}, 4)
		var wg sync.WaitGroup
		for j := range parsers {
			wg.Go(func() {
				sem <- struct{}{}
				defer func() { <-sem }()
				cmd := childexec.Command("go", "test", "-count=1", "-run", "TestStorage", "-v", "./"+parsers[j].dir)
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				outs[j], errs[j] = string(out), err
			})
		}
		wg.Wait()
		lessInputs, controls := 0, 0
		for j, p := range parsers {
			if errs[j] != nil {
				t.Fatalf("%s, %s: %v\n%s", p.name, p.form, errs[j], codegentest.Clip(outs[j], 0))
			}
			var got []string
			for _, l := range strings.Split(outs[j], "\n") {
				if strings.HasPrefix(l, "STORAGE ") {
					got = append(got, l)
				}
			}
			if len(got) != len(p.inputs) {
				t.Fatalf("%s, %s: %d reports for %d inputs\n%s", p.name, p.form, len(got), len(p.inputs), codegentest.Clip(outs[j], 0))
			}
			disagree := 0
			for i := range got {
				var agree, less bool
				if ordinary {
					g, w := strings.Fields(got[i]), strings.Fields(p.want[i])
					agree = g[5] == "0" && g[7] == w[7]
				} else {
					agree, less = compareStorage(got[i], p.want[i], p.fewer)
				}
				if less && !p.extra {
					lessInputs++
				}
				if !agree {
					disagree++
					if !p.extra {
						t.Errorf("%s input %d (%d bytes): %s %q, closure %q", p.name, i, len(p.inputs[i]), p.form, got[i], p.want[i])
					}
				}
			}
			if p.extra {
				controls++
				if disagree == 0 {
					t.Errorf("%s: %s agrees with the closure engine on every input", p.name, p.form)
				}
			}
		}
		if ordinary {
			return
		}
		if lessInputs == 0 {
			t.Error("no generated parser takes fewer side records than the engine: compare the default settings for equal counts")
		}
		if controls == 0 {
			t.Error("no negative control ran")
		}
		t.Logf("%d inputs take fewer side records with rule-ends", lessInputs)
	})
}
