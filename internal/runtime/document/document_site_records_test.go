//go:build !sxir_budget_controls_reference

package document_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/runtime/document"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

// A Document parse keeps the records of run sites and scan sites from the start of the parse, every
// site hot before its first walk and every walk recording from its first iteration ("Run Sites" in
// spec/runtime/parsing.md), so that neither its first parse nor a parse after edits counts more units
// than a parse of its text from scratch. The tests below hold the witnesses of those rules on the
// engine's backends.

var siteRecordBackends = []Backend{Closure, Bytecode, BytecodeIterative}

// freshUnits parses text from scratch on b and returns the units it counted and its result.
func freshUnits(t *testing.T, prog *Program, b Backend, text string, tune state.Tuning) (uint64, string) {
	t.Helper()
	var u uint64
	n, err := prog.ParseWith("main", text, ParseOptions{Backend: b, ComputeReport: &u, Tune: tune})
	return u, resultJSON(n, err)
}

// documentUnits parses d with the options o and the units report, and returns the units and the result.
func documentUnits(d *document.Document, o state.ParseOptions) (uint64, string, error) {
	var u uint64
	o.ComputeReport = &u
	n, err := d.ParseWith(o)
	return u, resultJSON(n, err), err
}

// siteRecordsG0 alternates a repetition of a literal with the literal alone in a repetition that a
// run site walks, so that the first walks of the outer site evaluate the inner site at every position:
// an ordinary parse walks it plain until it turns hot, and a Document records it from the start.
const siteRecordsG0 = `@start
rule main = L "y"
rule L = ("abcde"* "!" / "abcde")*`

// TestDocumentSiteRecordsFirstParse holds the first parse of a Document of siteRecordsG0 to at most
// the units of a parse from scratch, with the same result, at counts of the literal on both sides of
// the 16 iterations that turn a site hot in an ordinary parse, and to units linear in the input. A
// one-character edit at the start then costs the same at every length. The mutant whose sites turn
// hot as in an ordinary parse counts more than the parse from scratch on the first parse.
func TestDocumentSiteRecordsFirstParse(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	prog := mustCompile(t, siteRecordsG0)
	for _, b := range siteRecordBackends {
		t.Run(b.String(), func(t *testing.T) {
			first := map[int]uint64{}
			edited := map[int]uint64{}
			for _, k := range []int{13, 14, 15, 16, 17, 100, 200, 400} {
				text := strings.Repeat("abcde", k) + "y"
				fresh, want := freshUnits(t, prog, b, text, state.Tuning{})
				d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: b})
				if err != nil {
					t.Fatal(err)
				}
				u, got, _ := documentUnits(d, d.ParseDefaults())
				if u > fresh || got != want {
					t.Errorf("k=%d: first parse counts %d with %s; from scratch %d with %s", k, u, got, fresh, want)
				}
				first[k] = u
				if err := d.Edit(0, 5, "abcde"); err != nil {
					t.Fatal(err)
				}
				fresh, want = freshUnits(t, prog, b, d.Text(), state.Tuning{})
				u, got, _ = documentUnits(d, d.ParseDefaults())
				if u > fresh || got != want {
					t.Errorf("k=%d: reparse counts %d with %s; from scratch %d with %s", k, u, got, fresh, want)
				}
				edited[k] = u
			}
			if a, c := first[200]-first[100], first[400]-first[200]; c != 2*a {
				t.Errorf("first parse not linear: %d units from k=100 to 200, %d from 200 to 400", a, c)
			}
			if edited[100] != edited[200] || edited[200] != edited[400] {
				t.Errorf("reparse after an edit at the start depends on the length: %d, %d, %d units at k=100, 200, 400", edited[100], edited[200], edited[400])
			}
			cold := state.Tuning{SkipMut: state.SkipDocCold}
			text := strings.Repeat("abcde", 400) + "y"
			fresh, want := freshUnits(t, prog, b, text, cold)
			d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: b, Tune: cold})
			if err != nil {
				t.Fatal(err)
			}
			if u, got, _ := documentUnits(d, d.ParseDefaults()); got != want {
				t.Errorf("the mutant whose sites start cold gives %s; from scratch %s", got, want)
			} else if u <= fresh {
				t.Errorf("the mutant whose sites start cold counts %d units, no more than the %d of a parse from scratch", u, fresh)
			}
		})
	}
}

// siteRecordWitnesses are the texts and edits after which a Document whose walks recorded only from a
// visited position, as those of an ordinary parse do, counted more than a parse of the edited text from
// scratch: A ";1" B ";" with A forty "ab" and B k of them, edited to A ";2" B ";". v1 makes the walks
// without values of L reach the positions of the walk of M after the warm walks of the text before;
// c1 reaches them at descending positions through D, each walk taking the suffix of the one before.
// late tells that the mutant whose walks record late still counts more than the parse from scratch:
// c1's excess was the copies of those suffixes, which a Document shares and counts nothing for, so
// c1 holds the reparse to at most the parse from scratch only.
var siteRecordWitnesses = []struct {
	name, grammar string
	k             []int
	late          bool
}{
	{"v1", `@start
rule main = Warm ";" Body ";" !.
rule Warm = (&(L "x") "q" / "ab")*
rule L = ("ab" "")*
rule Body = "1" R1 / "2" R2
rule R1 = &(l:L "x") / "ab" &(l:L "x") / M
rule R2 = &(l:L "x") / "ab" &(l:L "x") / "abab" &(L "x") / "ababab" &(L "x") / "abababab" &(l:L ";") M
rule M = ("ab" "c"?)*`, []int{100, 1000}, true},
	{"c1", `@start
rule main = Warm ";" Body ";" !.
rule Warm = (&(L "x") "q" / "ab")*
rule L = ("ab" "")*
rule Body = "1" R1 / "2" R2
rule R1 = &(l:L "x") / "ab" &(l:L "x") / M
rule R2 = &(l:L "x") / "ab" &(l:L "x") / "abab" &(d:D) M
rule D = "ab" D "!" / L
rule M = ("ab" "c"?)*`, []int{100, 400}, false},
}

// siteRecordWitnessText returns the text of siteRecordWitnesses for k and its edit.
func siteRecordWitnessText(k int) (string, input.TextEdit) {
	return strings.Repeat("ab", 40) + ";1" + strings.Repeat("ab", k) + ";", input.TextEdit{Start: 81, End: 82, Text: "2"}
}

// TestDocumentSiteRecordWitnesses holds the reparse of each witness to at most the units of a parse
// from scratch, with the same result, and the mutant whose Document walks record only from a visited
// position to more where the witness tells so (late).
func TestDocumentSiteRecordWitnesses(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	for _, c := range siteRecordWitnesses {
		prog := mustCompile(t, c.grammar)
		for _, b := range siteRecordBackends {
			for _, k := range c.k {
				t.Run(fmt.Sprintf("%s/%v/%d", c.name, b, k), func(t *testing.T) {
					over := map[int]bool{}
					for _, mut := range []int{0, state.SkipDocLate} {
						tune := state.Tuning{SkipMut: mut}
						text, e := siteRecordWitnessText(k)
						d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: b, Tune: tune})
						if err != nil {
							t.Fatal(err)
						}
						if _, err := d.Parse(); err != nil {
							t.Fatal(err)
						}
						if err := d.Edit(e.Start, e.End, e.Text); err != nil {
							t.Fatal(err)
						}
						fresh, want := freshUnits(t, prog, b, d.Text(), tune)
						u, got, _ := documentUnits(d, d.ParseDefaults())
						if got != want {
							t.Fatalf("mutant %d: reparse gives %s; from scratch %s", mut, got, want)
						}
						if mut == 0 && u > fresh {
							t.Errorf("reparse counts %d units, more than the %d of a parse from scratch", u, fresh)
						}
						over[mut] = u > fresh
					}
					if c.late && !over[state.SkipDocLate] && k == c.k[len(c.k)-1] {
						t.Errorf("the mutant whose walks record from a visited position counts no more than a parse from scratch")
					}
				})
			}
		}
	}
}

// TestDocumentSiteRecordsUnderFreshLimit parses texts whose first Document parse counted more units than
// a parse from scratch before the sites of a Document were hot from the start, under a compute limit of
// the units of the parse from scratch: the first parse, a parse after ResetHistory, one after an
// EditBatch that replaces the whole text and one after an interrupted parse fail on no limit and give
// the result of the parse from scratch.
func TestDocumentSiteRecordsUnderFreshLimit(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	const nested = `@start
rule main = b* $$
rule b = "/*" (b / !"*/" .)* "*/"`
	const text = "/*/*  /*   /*   /*/* /*       /**/   */*/        */ /**/ *//**/  */ */*//* /* /*"
	prog := mustCompile(t, nested)
	for _, b := range siteRecordBackends {
		t.Run(b.String(), func(t *testing.T) {
			fresh, want := freshUnits(t, prog, b, text, state.Tuning{})
			d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: b})
			if err != nil {
				t.Fatal(err)
			}
			o := d.ParseDefaults()
			o.Limits.Compute = fresh
			check := func(step string) uint64 {
				t.Helper()
				u, got, err := documentUnits(d, o)
				var le *runtime.LimitError
				if errors.As(err, &le) || u > fresh || got != want {
					t.Errorf("%s: counts %d with %s under the limit %d; from scratch %s", step, u, got, fresh, want)
				}
				return u
			}
			check("first parse")
			d.ResetHistory()
			check("after ResetHistory")
			if err := d.EditBatch(d.Version(), input.TextEdit{Start: 0, End: len(text), Text: text}); err != nil {
				t.Fatal(err)
			}
			u := check("after EditBatch")
			// A parse after an EditBatch that replaces the whole text reuses nothing, so that half of
			// the units of the last one interrupt the next one.
			if err := d.EditBatch(d.Version(), input.TextEdit{Start: 0, End: len(text), Text: text}); err != nil {
				t.Fatal(err)
			}
			low := o
			low.Limits.Compute = u / 2
			if _, _, err := documentUnits(d, low); !errors.Is(err, runtime.ErrLimit) {
				t.Fatalf("parse under half the units: %v, want a limit error", err)
			}
			check("after an interrupted parse")
		})
	}
}

// twinEntryUnits are the units of the first parse of a Document of codegentest.DocumentTwinEntriesGrammar
// on its text with k copies, the same on every backend, and those of the parse from scratch.
var twinEntryUnits = map[int][2]uint64{20: {309, 562}, 100: {1429, 2642}}

// TestDocumentTwinCallsAnsweredByRuleEntries holds the first parse of a Document of
// codegentest.DocumentTwinEntriesGrammar, and its parse after an edit in the middle, to at most the units
// of a parse from scratch, with the same result: the walk without values takes the record of the walk
// with values, so the calls of the twin of lam after it are answered by the entries of lam. Without
// that answer the first parse counts 738 units at k = 20 against 562 from scratch, and 3,618 at k = 100
// against 2,642.
func TestDocumentTwinCallsAnsweredByRuleEntries(t *testing.T) {
	if !state.BudgetControlsEnabled {
		t.Skip("built without budget controls")
	}
	prog := mustCompile(t, codegentest.DocumentTwinEntriesGrammar)
	for _, b := range siteRecordBackends {
		t.Run(b.String(), func(t *testing.T) {
			for _, k := range []int{20, 100} {
				text := codegentest.DocumentTwinEntriesText(k)
				fresh, want := freshUnits(t, prog, b, text, state.Tuning{})
				d, err := prog.NewDocumentWith("main", text, ParseOptions{Backend: b})
				if err != nil {
					t.Fatal(err)
				}
				u, got, _ := documentUnits(d, d.ParseDefaults())
				if u > fresh || got != want {
					t.Errorf("k=%d: first parse counts %d with %s; from scratch %d with %s", k, u, got, fresh, want)
				}
				if pin, ok := twinEntryUnits[k]; !ok || pin != [2]uint64{u, fresh} {
					t.Errorf("k=%d: first parse counts %d and the parse from scratch %d; want %v", k, u, fresh, pin)
				}
				mid := 10 * (k / 2)
				if err := d.Edit(mid, mid+10, "abcdefghij"); err != nil {
					t.Fatal(err)
				}
				fresh, want = freshUnits(t, prog, b, d.Text(), state.Tuning{})
				u, got, _ = documentUnits(d, d.ParseDefaults())
				if u > fresh || got != want {
					t.Errorf("k=%d: reparse counts %d with %s; from scratch %d with %s", k, u, got, fresh, want)
				}
			}
		})
	}
}
