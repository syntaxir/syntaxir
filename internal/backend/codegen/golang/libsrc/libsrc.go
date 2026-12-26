// Package libsrc holds a generated copy of the source of the library of generated Go parsers
// (pkg/runtime/libgo), which code generation reads and the -lib embed and -lib only modes copy
// into the generated module. The library cannot embed its own source, since every generated parser
// links it. The copy is in the directory _libgo, which the go command does not build. It is
// generated from pkg/runtime/libgo by generate.go (go generate) and is never edited by hand: edit
// the library and regenerate. Some files of the library are themselves generated: package libprint
// prints them from the compositions of internal/ir/code/exec/compose, so a change of those files is
// made in the compositions, followed by go generate in libprint and then here. TestCopyCurrent fails
// when the copy differs from the library.
package libsrc

import (
	"embed"
	"io/fs"
)

//go:generate go run generate.go

//go:embed _libgo/*.go
var files embed.FS

// FS holds the files of the library (its .go files but the tests), at the root.
var FS fs.FS = sub()

func sub() fs.FS {
	s, err := fs.Sub(files, "_libgo")
	if err != nil {
		panic(err)
	}
	return s
}
