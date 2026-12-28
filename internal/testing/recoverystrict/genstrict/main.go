// Command genstrict writes the goldens of the differentials of package recoverystrict: for each of
// their grammars at the repository root -root, its inputs with their results by G^k into the
// directory -out, and those that G^k rejects with their recovered results into its subdirectory
// recovered, with the revision -rev of the engine in the headers, which must be
// recoverystrict.EngineCommit. Run it through hack/recovery-strict-goldens.sh, which runs it on that
// revision. Arguments name the grammars to write the goldens of; without one it writes all.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"

	"syntaxir.dev/sxir/internal/testing/recoverystrict"
)

func main() {
	root := flag.String("root", ".", "the root of the repository whose fixture files are used")
	out := flag.String("out", "", "the directory of the goldens")
	rev := flag.String("rev", "", "the commit of the engine, for the header of the goldens")
	flag.Parse()
	if err := run(*root, *out, *rev, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "genstrict:", err)
		os.Exit(1)
	}
}

func run(root, out, rev string, names []string) error {
	if out == "" || rev == "" {
		return fmt.Errorf("no -out directory or no -rev commit")
	}
	if rev != recoverystrict.EngineCommit {
		return fmt.Errorf("the goldens come from the engine of %s, not of %s", recoverystrict.EngineCommit, rev)
	}
	gs, err := recoverystrict.Grammars(root)
	if err != nil {
		return err
	}
	var failed []error // one per grammar, so that a run names every grammar that fails
	for _, g := range gs {
		if len(names) > 0 && !slices.Contains(names, g.Name) {
			continue
		}
		if err := write(g, root, out, rev); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", g.Name, err))
		}
	}
	return errors.Join(failed...)
}

// write writes the goldens of the grammar g.
func write(g recoverystrict.Grammar, root, out, rev string) error {
	recs, err := g.Oracle(root)
	if err != nil {
		return err
	}
	if err := recoverystrict.WriteRecords(g.GoldenPath(out), recoverystrict.Header{Engine: rev}, recs); err != nil {
		return err
	}
	recovered, err := g.RecoveredOracle(root)
	if err != nil {
		return err
	}
	if err := recoverystrict.WriteRecords(g.RecoveredPath(out), recoverystrict.Header{Engine: rev}, recovered); err != nil {
		return err
	}
	fmt.Printf("%s: %d inputs, %d rejected\n", g.Name, len(recs), len(recovered))
	return nil
}
