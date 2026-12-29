package print_test

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/backend/codegen/typescript/print"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestTSLibSettingsTypeCheck checks that the library type-checks with each setting that selects a
// text of it off (print.LibSwitchFlags), and with all of them off: Node runs a reference form with a
// type error, as it only strips the types.
func TestTSLibSettingsTypeCheck(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs tsc")
	}
	tsc := tooltest.RequireTSC(t)
	flags := print.LibSwitchFlags()
	on := map[string]int{}
	for _, f := range flags {
		on[f] = 1
	}
	fast := libOnlyText(t, common.GenOptions{Opt: on})
	check := func(name string, off ...string) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := common.GenOptions{Opt: maps.Clone(on), NoOpt: off}
			for _, f := range off {
				delete(o.Opt, f)
			}
			text := libOnlyText(t, o)
			if text == fast {
				t.Fatal("the library is the one with every setting on")
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "lib.ts"), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := childexec.Command(tsc, append(append([]string{}, strictTSArgs...), "lib.ts")...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("tsc: %v\n%s", err, out)
			}
		})
	}
	for _, f := range flags {
		check(f, f)
	}
	check("all", flags...)
}
