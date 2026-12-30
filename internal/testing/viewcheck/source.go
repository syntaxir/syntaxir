package viewcheck

import (
	_ "embed"
	"strings"
)

//go:embed check.go
var source string

// Source returns the source of this package as a file of the package pkg, for the programs that
// the tests build in modules of their own, which cannot import an internal package.
func Source(pkg string) string {
	return strings.Replace(source, "package viewcheck", "package "+pkg, 1)
}
