//go:build sxir_s4

package vm

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// TestS4FrameChargesNoKey checks the invariant that lets a frame leave out the charge of a memo key:
// a rule that a parse from scratch memoizes and whose key has variables runs in the generic
// protocol, which charges the key, and the loader refuses to make it a frame. The mutant
// no-charge-key makes it one, and the loader must refuse it.
func TestS4FrameChargesNoKey(t *testing.T) {
	const src = "var s string\nrule main = &item &item &item \"ab!\"\nrule item = a \"b\" { s == \"\" }\nrule a = \"a\""
	load := func() (s *s4prog, msg string) {
		defer func() {
			if r := recover(); r != nil {
				msg = fmt.Sprint(r)
			}
		}()
		m := compileModule(t, src)
		acts, err := LoadActions(m)
		if err != nil {
			t.Fatal(err)
		}
		s, err = s4Load(buildVMProgram(m, acts, state.Inlined, execBody))
		if err != nil {
			t.Fatal(err)
		}
		return s, ""
	}
	s, msg := load()
	if msg != "" {
		t.Fatalf("the loader panics without the mutant: %s", msg)
	}
	item := -1
	for i, r := range s.vm.rules {
		if r.Name == "item" {
			item = i
		}
	}
	if r := s.vm.rules[item]; !r.Memo || r.Transient || len(r.VarSlots) == 0 {
		t.Fatalf("item: memo %v, transient %v, %d variables in its key: the grammar no longer reaches the invariant", r.Memo, r.Transient, len(r.VarSlots))
	}
	if sr := s.rules[item]; sr.kind != kindGeneric || sr.why != "memo key" {
		t.Fatalf("item: kind %s (%s), want generic (memo key)", s4KindName(sr.kind), sr.why)
	}
	S4Mutant = "no-charge-key"
	defer func() { S4Mutant = "" }()
	if _, msg := load(); !strings.Contains(msg, "internal error: vm: s4: rule item runs as a frame, but its memo key has variables") {
		t.Fatalf("the loader with the mutant no-charge-key: %q, want its refusal of item", msg)
	}
}
