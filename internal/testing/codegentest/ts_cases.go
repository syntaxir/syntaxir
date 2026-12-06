package codegentest

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"syntaxir.dev/sxir/internal/testing/childexec"
)

// TSCCase is one TypeScript case of a batch: the directory it is checked in, and its files relative to that
// directory.
type TSCCase struct {
	Dir   string
	Files []string
}

// TSCRun is the outcome of tsc over the files of one case: its error and its combined output, exactly as
// exec.Cmd.CombinedOutput gives them for a run of that case alone.
type TSCRun struct {
	Err error
	Out []byte
}

// moduleLine finds a top-level import or export, which makes a file an ES module.
var moduleLine = regexp.MustCompile(`(?m)^(import|export)\b`)

// ambientLine finds a construct that declares into the global scope or into the program of the other files:
// a global augmentation, an ambient module, a UMD global export, or a triple-slash reference. Such a file
// can make another case pass only because of what it declares, so it never shares a tsc run.
var ambientLine = regexp.MustCompile(`(?m)^\s*(declare\s+(global|module)\b|export\s+as\s+namespace\b|///\s*<reference\b)`)

// RunTSCCases checks each case with tsc and the same flags, and returns the outcome of each one, aligned with
// cases, as a run of that case alone would give it.
//
// The cases that qualify for a batch (every file is an ES module with no ambient declaration and no
// triple-slash reference, and no file repeats) run in one tsc run when there are at least two of them. A
// batch that passes proves each of its cases passes alone, since no case can declare into another's scope.
// A batch that fails reruns its cases alone, so each case reports its own run's verdict and output. The cases
// that do not qualify run alone too.
func RunTSCCases(tsc string, flags []string, cases []TSCCase) []TSCRun {
	runs := make([]TSCRun, len(cases))
	var batch []int
	inBatch := make([]bool, len(cases))
	seen := map[string]bool{}
	for i, c := range cases {
		if qualifiesForBatch(c, seen) {
			batch = append(batch, i)
			inBatch[i] = true
		}
	}
	batchPassed := false
	if len(batch) > 1 {
		var files []string
		for _, i := range batch {
			for _, f := range cases[i].Files {
				files = append(files, filepath.Join(cases[i].Dir, f))
			}
		}
		cmd := childexec.Command(tsc, append(append([]string{}, flags...), files...)...)
		cmd.Dir = cases[batch[0]].Dir
		batchPassed = cmd.Run() == nil
	}
	for i, c := range cases {
		if batchPassed && inBatch[i] {
			continue
		}
		cmd := childexec.Command(tsc, append(append([]string{}, flags...), c.Files...)...)
		cmd.Dir = c.Dir
		runs[i].Out, runs[i].Err = cmd.CombinedOutput()
	}
	return runs
}

// qualifiesForBatch reports whether a case may share a tsc run: it has files, each file is an ES module with no
// ambient declaration or triple-slash reference and is not a declaration file, and no file repeats the
// path of one seen before (seen collects the paths of the cases before this one).
func qualifiesForBatch(c TSCCase, seen map[string]bool) bool {
	if len(c.Files) == 0 {
		return false
	}
	var paths []string
	for _, f := range c.Files {
		path := filepath.Join(c.Dir, f)
		if seen[path] || strings.HasSuffix(f, ".d.ts") {
			return false
		}
		src, err := os.ReadFile(path)
		if err != nil || !moduleLine.Match(src) || ambientLine.Match(src) {
			return false
		}
		paths = append(paths, path)
	}
	for _, p := range paths {
		seen[p] = true
	}
	return true
}
