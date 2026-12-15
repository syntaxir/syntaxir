package print_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// SXIR_TYPED_CHUNK_DIR retains both generated paths for paired allocation
// measurements. Normal test runs remove the fixtures automatically.
func TestGeneratedTypedChunkOwnership(t *testing.T) {
	t.Parallel()
	codegentest.EachMode(t, testGeneratedTypedChunkOwnership)
}

func testGeneratedTypedChunkOwnership(t *testing.T) {
	if testing.Short() {
		t.Skip("builds generated code")
	}
	g, err := parseTest(`type Token = { Text string }
type Item = { Token Token }
type Group = { Items []Item }
type Root = { Groups []Group; Missing *Group }
rule main = gs:group* $$ => Root{Groups: $gs.Value}
rule group = "[" xs:item* "]" => Group{Items: $xs.Value}
rule item = x:token => Item{Token: $x}
rule token Token = t:("é") #atomic => Token{Text: text($t)}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, conv := range []bool{false, true} {
		for _, variant := range typedAllocatorControls {
			t.Run(strconv.FormatBool(conv)+"/"+variant.name, func(t *testing.T) {
				code, err := codegentest.GenerateCode(t, g, common.GenOptions{Package: "chunks", Start: "main", Types: true, NoOpt: slices.Concat(codegentest.ConvertIf(conv), codegentest.NoOptIf(variant.objects, "typed-object-slabs"), codegentest.NoOptIf(variant.lists, "typed-list-slabs"), codegentest.NoOptIf(variant.legacy, "typed-output-bootstrap"))})
				if err != nil {
					t.Fatal(err)
				}
				dir := os.Getenv("SXIR_TYPED_CHUNK_DIR")
				if dir == "" {
					dir = t.TempDir()
				} else {
					dir = filepath.Join(dir, strconv.FormatBool(conv))
					if variant.name != "slabs" {
						dir = filepath.Join(dir, variant.name)
					}
					if err := os.MkdirAll(dir, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				for name, data := range map[string][]byte{
					"parser.go": code, "chunks_test.go": []byte(typedChunksFixture), "go.mod": []byte(codegentest.GoMod("chunks")),
				} {
					if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				cmd := childexec.Command("go", "test", "-count=1", "-run", "^TestChunk")
				cmd.Dir = dir
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("generated chunk ownership: %v\n%s", err, out)
				}
			})
		}
	}
}

const typedChunksFixture = `package chunks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestChunkValues(t *testing.T) {
	for _, unit := range []PositionUnit{CodePoints, Bytes} {
		empty, err := ParseValue("", WithUnit(unit))
		if err != nil || empty == nil || empty.Groups == nil || len(empty.Groups) != 0 { t.Fatal("empty root list") }
		for _, count := range []int{0, 1, 7, 8, 9, 23, 24, 25, 55, 56, 57, 63, 64, 65, 119, 120, 121, 255, 256, 257, 511, 512, 513, 1025} {
			// Several lists exhaust a partial chunk; empty and exact-size large
			// lists exercise the other list-allocation paths in the same parse.
			input := strings.Repeat("["+strings.Repeat("é", count)+"]", 3)+"[]"
			v, err := ParseValue(input, WithUnit(unit))
			if err != nil { t.Fatal(err) }
			if v.Missing != nil || len(v.Groups) != 4 { t.Fatal("root fields") }
			seen := map[*Token]bool{}
			items := map[*Item]bool{}
			width := 1
			if unit == Bytes { width = 2 }
			if v.Start != 0 || int(v.End) != 3*(count*width+2)+2 { t.Fatal("root span") }
			for j, group := range v.Groups {
				n := count
				if j == 3 { n = 0 }
				if int(group.Start) != j*(count*width+2) || int(group.End) != int(group.Start)+n*width+2 { t.Fatal("group span") }
				if group.Items == nil || len(group.Items) != n || cap(group.Items) != n { t.Fatal("list extent") }
				for i, item := range group.Items {
					if item == nil || items[item] { t.Fatal("item pointer reused") }
					items[item] = true
					x := item.Token
					start := j*(count*width+2)+1+i*width
					if x == nil || seen[x] || x.Text != "é" || int(x.Start) != start || int(x.End) != start+width || int(item.Start) != start || int(item.End) != start+width { t.Fatalf("count%d group%d item%d: %+v", count, j, i, item) }
					seen[x] = true
				}
			}
			before, err := json.Marshal(v)
			if err != nil { t.Fatal(err) }
			// A caller's append must not overwrite the following returned list.
			original := v.Groups[0].Items
			_ = append(original, &Item{})
			if _, err := ParseValue("[", WithUnit(unit)); err == nil { t.Fatal("invalid input accepted") }
			if _, err := ParseValue("[é]", WithUnit(unit)); err != nil { t.Fatal(err) }
			after, err := json.Marshal(v)
			if err != nil || !bytes.Equal(before, after) { t.Fatal("retained result changed after append or later parse") }
		}
	}
}

func BenchmarkChunkParseValue(b *testing.B) {
	for _, count := range []int{1, 24, 257, 1025} {
		input := strings.Repeat("["+strings.Repeat("é", count)+"]", 3)+"[]"
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			b.SetBytes(int64(len(input)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := ParseValue(input); err != nil { b.Fatal(err) }
			}
		})
	}
}
`
