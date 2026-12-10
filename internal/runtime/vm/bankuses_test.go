package vm

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestBankUsesCover checks, for every Flow body of the grammars of testdata/grammars, that the
// banks a decoded body names in its uses and its mask are the same, each named once, and that they
// cover every bank that an instruction of the body reaches: the bank of each argument and
// destination, also of a discarded destination, and every bank in which a destination of the null
// value is zeroed. A run takes its file only from the banks of its uses and, with mechanism G320,
// saves and restores only their tops, so a bank missing from them would let a body write above a
// top that no run gives back.
//
// The compiled grammars have no body whose only slot in a bank is the one of discarded
// destinations, but a loaded module may, so a hand-built body adds one. A bank that only zero
// writes reach cannot occur: a register has a slot in a bank only for a type other than the null
// value that it holds, and it holds a type only where a reached instruction writes or reads it as
// that type (bytecode.FlowTyping.Holds), which reaches the bank too.
func TestBankUsesCover(t *testing.T) {
	t.Run("discarded only", func(t *testing.T) {
		f := &bytecode.Flow{Code: []bytecode.FlowInstr{
			{Op: bytecode.FlowPos, Dst: []int{-1}},
			{Op: bytecode.FlowReturnFail},
		}}
		xf := decodeFlow(&Program{}, f)
		if msg := bankUsesCover(xf, f); msg != "" {
			t.Fatal(msg)
		}
		if xf.mask != 1<<bankWord {
			t.Errorf("mask %b, want only the bank of words", xf.mask)
		}
	})
	paths, err := filepath.Glob("../../../testdata/grammars/*/*.sxir")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no grammars: %v", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			m := compileModule(t, string(src))
			for k, f := range m.Flows {
				if msg := bankUsesCover(decodeFlow(&Program{}, f), f); msg != "" {
					t.Errorf("rule %d's body: %s", k, msg)
				}
			}
		})
	}
}

// bankUsesCover returns what is wrong with the uses and the mask of xf, decoded from f, or "".
func bankUsesCover(xf *xflow, f *bytecode.Flow) string {
	var n [numBanks]int
	var mask uint16
	for _, u := range xf.uses {
		if n[u.bank] != 0 || u.n <= 0 {
			return "a bank named twice or with no slots in uses"
		}
		n[u.bank] = u.n
		mask |= 1 << u.bank
	}
	if mask != xf.mask {
		return "uses and mask name other banks"
	}
	ty, err := f.Types()
	if err != nil {
		return err.Error()
	}
	need := func(b int, s int32) bool { return b < 0 || n[b] > int(s) }
	// The discarded destinations of a bank share one slot, after the slots of the registers.
	var sink [numBanks]int32
	for _, r := range xf.slots {
		for b, s := range r {
			if s >= 0 {
				sink[b]++
			}
		}
	}
	for pc, in := range f.Code {
		if ty.Args[pc] == nil {
			continue // not reached
		}
		for i, d := range in.Dst {
			switch t := ty.Dst[pc][i]; {
			case t == bytecode.FlowTNull:
				if d >= 0 {
					for b, s := range xf.slots[d] {
						if s >= 0 && !need(b, s) {
							return "a bank that a zero write reaches is missing"
						}
					}
				}
			case d < 0:
				if b := bankOf(t); !need(b, sink[b]) {
					return "the bank of a discarded destination is missing"
				}
			default:
				if !need(bankOf(t), xf.slots[d][bankOf(t)]) {
					return "the bank of a destination is missing"
				}
			}
		}
		for i, a := range in.Args {
			if b := bankOf(ty.Args[pc][i]); b >= 0 && !need(b, xf.slots[a][b]) {
				return "the bank of an argument is missing"
			}
		}
	}
	return ""
}
