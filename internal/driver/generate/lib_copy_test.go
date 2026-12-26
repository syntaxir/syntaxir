package generate_test

import (
	"bytes"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver/generate"
)

// TestGoLibraryCopyHasNoMaintainerNotes checks that the library copied into a user's module says nothing about how
// this repository keeps its own copies of it, which would be false there.
func TestGoLibraryCopyHasNoMaintainerNotes(t *testing.T) {
	files, err := generate.Go(nil, common.GenOptions{Module: "example.com/p", Lib: common.LibOnly})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no files of the library")
	}
	for _, f := range files {
		for _, note := range []string{"codegen/golang/libsrc", "go generate"} {
			if bytes.Contains(f.Content, []byte(note)) {
				t.Errorf("%s mentions %q", f.Path, note)
			}
		}
	}
}
