package engine

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// skipLeaders is a grammar whose strict passes have rule flags of their own: the left call of a in
// the skip of the recovery of s makes s a leader only in the recovery analysis.
const skipLeaders = "rule a = s \"x\" / a \"w\" / \"a\"\n@start\nrule s = \"(\" #recover(skip=s \"z\") / a"

// TestCompiledStrictPart checks the strict part of a compiled grammar: a file holds the strict module
// exactly when the strict passes have rule flags of their own, a loaded program runs it in its strict
// passes and saves it again, and a loader refuses a strict module that does not belong to the
// module.
func TestCompiledStrictPart(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, skipLeaders)
	sp, err := prog.strictProgram()
	if err != nil {
		t.Fatal(err)
	}
	if sp == prog {
		t.Fatal("the strict passes of the grammar have the flags of the grammar")
	}
	for _, mode := range []CompiledMode{CompiledParse, CompiledRecognize, CompiledDocument} {
		data, err := prog.Marshal("s", mode)
		if err != nil {
			t.Fatal(err)
		}
		loaded, _, err := LoadProgram(data)
		if err != nil {
			t.Fatalf("%s mode: %v", mode, err)
		}
		lsp, err := loaded.strictProgram()
		if err != nil {
			t.Fatal(err)
		}
		want, err := sp.modeModule(mode)
		if err != nil {
			t.Fatal(err)
		}
		if lsp == loaded || !bytes.Equal(encodeCompiled("s", mode, lsp.Module(), nil, nil), encodeCompiled("s", mode, want, nil, nil)) {
			t.Errorf("%s mode: the loaded strict program is not the strict module", mode)
		}
		if again, err := loaded.Marshal("s", mode); err != nil || !bytes.Equal(again, data) {
			t.Errorf("%s mode: saved again, the data differs (%v)", mode, err)
		}
	}
	// A grammar whose strict passes have its rule flags has no strict part, with #recover or without.
	for _, src := range []string{`rule main = ("a" ";") #recover(skip=[^;]* ";")`, `rule main = "a"`} {
		p := mustCompile(t, src)
		data, err := p.Marshal("main", CompiledParse)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(data, encodeCompiled("main", CompiledParse, p.Module(), nil, nil)) {
			t.Errorf("%q: the file has a strict part", src)
		}
		loaded, _, err := LoadProgram(data)
		if err != nil {
			t.Fatal(err)
		}
		if lsp, err := loaded.strictProgram(); err != nil || lsp != loaded {
			t.Errorf("%q: the loaded strict program is not the program (%v)", src, err)
		}
	}
	other := mustCompile(t, strings.Replace(skipLeaders, "@start\nrule s", "@start\nrule t = s\nrule s", 1))
	osp, err := other.strictProgram()
	if err != nil {
		t.Fatal(err)
	}
	plain := mustCompile(t, "@start\nrule s = \"a\"")
	for _, bad := range []struct {
		name, want string
		m, part    *bytecode.Module
	}{
		{"a strict module of a grammar without a recovery", "without a #recover", plain.Module(), sp.Module()},
		{"a strict module with other start rules", "does not match", prog.Module(), osp.Module()},
	} {
		if _, _, err := LoadProgram(encodeCompiled("s", CompiledParse, bad.m, nil, bad.part)); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%s: loaded (%v)", bad.name, err)
		}
	}
}

// TestModuleRecoveryMarks checks the marks of recovery of a compiled module: the rules that reach a
// fallible #recover are marked recovers, those that do not are pass-independent in a parse without
// insertion, and in one with insertion when they do not reach #missing either,
// a loaded program reads the marks of its start rule, and a loader refuses marks that differ from
// the code (bytecode.Validate) or between the modules of the file.
func TestModuleRecoveryMarks(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `@start(default)
rule main = item* $$
@start
rule word = [a-z]+
@start
rule sure = (word?) #recover(skip=".")
rule item = (word ";") #recover(skip=[^;]* ";") / gap
rule gap = "," #missing`)
	m := prog.Module()
	marks := map[string][3]bool{}
	for i := range m.Rules {
		r := &m.Rules[i]
		if !r.ValueFreeTwin {
			marks[m.Strings[r.Name]] = [3]bool{r.Recovers, r.PassIndependent(true), r.PassIndependent(false)}
		}
	}
	for name, want := range map[string][3]bool{"main": {true, false, false}, "item": {true, false, false}, "word": {false, true, true}, "sure": {false, true, true}, "gap": {false, false, true}} {
		if marks[name] != want {
			t.Errorf("%s: recovers, pass-independent inserting and not %v, want %v", name, marks[name], want)
		}
	}
	data, err := prog.Marshal("", CompiledParse)
	if err != nil {
		t.Fatal(err)
	}
	loaded, _, err := LoadProgram(data)
	if err != nil {
		t.Fatal(err)
	}
	for start, want := range map[string]bool{"main": true, "": true, "word": false, "sure": false} {
		if _, got, _ := loaded.sharedProgram.RecoveryFacts(start); got != want {
			t.Errorf("loaded start %q: recovers %v, want %v", start, got, want)
		}
		if _, got, _ := prog.sharedProgram.RecoveryFacts(start); got != want {
			t.Errorf("start %q: recovers %v, want %v", start, got, want)
		}
	}
	// A forged mark is refused: one cleared on the rule that holds the recovery, on a rule that calls
	// it, or set on a rule that reaches no test for a strict pass, in the module or in its insertion
	// module.
	ins, err := prog.insertionProgram()
	if err != nil {
		t.Fatal(err)
	}
	forge := func(mod *bytecode.Module, name string) *bytecode.Module {
		bad := *mod
		bad.Rules = append([]bytecode.RuleInfo(nil), mod.Rules...)
		for i := range bad.Rules {
			if bad.Strings[bad.Rules[i].Name] == name {
				bad.Rules[i].Recovers = !bad.Rules[i].Recovers
			}
		}
		return &bad
	}
	for _, name := range []string{"main", "item", "word"} {
		if _, _, err := LoadProgram(encodeCompiled("", CompiledParse, forge(m, name), ins.Module(), nil)); err == nil || !strings.Contains(err.Error(), "recovers") {
			t.Errorf("%s forged in the module: loaded (%v)", name, err)
		}
		if _, _, err := LoadProgram(encodeCompiled("", CompiledParse, m, forge(ins.Module(), name), nil)); err == nil {
			t.Errorf("%s forged in the insertion module: loaded", name)
		}
	}
	// The modules of a file agree on the marks of their rules (sameRecoveryMarks), which the
	// loader checks besides each module's marks against its code: the strict module on Missing and
	// Recovers, the insertion module on Missing only.
	mark := func(mod *bytecode.Module, name string, set func(*bytecode.RuleInfo)) *bytecode.Module {
		bad := *mod
		bad.Rules = append([]bytecode.RuleInfo(nil), mod.Rules...)
		for i := range bad.Rules {
			if bad.Strings[bad.Rules[i].Name] == name {
				set(&bad.Rules[i])
			}
		}
		return &bad
	}
	flipMissing := func(r *bytecode.RuleInfo) { r.Missing = !r.Missing }
	flipRecovers := func(r *bytecode.RuleInfo) { r.Recovers = !r.Recovers }
	for _, recovers := range []bool{false, true} {
		if !sameRecoveryMarks(m, ins.Module(), recovers) {
			t.Errorf("recovers %v: the module and its insertion module disagree on the marks", recovers)
		}
		if sameRecoveryMarks(m, mark(ins.Module(), "gap", flipMissing), recovers) {
			t.Errorf("recovers %v: a forged missing mark agrees with the module", recovers)
		}
		if got := sameRecoveryMarks(m, mark(ins.Module(), "item", flipRecovers), recovers); got == recovers {
			t.Errorf("recovers %v: a forged recovers mark agrees %v", recovers, got)
		}
	}
}

// TestRecoveryMarksByInsertionMode checks a recovery that is sure only with token insertion, whose
// expression is a #missing literal: the module, lowered without insertion, marks its rule recovers
// and tests for a strict pass there, while the insertion module does neither. The file loads, a
// loaded program reads each mode's fact from the marks of its modules, and a parse that inserts has
// no recovery enabled where one that does not insert has.
func TestRecoveryMarksByInsertionMode(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = item* $$
rule item = "x" semi
rule semi = (";" #missing) #recover(skip=[^;x]+)`)
	ins, err := prog.insertionProgram()
	if err != nil {
		t.Fatal(err)
	}
	strictTest := func(mod *bytecode.Module, name string) (marked, tests bool) {
		for i := range mod.Rules {
			r := &mod.Rules[i]
			if mod.Strings[r.Name] != name || r.ValueFreeTwin {
				continue
			}
			for _, f := range []*bytecode.Flow{mod.Flows[i], mod.Streams[i]} {
				tests = tests || f != nil && slices.ContainsFunc(f.Code, func(in bytecode.FlowInstr) bool { return in.Op == bytecode.FlowStrict })
			}
			return r.Recovers, tests
		}
		t.Fatalf("no rule %s", name)
		return false, false
	}
	for _, c := range []struct {
		mod  *bytecode.Module
		want bool
	}{{prog.Module(), true}, {ins.Module(), false}} {
		for _, name := range []string{"semi", "item", "main"} {
			if marked, tests := strictTest(c.mod, name); marked != c.want || tests != (c.want && name == "semi") {
				t.Errorf("inserting %v, rule %s: marked %v, tests for a strict pass %v", !c.want, name, marked, tests)
			}
		}
	}
	data, err := prog.Marshal("main", CompiledParse)
	if err != nil {
		t.Fatal(err)
	}
	loaded, _, err := LoadProgram(data)
	if err != nil {
		t.Fatal(err)
	}
	// The program and the loaded program read the fact of each mode, the latter from the marks of
	// each of its modules, and a parse that inserts has no recovery enabled where one that does not
	// insert has.
	for name, p := range map[string]*Program{"compiled": prog, "loaded": loaded} {
		if _, recovers, recoversIns := p.sharedProgram.RecoveryFacts("main"); !recovers || recoversIns {
			t.Errorf("%s: recovers %v without insertion and %v with it, want true and false", name, recovers, recoversIns)
		}
		for _, n := range []int{0, 8} {
			if got := state.RecoveryEnabled(ParseOptions{MissingTokens: n}, &p.sharedProgram, "main"); got != (n == 0) {
				t.Errorf("%s: missing-token limit %d: recovery enabled %v", name, n, got)
			}
		}
	}
	// The insertion module's mark agrees with its own code, not with the module's: setting it as
	// the module has it is refused.
	bad := *ins.Module()
	bad.Rules = append([]bytecode.RuleInfo(nil), bad.Rules...)
	for i := range bad.Rules {
		bad.Rules[i].Recovers = true
	}
	if _, _, err := LoadProgram(encodeCompiled("main", CompiledParse, prog.Module(), &bad, nil)); err == nil || !strings.Contains(err.Error(), "reaches no test") {
		t.Errorf("insertion module marked as the module: loaded (%v)", err)
	}
}

// skipSecondCall is the grammar of spec/proofs/strict-first.md#cost whose rule r only the skip of e
// calls a second time: a strict pass that took its memo decisions from the grammar without its skips
// would not memoize r and would count units quadratic in the length of q^m z^m.
const skipSecondCall = `@start
rule main = (p / "q")* e $$
rule p = q r "!"
rule q = "q" q / ""
rule r = z "?"
rule z = zz*
rule zz = "z" @error("zed")
rule e = "." #recover(skip=r "y")`

// TestStrictPassMemoOfSkipCalls checks that the memo decisions of a strict pass are those of the
// grammar with recovery, the calls of skips included: on skipSecondCall the strict program, compiled
// and loaded, memoizes r, and the units of a strict-only parse on q^m z^m grow linearly in m on
// every backend, as they do not without the call of the skip. A loader refuses a strict module that
// memoizes less than the module.
func TestStrictPassMemoOfSkipCalls(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, skipSecondCall)
	data, err := prog.Marshal("main", CompiledParse)
	if err != nil {
		t.Fatal(err)
	}
	loaded, _, err := LoadProgram(data)
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]*Program{"compiled": prog, "loaded": loaded} {
		sp, err := p.strictProgram()
		if err != nil {
			t.Fatal(err)
		}
		m := sp.Module()
		for i := range m.Rules {
			if r := &m.Rules[i]; m.Strings[r.Name] == "r" && !r.ValueFreeTwin && (!r.Memo || r.Transient) {
				t.Errorf("%s: the strict program does not memoize r", name)
			}
		}
		for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
			if name == "loaded" && b == Closure {
				continue
			}
			units := func(n int) uint64 {
				var u uint64
				in := strings.Repeat("q", n) + strings.Repeat("z", n)
				if _, err := p.ParseWith("main", in, ParseOptions{Backend: b, NoRecovery: true, ComputeReport: &u}); err == nil {
					t.Fatalf("%s %v: the strict pass accepts %q", name, b, in)
				}
				return u
			}
			if small, large := units(64), units(256); large > 6*small {
				t.Errorf("%s %v: the strict pass counts %d units on m=64 and %d on m=256", name, b, small, large)
			}
		}
	}
	// The check catches the quadratic strict pass: without the call of the skip, r is called at one
	// place and not memoized.
	once := mustCompile(t, strings.Replace(skipSecondCall, `#recover(skip=r "y")`, `#recover(skip="y")`, 1))
	units := func(n int) uint64 {
		var u uint64
		once.ParseWith("main", strings.Repeat("q", n)+strings.Repeat("z", n), ParseOptions{Backend: Bytecode, NoRecovery: true, ComputeReport: &u})
		return u
	}
	if small, large := units(64), units(256); large <= 6*small {
		t.Errorf("without the call of the skip, the strict pass counts %d units on m=64 and %d on m=256", small, large)
	}
	// A strict module that does not memoize what the module grows as a leader is refused. Rule b,
	// which is no leader, shows that the grammar memoizes: with every rule a leader, the same file
	// is the one that the grammar compiled with memoization off gives, which loads.
	lead := mustCompile(t, strings.Replace(skipLeaders, `/ "a"`, `/ b`, 1)+"\nrule b = \"a\"")
	sp, err := lead.strictProgram()
	if err != nil {
		t.Fatal(err)
	}
	bad := *sp.Module()
	bad.Rules = append([]bytecode.RuleInfo(nil), bad.Rules...)
	for i := range bad.Rules {
		if r := &bad.Rules[i]; bad.Strings[r.Name] == "s" && !r.Leader {
			r.Memo = false
		}
	}
	if _, _, err := LoadProgram(encodeCompiled("s", CompiledParse, lead.Module(), nil, &bad)); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Errorf("a strict module that does not memoize s: loaded (%v)", err)
	}
}

// TestSureRecoveryHasNoStrictTest checks that a #recover whose expression the facts prove always
// succeeds is lowered without a test for a strict pass, so that its rule, which the facts do not
// mark recovers, has code that agrees with the mark and loads, and that a mark set on it is refused.
func TestSureRecoveryHasNoStrictTest(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = empty #recover(skip=main)
rule empty = ""`)
	m := prog.Module()
	for i := range m.Rules {
		r := &m.Rules[i]
		if r.Recovers {
			t.Errorf("rule %s is marked recovers", m.Strings[r.Name])
		}
		for _, f := range []*bytecode.Flow{m.Flows[i], m.Streams[i]} {
			if f != nil && slices.ContainsFunc(f.Code, func(in bytecode.FlowInstr) bool { return in.Op == bytecode.FlowStrict }) {
				t.Errorf("rule %s tests for a strict pass", m.Strings[r.Name])
			}
		}
	}
	data, err := prog.Marshal("main", CompiledParse)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadProgram(data); err != nil {
		t.Fatal(err)
	}
	bad := *m
	bad.Rules = append([]bytecode.RuleInfo(nil), m.Rules...)
	for i := range bad.Rules {
		bad.Rules[i].Recovers = true
	}
	if _, _, err := LoadProgram(encodeCompiled("main", CompiledParse, &bad, nil, nil)); err == nil || !strings.Contains(err.Error(), "reaches no test") {
		t.Errorf("forged marks: loaded (%v)", err)
	}
}

// TestInertRecoveryChargesNoUnit checks that an inert #recover, in a strict pass, counts the units
// of its expression and no unit of its own (spec/bytecode/README.md#recovery-passes): a parse that
// succeeds in its strict pass, and a strict-only parse that fails, count on every backend what the
// grammar without the #recover counts.
func TestInertRecoveryChargesNoUnit(t *testing.T) {
	t.Parallel()
	with := mustCompile(t, `rule main = item* $$
rule item = ("a" ";") #recover(skip=[^;]* ";")`)
	without := mustCompile(t, `rule main = item* $$
rule item = "a" ";"`)
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		for _, c := range []struct {
			input  string
			strict bool
		}{{"a;a;a;", false}, {"a;a;a;", true}, {"a;b;a;", true}} {
			units := func(p *Program) uint64 {
				var u uint64
				_, err := p.ParseWith("main", c.input, ParseOptions{Backend: b, NoRecovery: c.strict, ComputeReport: &u})
				if (err == nil) != (c.input == "a;a;a;") {
					t.Fatalf("%v %q: %v", b, c.input, err)
				}
				return u
			}
			if got, want := units(with), units(without); got != want {
				t.Errorf("%v %q strict-only %v: %d units with the #recover, %d without", b, c.input, c.strict, got, want)
			}
		}
	}
}

// TestStrictModuleMemoization checks the memoization that the loader requires of a strict module,
// on a grammar whose skip closes the only left-recursion cycle: a is a leader of the module and a
// rule that the strict module does not grow, so the strict module memoizes it exactly when the
// grammar memoizes at all. Both compilations load; a strict module that leaves it unmemoized with
// memoization on is refused by the check of the strict module, and one that memoizes it with
// memoization off by the module validator.
func TestStrictModuleMemoization(t *testing.T) {
	t.Parallel()
	const src = "rule main = a\nrule a = \"x\" #recover(skip=a) / \"y\""
	for _, off := range []bool{false, true} {
		prog := mustCompile(t, src, checkpkg.Options{DisableMemo: off})
		sp, err := prog.strictProgram()
		if err != nil {
			t.Fatal(err)
		}
		if sp == prog {
			t.Fatalf("memoization off %v: no strict program", off)
		}
		m, err := prog.modeModule(CompiledParse)
		if err != nil {
			t.Fatal(err)
		}
		strict, err := sp.modeModule(CompiledParse)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := LoadProgram(encodeCompiled("main", CompiledParse, m, nil, strict)); err != nil {
			t.Errorf("memoization off %v: %v", off, err)
		}
		bad := *strict
		bad.Rules = append([]bytecode.RuleInfo(nil), strict.Rules...)
		flipped := false
		for i := range bad.Rules {
			if r := &bad.Rules[i]; bad.Strings[r.Name] == "a" {
				if r.Leader || r.Memo == off {
					t.Fatalf("memoization off %v: the strict a is leader %v, memoized %v", off, r.Leader, r.Memo)
				}
				r.Memo, flipped = off, true
			}
		}
		if !flipped {
			t.Fatal("no rule a in the strict module")
		}
		// With memoization off the module validator already refuses the memoized a, a plain rule.
		_, _, err = LoadProgram(encodeCompiled("main", CompiledParse, m, nil, &bad))
		if err == nil || !off && !strings.Contains(err.Error(), "strict module does not match") {
			t.Errorf("memoization off %v: the strict a memoized %v loaded (%v)", off, off, err)
		}
	}
}
