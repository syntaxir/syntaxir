package engine

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/bytecode"
)

// documentModuleSrc is a grammar whose repetition a Document resumes, so that its module of
// Documents runs the operations of a resumed run and its module of the ordinary parses does not.
const documentModuleSrc = "rule main = item* !.\nrule item = [a-z]+ \",\""

// resumesRuns reports whether a body of m runs RESUMEON, the operation that a resumed run starts
// with.
func resumesRuns(m *bytecode.Module) bool {
	for _, f := range m.Flows {
		for _, in := range f.Code {
			if in.Op == bytecode.FlowResumeOn {
				return true
			}
		}
	}
	return false
}

// moduleCalls is a Source that records which of its modules the parses take.
type moduleCalls struct {
	state.Source
	ordinary, document int
}

func (s *moduleCalls) Module() (*bytecode.Module, error) {
	s.ordinary++
	return s.Source.Module()
}

func (s *moduleCalls) DocumentModule() (*bytecode.Module, error) {
	s.document++
	return s.Source.DocumentModule()
}

// TestDocumentParsesRunTheDocumentModule checks that a Document parse and a traced parse of a
// program compiled from a grammar run the module of Documents on both VMs, which resumes runs and
// is marked as lowered for Documents (bytecode.Module.Document), and never take the module of the
// ordinary parses, which neither resumes runs nor records the examined input.
func TestDocumentParsesRunTheDocumentModule(t *testing.T) {
	t.Parallel()
	for _, b := range vmBackends {
		for _, c := range []struct {
			name  string
			parse func(p *Program) error
		}{
			{"Document", func(p *Program) error {
				_, err := p.NewDocumentWith("main", "ab,cd,", ParseOptions{Backend: b})
				return err
			}},
			{"traced parse", func(p *Program) error {
				_, err := p.ParseWith("main", "ab,cd,", ParseOptions{Backend: b, Trace: func(TraceEvent) {}})
				return err
			}},
		} {
			p := mustCompile(t, documentModuleSrc)
			calls := &moduleCalls{Source: p.src}
			p.src = calls
			if err := c.parse(p); err != nil {
				t.Fatalf("%v %s: %v", b, c.name, err)
			}
			if calls.ordinary != 0 || calls.document == 0 {
				t.Errorf("%v %s: took the module of the ordinary parses %d times and that of Documents %d times, want 0 and some",
					b, c.name, calls.ordinary, calls.document)
			}
			if m := p.DocumentModule(); !m.Document || !resumesRuns(m) {
				t.Errorf("%v %s: the module of Documents is marked %v and resumes runs: %v, want both", b, c.name, m.Document, resumesRuns(m))
			}
		}
	}
}

// TestCompiledDocumentModeNeedsDocumentModule checks that a document-mode file whose module, or
// insertion module, is not lowered for Documents (bytecode.Module.Document) does not load, while a
// file of another mode loads with a module lowered for Documents, as the compiler writes one
// without ordinary-modules.
func TestCompiledDocumentModeNeedsDocumentModule(t *testing.T) {
	t.Parallel()
	p := mustCompile(t, documentModuleSrc)
	if p.Module().Document || !p.DocumentModule().Document {
		t.Fatalf("the modules are marked %v and %v, want false and true", p.Module().Document, p.DocumentModule().Document)
	}
	withMissing := mustCompile(t, `rule main = "a" ";" #missing`)
	ins, err := withMissing.insertionProgram()
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []struct {
		name    string
		m, part *bytecode.Module
	}{
		{"the module of the ordinary parses", p.Module(), nil},
		{"the insertion module of the ordinary parses", withMissing.DocumentModule(), ins.Module()},
		{"both modules of the ordinary parses", withMissing.Module(), ins.Module()},
	} {
		if _, _, err := LoadProgram(encodeCompiled("main", CompiledDocument, bad.m, bad.part, nil)); err == nil || !strings.Contains(err.Error(), "not lowered for Documents") {
			t.Errorf("a document-mode file with %s: loaded (%v)", bad.name, err)
		}
	}
	for _, good := range []struct {
		name    string
		mode    CompiledMode
		m, part *bytecode.Module
	}{
		{"a document-mode file with the modules of Documents", CompiledDocument, withMissing.DocumentModule(), ins.DocumentModule()},
		{"a parse-mode file with the module of Documents", CompiledParse, p.DocumentModule(), nil},
		{"a parse-mode file with the module of the ordinary parses", CompiledParse, p.Module(), nil},
		{"a recognize-mode file with the module of Documents", CompiledRecognize, p.DocumentModule(), nil},
	} {
		if _, _, err := LoadProgram(encodeCompiled("main", good.mode, good.m, good.part, nil)); err != nil {
			t.Errorf("%s: %v", good.name, err)
		}
	}
}
