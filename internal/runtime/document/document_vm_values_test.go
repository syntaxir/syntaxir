package document_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"weak"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/runtime/document"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/runtime/vm"
	"syntaxir.dev/sxir/internal/testing/valuetest"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime/input"
	"syntaxir.dev/sxir/pkg/runtime/value"
	valueimpl "syntaxir.dev/sxir/pkg/runtime/value/impl"
)

func BenchmarkDocumentVMValuesUnchanged(b *testing.B) {
	prog, err := entry.Compile(mustParse(reparseGrammar), entry.Options{})
	if err != nil {
		b.Fatal(err)
	}
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		b.Run(backend.String(), func(b *testing.B) {
			doc, err := prog.NewDocumentWith("main", strings.Repeat("ab\n", 50000), ParseOptions{Backend: backend})
			if err != nil {
				b.Fatal(err)
			}
			if _, err := doc.Parse(); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for b.Loop() {
				if _, err := doc.Parse(); err != nil || doc.Stats().Evaluated != 0 {
					b.Fatalf("cached parse evaluated a rule: %v", err)
				}
			}
		})
	}
}

// A Document keeps the backend state of its last parse, but not the parser that ran it: the
// parser holds the whole parse state (runs, trail, slabs), which the next parse replaces. The
// reference build keeps no backend state, and the parser must not stay reachable there either.
func TestDocumentKeptMachineReleasesParser(t *testing.T) {
	prog := mustCompile(t, `rule main = ls:line* $$ => map($ls, (l) => l)
rule line = [a-z]+ "\n"`)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		t.Run(backend.String(), func(t *testing.T) {
			doc, err := prog.NewDocumentWith("main", strings.Repeat("abc\n", 1000), ParseOptions{Backend: backend})
			if err != nil {
				t.Fatal(err)
			}
			for range 2 { // the second parse attaches the kept machine to a new parser
				var parsed weak.Pointer[state.Parser]
				if _, err := doc.ParseWithCapture(doc.ParseDefaults(), func(p *state.Parser, _ value.Node, err error) error {
					parsed = weak.Make(p)
					return err
				}); err != nil {
					t.Fatal(err)
				}
				switch mc := doc.Machine().(type) {
				case *vm.Machine:
					if mc.Parser() != nil {
						t.Fatal("kept machine refers to the finished parser")
					}
				case nil:
					// The closure backend keeps no state beside the parser; the reference build keeps none
					// for any backend.
					if backend != Closure && document.ReuseDocumentVMValues {
						t.Fatal("document kept no machine")
					}
				default:
					t.Fatalf("document kept %T", doc.Machine())
				}
				for range 5 {
					runtime.GC()
				}
				if parsed.Value() != nil {
					t.Fatal("finished parser is still reachable from the Document")
				}
			}
		})
	}
}

func TestDocumentVMValueStorage(t *testing.T) {
	prog := mustCompile(t, `rule main = line* $$
rule line = [a-z / "é" / "😀"]+ #atomic "\n"`)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			t.Run(fmt.Sprintf("%s/%s", backend, unit), func(t *testing.T) {
				opts := ParseOptions{Backend: backend, Unit: unit}
				doc, err := prog.NewDocumentWith("main", strings.Repeat("abé😀\n", 5000), opts)
				if err != nil {
					t.Fatal(err)
				}
				check := func() value.Node {
					t.Helper()
					n, err := doc.Parse()
					if got, want := resultJSON(n, err), resultJSON(prog.ParseWith("main", doc.Text(), opts)); got != want {
						t.Fatal("reused document differs from fresh parsing")
					}
					if r := documentVMValues(doc); r != nil && r.InUse() != 0 {
						t.Fatal("completed parse retained an active VM stack")
					}
					if r := documentVMValues(doc); r != nil && r.Held() != 0 {
						t.Fatal("VM scratch retained a result or transient value")
					}
					return n
				}
				n := check()
				if nodes.D(nodes.Stored(n)).Len() != 1 || valuetest.At(nodes.D(nodes.Stored(n)).Elem(0)).Type() != valueimpl.TypeList || nodes.D(valuetest.At(nodes.D(nodes.Stored(n)).Elem(0))).Len() != 5000 {
					t.Fatal("expected one list containing all input lines")
				}
				retained := append([]*valueimpl.Node(nil), nodes.D(valuetest.At(nodes.D(nodes.Stored(n)).Elem(0))).MaterializeElems(valueimpl.ShiftHeap)[:3]...)
				before := make([]string, len(retained))
				for i, child := range retained {
					before[i] = resultJSON(value.NodeOf(child, nil), nil)
				}
				var backing *vm.Registers
				if document.ReuseDocumentVMValues && backend != Closure {
					// The registers hold the frames of the running bodies, which the grammar bounds,
					// not the elements of the list.
					if c, bound := documentVMValues(doc).Bytes(), keptRegisterBound(prog.Module()); c == 0 || c > bound {
						t.Fatalf("large parse kept %d bytes of registers, want 1 to %d", c, bound)
					}
					backing = documentVMValues(doc)
				} else if documentVMValues(doc) != nil {
					t.Fatal("closure or reference parse retained VM value storage")
				}
				check()
				if doc.Stats().Evaluated != 0 {
					t.Fatal("unchanged parse did not reuse the whole root")
				}
				at := doc.Input().Count() / 2
				if err := doc.Edit(at, at+1, "x"); err != nil {
					t.Fatal(err)
				}
				check()
				if backing != nil && !documentVMValues(doc).Same(backing) {
					t.Fatal("same-sized reparse replaced the reusable VM stack")
				}
				if err := doc.Edit(doc.Input().Count()-1, doc.Input().Count(), "!"); err != nil {
					t.Fatal(err)
				}
				check() // An ordinary syntax error must still clear every slot.
				check() // Repeated failure can reuse memoized work.
				if err := doc.Edit(doc.Input().Count()-1, doc.Input().Count(), "\n"); err != nil {
					t.Fatal(err)
				}
				check()
				if backing != nil {
					dirty := documentVMValues(doc)
					doc.SetDefaultTrace(func(e TraceEvent) {
						if e.Kind == TraceExit && e.Rule == "line" && !e.Memo && e.Matched {
							panic("stop after writing values")
						}
					})
					if err := doc.Edit(at, at+1, "y"); err != nil {
						t.Fatal(err)
					}
					func() {
						defer func() {
							if recover() != "stop after writing values" {
								t.Fatal("expected dirty-stack interruption")
							}
						}()
						doc.Parse()
					}()
					if documentVMValues(doc) != nil || doc.Stats().Evaluated == 0 {
						t.Fatal("dirty-stack abort did not discard reusable state")
					}
					if dirty.Held() != 0 {
						t.Fatal("dirty-stack interruption retained a value")
					}
					doc.SetDefaultTrace(nil)
					check()
				}
				if err := doc.Edit(0, doc.Input().Count(), "é😀\n"); err != nil {
					t.Fatal(err)
				}
				check() // A small parse after a large one must not expose old values.
				if r := documentVMValues(doc); r != nil && r.Bytes() > keptRegisterBound(prog.Module()) {
					t.Fatal("small document retained the large input's VM stack")
				}
				for i, child := range retained {
					if resultJSON(value.NodeOf(child, nil), nil) != before[i] {
						t.Fatal("stack reuse changed a retained prefix node")
					}
				}
				if backing != nil {
					doc.SetDefaultTrace(func(e TraceEvent) {
						if e.Kind == TraceEnter {
							panic("stop before cached root")
						}
					})
					func() {
						defer func() {
							if recover() != "stop before cached root" {
								t.Fatal("expected trace interruption")
							}
						}()
						doc.Parse()
					}()
					if documentVMValues(doc) != nil {
						t.Fatal("aborted parse retained its VM stack")
					}
					doc.SetDefaultTrace(nil)
					check()
				}
			})
		}
	}
}

func benchmarkDocumentVMValuesShrink(b *testing.B, edit bool) {
	prog, err := entry.Compile(mustParse(reparseGrammar), entry.Options{})
	if err != nil {
		b.Fatal(err)
	}
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, valid := range []bool{true, false} {
			b.Run(fmt.Sprintf("%s/valid=%t", backend, valid), func(b *testing.B) {
				doc, err := prog.NewDocumentWith("main", strings.Repeat("ab\n", 50000), ParseOptions{Backend: backend})
				if err != nil {
					b.Fatal(err)
				}
				if _, err := doc.Parse(); err != nil {
					b.Fatal(err)
				}
				small := "ab\n"
				if !valid {
					small = "!\n"
				}
				if err := doc.Edit(0, doc.Input().Count(), small); err != nil {
					b.Fatal(err)
				}
				if _, err := doc.Parse(); (err == nil) != valid {
					b.Fatalf("small input valid=%t: %v", valid, err)
				}
				b.ReportAllocs()
				i := 0
				for b.Loop() {
					if edit {
						ins := "x"
						if i%2 != 0 {
							ins = "y"
						}
						if !valid {
							ins = "!"
							if i%2 != 0 {
								ins = "?"
							}
						}
						if err := doc.Edit(0, 1, ins); err != nil {
							b.Fatal(err)
						}
						i++
					}
					if _, err := doc.Parse(); (err == nil) != valid {
						b.Fatalf("small input valid=%t: %v", valid, err)
					}
				}
				var n uint64
				if r := documentVMValues(doc); r != nil {
					n = r.Bytes()
				}
				b.ReportMetric(float64(n), "stack-bytes")
			})
		}
	}
}

// keptRegisterBound returns the most bytes of registers that a Document keeps between parses of
// the module m: the first chunk of each bank of registers (vm.KeptRegisterBytes for the largest Flow
// body of m).
func keptRegisterBound(m *bytecode.Module) uint64 {
	n := 0
	add := func(f *bytecode.Flow) {
		if f != nil {
			n = max(n, f.Regs)
		}
	}
	for _, f := range m.Flows {
		add(f)
	}
	for _, f := range m.Streams {
		add(f)
	}
	for i := range m.OperatorsRules {
		p := &m.OperatorsRules[i]
		add(p.SkipFlow)
		for j := range p.Operands {
			add(p.Operands[j].Flow)
		}
		for _, ops := range [][]bytecode.OperatorInfo{p.Prefix, p.InfixPostfix} {
			for j := range ops {
				add(ops[j].Line.Flow)
			}
		}
	}
	return vm.KeptRegisterBytes(n)
}

// documentVMValues returns a view of the first chunks of the VM registers that the Document d keeps
// for its next parse, or nil.
func documentVMValues(d *document.Document) *vm.Registers {
	if mc, ok := d.Machine().(*vm.Machine); ok {
		return mc.Registers()
	}
	return nil
}

func BenchmarkDocumentVMValuesShrink(b *testing.B) {
	benchmarkDocumentVMValuesShrink(b, false)
}

func BenchmarkDocumentVMValuesShrinkEdits(b *testing.B) {
	benchmarkDocumentVMValuesShrink(b, true)
}

func TestDocumentVMValueStorageForEmptyInput(t *testing.T) {
	// Many value-building nullable calls fill many registers despite an empty
	// input. The registers the Document keeps for the next parse hold no value.
	prog := mustCompile(t, "rule main = "+strings.Repeat("item ", 2048)+"$$\nrule item = \"\" #atomic")
	for _, backend := range []Backend{Bytecode, BytecodeIterative} {
		for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
			t.Run(fmt.Sprintf("%s/%s", backend, unit), func(t *testing.T) {
				opts := ParseOptions{Backend: backend, Unit: unit}
				doc, err := prog.NewDocumentWith("main", "", opts)
				if err != nil {
					t.Fatal(err)
				}
				for i := 0; i < 2; i++ {
					n, err := doc.Parse()
					if err != nil || !n.IsValid() || nodes.D(nodes.Stored(n)).Len() != 2048 {
						t.Fatalf("empty sequence: %v, %v", n, err)
					}
					if r := documentVMValues(doc); r != nil && r.Held() != 0 {
						t.Fatal("empty input retained a value in the VM registers")
					}
					if got, want := resultJSON(n, err), resultJSON(prog.ParseWith("main", "", opts)); got != want {
						t.Fatal("discarded stack changed the nullable sequence")
					}
				}
			})
		}
	}
}
