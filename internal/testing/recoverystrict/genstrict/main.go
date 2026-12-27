// Command genstrict writes the goldens of the strict-valid differential (package recoverystrict):
// for each grammar of the differential at the repository root -root, its inputs with their results
// by G^k, into the directory -out, with the revision -rev of the engine in the header. Run it through
// hack/recovery-strict-goldens.sh, which runs it on the revision whose engine is the oracle.
package main

import (
	"flag"
	"fmt"
	"os"

	"syntaxir.dev/sxir/internal/testing/recoverystrict"
)

func main() {
	root := flag.String("root", ".", "the root of the repository whose fixture files are used")
	out := flag.String("out", "", "the directory of the goldens")
	rev := flag.String("rev", "", "the commit of the engine, for the header of the goldens")
	flag.Parse()
	if err := run(*root, *out, *rev); err != nil {
		fmt.Fprintln(os.Stderr, "genstrict:", err)
		os.Exit(1)
	}
}

func run(root, out, rev string) error {
	if out == "" || rev == "" {
		return fmt.Errorf("no -out directory or no -rev commit")
	}
	gs, err := recoverystrict.Grammars(root)
	if err != nil {
		return err
	}
	for _, g := range gs {
		recs, err := g.Oracle(root)
		if err != nil {
			return err
		}
		if err := recoverystrict.WriteRecords(g.GoldenPath(out), recoverystrict.Header{Engine: rev}, recs); err != nil {
			return err
		}
		fmt.Printf("%s: %d inputs\n", g.Name, len(recs))
	}
	return nil
}
