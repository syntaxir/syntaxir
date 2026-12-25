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
			at := fmt.Sprintf("%s:%d", rel, b.Line)
			if marker == "commands" {
				t.Run(fmt.Sprintf("%s/line %d", rel, b.Line), func(t *testing.T) {
					checkReadyMadeCommands(t, bin, alpha, at, blocks, i)
				})
				continue
			}
			ran++
			b.Marker = marker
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
				requireAlphaParsers(t, env, dir, alpha)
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

// requireAlphaParsers makes the module in dir require the alpha-parsers checkout.
func requireAlphaParsers(t *testing.T, env []string, dir, alpha string) {
	t.Helper()
	replace := "go mod edit -require=syntaxir.dev/alpha-parsers@v0.0.0 -replace='syntaxir.dev/alpha-parsers=" + alpha + "'"
	if out, failed, err := runProgramStatus(env, dir, replace); err != nil || failed {
		t.Fatalf("go mod edit: %v %s", err, out)
	}
}

// checkReadyMadeCommands runs a command block that takes a grammar from the alpha-parsers module, in a
// module that requires it, and compares the output with the block that shows it.
func checkReadyMadeCommands(t *testing.T, bin, alpha, at string, blocks []exampleBlock, i int) {
	t.Helper()
	dir := t.TempDir()
	env, err := programEnv(t, bin, dir)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := runProgramLine(env, dir, "go mod init example.com/app"); err != nil {
		t.Fatalf("go mod init: %v %s", err, out)
	}
	requireAlphaParsers(t, env, dir, alpha)
	command := strings.Join(blocks[i].Body, "\n")
	got, failed, err := runProgramStatus(env, dir, command)
	if err != nil {
		t.Fatalf("%s: %s: %v", at, command, err)
	}
	if !isShownOutput(blocks, i+1) || failed {
		t.Fatalf("%s: %s: the block needs a shown output and must succeed:\n%s", at, command, got)
	}
	checkShownOutput(t, at, command, got, blocks, i, nil)
}
