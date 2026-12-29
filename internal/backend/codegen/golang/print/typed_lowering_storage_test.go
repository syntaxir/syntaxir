package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/typedlower"
	"syntaxir.dev/sxir/internal/ir/code"
	"syntaxir.dev/sxir/internal/ir/code/exec/conform"
	"syntaxir.dev/sxir/internal/ir/code/exec/prim"
	"syntaxir.dev/sxir/internal/ir/code/tval"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// typedStorageCases returns the grammars that TestTypedLoweringStorage generates: typedLoweringCases, and CSV, as a
// parser of streams too, and JSON with inputs of as many elements as make the chunks grow.
func typedStorageCases(t *testing.T) []codegentest.Case {
	t.Helper()
	cases := append([]codegentest.Case{}, typedLoweringCases...)
	var rows, wide, object, array strings.Builder
	for i := range 700 {
		fmt.Fprintf(&rows, "a%d,\"b,%d\",,d\n", i, i)
		fmt.Fprintf(&wide, "%d,", i)
		fmt.Fprintf(&object, `%q:[%d,{"n":null}],`, fmt.Sprint("k", i), i)
		fmt.Fprintf(&array, `[%d,[]],`, i)
	}
	for _, c := range []struct {
		name   string
		inputs []string
	}{
		{"csv", []string{"", "a,b\n\nc\r\n", "a,\"b", "a\"b", rows.String(), wide.String() + "\n" + wide.String(), rows.String() + "\"x"}},
		{"json", []string{"", "{}", "[]", `{"a":[1,2,{"b":[]}],"c":"d"}`, "[1,]", "{" + object.String() + `"z":1}`, "[" + array.String() + "0]", "[" + array.String()}},
	} {
		src, err := os.ReadFile(filepath.Join("../../../../../testdata/grammars", c.name, c.name+".sxir"))
		if err != nil {
			t.Fatal(err)
		}
		cases = append(cases, codegentest.Case{Name: c.name, Src: string(src), Inputs: c.inputs})
	}
	return cases
}

// TestTypedLoweringStorage compiles and runs parsers with typed-lowering on and off with each form in which a parser
// stores its typed values: the memory profile, each setting of the storage off, and the embedded library. The
// values, the errors and the compute units are equal. The form of the streams compares the streamed elements too,
// which every parser converts from nodes.
func TestTypedLoweringStorage(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testTypedLoweringStorage)
}

func testTypedLoweringStorage(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	cases := typedStorageCases(t)
	for _, form := range []struct {
		name string
		opts common.GenOptions
		// long is set for a form that only the long tier runs.
		long bool
	}{
		{"memory", common.GenOptions{Optimize: "memory", Lib: common.LibImport}, false},
		{"memory, embedded", common.GenOptions{Optimize: "memory", Lib: common.LibEmbed}, true},
		{"embedded", common.GenOptions{Lib: common.LibEmbed}, true},
		{"fixed chunks", common.GenOptions{NoOpt: []string{golang.TypedChunkGrowth}, Lib: common.LibImport}, false},
		{"no list chunks", common.GenOptions{NoOpt: []string{golang.TypedListSlabs}, Lib: common.LibImport}, true},
		{"no object chunks", common.GenOptions{NoOpt: []string{golang.TypedObjectSlabs}, Lib: common.LibImport}, true},
		{"no bootstrap", common.GenOptions{NoOpt: []string{golang.TypedOutputBootstrap}, Lib: common.LibImport}, true},
		{"stream", common.GenOptions{Stream: true, Lib: common.LibImport}, false},
	} {
		t.Run(form.name, func(t *testing.T) {
			if form.long && !codegentest.Long() {
				t.Skip("long tier only: another form of the storage runs")
			}
			t.Parallel()
			dir := t.TempDir()
			write := func(name string, text []byte) {
				t.Helper()
				path := filepath.Join(dir, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, text, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("go.mod", []byte(codegentest.GoMod("typedstorage")))
			lists := 0
			for i, c := range cases {
				if form.opts.Stream && !strings.Contains(c.Src, "#stream") {
					continue // a stream parser needs a #stream repetition
				}
				g, err := parseTest(c.Src)
				if err != nil {
					t.Fatal(err)
				}
				for pkg, on := range map[string]int{"off": 0, "on": 1} {
					opts := form.opts
					opts.Package, opts.Types, opts.NoLimitControls = pkg, true, !codegentest.FixtureBudgetControls(t)
					opts.Module = fmt.Sprintf("typedstorage/c%d/%s", i, pkg)
					opts.Opt = map[string]int{typedlower.TypedLowering: on}
					files, err := codegentest.GenerateRaw(t, g, opts)
					if err != nil {
						t.Fatal(err)
					}
					for _, f := range files {
						write(fmt.Sprintf("c%d/%s/%s", i, pkg, f.Path), f.Content)
					}
					text := string(codegentest.MergeGenerated(files))
					stacks := strings.Contains(text, "type tstacks struct")
					if stacks {
						lists++
					}
					// Only a parser with limit controls counts memory.
					if counted := stacks && !opts.NoLimitControls; on == 0 && stacks || counted != strings.Contains(text, "Stack.MemoryBytes()") {
						t.Errorf("%s, %s: the parser has scratch stacks: %v, and its memory count is to hold them: %v", c.Name, pkg, stacks, counted)
					}
				}
				inputs := make([][]byte, len(c.Inputs)) // as bytes, since an input need not be valid UTF-8
				for k, in := range c.Inputs {
					inputs[k] = []byte(in)
				}
				r := strings.NewReplacer("OFF", fmt.Sprintf("typedstorage/c%d/off", i), "ON", fmt.Sprintf("typedstorage/c%d/on", i),
					"INPUTS", fmt.Sprintf("%#v", inputs), "/*UNITS*/", map[bool]string{true: ", sxirruntime.WithComputeReport(u)"}[codegentest.FixtureBudgetControls(t)])
				write(fmt.Sprintf("c%d/cmp_test.go", i), []byte(r.Replace(typedStorageTest)))
				if form.opts.Stream {
					write(fmt.Sprintf("c%d/stream_test.go", i), []byte(r.Replace(typedStorageStreamTest)))
				}
			}
			if lists == 0 {
				t.Error("no parser gathers a list on a scratch stack")
			}
			cmd := childexec.Command("go", "test", "./...")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", codegentest.GoFlagsEnv)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out[:min(len(out), 8000)])
			}
		})
	}
}

const typedStorageTest = `package c

import (
	"encoding/json"
	"fmt"
	"testing"

	off "OFF"
	on "ON"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

func show(v any, err error, units uint64) string {
	b, jerr := json.Marshal(v)
	return fmt.Sprint(string(b), " ", err, " ", units, " ", jerr)
}

func options(b bool, u *uint64) []sxirruntime.ParseOption {
	unit := off.CodePoints
	if b {
		unit = off.Bytes
	}
	return []sxirruntime.ParseOption{off.WithUnit(unit)/*UNITS*/}
}

func clip(s string) string { return s[:min(len(s), 300)] }

func TestEqual(t *testing.T) {
	for _, in := range INPUTS {
		for _, b := range []bool{false, true} {
			var u1, u2 uint64
			v1, e1 := off.ParseValue(string(in), options(b, &u1)...)
			v2, e2 := on.ParseValue(string(in), options(b, &u2)...)
			if x, y := show(v1, e1, u1), show(v2, e2, u2); x != y {
				t.Errorf("%q:\noff %s\non  %s", clip(string(in)), clip(x), clip(y))
			}
		}
	}
}
`

const typedStorageStreamTest = `package c

import (
	"bytes"
	"testing"

	off "OFF"
	on "ON"
)

func TestStreamEqual(t *testing.T) {
	elements := 0
	for _, in := range INPUTS {
		for _, b := range []bool{false, true} {
			var u1, u2 uint64
			var v1 []off.StreamValue
			var v2 []on.StreamValue
			e1 := off.ParseStreamValue(bytes.NewReader(in), func(v off.StreamValue) error { v1 = append(v1, v); return nil }, options(b, &u1)...)
			e2 := on.ParseStreamValue(bytes.NewReader(in), func(v on.StreamValue) error { v2 = append(v2, v); return nil }, options(b, &u2)...)
			if x, y := show(v1, e1, u1), show(v2, e2, u2); x != y {
				t.Errorf("%q:\noff %s\non  %s", clip(string(in)), clip(x), clip(y))
			}
			elements += len(v2)
		}
	}
	if elements == 0 {
		t.Error("no element was streamed")
	}
}
`

// TestStackOpsHaveConformanceCases checks that the conformance cases cover every operation of the scratch stacks that
// the library takes part in. The others only name the storage, read a capture or count units in printed code.
func TestStackOpsHaveConformanceCases(t *testing.T) {
	printed := []string{tval.OpScratch, tval.OpPart, tval.OpMade}
	var ops []string
	for _, ctx := range []string{"", prim.TCtx} {
		m := code.NewModule("stacks")
		m.AddComponent("host", "The values of the runtime.")
		m.AddHandle(prim.TValue, "host", "A value.")
		m.AddOp(&code.Op{Name: prim.OpEval, Component: "host", Kind: code.OpPrimitive, Contract: "Evaluates an action."})
		tval.Declare(m, prim.TValue, ctx)
		for _, o := range m.Ops {
			if o.Component == tval.Stacks && !slices.Contains(printed, o.Name) {
				ops = append(ops, o.Name)
			}
		}
	}
	slices.Sort(ops)
	if want := slices.Sorted(slices.Values(conform.StackOps)); !slices.Equal(ops, want) {
		t.Errorf("the dialect has the operations %v on the scratch stacks, the cases cover %v", ops, want)
	}
}
