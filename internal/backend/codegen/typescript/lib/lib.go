// Package lib holds the TypeScript library of generated parsers (lib.ts and the files it
// assembles), which the TypeScript generator reads and the -lib modes copy.
package lib

import (
	"embed"
	"io/fs"
)

//go:embed *.ts
var files embed.FS

// FS holds the files of the library, with the reference regions of lib.ts resolved for the build
// (regions).
var FS fs.FS = mustResolve(files, regions)

// Resolve returns the library in dir, which holds the files of this package's directory, with the
// reference regions of lib.ts resolved for the build like FS. Tests give it the live directory, so
// that the parsers they generate run the library of the build's reference tags.
func Resolve(dir fs.FS) (fs.FS, error) {
	return resolveFS(dir, regions)
}
