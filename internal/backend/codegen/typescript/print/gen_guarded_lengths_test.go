package print_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/driver"
	"syntaxir.dev/sxir/internal/driver/generate"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// lengthStores returns the lines of the TypeScript bundle text that store the length of an array.
func lengthStores(text string) []string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, ".length = ") {
			out = append(out, strings.TrimSpace(l))
		}
	}
	return out
}

// TestGuardedLengthsTS pins the setting ts-guarded-lengths: with it on, the only store of an array
// length in the library and in the printed parser is the guarded one in truncate, and every
// truncation calls it; with it off, the library's truncate stores the length bare, and the printed
// parser calls it the same.
func TestGuardedLengthsTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest(`rule main = "a"* "b"?`)
	if err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Package: "guarded", Start: "main", NoLimitControls: true}
	on, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.NoOpt = []string{"ts-guarded-lengths"}
	off, err := codegentest.GenerateTSBundle(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := lengthStores(string(on)); len(got) != 1 || got[0] != "if (a.length > n) a.length = n;" {
		t.Errorf("on: stores of a length = %q, want only the guard of truncate", got)
	}
	if got := lengthStores(string(off)); len(got) != 1 || got[0] != "a.length = n;" {
		t.Errorf("off: stores of a length = %q, want only the bare store of truncate", got)
	}
	if !strings.Contains(string(on), "truncate(") {
		t.Error("the parser never calls truncate")
	}
	if got, want := strings.Count(string(on), "truncate("), strings.Count(string(off), "truncate("); got != want {
		t.Errorf("calls of truncate: on %d, off %d; the setting changes only the library", got, want)
	}
}

// libOnlyText returns the text of the library alone (LibOnly) generated with the options o.
func libOnlyText(t *testing.T, o common.GenOptions) string {
	t.Helper()
	o.Lib, o.TSLib = common.LibOnly, codegentest.TSLibSource()
	files, err := generate.TypeScriptWith(codegentest.Compile, nil, o, driver.Options{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("the library alone has %d files, want 1", len(files))
	}
	return string(files[0].Content)
}

// TestGuardedLengthsFullLibraryTS pins the setting on the whole library that -lib only writes, which has every
// feature: with it on, truncate carries the guard and no other store of a length is left; with it off,
// truncate stores the length bare. The setting acts on the library being printed.
func TestGuardedLengthsFullLibraryTS(t *testing.T) {
	t.Parallel()
	on := libOnlyText(t, common.GenOptions{})
	off := libOnlyText(t, common.GenOptions{NoOpt: []string{"ts-guarded-lengths"}})
	if got := lengthStores(on); len(got) != 1 || got[0] != "if (a.length > n) a.length = n;" {
		t.Errorf("on: stores of a length = %q, want only the guard of truncate", got)
	}
	if got := lengthStores(off); len(got) != 1 || got[0] != "a.length = n;" {
		t.Errorf("off: stores of a length = %q, want only the bare store of truncate", got)
	}
	if on == off || strings.Replace(on, "if (a.length > n) a.length = n;", "a.length = n;", 1) != off {
		t.Error("the setting changes more than the body of truncate")
	}
}

// TestGuardedLengthsImportedLibraryTS pins that a parser that imports its library does not carry the setting:
// the parser files are the same text either way, and the library they import is the one printed with the
// setting (-lib only).
func TestGuardedLengthsImportedLibraryTS(t *testing.T) {
	t.Parallel()
	g, err := parseTest(`rule main = "a"* "b"?`)
	if err != nil {
		t.Fatal(err)
	}
	opts := common.GenOptions{Start: "main", NoLimitControls: true, Lib: common.LibImport, LibModule: "./shared/rt.ts"}
	on, err := codegentest.GenerateTS(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.NoOpt = []string{"ts-guarded-lengths"}
	off, err := codegentest.GenerateTS(g, opts)
	if err != nil {
		t.Fatal(err)
	}
	if len(on) != len(off) {
		t.Fatalf("%d files on, %d off", len(on), len(off))
	}
	for i := range on {
		if on[i].Path != off[i].Path || string(on[i].Content) != string(off[i].Content) {
			t.Errorf("%s differs with the setting off: the parser of an imported library does not carry it", on[i].Path)
		}
		if strings.Contains(string(on[i].Content), ".length = ") && !strings.Contains(string(on[i].Content), "truncate(") {
			t.Errorf("%s stores a length without truncate", on[i].Path)
		}
	}
}

// TestLibrarySourceStoresLengthsOnlyInTruncate checks the sources of the library: no file stores the length of an
// array except the body of truncate, so that every truncation goes through the setting.
func TestLibrarySourceStoresLengthsOnlyInTruncate(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"lib.ts", "budget.ts", "trace.ts", "profile.ts"} {
		src, err := os.ReadFile(filepath.Join("..", "lib", name))
		if err != nil {
			t.Fatal(err)
		}
		stores := lengthStores(string(src))
		if name == "lib.ts" {
			if len(stores) != 1 || stores[0] != "if (a.length > n) a.length = n;" {
				t.Errorf("%s: stores of a length = %q, want only the guard of truncate", name, stores)
			}
		} else if len(stores) != 0 {
			t.Errorf("%s: stores of a length = %q, want none", name, stores)
		}
	}
}
