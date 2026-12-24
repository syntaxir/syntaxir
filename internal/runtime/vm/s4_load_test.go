package vm

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/state"
)

var s4Update = flag.Bool("s4-update", false, "rewrite testdata/s4_kinds.txt from the S4 loader")

// s4Served are the corpus grammars that the S4 loader serves. Its refusals are scaffolding that
// only shrinks: a grammar leaves this list only with a reason.
var s4Served = []string{"calc", "calc_lr", "cel", "csv", "cue", "duckdb", "golang", "json", "minilang", "outline", "python", "typescript", "xml", "yaml"}

// s4CorpusGrammars returns the grammar files of the corpus and of the examples.
func s4CorpusGrammars(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, pat := range []string{"../../../testdata/grammars/*/*.sxir", "../../../examples/*/*.sxir"} {
		m, err := filepath.Glob(pat)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, m...)
	}
	if len(out) == 0 {
		t.Fatal("no corpus grammars")
	}
	return out
}

// TestS4CorpusKinds pins the call kind and the save set of each rule of the corpus grammars, in the
// inlined family, to testdata/s4_kinds.txt, which -s4-update rewrites.
func TestS4CorpusKinds(t *testing.T) {
	var sb strings.Builder
	for _, g := range s4CorpusGrammars(t) {
		src, err := os.ReadFile(g)
		if err != nil {
			t.Fatal(err)
		}
		m := compileModule(t, string(src))
		acts, err := LoadActions(m)
		if err != nil {
			t.Fatal(err)
		}
		vm := buildVMProgram(m, acts, state.Inlined, execBody)
		fmt.Fprintf(&sb, "# %s\n", filepath.Base(g))
		s, err := s4Load(vm)
		if err != nil {
			fmt.Fprintf(&sb, "refused: %v\n", err)
			continue
		}
		for i, sr := range s.rules {
			why := ""
			if sr.why != "" {
				why = " (" + sr.why + ")"
			}
			fmt.Fprintf(&sb, "%s: %s%s %s\n", vm.rules[i].Name, s4KindName(sr.kind), why, s4SaveName(sr.save))
		}
	}
	const golden = "testdata/s4_kinds.txt"
	if *s4Update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(sb.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got := sb.String(); got != string(want) {
		t.Errorf("the kinds and save sets differ from %s (rewrite it with -s4-update):\n%s", golden, firstDiff(got, string(want)))
	}
}

// firstDiff returns the first line where got and want differ.
func firstDiff(got, want string) string {
	g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
	for i := range max(len(g), len(w)) {
		var a, b string
		if i < len(g) {
			a = g[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b {
			return fmt.Sprintf("line %d: got %q, want %q", i+1, a, b)
		}
	}
	return ""
}

// TestS4Serves reports the corpus grammars that the S4 loader serves and refuses, and checks that
// it serves every grammar of s4Served, in both families.
func TestS4Serves(t *testing.T) {
	for _, g := range s4CorpusGrammars(t) {
		src, err := os.ReadFile(g)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimSuffix(filepath.Base(g), ".sxir")
		m := compileModule(t, string(src))
		acts, err := LoadActions(m)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range []state.Family{state.Inlined, state.CallPreserving} {
			vm := buildVMProgram(m, acts, f, execBody)
			s, err := s4Load(vm)
			switch {
			case err != nil:
				t.Logf("%s (family %v): refused: %v", name, f, err)
				if slices.Contains(s4Served, name) {
					t.Errorf("%s (family %v): refused, and s4Served lists it: %v", name, f, err)
				}
			default:
				frames := 0
				for _, sr := range s.rules {
					if sr.kind&kFrame != 0 {
						frames++
					}
				}
				t.Logf("%s (family %v): served, %d of %d rules called as frames", name, f, frames, len(s.rules))
			}
		}
	}
}

// TestS4KindsAndSaveSets pins the call kind and the save set of the rules of a grammar that has
// one rule of each kind against the summaries of the module.
func TestS4KindsAndSaveSets(t *testing.T) {
	src := `rule main = (plain / memo memo / rec / caps / recov / cut) $$
rule plain = "p"
rule memo = &m m
rule m = "m"
rule rec = "(" rec ")" / "r"
rule caps = x:"c" "d"
rule recov = ("a" ";") #recover(skip=[^;]* ";")
rule cut = "u" ^ "v" / "u"`
	m := compileModule(t, src)
	acts, err := LoadActions(m)
	if err != nil {
		t.Fatal(err)
	}
	vm := buildVMProgram(m, acts, state.Inlined, execBody)
	s, err := s4Load(vm)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for i, sr := range s.rules {
		got[vm.rules[i].Name] = s4KindName(sr.kind) + " " + s4SaveName(sr.save)
	}
	for name, want := range map[string]string{
		"rec":   "firstm {depth}",
		"caps":  "first+caps {frame trail frametop}",
		"recov": "plain {rec}",
		"cut":   "plain {}",
	} {
		if got[name] != want {
			t.Errorf("rule %s: %s, want %s", name, got[name], want)
		}
	}
	for name, kind := range got {
		t.Logf("%s: %s", name, kind)
	}
}

func s4KindName(k kindFlags) string {
	if k&kCaps != 0 {
		return s4KindName(k&^kCaps) + "+caps"
	}
	switch k {
	case kindPlain:
		return "plain"
	case kindFirst:
		return "first"
	case kindFirstM:
		return "firstm"
	case kindStep:
		return "step"
	case kindLeft:
		return "left"
	case kindGeneric:
		return "generic"
	}
	return "?"
}

func s4SaveName(s saveSet) string {
	var rows []string
	for i, n := range saveRowNames {
		if s&(1<<i) != 0 {
			rows = append(rows, n)
		}
	}
	return "{" + strings.Join(rows, " ") + "}"
}
