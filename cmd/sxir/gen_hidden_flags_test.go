package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"strings"
	"testing"
)

// TestHideFlagsUsage checks that hideFlags leaves the named flags out of the usage and prints the
// others as the default usage does, defaults included.
func TestHideFlagsUsage(t *testing.T) {
	newSet := func(out *strings.Builder) *flag.FlagSet {
		fs := flag.NewFlagSet("gen", flag.ContinueOnError)
		fs.SetOutput(out)
		fs.String("lib", "embed", "how the code reaches the library")
		fs.String("internal", "", "internal")
		fs.Bool("types", false, "also generate typed values")
		return fs
	}
	var want, got strings.Builder
	plain := newSet(&want)
	plain.Usage()
	hidden := newSet(&got)
	hideFlags(hidden, "internal")
	hidden.Usage()
	wantText := strings.Replace(want.String(), "  -internal string\n    \tinternal\n", "", 1)
	if wantText == want.String() {
		t.Fatalf("the default usage does not list -internal as expected:\n%s", want.String())
	}
	if got.String() != wantText {
		t.Errorf("usage with -internal hidden:\n%s\nwant:\n%s", got.String(), wantText)
	}
	if err := hidden.Parse([]string{"-internal=x"}); err != nil {
		t.Errorf("a hidden flag does not parse: %v", err)
	}
}

// TestGenChargeUnitsHiddenAndAccepted checks that gen keeps -charge-units and -go.charge-units out of
// -h and still takes them.
func TestGenChargeUnitsHiddenAndAccepted(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	read := make(chan []byte)
	go func() {
		// Drained while gen writes, so that a usage longer than the pipe's buffer cannot block it.
		b, _ := io.ReadAll(r)
		read <- b
	}()
	stderr := os.Stderr
	os.Stderr = w
	helpErr := genCmd([]string{"-h"}, io.Discard)
	os.Stderr = stderr
	w.Close()
	usage := <-read
	if !errors.Is(helpErr, flag.ErrHelp) || !strings.Contains(string(usage), "-no-limits") {
		t.Fatalf("gen -h: %v, usage:\n%s", helpErr, usage)
	}
	if strings.Contains(string(usage), "charge-units") {
		t.Errorf("gen -h lists -charge-units:\n%s", usage)
	}
	g := writeFile(t, "kv.sxir", kv)
	if _, err := runGenGo(t, "-g", g, "-charge-units=event"); err != nil {
		t.Errorf("gen -charge-units=event: %v", err)
	}
	if _, err := runGenGo(t, "-g", g, "-charge-units=bogus"); err == nil || !strings.Contains(err.Error(), "unknown value") {
		t.Errorf("gen -charge-units=bogus: %v, want an unknown value error", err)
	}
}
