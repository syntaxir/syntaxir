package engine

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	checkpkg "syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
	"syntaxir.dev/sxir/pkg/runtime"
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
	// A mark cleared on the rule that holds the recovery or on a rule that calls it is refused, in the
	// module and in its insertion module, and so is one set on a rule that an unmarked rule calls. One
	// set on a rule that reaches no test for a strict pass and that only marked rules call loads,
	// since a rule may be marked for a recovery that the lowering writes no code for.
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
				bad.Rules[i].Adoptable, bad.Rules[i].AnswersDeferred = false, false // a rule that recovers is not adoptable
			}
		}
		return &bad
	}
	for name, loads := range map[string]bool{"main": false, "item": false, "word": false, "sure": true} {
		for what, data := range map[string][]byte{
			"module":           encodeCompiled("", CompiledParse, forge(m, name), ins.Module(), nil),
			"insertion module": encodeCompiled("", CompiledParse, m, forge(ins.Module(), name), nil),
		} {
			if _, _, err := LoadProgram(data); (err == nil) != loads || err != nil && !strings.Contains(err.Error(), "not marked recovers") {
				t.Errorf("%s forged in the %s: %v, want it to load: %v", name, what, err, loads)
			}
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

// TestRecoveryMarksByInsertionMode checks a recovery that is sure only without token insertion: its
// expression calls u, which only insertion puts on a left-recursion cycle, on which the expression
// can read a failing seed. The module, lowered without insertion, neither marks main recovers nor
// tests for a strict pass there, while the insertion module does both. The file loads, a loaded
// program reads each mode's fact from the marks of its modules, and only a parse that inserts has
// recovery enabled.
func TestRecoveryMarksByInsertionMode(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = u #recover(skip="!") $$
rule u = "(" #missing u "k" / ""`)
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
		mod     *bytecode.Module
		inserts bool
	}{{prog.Module(), false}, {ins.Module(), true}} {
		for name, want := range map[string]bool{"main": c.inserts, "u": false} {
			if marked, tests := strictTest(c.mod, name); marked != want || tests != want {
				t.Errorf("inserting %v, rule %s: marked %v, tests for a strict pass %v, want %v", c.inserts, name, marked, tests, want)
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
	for name, p := range map[string]*Program{"compiled": prog, "loaded": loaded} {
		if _, recovers, recoversIns := p.sharedProgram.RecoveryFacts("main"); recovers || !recoversIns {
			t.Errorf("%s: recovers %v without insertion and %v with it, want false and true", name, recovers, recoversIns)
		}
		for _, n := range []int{0, 8} {
			if got := state.RecoveryEnabled(ParseOptions{MissingTokens: n}, &p.sharedProgram, "main"); got != (n > 0) {
				t.Errorf("%s: missing-token limit %d: recovery enabled %v", name, n, got)
			}
		}
	}
	// The insertion module's marks agree with its own code, not with the module's: clearing them
	// as the module has them is refused.
	bad := *ins.Module()
	bad.Rules = append([]bytecode.RuleInfo(nil), bad.Rules...)
	for i := range bad.Rules {
		bad.Rules[i].Recovers = false
	}
	if _, _, err := LoadProgram(encodeCompiled("main", CompiledParse, prog.Module(), &bad, nil)); err == nil || !strings.Contains(err.Error(), "not marked recovers") {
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
				var u runtime.ComputeReport
				in := strings.Repeat("q", n) + strings.Repeat("z", n)
				if _, err := p.ParseWith("main", in, ParseOptions{Backend: b, NoRecovery: true, ComputeReport: &u}); err == nil {
					t.Fatalf("%s %v: the strict pass accepts %q", name, b, in)
				}
				return u.Units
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
		var u runtime.ComputeReport
		once.ParseWith("main", strings.Repeat("q", n)+strings.Repeat("z", n), ParseOptions{Backend: Bytecode, NoRecovery: true, ComputeReport: &u})
		return u.Units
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
// mark recovers, has code that agrees with the mark and loads, and that marks set on it load too and
// change no result: the parse then runs a recovery pass, in which nothing recovers.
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
		bad.Rules[i].Recovers, bad.Rules[i].Adoptable, bad.Rules[i].AnswersDeferred = true, false, false
	}
	marked, _, err := LoadProgram(encodeCompiled("main", CompiledParse, &bad, nil, nil))
	if err != nil {
		t.Fatalf("marks set on rules that never recover: %v", err)
	}
	for _, input := range []string{"", "x"} {
		_, want := prog.ParseWith("main", input, ParseOptions{Backend: Bytecode})
		if _, err := marked.ParseWith("main", input, ParseOptions{Backend: Bytecode}); fmt.Sprint(err) != fmt.Sprint(want) {
			t.Errorf("%q: %v with the marks set, %v without", input, err, want)
		}
	}
}

// TestLoadRecoveryWithoutCode checks that a compiled grammar loads when a rule is marked recovers for
// a #recover that the lowering writes no code for: one that only the skip of a #recover that never
// fails calls, and one in an alternative after one that cannot fail. The loaded program parses as the
// compiled one.
func TestLoadRecoveryWithoutCode(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"rule main = empty #recover(skip=item) $$\nrule empty = \"\"\nrule item = \"x\" #recover(skip=\"y\")",
		"rule main = (\"\" / \"x\" #recover(skip=\"y\")) $$",
		"rule main = (\"\" / \"x\" #recover(skip=\"y\")) \";\" #missing $$",
	} {
		prog := mustCompile(t, src)
		if _, recovers, _ := prog.sharedProgram.RecoveryFacts("main"); !recovers {
			t.Errorf("%q: main is not marked recovers", src)
		}
		for _, mode := range []CompiledMode{CompiledParse, CompiledRecognize, CompiledDocument} {
			data, err := prog.Marshal("main", mode)
			if err != nil {
				t.Fatal(err)
			}
			loaded, _, err := LoadProgram(data)
			if err != nil {
				t.Errorf("%q, %s mode: %v", src, mode, err)
				continue
			}
			if mode != CompiledParse {
				continue
			}
			for _, input := range []string{"", ";", "x", "y"} {
				for _, n := range []int{0, 8} {
					_, want := prog.ParseWith("main", input, ParseOptions{Backend: Bytecode, MissingTokens: n})
					if _, err := loaded.ParseWith("main", input, ParseOptions{Backend: Bytecode, MissingTokens: n}); fmt.Sprint(err) != fmt.Sprint(want) {
						t.Errorf("%q, input %q, missing-token limit %d: loaded %v, compiled %v", src, input, n, err, want)
					}
				}
			}
		}
	}
}

// TestLoadTestdataGrammars checks that the compiled files of the grammars of testdata/grammars load
// in every mode.
func TestLoadTestdataGrammars(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob("../../../testdata/grammars/*/*.sxir")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no grammars: %v", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(filepath.Dir(path)), func(t *testing.T) {
			t.Parallel()
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			prog := mustCompile(t, string(src))
			for _, mode := range []CompiledMode{CompiledParse, CompiledRecognize, CompiledDocument} {
				data, err := prog.Marshal("", mode)
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := LoadProgram(data); err != nil {
					t.Errorf("%s mode: %v", mode, err)
				}
			}
		})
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
				var u runtime.ComputeReport
				_, err := p.ParseWith("main", c.input, ParseOptions{Backend: b, NoRecovery: c.strict, ComputeReport: &u})
				if (err == nil) != (c.input == "a;a;a;") {
					t.Fatalf("%v %q: %v", b, c.input, err)
				}
				return u.Units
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
		// The strict a marked transient, which ordinary parses would not memoize, is refused.
		transient := *strict
		transient.Rules = append([]bytecode.RuleInfo(nil), strict.Rules...)
		for i := range transient.Rules {
			if r := &transient.Rules[i]; transient.Strings[r.Name] == "a" {
				if r.Transient {
					t.Fatalf("memoization off %v: the strict a is transient", off)
				}
				r.Transient = true
			}
		}
		if _, _, err := LoadProgram(encodeCompiled("main", CompiledParse, m, nil, &transient)); err == nil || !strings.Contains(err.Error(), "strict module does not match") {
			t.Errorf("memoization off %v: a transient strict a loaded (%v)", off, err)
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

// TestModuleAnswersDeferredMarks checks that a loader refuses an AnswersDeferred mark on a rule that is
// not adoptable, and one on a rule with a value in a module with a left-recursion cycle, where the
// value-free twin of the same rule keeps the mark.
func TestModuleAnswersDeferredMarks(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		what, grammar, rule string
		adoptable           bool // the rule has the Adoptable mark
	}{
		{"not adoptable", `rule main = item* $$
rule item = (k "." / k ";") #recover(skip=[^;]* ";")
rule k = l [0-9]
rule l = [a-z]`, "l", false},
		{"a value with a cycle", `rule main = item* $$
rule item = (&(k ".") k "." / k ";") #recover(skip=[^;]* ";")
rule k = l [0-9]
rule l = [a-z]
rule e = e "+" k / k`, "k", true},
	} {
		m := mustCompile(t, c.grammar).Module()
		if _, _, err := LoadProgram(encodeCompiled("main", CompiledParse, m, nil, nil)); err != nil {
			t.Fatalf("%s: the compiled module: %v", c.what, err)
		}
		bad := *m
		bad.Rules = slices.Clone(m.Rules)
		found := false
		for i := range bad.Rules {
			r := &bad.Rules[i]
			if bad.Strings[r.Name] != c.rule || r.ValueFreeTwin {
				continue
			}
			found = true
			if r.Adoptable != c.adoptable || r.AnswersDeferred {
				t.Fatalf("%s: rule %s is marked adoptable %v and answers-deferred %v", c.what, c.rule, r.Adoptable, r.AnswersDeferred)
			}
			r.AnswersDeferred = true
		}
		if !found {
			t.Fatalf("%s: no rule %s with a value", c.what, c.rule)
		}
		if _, _, err := LoadProgram(encodeCompiled("main", CompiledParse, &bad, nil, nil)); err == nil || !strings.Contains(err.Error(), "answers-deferred") {
			t.Errorf("%s: loaded with the mark on %s (%v)", c.what, c.rule, err)
		}
	}
}

// TestModuleAdoptableMarks checks the Adoptable marks of a module and of its insertion module, that
// a compiled grammar keeps them, and that a loader refuses a mark on a rule that is not memoized,
// that recovers or that reaches a call of a memoized rule.
func TestModuleAdoptableMarks(t *testing.T) {
	t.Parallel()
	prog := mustCompile(t, `rule main = item* gap? $$
rule item = (kw "1" / kw "2" / name "3" / name "4" / outer "5" / outer "6") #recover(skip=[^;]* ";")
rule kw = "if" !idc
rule idc = [a-z]
rule name = w "_"?
rule w = [a-z]+
rule outer = "(" kw ")"
rule gap = "," #missing`)
	ins, err := prog.insertionProgram()
	if err != nil {
		t.Fatal(err)
	}
	marked := func(m *bytecode.Module) []string {
		var names []string
		for _, r := range m.Rules {
			if name := m.Strings[r.Name]; r.Adoptable && !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		return names
	}
	m := prog.Module()
	if got, want := marked(m), []string{"kw"}; !slices.Equal(got, want) {
		t.Errorf("adoptable rules %v, want %v", got, want)
	}
	if got, want := marked(ins.Module()), []string{"kw", "name"}; !slices.Equal(got, want) {
		t.Errorf("adoptable rules with insertion %v, want %v", got, want)
	}
	data, err := prog.Marshal("main", CompiledParse)
	if err != nil {
		t.Fatal(err)
	}
	loaded, _, err := LoadProgram(data)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := marked(loaded.Module()), marked(m); !slices.Equal(got, want) {
		t.Errorf("adoptable rules of the loaded module %v, want %v", got, want)
	}
	for _, name := range []string{"idc", "item", "outer"} {
		bad := *m
		bad.Rules = slices.Clone(m.Rules)
		for i := range bad.Rules {
			if bad.Strings[bad.Rules[i].Name] == name {
				bad.Rules[i].Adoptable = true
			}
		}
		if _, _, err := LoadProgram(encodeCompiled("main", CompiledParse, &bad, ins.Module(), nil)); err == nil || !strings.Contains(err.Error(), "adoptable") {
			t.Errorf("%s marked adoptable: loaded (%v)", name, err)
		}
	}
}

// TestAdoptableMarksAgree checks that the rules of the closure engine, of a bytecode VM on the
// program and of one on the loaded compiled grammar carry the same Adoptable and AnswersDeferred facts, by name
// and value-free twin, in the program and in its insertion program. The module of a program is lowered
// without its strict program, so the grammars include one with a left-recursion cycle, whose rule
// name repeats and is quiet in the pass with insertion but not in the strict program, and one whose
// cycle closes through a skip.
func TestAdoptableMarksAgree(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		src        string
		plain, ins []string // the adoptable rules that are not twins
	}{
		"no cycle": {`rule main = (kw "1" / kw "2" / name "3" / name "4" / gap) #recover(skip=[^;]* ";")
rule kw = "if" !idc
rule idc = [a-z]
rule name = w "_"?
rule w = [a-z]+
rule gap = "," #missing`, []string{"kw"}, []string{"kw", "name"}},
		"cycle": {`rule main = (kw "1" / kw "2" / name "3" / name "4" / sum "5" / gap) #recover(skip=[^;]* ";")
rule kw = "if" !idc
rule idc = [a-z]
rule name = w "_"?
rule w = [a-z]+
rule sum = sum "+" idc / idc
rule gap = "," #missing`, []string{"kw"}, []string{"kw"}},
		"cycle through a skip": {`rule main = (kw "1" / kw "2" / name "3" / name "4" / s "5" / gap) #recover(skip=[^;]* ";")
rule kw = "if" !idc
rule idc = [a-z]
rule name = w "_"?
rule w = [a-z]+
rule s = "(" #recover(skip=s "z")
rule gap = "," #missing`, []string{"kw"}, []string{"kw"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			prog := mustCompile(t, tc.src)
			data, err := prog.Marshal("main", CompiledParse)
			if err != nil {
				t.Fatal(err)
			}
			loaded, _, err := LoadProgram(data)
			if err != nil {
				t.Fatal(err)
			}
			type rule struct {
				name    string
				novalue bool
			}
			facts := func(p *Program, b Backend, inserts bool) (map[rule][2]bool, []string) {
				if inserts {
					ins, err := p.insertionProgram()
					if err != nil {
						t.Fatal(err)
					}
					p = ins
				}
				rules, err := p.ruleSet(b, 0, nil)
				if err != nil {
					t.Fatal(err)
				}
				got, names := map[rule][2]bool{}, []string(nil)
				for _, r := range rules {
					if r == nil {
						continue
					}
					got[rule{r.Name, r.Novalue}] = [2]bool{r.AdoptableIn(inserts), r.AnswersDeferredIn(inserts)}
					if want := r.AdoptableIn(inserts) && (r.Novalue || name == "no cycle"); r.AnswersDeferredIn(inserts) != want {
						t.Errorf("inserting %v: a deferred call of %s (novalue %v) is answered: %v, want %v", inserts, r.Name, r.Novalue, !want, want)
					}
					if r.AdoptableIn(inserts) && !r.Novalue {
						names = append(names, r.Name)
					}
				}
				slices.Sort(names)
				return got, names
			}
			for _, inserts := range []bool{false, true} {
				want, names := facts(prog, Closure, inserts)
				list := tc.plain
				if inserts {
					list = tc.ins
				}
				if !slices.Equal(names, list) {
					t.Errorf("inserting %v: adoptable rules of the closure engine %v, want %v", inserts, names, list)
				}
				for which, p := range map[string]*Program{"compiled": prog, "loaded": loaded} {
					if got, _ := facts(p, BytecodeIterative, inserts); !maps.Equal(got, want) {
						t.Errorf("inserting %v: facts of the %s module %v, want those of the closure engine %v", inserts, which, got, want)
					}
				}
			}
		})
	}
}
