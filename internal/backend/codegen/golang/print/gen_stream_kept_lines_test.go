package print_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// TestGeneratedStreamKeptLineStarts checks on generated Go streams what TestStreamKeptLineStarts checks
// on the engine's: the line starts that a stream keeps below its base number those of
// StreamFarthestCases, the same however the reader splits the input, their memory count is
// lineStartBytes each, and the error is that of the batch parse. The copy of the input that converts
// offsets below the floor in code points has the same length for every split.
func TestGeneratedStreamKeptLineStarts(t *testing.T) {
	t.Parallel()
	for _, bad := range streamKeptLinesGo(t) {
		t.Error(bad)
	}
}

// streamKeptLinesGo generates the streams of StreamFarthestCases against a library that reports what
// the first commit keeps, runs them, and returns how they break the agreement.
func streamKeptLinesGo(t *testing.T) []string {
	t.Helper()
	goBin := skipRunsGoBin(t)
	codegentest.NeedsBudgetControls(t)
	patch, check := codegentest.GoLibPatch(t, func(name, src string) string {
		if name != "stream.go" {
			return src
		}
		const end = "\t\ts.prefix.reset(string(s.bs[:s.lowTo]))\n\t}\n}\n"
		if strings.Count(src, end) != 1 {
			t.Fatalf("runtime anchor changed: %q", end)
		}
		return strings.Replace(src, end, strings.TrimSuffix(end, "}\n")+"\tif KeptHook != nil {\n\t\twindow, kept, bytes := p.streamLineStarts()\n\t\tKeptHook(window, kept, bytes, len(s.prefix.src))\n\t}\n}\n", 1)
	})
	lib := codegentest.LibCopyWith(t, patch, map[string]string{"zz_hooks.go": "package libgo\n\nvar KeptHook func(window, kept int, bytes uint64, copied int)\n"})
	check()
	dir := t.TempDir()
	var imports, cases strings.Builder
	for i, c := range codegentest.StreamFarthestCases {
		g, err := parseTest(c.Src)
		if err != nil {
			t.Fatal(err)
		}
		pkg := "g" + strconv.Itoa(i)
		codegentest.GeneratePackageIn(t, dir, "kept", pkg, g, common.GenOptions{Start: "main", Stream: true})
		fmt.Fprintf(&imports, "\t%s \"kept/%s\"\n", pkg, pkg)
		for j, in := range c.Inputs {
			fmt.Fprintf(&cases, "\trun(%d, %d, %q, func(s string, opts ...sxirruntime.ParseOption) error { _, err := %s.Parse(s, opts...); return err }, func(r io.Reader, opts ...sxirruntime.ParseOption) error { return %s.ParseStream(r, func(%s.Node) error { return nil }, opts...) })\n",
				i, j, in, pkg, pkg, pkg)
		}
	}
	main := strings.NewReplacer("IMPORTS", imports.String(), "CASES", cases.String()).Replace(streamKeptLinesConsumer)
	for name, content := range map[string]string{
		"go.mod":  codegentest.GoModAt("kept", lib),
		"main.go": main,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := childexec.Command(goBin, "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), codegentest.GoFlagsEnv, "GOTOOLCHAIN=local")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go run: %v\n%s", err, out)
	}
	var bad []string
	results := 0
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if f[0] != "kept" || len(f) != 5 {
			bad = append(bad, strings.TrimSpace(line))
			continue
		}
		results++
		c, _ := strconv.Atoi(f[1])
		in, _ := strconv.Atoi(f[2])
		unit, _ := strconv.Atoi(f[3])
		kept, _ := strconv.Atoi(f[4])
		if want := codegentest.StreamFarthestCases[c].Kept[in][unit]; kept != want {
			bad = append(bad, fmt.Sprintf("case %d input %d unit %d: the stream keeps %d line starts below its base, want %d", c, in, unit, kept, want))
		}
	}
	want := 0
	for _, c := range codegentest.StreamFarthestCases {
		want += 2 * len(c.Inputs)
	}
	if results != want {
		bad = append(bad, fmt.Sprintf("%d results, want %d\n%s", results, want, out))
	}
	return bad
}

// streamKeptLinesConsumer parses each input of the cases, each generated as package g<i>, in both
// units, as a batch and as a stream read 1, 3 and all bytes at a time. For each it prints "kept",
// the case, the input, the unit (0 code points, 1 bytes) and the line starts kept below the base, and
// a line for each disagreement: between the splits, with the batch error, or with the memory count of
// lineStartBytes per line start.
const streamKeptLinesConsumer = `package main

import (
	"errors"
	"fmt"
	"io"

	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/input"
	sxirrt "syntaxir.dev/sxir/pkg/runtime/libgo"
	"syntaxir.dev/sxir/pkg/runtime/value"
IMPORTS)

type chunkReader struct {
	s    string
	size int
}

func (r *chunkReader) Read(b []byte) (int, error) {
	if r.s == "" {
		return 0, io.EOF
	}
	n := copy(b[:min(len(b), r.size)], r.s)
	r.s = r.s[n:]
	return n, nil
}

func run(c, in int, s string, batch func(string, ...sxirruntime.ParseOption) error, stream func(io.Reader, ...sxirruntime.ParseOption) error) {
	for u, unit := range []input.PositionUnit{input.CodePoints, input.Bytes} {
		opts := []sxirruntime.ParseOption{sxirruntime.WithUnit(unit)}
		var want *value.SyntaxError
		if err := batch(s, opts...); !errors.As(err, &want) {
			fmt.Printf("case %d input %d unit %d: batch error %v\n", c, in, u, err)
			continue
		}
		kept, copied := -1, -1
		for _, size := range []int{1, 3, len(s)} {
			calls := 0
			var k, cp int
			sxirrt.KeptHook = func(window, n int, bytes uint64, copy int) {
				calls++
				k, cp = n, copy
				if bytes != uint64(window+n)*8 {
					fmt.Printf("case %d input %d unit %d size %d: %d line starts counted as %d bytes\n", c, in, u, size, window+n, bytes)
				}
			}
			err := stream(&chunkReader{s, size}, opts...)
			var got *value.SyntaxError
			switch {
			case !errors.As(err, &got):
				fmt.Printf("case %d input %d unit %d size %d: stream error %v\n", c, in, u, size, err)
			case got.Pos != want.Pos || got.Line != want.Line || got.Col != want.Col:
				fmt.Printf("case %d input %d unit %d size %d: stream error at %d:%d:%d, batch at %d:%d:%d\n", c, in, u, size, got.Pos, got.Line, got.Col, want.Pos, want.Line, want.Col)
			case calls != 1:
				fmt.Printf("case %d input %d unit %d size %d: %d first commits\n", c, in, u, size, calls)
			case kept >= 0 && (k != kept || cp != copied):
				fmt.Printf("case %d input %d unit %d size %d: keeps %d line starts and copies %d bytes, %d and %d at the earlier splits\n", c, in, u, size, k, cp, kept, copied)
			}
			kept, copied = k, cp
		}
		fmt.Printf("kept %d %d %d %d\n", c, in, u, kept)
	}
}

func main() {
CASES}
`
