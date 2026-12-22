//go:build sxir_long

package print_test

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"testing"

	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/mutanttest"
)

// resumableFromZero sets the threshold of the resumable forms to 0, as the build sxir_deep_at0 does, in a
// copy of the library.
var resumableFromZero = mutanttest.Edit{File: "pkg/runtime/libgo/deep_from.go", Old: "const deepFrom = 128\n", New: "const deepFrom = 0\n"}

// TestGeneratedFramesLiveAcrossResumableCalls runs the cases of TestGeneratedFramesLiveAcrossCalls with every
// call in its resumable form: the poisoned library's threshold is 0, as in the build sxir_deep_at0, so the
// resumable forms of invoke, of the plain invocation and of the levels of an Operators Rule give back the
// frames that the poison checks.
func TestGeneratedFramesLiveAcrossResumableCalls(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, func(t *testing.T) {
		goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
		if _, err := os.Stat(goBin); err != nil {
			t.Skip("go command not found")
		}
		lib := codegentest.LibFramePoison(t, func(name, src string) string {
			if name != path.Base(resumableFromZero.File) {
				return src
			}
			out, err := resumableFromZero.Apply(src)
			if err != nil {
				t.Fatal(err)
			}
			return out
		})
		framesLiveWithLib(t, goBin, lib)
	})
}
