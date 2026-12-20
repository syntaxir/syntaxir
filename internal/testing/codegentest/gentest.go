// Package codegentest holds what the tests of the parser engine and its generators share: the grammars
// and inputs of the test corpus, and the generation, fixture forms and test modules of generated
// parsers, so the tests in each package run the same corpus the same way.
package codegentest

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	tslib "syntaxir.dev/sxir/internal/backend/codegen/typescript/lib"
)

// LibGoSource is the Go library source that tests give to the generator: the live directory
// pkg/runtime/libgo of this module, so that a test exercises the library as it is being edited. Package
// codegen generates from its embedded files instead.
func LibGoSource() fs.FS { return os.DirFS(filepath.Join(moduleRoot(), "pkg", "runtime", "libgo")) }

// TSLibSource is the TypeScript library source that tests give to the generator: the live
// directory internal/backend/codegen/typescript/lib of this module, with the reference regions of
// lib.ts resolved for the build (tslib.Resolve), so that a reference tag reaches the parsers that
// tests generate.
func TSLibSource() fs.FS {
	f, err := tslib.Resolve(os.DirFS(filepath.Join(moduleRoot(), "internal", "backend", "codegen", "typescript", "lib")))
	if err != nil {
		panic("codegentest: " + err.Error())
	}
	return f
}

// WithLib returns opts with the library sources set to the live library directories.
func WithLib(opts common.GenOptions) common.GenOptions {
	opts.LibGo = LibGoSource()
	opts.TSLib = TSLibSource()
	return opts
}

// ModuleRoot returns the root directory of this module (see moduleRoot).
func ModuleRoot() string { return moduleRoot() }

// moduleRoot returns the root directory of this module, the nearest directory above the working
// directory that has a go.mod; tests run in the directory of their package.
var moduleRoot = sync.OnceValue(func() string {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			panic("codegentest: no go.mod above the working directory")
		}
		dir = parent
	}
})

// path returns the path of name, a slash-separated path relative to the directory of this package.
func path(t testing.TB, name string) string {
	t.Helper()
	return filepath.Join(moduleRoot(), "internal", "testing", "codegentest", filepath.FromSlash(name))
}
