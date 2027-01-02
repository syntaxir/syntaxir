//go:build sxir_long

package engine_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// nodeMarkMutants give the nodes of one kind that the closures make no mark, or a mark also where their rule does not
// own them. The empty tuple of captureMatcher has only the second: captures alone make it, which own nothing. A
// recovery does not: it builds no value for a body without one, except for a body of type _|_, which never matches.
var nodeMarkMutants = []struct {
	name string
	edit mutanttest.Edit
}{
	{"a literal has no mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "func (b *Builder) literal(val string, fold bool, desc state.ExpID, build, own bool) state.Matcher {\n\tflags := valueimpl.FlagIf(own, ", New: "func (b *Builder) literal(val string, fold bool, desc state.ExpID, build, own bool) state.Matcher {\n\tflags := valueimpl.FlagIf(false, "}},
	{"a literal always has a mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "func (b *Builder) literal(val string, fold bool, desc state.ExpID, build, own bool) state.Matcher {\n\tflags := valueimpl.FlagIf(own, ", New: "func (b *Builder) literal(val string, fold bool, desc state.ExpID, build, own bool) state.Matcher {\n\tflags := valueimpl.FlagIf(true, "}},
	{"a character has no mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "func single(build, own bool, desc state.ExpID, accept func(*state.Parser, rune) bool) state.Matcher {\n\tflags := valueimpl.FlagIf(own, ", New: "func single(build, own bool, desc state.ExpID, accept func(*state.Parser, rune) bool) state.Matcher {\n\tflags := valueimpl.FlagIf(false, "}},
	{"a character always has a mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "func single(build, own bool, desc state.ExpID, accept func(*state.Parser, rune) bool) state.Matcher {\n\tflags := valueimpl.FlagIf(own, ", New: "func single(build, own bool, desc state.ExpID, accept func(*state.Parser, rune) bool) state.Matcher {\n\tflags := valueimpl.FlagIf(true, "}},
	{"a text has no mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "func (b *Builder) atomic(m state.Matcher, build, own bool) state.Matcher {\n\tflags := valueimpl.FlagIf(own, ", New: "func (b *Builder) atomic(m state.Matcher, build, own bool) state.Matcher {\n\tflags := valueimpl.FlagIf(false, "}},
	{"a text always has a mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "func (b *Builder) atomic(m state.Matcher, build, own bool) state.Matcher {\n\tflags := valueimpl.FlagIf(own, ", New: "func (b *Builder) atomic(m state.Matcher, build, own bool) state.Matcher {\n\tflags := valueimpl.FlagIf(true, "}},
	{"a tuple has no mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "\t// The value is the tuple node of the elements, flattened through nested sequences.\n\tflags := valueimpl.FlagIf(own, ", New: "\t// The value is the tuple node of the elements, flattened through nested sequences.\n\tflags := valueimpl.FlagIf(false, "}},
	{"a tuple always has a mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "\t// The value is the tuple node of the elements, flattened through nested sequences.\n\tflags := valueimpl.FlagIf(own, ", New: "\t// The value is the tuple node of the elements, flattened through nested sequences.\n\tflags := valueimpl.FlagIf(true, "}},
	{"a list has no mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "\t\treturn b.scanSiteList(m, elemValue, rs, min, build, own, scan)\n\t}\n\tflags := valueimpl.FlagIf(own, ", New: "\t\treturn b.scanSiteList(m, elemValue, rs, min, build, own, scan)\n\t}\n\tflags := valueimpl.FlagIf(false, "}},
	{"a list always has a mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "\t\treturn b.scanSiteList(m, elemValue, rs, min, build, own, scan)\n\t}\n\tflags := valueimpl.FlagIf(own, ", New: "\t\treturn b.scanSiteList(m, elemValue, rs, min, build, own, scan)\n\t}\n\tflags := valueimpl.FlagIf(true, "}},
	{"a list of a scan has no mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "min int, build, own bool, site int) state.Matcher {\n\tflags := valueimpl.FlagIf(own, ", New: "min int, build, own bool, site int) state.Matcher {\n\tflags := valueimpl.FlagIf(false, "}},
	{"a list of a scan always has a mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "min int, build, own bool, site int) state.Matcher {\n\tflags := valueimpl.FlagIf(own, ", New: "min int, build, own bool, site int) state.Matcher {\n\tflags := valueimpl.FlagIf(true, "}},
	{"a recovered error has no mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "func recoverAttr(m, skip state.Matcher, build, own, wrap, threshold bool) state.Matcher {\n\tflags := valueimpl.FlagIf(own && !wrap, ", New: "func recoverAttr(m, skip state.Matcher, build, own, wrap, threshold bool) state.Matcher {\n\tflags := valueimpl.FlagIf(false, "}},
	{"a recovered error always has a mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "func recoverAttr(m, skip state.Matcher, build, own, wrap, threshold bool) state.Matcher {\n\tflags := valueimpl.FlagIf(own && !wrap, ", New: "func recoverAttr(m, skip state.Matcher, build, own, wrap, threshold bool) state.Matcher {\n\tflags := valueimpl.FlagIf(true, "}},
	{"a recovered error in the tuple of its rule has a mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "func recoverAttr(m, skip state.Matcher, build, own, wrap, threshold bool) state.Matcher {\n\tflags := valueimpl.FlagIf(own && !wrap, ", New: "func recoverAttr(m, skip state.Matcher, build, own, wrap, threshold bool) state.Matcher {\n\tflags := valueimpl.FlagIf(own, "}},
	{"an empty tuple always has a mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "func captureMatcher(s ir.Shape, m state.Matcher, own bool) state.Matcher {\n\tmode, sh := check.SingleMode(s.Mode), shaper(s, own)\n\tif mode == check.SinglePass && !sh.Elems {\n\t\treturn m\n\t}\n\tflags := valueimpl.FlagIf(own, ", New: "func captureMatcher(s ir.Shape, m state.Matcher, own bool) state.Matcher {\n\tmode, sh := check.SingleMode(s.Mode), shaper(s, own)\n\tif mode == check.SinglePass && !sh.Elems {\n\t\treturn m\n\t}\n\tflags := valueimpl.FlagIf(true, "}},
	{"a shaped tuple has no mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "Shared: s.Shared, Own: own,", New: "Shared: s.Shared, Own: false,"}},
	{"a shaped tuple always has a mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "Shared: s.Shared, Own: own,", New: "Shared: s.Shared, Own: true,"}},
	{"a tuple around one value has no mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "program.Shaper{K: 1, Own: own}", New: "program.Shaper{K: 1, Own: false}"}},
	{"a tuple around one value always has a mark", mutanttest.Edit{File: "internal/backend/closure/builder.go",
		Old: "program.Shaper{K: 1, Own: own}", New: "program.Shaper{K: 1, Own: true}"}},
}

// TestNodeMarkMutantsFail is the negative control of TestNodeMarksAgree.
func TestNodeMarkMutantsFail(t *testing.T) {
	mutanttest.SkipUnlessChanged(t, mutanttest.Pipeline...)
	batch := make([]mutanttest.Mutant, len(nodeMarkMutants))
	for i, m := range nodeMarkMutants {
		file := filepath.Join(codegentest.ModuleRoot(), filepath.FromSlash(m.edit.File))
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		out, err := m.edit.Apply(string(src))
		if err != nil {
			t.Fatal(err)
		}
		batch[i] = mutanttest.Mutant{Replace: map[string]string{file: out}, Pkgs: []string{"."}, Run: "^TestNodeMarksAgree$"}
	}
	b := mutanttest.NewBatch(t, "", append(os.Environ(), childexec.ModuleGoFlags()), nil, batch)
	failed := regexp.MustCompile(`(?m)^--- FAIL: TestNodeMarksAgree `)
	for i, m := range nodeMarkMutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			if out, err := b.Test(i); err == nil || !failed.Match(out) {
				t.Errorf("the test does not fail (%v):\n%s", err, out)
			}
		})
	}
}
