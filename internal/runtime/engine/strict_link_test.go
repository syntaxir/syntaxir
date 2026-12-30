package engine

import (
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
)

// strictLinkGrammar has a rule, a, that is left-recursive only through the skip of its #recover, so
// that it gets a value-free twin for its call in a lookahead in the strict program, where the skip
// makes no left call, and none in the recovery program, where a is a leader. The twin of c, a
// pass-independent rule called in a lookahead after a, therefore has another ID in each program.
const strictLinkGrammar = `
rule main = &a &c (a / c) $$
rule a = "x" #recover(skip=a "y")
rule c = "c" "d"
`

// TestLinkStrictTwinIDs checks that a rule of the recovery program is linked to the rule of the
// same name and Novalue in the strict program (state.Rule.StrictID), not to the rule of its own ID,
// and that a rule that is not pass-independent is linked to none, on every backend and for a
// program loaded with its strict module.
func TestLinkStrictTwinIDs(t *testing.T) {
	t.Parallel()
	compiled := mustCompile(t, strictLinkGrammar)
	data, err := compiled.Marshal("main", CompiledParse)
	if err != nil {
		t.Fatal(err)
	}
	loaded, _, err := LoadProgram(data)
	if err != nil {
		t.Fatal(err)
	}
	for name, prog := range map[string]*Program{"compiled": compiled, "loaded": loaded} {
		strict, err := prog.strictProgram()
		if err != nil {
			t.Fatal(err)
		}
		if strict == prog {
			t.Fatalf("%s: the strict program is the program itself: the grammar no longer has a cycle through a skip", name)
		}
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			if name == "loaded" && b == Closure {
				continue
			}
			for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
				if name == "loaded" && f == state.CallPreserving {
					continue // a file of parse mode has no module lowered for Documents
				}
				if err := prog.linkStrict(strict, b, f, nil); err != nil {
					t.Fatal(err)
				}
				rules, err := prog.ruleSet(b, f, nil)
				if err != nil {
					t.Fatal(err)
				}
				strictRules, err := strict.ruleSet(b, f, nil)
				if err != nil {
					t.Fatal(err)
				}
				moved := false
				for _, r := range rules {
					if r == nil {
						continue
					}
					if !r.PassIndependent(false) {
						if r.StrictID != -1 {
							t.Errorf("%s %v family %d: rule %s (novalue %v) is linked to %d, want none", name, b, f, r.Name, r.Novalue, r.StrictID)
						}
						continue
					}
					if r.StrictID < 0 || r.StrictID >= len(strictRules) {
						t.Errorf("%s %v family %d: rule %s (novalue %v) is linked to %d", name, b, f, r.Name, r.Novalue, r.StrictID)
						continue
					}
					s := strictRules[r.StrictID]
					if s.Name != r.Name || s.Novalue != r.Novalue {
						t.Errorf("%s %v family %d: rule %s (novalue %v) is linked to %s (novalue %v)", name, b, f, r.Name, r.Novalue, s.Name, s.Novalue)
					}
					moved = moved || r.StrictID != r.ID
				}
				if !moved {
					t.Errorf("%s %v family %d: every rule has its own ID in the strict program; the test needs a twin that moves", name, b, f)
				}
			}
		}
	}
}

// strictLinkMissingGrammar is strictLinkGrammar whose main also calls a rule, m, that reaches
// #missing and no #recover: pass-independent in a recovery pass that does not insert, and not in
// one that does.
const strictLinkMissingGrammar = `
rule main = &a &c (a / c) m $$
rule a = "x" #recover(skip=a "y")
rule c = "c" "d"
rule m = "m" ";" #missing
`

// TestLinkStrictInsertionMode checks that the links of a recovery pass follow its insertion mode
// (program.Rule.PassIndependent): the rule m, which reaches #missing, is linked to its strict
// counterpart in the program of a pass that does not insert and to none in the insertion program,
// on every backend, and so in their recognizers, against the strict recognizer, and in the metered
// programs that closure parses under a limit run. Links made without regard to the mode are caught.
func TestLinkStrictInsertionMode(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, strictLinkMissingGrammar)
	strict, err := prog.strictProgram()
	if err != nil {
		t.Fatal(err)
	}
	ins, err := prog.insertionProgram()
	if err != nil {
		t.Fatal(err)
	}
	recognizer := func(p *Program) *Program {
		t.Helper()
		rec, err := p.Recognizer()
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	type recoveryProgram struct {
		name      string
		p, strict *Program
		inserts   bool
		closure   bool // only the closure backend runs it
	}
	programs := []recoveryProgram{
		{"plain", prog, strict, false, false},
		{"insertion", ins, strict, true, false},
		{"recognizer", recognizer(prog), recognizer(strict), false, false},
		{"insertion recognizer", recognizer(ins), recognizer(strict), true, false},
	}
	if state.BudgetControlsEnabled {
		for _, c := range programs[:len(programs):len(programs)] {
			programs = append(programs, recoveryProgram{"metered " + c.name, c.p.meteredProgram(), c.strict, c.inserts, true})
		}
	}
	// linkedM reports whether the rule m of rules is linked to a rule m of strictRules.
	linkedM := func(rules, strictRules []*state.Rule) bool {
		for _, r := range rules {
			if r != nil && r.Name == "m" {
				return r.StrictID >= 0 && strictRules[r.StrictID].Name == "m"
			}
		}
		t.Fatal("no rule m")
		return false
	}
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
			for _, c := range programs {
				if c.closure && b != Closure {
					continue
				}
				if err := c.p.linkStrict(c.strict, b, f, nil); err != nil {
					t.Fatal(err)
				}
				strictRules, err := c.strict.ruleSet(b, f, nil)
				if err != nil {
					t.Fatal(err)
				}
				rules, err := c.p.ruleSet(b, f, nil)
				if err != nil {
					t.Fatal(err)
				}
				if got := linkedM(rules, strictRules); got == c.inserts {
					t.Errorf("%s, %v family %d: m linked %v", c.name, b, f, got)
				}
				// The mutant links in the other mode.
				state.LinkStrict(rules, strictRules, !c.inserts)
				if linkedM(rules, strictRules) != c.inserts {
					t.Errorf("%s, %v family %d: links in the other mode are not caught", c.name, b, f)
				}
				state.LinkStrict(rules, strictRules, c.inserts)
			}
		}
	}
}

// TestStrictMemoFirstCalls checks that a recovery pass of a parse that defers memoization reuses the
// entries of the strict memo on the first calls of a rule at a position (state.Parser.DeferredAnswer):
// the strict pass stores w where it calls it twice, in the first alternative of an item and again in
// the second, and the recovery pass reuses both calls there, the first, which it would otherwise
// defer, included. The rule w calls a rule, so that it is not transient and its calls are memoized,
// and repeats nothing, so that it is adoptable without insertion, and both calls use its value, so that neither evaluates its value-free twin (spec/parsing.md).
func TestStrictMemoFirstCalls(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, "rule main = item* $$\nrule item = (w \",\" / w \";\") #recover(skip=[^;]* \";\")\nrule w = l l\nrule l = [a-z]")
	const input = "ab;cd;1;ef;"
	strict, err := prog.strictProgram()
	if err != nil {
		t.Fatal(err)
	}
	pass := func(active *Program, isStrict bool, strictMemo *state.MemoTable) *state.Parser {
		t.Helper()
		p := state.NewParser(&active.sharedProgram, input, 0, true)
		p.DeferMemo = true
		p.Strict = isStrict
		if strictMemo != nil {
			p.ReadStrict(strictMemo, state.StrictUsesOf(0))
		}
		active.Run(p, Closure, "main")
		return p
	}
	first := pass(strict, true, nil)
	if first.Memo.Len() == 0 {
		t.Fatal("the strict pass memoized nothing, so the recovery pass has no entry to reuse")
	}
	if err := prog.linkStrict(strict, Closure, state.FamilyOf(first), nil); err != nil {
		t.Fatal(err)
	}
	alone := pass(prog, false, nil).Stats.Reused
	shared := pass(prog, false, first.Memo).Stats.Reused
	// The strict pass calls w twice in each of the two items before the error and twice at the error,
	// where the engine evaluates both alternatives and the first evaluation of w stores its failure. The
	// recovery pass takes the six results. Without the strict memo it finds two of them, the second calls
	// of the second item and at the error, in its own memo, as the first item made it memoize w on the
	// first call.
	if shared != alone+4 {
		t.Errorf("the recovery pass reused %d results with the strict memo and %d without; want 4 more, both calls of w in the first valid item and the first calls in the second and at the error", shared, alone)
	}
}
