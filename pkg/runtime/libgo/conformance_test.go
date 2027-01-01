package libgo_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/golang/libprint"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

func TestMain(m *testing.M) {
	removeGoCache := codegentest.SetGoCache()
	code := m.Run()
	removeGoCache()
	os.Exit(code)
}

// libOverlay writes a go build overlay (go help build, -overlay) that adds the tests of
// testdata/conformance and the conformance bindings that the library's printer prints
// (libgo.GoExpBindings, libgo.GoTypedExpBindings, libgo.GoDocBindings, libgo.GoRuleBindings, libgo.GoTypedRuleBindings, libgo.GoOprBindings, libgo.GoTypedOprBindings,
// libgo.GoMissingBindings, libgo.GoCtxBindings, libgo.GoFrameBindings, libgo.GoTypedFrameBindings, libgo.GoActionStateBindings,
// libgo.GoTypedActionStateBindings, libgo.GoObsBindings) to the
// library package, and returns its path. The tests bind the operations to unexported code of the
// library, so they belong to package runtime; mutate, if it is not nil, changes the source of a file
// of the library from its name.
func libOverlay(t *testing.T, mutate func(name, src string) string) string {
	t.Helper()
	src := filepath.Join(codegentest.ModuleRoot(), "pkg", "runtime", "libgo")
	dir := t.TempDir()
	replace := map[string]string{}
	add := func(name string, data []byte) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		replace[filepath.Join(src, name)] = path
	}
	if mutate != nil {
		entries, err := os.ReadDir(src)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if n := e.Name(); !e.IsDir() && strings.HasSuffix(n, ".go") && !strings.HasSuffix(n, "_test.go") {
				data, err := os.ReadFile(filepath.Join(src, n))
				if err != nil {
					t.Fatal(err)
				}
				if m := mutate(n, string(data)); m != string(data) {
					add(n, []byte(m))
				}
			}
		}
	}
	tests, err := os.ReadDir(filepath.Join("testdata", "conformance"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range tests {
		data, err := os.ReadFile(filepath.Join("testdata", "conformance", e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		add(e.Name(), data)
	}
	for file, print := range map[string]func() (string, error){
		"exp_bind_exec_test.go":      libprint.GoExpBindings,
		"texp_bind_exec_test.go":     libprint.GoTypedExpBindings,
		"doc_bind_exec_test.go":      libprint.GoDocBindings,
		"opr_bind_exec_test.go":      libprint.GoOprBindings,
		"topr_bind_exec_test.go":     libprint.GoTypedOprBindings,
		"ctx_bind_exec_test.go":      libprint.GoCtxBindings,
		"frame_bind_exec_test.go":    libprint.GoFrameBindings,
		"tframe_bind_exec_test.go":   libprint.GoTypedFrameBindings,
		"rule_bind_exec_test.go":     libprint.GoRuleBindings,
		"trule_bind_exec_test.go":    libprint.GoTypedRuleBindings,
		"missing_bind_exec_test.go":  libprint.GoMissingBindings,
		"actions_bind_exec_test.go":  libprint.GoActionStateBindings,
		"tactions_bind_exec_test.go": libprint.GoTypedActionStateBindings,
		libprint.GoObsBindingsFile:   libprint.GoObsBindings,
	} {
		src, err := print()
		if err != nil {
			t.Fatal(err)
		}
		add(file, []byte(src))
	}
	data, err := json.Marshal(struct{ Replace map[string]string }{replace})
	if err != nil {
		t.Fatal(err)
	}
	overlay := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlay, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return overlay
}

// libEnv is the environment of the runs of go test on the library package under an overlay of libOverlay.
func libEnv() []string {
	return append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off", childexec.ModuleGoFlags())
}

// checkedLibTests returns the tests of the library package, those of testdata/conformance among them, that match one of
// names, for runs with mutants, after they have passed without one.
func checkedLibTests(t *testing.T, names ...string) *mutanttest.Tests {
	t.Helper()
	tests := libTests(t, names...)
	tests.Check(t)
	return tests
}

// libTests returns the same tests before they have run.
func libTests(t *testing.T, names ...string) *mutanttest.Tests {
	t.Helper()
	return &mutanttest.Tests{Dir: codegentest.ModuleRoot(), Env: libEnv(), Pkg: "./pkg/runtime/libgo", Names: names, Overlay: libOverlay(t, nil)}
}

// TestLibExecConformance runs testdata/conformance/exec_conformance_test.go, which binds the
// operations of the parser VM to unexported code of the library, and the other tests of
// testdata/conformance as tests of package runtime, added to it by an overlay.
func TestLibExecConformance(t *testing.T) {
	args := []string{"-count=1", "-v", "-run", "^Test(ExecConformance|ValueConformance|ValueBoxedOperands|ValueBoxedStringCharges|ValueCompareStrings|ValueMemberTable|ValueBuiltinTable|ValueLengthUnits|ValueStructTable|ValueHullTable|ValueIterTable|ValuePushTable|ValueCastTable)"}
	if testing.Short() {
		args = append(args, "-short")
	}
	cmd := childexec.Command("go", append(append([]string{"test", "-overlay=" + libOverlay(t, nil)}, args...), "./pkg/runtime/libgo")...)
	cmd.Dir, cmd.Env = codegentest.ModuleRoot(), libEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go test: %v\n%s", err, out)
	}
	for _, name := range []string{"TestExecConformance", "TestExecConformanceDetectsBrokenLib", "TestExecConformanceRule", "TestExecConformanceRuleDetectsBrokenLib", "TestExecConformanceRuleDetectsCharges", "TestExecConformanceTypedRule", "TestExecConformanceTypedRuleDetectsBrokenLib", "TestExecConformanceTypedRuleDetectsCharges", "TestExecConformanceObs", "TestExecConformanceObsDetectsBrokenLib", "TestExecConformanceExp", "TestExecConformanceExpDetectsBrokenLib", "TestExecConformanceTypedExpDetectsBrokenLib", "TestExecConformancePut", "TestExecConformancePutDetectsBrokenLib", "TestExecConformanceExpDetectsCharges", "TestExecConformanceDoc", "TestExecConformanceDocDetectsBrokenLib", "TestExecConformanceOpr", "TestExecConformanceOprDetectsBrokenLib", "TestExecConformanceOprOperatorTypeIsChecked", "TestExecConformanceOprConversionFailureIsChecked", "TestExecConformanceCtx", "TestExecConformanceCtxDetectsBrokenLib", "TestExecConformanceCtxDetectsCharges", "TestExecConformanceFrame", "TestExecConformanceFrameDetectsBrokenLib", "TestExecConformanceActionState", "TestExecConformanceActionStateDetectsBrokenLib", "TestExecConformanceStacks", "TestExecConformanceStacksDetectsBrokenLib", "TestValueConformance", "TestValueConformanceDetectsBrokenLib", "TestValueBoxedOperands", "TestValueBoxedStringCharges", "TestValueCompareStrings", "TestValueMemberTable", "TestValueBuiltinTable", "TestValueLengthUnits", "TestValueStructTable", "TestValueHullTable", "TestValueIterTable", "TestValuePushTable", "TestValueCastTable"} {
		if !strings.Contains(string(out), "--- PASS: "+name+" ") {
			t.Errorf("go test did not run %s:\n%s", name, out)
		}
	}
}
