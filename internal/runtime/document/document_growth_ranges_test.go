package document_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/driver/entry"
	"syntaxir.dev/sxir/internal/runtime/document"
	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/internal/testing/enginetest"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
)

// The memo of a Document records, for each result, the input that its evaluation examined, which
// decides its reuse after an edit. In a context of growths, results are compared by value alone, so
// a growing result can stand for an equal one that examined more: the shared result keeps the hull
// of both ranges (spec/runtime/documents.md, Reuse Model). These tests check the recorded ranges
// against the parse that reuses nothing in a context (ContextMemoOff), whose results are evaluated
// where they are used: the memo of the two Documents must be the same after every parse.

// growthRangesLimits bounds the parses of random grammars, which may grow without end.
var growthRangesLimits = sxirruntime.Limits{Compute: 1 << 22, Memory: sxirruntime.Unlimited, Depth: 1 << 12}

// growthRangesWitnesses are grammars and texts whose memo records less than the reference's after
// the first parse when a part of the recording of ranges is left out (control): the hull of the
// ranges of a growing result shared by an equal result of a later step, or the touch of the current
// ranges of the growing results and outcomes that a reused result compared.
var growthRangesWitnesses = []struct {
	name, src, text string
	control         int
}{
	{"hull", "@start\nrule main = R0 !.\nrule R0 = R3 &R2 / R1 / \"c\"\nrule R1 = R2 \"a\"? / &R3 / \"c\"\n" +
		"rule R2 = &R1 \"c\" \"b\"? / R1 / R3 \"c\" / \"a\"\nrule R3 = R1 R0 R1 / &R2 / R3 \"b\" \"d\" / \"b\"\n", "cbbadc", state.CtxNoHull},
	{"hull longer text", "@start\nrule main = R0 !.\nrule R0 = R3 &R2 / R1 / \"c\"\nrule R1 = R2 \"a\"? / &R3 / \"c\"\n" +
		"rule R2 = &R1 \"c\" \"b\"? / R1 / R3 \"c\" / \"a\"\nrule R3 = R1 R0 R1 / &R2 / R3 \"b\" \"d\" / \"b\"\n", "cbacadddcabda", state.CtxNoHull},
	{"touch", "@start\nrule main = R0 !.\nrule R0 = R3 \"d\" &R0 / R0 / \"d\"\nrule R1 = &(R1 \"c\") &(R0 \"a\") / \"b\"\n" +
		"rule R2 = &(R3 \"c\") &R3 R0 / R1 R3 &R0 / \"c\"\nrule R3 = &(R2 \"d\") &R0 &R2 / R2 R1 / R1 R1 \"a\"? / \"c\"\n", "babbadacd", state.CtxNoCompareTouch},
	{"touch shorter text", "@start\nrule main = R0 !.\nrule R0 = R3 \"d\" &R0 / R0 / \"d\"\nrule R1 = &(R1 \"c\") &(R0 \"a\") / \"b\"\n" +
		"rule R2 = &(R3 \"c\") &R3 R0 / R1 R3 &R0 / \"c\"\nrule R3 = &(R2 \"d\") &R0 &R2 / R2 R1 / R1 R1 \"a\"? / \"c\"\n", "bbcbaa", state.CtxNoCompareTouch},
	{"touch five rules", "@start\nrule main = R0 !.\nrule R0 = R0 &(R3 \"b\") / &R1 R1 / R1 \"a\"? / \"d\"\nrule R1 = R4 / R2 / \"a\"\n" +
		"rule R2 = \"b\" &(R0 \"b\") / R3 / \"c\"\nrule R3 = R4 \"b\" / R1 \"c\"? R4 / R3 \"d\"? / \"b\"\nrule R4 = &(R3 \"c\") R0 \"c\" / \"d\"\n", "daaabd", state.CtxNoCompareTouch},
}

// memoRanges lists the entries of the memo of d with what decides their reuse.
func memoRanges(d *document.Document) string {
	var b strings.Builder
	d.Memo().EachAt(func(pos int, e *state.MemoEntry) {
		fmt.Fprintf(&b, "%d rule %d/%d ok=%v end=%d examined=%d from=%d far=%d growing=%v\n", pos, e.Rule, e.Min, e.Ok, e.End, e.Examined, e.From, e.Far, e.Growing)
	})
	return b.String()
}

// growthRangesEdit is an edit of a Document.
type growthRangesEdit struct {
	start, end int
	text       string
}

// growthRangesDiff parses a Document of text with prog over the edits on backend b, with the test-only
// settings tune, and the same with ContextMemoOff, and returns the first parse after which their memo
// differs, or "".
func growthRangesDiff(t *testing.T, prog *Program, text string, edits []growthRangesEdit, b Backend, tune state.Tuning) string {
	t.Helper()
	run := func(o ParseOptions) []string {
		o.Backend, o.Limits = b, growthRangesLimits
		d, err := prog.NewDocumentWith("main", text, o)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for i := 0; ; i++ {
			_, err := d.ParseWith(o)
			out = append(out, fmt.Sprintf("%q: %v\n%s", d.Text(), err, memoRanges(d)))
			if i == len(edits) {
				return out
			}
			if err := d.Edit(edits[i].start, edits[i].end, edits[i].text); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, want := run(ParseOptions{Tune: tune}), run(ParseOptions{ContextMemoOff: true})
	for i := range want {
		if got[i] != want[i] {
			return fmt.Sprintf("after parse %d:\nDocument memo\n%s\nreference memo\n%s", i, got[i], want[i])
		}
	}
	return ""
}

func TestDocumentGrowthRangesMatchReference(t *testing.T) {
	for _, w := range growthRangesWitnesses {
		t.Run(w.name, func(t *testing.T) {
			prog := mustCompile(t, w.src)
			for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
				if d := growthRangesDiff(t, prog, w.text, nil, b, state.Tuning{}); d != "" {
					t.Errorf("%v: %s", b, d)
				}
				if growthRangesDiff(t, prog, w.text, nil, b, state.Tuning{MemoMut: w.control}) == "" {
					t.Errorf("%v: the control records the reference's ranges", b)
				}
			}
		})
	}
}

// growthRangesSearch parses Documents of random grammars of 2 to rules+1 mutually left-recursive rules
// with lookaheads, from seed on, with texts of 3 to text+2 characters over random edits, and returns
// the first whose memo differs from the reference's.
func growthRangesSearch(t *testing.T, seed uint64, grammars, rules, text int, b Backend, tune state.Tuning) string {
	t.Helper()
	r := rand.New(rand.NewPCG(seed, 11))
	maxText := text
	randText := func(n int) string {
		s := make([]byte, n)
		for i := range s {
			s[i] = "abcd"[r.IntN(4)]
		}
		return string(s)
	}
	lit := func() string { return fmt.Sprintf("%q", randText(1)) }
	for range grammars {
		nr := 2 + r.IntN(rules)
		ref := func() string { return fmt.Sprintf("R%d", r.IntN(nr)) }
		item := func() string {
			switch k := r.IntN(14); {
			case k < 5:
				return lit()
			case k < 9:
				return ref()
			case k < 11:
				return "&" + ref()
			case k < 12:
				return "&(" + ref() + " " + lit() + ")"
			case k < 13:
				return "!" + ref()
			default:
				return lit() + "?"
			}
		}
		var src strings.Builder
		src.WriteString("@start\nrule main = R0 !.\n")
		for i := range nr {
			var alts []string
			for range 1 + r.IntN(3) {
				first := item()
				if r.IntN(4) > 0 {
					first = ref()
				}
				its := []string{first}
				for range r.IntN(3) {
					its = append(its, item())
				}
				alts = append(alts, strings.Join(its, " "))
			}
			alts = append(alts, lit())
			fmt.Fprintf(&src, "rule R%d = %s\n", i, strings.Join(alts, " / "))
		}
		g, err := enginetest.Parse(src.String())
		if err != nil {
			continue
		}
		prog, err := entry.Compile(g, entry.Options{})
		if err != nil {
			continue
		}
		for range 3 {
			t0 := randText(3 + r.IntN(maxText))
			var edits []growthRangesEdit
			n := len(t0)
			for range 6 {
				s := r.IntN(n + 1)
				e := s + min(r.IntN(n-s+1), 2)
				x := randText(r.IntN(3))
				edits = append(edits, growthRangesEdit{s, e, x})
				n += len(x) - (e - s)
			}
			if d := growthRangesDiff(t, prog, t0, edits, b, tune); d != "" {
				return fmt.Sprintf("%s\ntext %q, edits %v\n%s", src.String(), t0, edits, d)
			}
		}
	}
	return ""
}

func TestDocumentGrowthRangesRandom(t *testing.T) {
	for _, b := range []Backend{Closure, Bytecode, BytecodeIterative} {
		if d := growthRangesSearch(t, 1, 1000, 3, 12, b, state.Tuning{}); d != "" {
			t.Errorf("%v: %s", b, d)
		}
	}
}
