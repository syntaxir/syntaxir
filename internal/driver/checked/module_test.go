package checked

import (
	"errors"
	"testing"

	"syntaxir.dev/sxir/internal/backend/vmlower"
	"syntaxir.dev/sxir/internal/frontend/check"
	"syntaxir.dev/sxir/internal/pass"
	"syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/testing/compiletest"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// TestModuleBuiltOncePerSource checks that a source compiles its bytecode module once, on the
// first call of Module, and that BuiltModule observes it without building it.
func TestModuleBuiltOncePerSource(t *testing.T) {
	t.Parallel()
	s := Of(compiletest.Program(t, `rule main = "a"`, check.Options{}), pass.Settings{})
	if m := s.BuiltModule(); m != nil {
		t.Fatalf("BuiltModule() = %p before Module, want nil", m)
	}
	m, err := s.Module()
	if err != nil || m == nil {
		t.Fatalf("Module() = %v, %v", m, err)
	}
	if again, _ := s.Module(); again != m {
		t.Errorf("second Module() = %p, want the first module %p", again, m)
	}
	if got := s.BuiltModule(); got != m {
		t.Errorf("BuiltModule() = %p, want %p", got, m)
	}
}

// TestModuleErrorSharedByPrograms checks that an internal error of the bytecode compilation is
// reported by every program that runs the source, not only by the one whose call compiled it: a
// later program must not get a nil module. The error is recorded directly, since no grammar makes
// the compilation fail.
func TestModuleErrorSharedByPrograms(t *testing.T) {
	t.Parallel()
	s := Of(compiletest.Program(t, `rule main = "a"`, check.Options{}), pass.Settings{})
	want := errors.New("internal error: injected")
	s.moduleOnce.Do(func() { s.moduleErr = want })
	for name, p := range map[string]*engine.Program{"first": engine.New(s), "sharing": engine.New(s)} {
		func() {
			defer func() {
				if got := recover(); got != want {
					t.Errorf("%s: Module() panicked with %v, want %v", name, got, want)
				}
			}()
			m := p.Module()
			t.Errorf("%s: Module() returned %v without panicking", name, m)
		}()
	}
}

// TestOrdinaryModules checks the two modules of a source: the module of the ordinary parses runs no
// operation of a resumed run where ordinary-modules is on, the module of Documents runs them, and
// with the setting off the module of Documents is the module of the ordinary parses, which holds
// them. Only a module that holds them is marked as lowered for Documents. Each is built once, and
// parse mode saves the first, document mode the second.
func TestOrdinaryModules(t *testing.T) {
	t.Parallel()
	const src = `rule main = item* !.
rule item = [a-z]+ ","`
	resumes := func(m *bytecode.Module) bool {
		for _, f := range m.Flows {
			for _, in := range f.Code {
				if in.Op == bytecode.FlowResumeOn {
					return true
				}
			}
		}
		return false
	}
	off, err := pass.Settings{}.Without(vmlower.OrdinaryModules)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name     string
		settings pass.Settings
		ordinary bool
	}{{"on", pass.Settings{}, true}, {"off", off, false}} {
		s := Of(compiletest.Program(t, src, check.Options{}), c.settings)
		m, err := s.Module()
		if err != nil {
			t.Fatal(err)
		}
		d, err := s.DocumentModule()
		if err != nil {
			t.Fatal(err)
		}
		if again, _ := s.DocumentModule(); again != d {
			t.Errorf("%s: second DocumentModule() = %p, want the first module %p", c.name, again, d)
		}
		if got := resumes(m); got == c.ordinary {
			t.Errorf("%s: the module of the ordinary parses resumes runs: %v", c.name, got)
		}
		if !resumes(d) {
			t.Errorf("%s: the module of Documents resumes no run", c.name)
		}
		if m.Document == c.ordinary || !d.Document {
			t.Errorf("%s: the modules are marked as lowered for Documents: %v and %v, want %v and true", c.name, m.Document, d.Document, !c.ordinary)
		}
		if same := d == m; same == c.ordinary {
			t.Errorf("%s: the module of Documents is the module of the ordinary parses: %v, want %v", c.name, same, !c.ordinary)
		}
		prog := engine.New(s)
		for mode, want := range map[engine.CompiledMode]*bytecode.Module{engine.CompiledParse: m, engine.CompiledDocument: d} {
			data, err := prog.Marshal("", mode)
			if err != nil {
				t.Fatal(err)
			}
			loaded, _, err := engine.LoadProgram(data)
			if err != nil {
				t.Fatalf("%s %s: %v", c.name, mode, err)
			}
			if got := resumes(loaded.Module()); got != resumes(want) {
				t.Errorf("%s: the %s-mode file resumes runs: %v, want %v", c.name, mode, got, resumes(want))
			}
		}
	}
}
