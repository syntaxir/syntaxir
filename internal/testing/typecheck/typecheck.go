// Package typecheck lets tests type-check Go packages in a test binary built with -trimpath, which the
// tree declares (hack/goflags). Such a binary holds no GOROOT: go/build.Default.GOROOT is "", so
// importer.Default and the importers of go/importer without a lookup find no standard package. The
// importer of this package reads the export data that the go command of PATH reports, and BuildContext
// is go/build.Default with the GOROOT of that command.
package typecheck

import (
	"fmt"
	"go/build"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// Importer returns an importer for the packages of fset that reads the export data of each package and
// of its dependencies from `go list -export`, run in the working directory, with its GOFLAGS but
// -mod=readonly, since a workspace refuses the -mod=mod of the tests that build generated programs. It
// is for one type check at a time.
func Importer(fset *token.FileSet) types.Importer {
	exports := map[string]string{}
	return importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		if exports[path] == "" {
			out, err := childexec.Command("go", "list", "-mod=readonly", "-export", "-deps", "-f", "{{.ImportPath}}\t{{.Export}}", "--", path).Output()
			if err != nil {
				if e, ok := err.(*exec.ExitError); ok {
					return nil, fmt.Errorf("go list %s: %v: %s", path, err, e.Stderr)
				}
				return nil, fmt.Errorf("go list %s: %v", path, err)
			}
			for line := range strings.Lines(string(out)) {
				p, file, _ := strings.Cut(strings.TrimRight(line, "\n"), "\t")
				exports[p] = file
			}
		}
		if exports[path] == "" {
			return nil, fmt.Errorf("go list reports no export data for %s", path)
		}
		return os.Open(exports[path])
	})
}

// BuildContext returns go/build.Default with the GOROOT of the go command of PATH.
func BuildContext(t testing.TB) build.Context {
	t.Helper()
	out, err := childexec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatalf("go env GOROOT: %v", err)
	}
	ctx := build.Default
	ctx.GOROOT = strings.TrimSpace(string(out))
	return ctx
}
