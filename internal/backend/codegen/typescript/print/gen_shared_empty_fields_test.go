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
