package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// readyMadeMarker starts the marker of a program that uses the ready-made parsers.
const readyMadeMarker = "alpha-parsers "

// TestReadyMadeParserExamples runs the programs that use the ready-made parsers, which are in the
// separate alpha-parsers repository. $SXIR_ALPHA_PARSERS names a checkout of it, relative to the
// repository root; hack/test-alpha-parsers.sh runs this test.
func TestReadyMadeParserExamples(t *testing.T) {
	alpha := os.Getenv("SXIR_ALPHA_PARSERS")
	if alpha == "" || alpha == "skip" {
		t.Skip("SXIR_ALPHA_PARSERS names no alpha-parsers checkout: the programs that use the ready-made parsers are not run")
	}
	if !filepath.IsAbs(alpha) {
		alpha = filepath.Join("..", alpha)
	}
	alpha, err := filepath.Abs(alpha)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(alpha, "go.mod")); err != nil {
		t.Fatalf("SXIR_ALPHA_PARSERS: no checkout at %s: %v", alpha, err)
	}
	t.Run("API", func(t *testing.T) { checkReadyMadeAPI(t, alpha) })
	bin, err := sxirBinary()
	if err != nil {
		t.Fatal(err)
	}
	ran := 0
	for _, rel := range exampleDocs(t) {
		_, _, blocks, err := pageFiles(rel)
		if err != nil {
			t.Fatal(err)
		}
		for i, b := range blocks {
			marker, ok := strings.CutPrefix(b.Marker, readyMadeMarker)
			if !ok {
				continue
			}
			ran++
			b.Marker = marker
			at := fmt.Sprintf("%s:%d", rel, b.Line)
			t.Run(rel+"/"+strings.Fields(marker)[1], func(t *testing.T) {
				dir := t.TempDir()
				p := parseProgramMarker(marker)
				env, err := programEnv(t, bin, dir)
				if err != nil {
					t.Fatal(err)
				}
				if out, err := runProgramLine(env, dir, "go mod init "+p.Module); err != nil {
					t.Fatalf("go mod init: %v %s", err, out)
				}
				if err := requireWorktree(env, dir); err != nil {
					t.Fatal(err)
				}
				replace := "go mod edit -require=syntaxir.dev/alpha-parsers@v0.0.0 -replace='syntaxir.dev/alpha-parsers=" + alpha + "'"
				if out, failed, err := runProgramStatus(env, dir, replace); err != nil || failed {
					t.Fatalf("go mod edit: %v %s", err, out)
				}
				saveExampleFile(t, dir, p.Name, programText(b, p))
				// The requirements of alpha-parsers reach the module only through go mod tidy.
				if out, failed, err := runProgramStatus(env, dir, "go mod tidy"); err != nil || failed {
					t.Fatalf("go mod tidy: %v %s", err, out)
				}
				checkProgram(t, bin, dir, at, b, blocks, i)
			})
		}
	}
	if ran == 0 {
		t.Error("no page has a program that uses the ready-made parsers")
	}
}
