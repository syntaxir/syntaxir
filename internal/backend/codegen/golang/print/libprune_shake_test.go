package print_test

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/golang/print"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/compiletest"
)

// usedFeaturesLine reads the features that the copy of the library of a generated parser was pruned
// for, from the declaration of usedFeatures in its features.go.
var usedFeaturesLine = regexp.MustCompile(`(?m)^const usedFeatures feature = (\d+) //`)

// TestShakeMatchesFormat checks that the pruning of the Go library writes the same bytes as the
// reference that formats each file it writes, and that gofmt leaves them unchanged, for the parsers
// of the corpus: the pruning cuts the formatted library and joins what is left as gofmt would, without
// formatting it again (print.CheckShake). It also checks that the copy of the library a generation
// wrote is that pruning, so the roots it is checked with are the parser's.
func TestShakeMatchesFormat(t *testing.T) {
	t.Parallel()
	cases := codegentest.Representative(codegentest.CorpusWithParsers(t))
	var checked atomic.Int32
	codegentest.EachParallel(t, cases, func(t *testing.T, c codegentest.Case) {
		g, err := compiletest.Parse(c.Src)
		if err != nil {
			return
		}
		opts := common.GenOptions{Package: "p", Lib: common.LibEmbed, Module: "example.com/p"}
		files, err := codegentest.GenerateRaw(t, g, opts)
		if err != nil {
			return
		}
		var parser, lib []common.GeneratedFile
		var fs common.FeatureSet
		found := false
		for _, f := range files {
			if !strings.HasPrefix(f.Path, print.EmbeddedLibDir+"/") {
				parser = append(parser, f)
				continue
			}
			lib = append(lib, f)
			if m := usedFeaturesLine.FindSubmatch(f.Content); m != nil {
				n, err := strconv.ParseUint(string(m[1]), 10, 32)
				if err != nil {
					t.Fatal(err)
				}
				fs, found = common.FeatureSet(n), true
			}
		}
		if !found {
			t.Fatalf("%s: the copy of the library declares no usedFeatures", c.Name)
		}
		// GenerateRaw writes the copy of the library that checks the features of the parser.
		opts.FeatureWitness = true
		if err := print.CheckShake(codegentest.WithLib(opts), fs, parser, lib); err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
		checked.Add(1)
	})
	if n := checked.Load(); n < int32(codegentest.ScaleFloor(100)) {
		t.Fatalf("checked %d parsers", n)
	}
}

// TestShakeMatchesFormatEveryFeatureSet checks the pruning against the reference as
// TestShakeMatchesFormat does, for each feature set and roots that name every third declaration of the
// library, so that the cuts fall between kept declarations of every kind. The default tier checks the
// empty and the full set and those with one feature or all but one; the long tier checks every set.
func TestShakeMatchesFormatEveryFeatureSet(t *testing.T) {
	t.Parallel()
	opts := codegentest.WithLib(common.GenOptions{})
	names, err := print.LibUnitNames(opts)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString("package p\n\nvar _ = []any{\n")
	for i, n := range names {
		if i%3 == 0 && n != "_" {
			fmt.Fprintf(&b, "\t%s,\n", n)
		}
	}
	b.WriteString("}\n")
	roots := []common.GeneratedFile{{Path: "parser.go", Content: []byte(b.String())}}
	var sets []common.FeatureSet
	n := len(common.FeatureNames())
	if codegentest.Long() {
		for fs := range common.FeatureSet(1 << n) {
			sets = append(sets, fs)
		}
	} else {
		all := common.FeatureSet(common.AllFeatures)
		sets = append(sets, 0, all)
		for i := range n {
			sets = append(sets, 1<<i, all&^(1<<i))
		}
	}
	codegentest.EachParallel(t, sets, func(t *testing.T, fs common.FeatureSet) {
		for _, r := range [][]common.GeneratedFile{nil, roots} {
			if err := print.CheckShake(opts, fs, r, nil); err != nil {
				t.Error(err)
			}
		}
	})
}
