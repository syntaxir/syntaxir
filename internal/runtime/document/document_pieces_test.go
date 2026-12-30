package document_test

import (
	"fmt"
	"strings"
	"testing"

	. "syntaxir.dev/sxir/internal/runtime/engine"
	"syntaxir.dev/sxir/internal/runtime/nodes"
	"syntaxir.dev/sxir/internal/runtime/state"
	"syntaxir.dev/sxir/pkg/runtime/input"
)

func TestDocumentPiecesCodePointNormalizationAndNodeText(t *testing.T) {
	program := mustCompile(t, `rule main Word = ([a-z]+ $$) #atomic
type Word = node[string]`)
	prefix := strings.Repeat("x", state.DocumentPieceMinSize)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		t.Run(backend.String(), func(t *testing.T) {
			doc, err := program.NewDocumentWith("main", prefix+"abef", ParseOptions{Backend: backend})
			if err != nil {
				t.Fatal(err)
			}
			if state.DocumentPieceInput && doc.Input().Pieces == nil {
				t.Fatal("expected piece storage")
			}
			if err := doc.Edit(len(prefix)+2, len(prefix)+2, "cd"); err != nil {
				t.Fatal(err)
			}
			old, err := doc.Parse()
			if err != nil || nodes.D(nodes.Stored(old)).Text() != prefix+"abcdef" {
				t.Fatalf("cross-piece node text: %v, %v", old, err)
			}
			if err := doc.Edit(0, 0, "z"); err != nil {
				t.Fatal(err)
			}
			if _, err := doc.Parse(); err != nil || nodes.D(nodes.Stored(old)).Text() != prefix+"abcdef" {
				t.Fatalf("retained node text changed: %v, %v", old, err)
			}
		})
	}

	invalid := mustCompile(t, `rule main = "x"* "��" $$`)
	doc, err := invalid.NewDocument("main", prefix+"\xc3")
	if err != nil {
		t.Fatal(err)
	}
	if state.DocumentPieceInput && doc.Input().Pieces == nil {
		t.Fatal("expected piece storage")
	}
	if err := doc.Edit(len(prefix)+1, len(prefix)+1, "\xa9"); err != nil {
		t.Fatal(err)
	}
	if got := doc.Text(); got != prefix+"��" {
		t.Fatalf("code-point pieces re-decoded across edit: %x", got)
	}
	got, err := doc.Parse()
	want, werr := invalid.ParseWith("main", prefix+"��", ParseOptions{})
	if resultJSON(got, err) != resultJSON(want, werr) {
		t.Fatal(fmt.Sprintf("normalized parse: got %s, want %s", resultJSON(got, err), resultJSON(want, werr)))
	}
}

func TestDocumentPiecesCompactionPreservesEarlierNodeText(t *testing.T) {
	if !state.DocumentPieceInput {
		t.Skip("piece storage is disabled")
	}
	program := mustCompile(t, `rule main Word = ([a-z]+ $$) #atomic
type Word = node[string]`)
	initial := strings.Repeat("a", state.DocumentPieceMinSize)
	for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		t.Run(unit.String(), func(t *testing.T) {
			doc, err := program.NewDocumentWith("main", initial, ParseOptions{Unit: unit})
			if err != nil {
				t.Fatal(err)
			}
			old, err := doc.Parse()
			if err != nil || nodes.D(nodes.Stored(old)).Text() != initial {
				t.Fatalf("initial parse: %v, %v", old, err)
			}
			for range 512 {
				pos := doc.Input().Loaded()
				if err := doc.Edit(pos, pos, "a"); err != nil {
					t.Fatal(err)
				}
			}
			// The pieces next to an edit merge while they are short, so the text of 4,608 positions has at
			// most three.
			if got := len(doc.Input().Pieces.Parts); got > 3 {
				t.Fatalf("expected at most 3 pieces after 512 edits, got %d", got)
			}
			current, err := doc.Parse()
			if err != nil || nodes.D(nodes.Stored(current)).Text() != strings.Repeat("a", state.DocumentPieceMinSize+512) {
				t.Fatalf("post-compaction parse: %v, %v", current, err)
			}
			if nodes.D(nodes.Stored(old)).Text() != initial {
				t.Fatalf("retained node text changed: %q", nodes.D(nodes.Stored(old)).Text())
			}
		})
	}
}

func TestDocumentPiecesCrossBoundaryParsing(t *testing.T) {
	prefix := strings.Repeat("x", state.DocumentPieceMinSize)
	for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
		t.Run(backend.String(), func(t *testing.T) {
			program := mustCompile(t, `rule main = "x"* "aé" "b" $$`)
			doc, err := program.NewDocumentWith("main", prefix+"a\xc3b", ParseOptions{Backend: backend, Unit: input.Bytes})
			if err != nil {
				t.Fatal(err)
			}
			if state.DocumentPieceInput && doc.Input().Pieces == nil {
				t.Fatal("expected piece storage")
			}
			if err := doc.Edit(len(prefix)+2, len(prefix)+2, "\xa9"); err != nil {
				t.Fatal(err)
			}
			if got := doc.Text(); got != prefix+"aéb" {
				t.Fatalf("joined text: %x", got)
			}
			if err := doc.Edit(len(prefix)+2, len(prefix)+2, "x"); err == nil {
				t.Fatal("accepted an edit inside a rune spanning pieces")
			}
			got, err := doc.Parse()
			want, werr := program.ParseWith("main", prefix+"aéb", ParseOptions{Backend: backend, Unit: input.Bytes})
			if resultJSON(got, err) != resultJSON(want, werr) {
				t.Fatalf("cross-piece literal: got %s, want %s", resultJSON(got, err), resultJSON(want, werr))
			}
		})
	}
}

func TestDocumentPiecesSmallDocumentPromotion(t *testing.T) {
	program := mustCompile(t, `rule main = [a-z]+ $$`)
	for _, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		for _, backend := range []Backend{Closure, Bytecode, BytecodeIterative} {
			t.Run(unit.String()+"/"+backend.String(), func(t *testing.T) {
				initial := strings.Repeat("a", state.DocumentPieceMinSize-1)
				opts := ParseOptions{Unit: unit, Backend: backend}
				doc, err := program.NewDocumentWith("main", initial, opts)
				if err != nil {
					t.Fatal(err)
				}
				if doc.Input().Pieces != nil {
					t.Fatal("small Document unexpectedly uses piece storage")
				}
				if _, err := doc.Parse(); err != nil {
					t.Fatalf("initial flat parse: %v", err)
				}
				if err := doc.Edit(len(initial), len(initial), "b"); err != nil {
					t.Fatal(err)
				}
				if state.DocumentPieceInput && doc.Input().Pieces == nil {
					t.Fatal("Document did not promote at threshold")
				}
				got, err := doc.Parse()
				want, werr := program.ParseWith("main", initial+"b", opts)
				if resultJSON(got, err) != resultJSON(want, werr) {
					t.Fatalf("promoted parse: got %s, want %s", resultJSON(got, err), resultJSON(want, werr))
				}
			})
		}
	}

	invalid := mustCompile(t, `rule main = "a"* "b"? "�" $$`)
	initial := strings.Repeat("a", state.DocumentPieceMinSize-2) + "\xff"
	doc, err := invalid.NewDocument("main", initial)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := doc.Parse(); err != nil {
		t.Fatalf("initial invalid UTF-8 parse: %v", err)
	}
	if err := doc.Edit(state.DocumentPieceMinSize-2, state.DocumentPieceMinSize-2, "b"); err != nil {
		t.Fatal(err)
	}
	got, err := doc.Parse()
	want, werr := invalid.ParseWith("main", strings.Repeat("a", state.DocumentPieceMinSize-2)+"b�", ParseOptions{})
	if resultJSON(got, err) != resultJSON(want, werr) {
		t.Fatalf("promoted invalid UTF-8 parse: got %s, want %s", resultJSON(got, err), resultJSON(want, werr))
	}

	// The decision uses logical code points, not UTF-8 byte length.
	wide := strings.Repeat("é", state.DocumentPieceMinSize/2)
	doc, err = program.NewDocumentWith("main", wide, ParseOptions{Unit: input.CodePoints})
	if err != nil {
		t.Fatal(err)
	}
	if doc.Input().Pieces != nil {
		t.Fatal("byte length alone selected pieces for a small code-point Document")
	}
}
