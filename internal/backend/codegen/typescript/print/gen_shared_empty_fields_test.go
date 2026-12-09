package print_test

import (
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestSharedEmptyFieldsTS pins the setting ts-shared-empty-fields: with it on, the library's retypeNode gives
// the node it converts the shared empty field list of its source when that is the shared one; with it off,
// the library copies the field list as the reference form does, and the printed parser is the same text.
func TestSharedEmptyFieldsTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest("type T = node[string]\nrule main T = \"abc\"")
	if err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Package: "shared", Start: "main", NoLimitControls: true, Types: true}
	on, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.NoOpt = []string{"ts-shared-empty-fields"}
	off, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	const shared, copied = "v.fields === noFields ? noFields : v.fields.slice()", "v.fields.slice(), v.terminal"
	if !strings.Contains(string(on), shared) || strings.Contains(string(off), shared) {
		t.Errorf("the shared form is in the library on: %v, off: %v", strings.Contains(string(on), shared), strings.Contains(string(off), shared))
	}
	if !strings.Contains(string(off), copied) {
		t.Error("the library with the setting off does not copy the field list")
	}
	strip := func(b []byte) string { return strings.Replace(string(b), shared, "v.fields.slice()", 1) }
	if strip(on) != string(off) {
		t.Error("the setting changes more than the one text of retypeNode")
	}
}

// TestSharedEmptyFieldsFullLibraryTS pins the setting on the whole library that -lib only writes, which has
// every feature: with it on, retypeNode shares the empty field list of its source; with it off, it copies the
// field list. The setting acts on the library being printed and changes nothing else in it.
func TestSharedEmptyFieldsFullLibraryTS(t *testing.T) {
	t.Parallel()
	const shared = "v.fields === noFields ? noFields : v.fields.slice()"
	on := libOnlyText(t, common.GenOptions{})
	off := libOnlyText(t, common.GenOptions{NoOpt: []string{"ts-shared-empty-fields"}})
	if strings.Count(on, shared) != 1 {
		t.Errorf("on: %d shared forms in the library, want 1", strings.Count(on, shared))
	}
	if strings.Contains(off, shared) {
		t.Error("off: the library keeps the shared form")
	}
	if on == off || strings.Replace(on, shared, "v.fields.slice()", 1) != off {
		t.Error("the setting changes more than the one text of retypeNode")
	}
}

// TestSharedEmptyFieldsImportedLibraryTS pins that a parser that imports its library does not carry the
// setting: the parser files are the same text either way, and the library they import is the one printed
// with the setting (-lib only).
func TestSharedEmptyFieldsImportedLibraryTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest("type T = node[string]\nrule main T = \"abc\"")
	if err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Start: "main", NoLimitControls: true, Types: true, Lib: common.LibImport, LibModule: "./shared/rt.ts"}
	on, err := codegentest.GenerateTS(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.NoOpt = []string{"ts-shared-empty-fields"}
	off, err := codegentest.GenerateTS(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(on) != len(off) {
		t.Fatalf("%d files on, %d off", len(on), len(off))
	}
	for i := range on {
		if on[i].Path != off[i].Path || string(on[i].Content) != string(off[i].Content) {
			t.Errorf("%s differs with the setting off: the parser of an imported library does not carry it", on[i].Path)
		}
		if strings.Contains(string(on[i].Content), "noFields ? noFields") {
			t.Errorf("%s carries the shared form of retypeNode, which belongs to the library", on[i].Path)
		}
	}
}
