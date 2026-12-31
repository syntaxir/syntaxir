package common_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/childexec"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// hashSecretGrammar returns a grammar that calls the rule r at the end of the text under as many keys as
// the text has numbers, each evaluated inside a lookahead. With walks, r walks a run site that is keyed
// by the variable, from every position of the x at the end.
func hashSecretGrammar(walks bool) string {
	var digits []string
	for i := range 10 {
		digits = append(digits, fmt.Sprintf("\"%d\" {v := v * 10 + %d}", i, i))
	}
	r := `{v != -7} "."`
	if walks {
		r = `({v != -7} "x")* "y" / ({v != -7} "x")* "."`
	}
	return "var v int = 0\n@start\nrule main = y* r $$\nrule y = &({v := 0} (" + strings.Join(digits, " / ") +
		")+ \",\" (num \",\")* r) num \",\"\nrule r = " + r + "\nrule num = [0-9]+\n"
}

// hashSecretText returns a text of hashSecretGrammar with 80 keys, more than a lookup walks without an
// index.
func hashSecretText(walks bool) string {
	var text strings.Builder
	for i := range 80 {
		fmt.Fprintf(&text, "%d,", i+1)
	}
	if walks {
		text.WriteString(strings.Repeat("x", 40))
	}
	return text.String() + "."
}

// TestGeneratedParsersHideTheHashSecret checks that the outcomes, the units, the Memory that they need
// and the statistics of the parses of a generated Document, in Go, in typed Go and in TypeScript, are the
// same under two secrets and under one that gives every key one hash, and in TypeScript also where the
// host has no source of random numbers or refuses to draw one.
func TestGeneratedParsersHideTheHashSecret(t *testing.T) {
	t.Parallel()
	codegentest.NeedsBudgetControls(t)
	if testing.Short() {
		t.Skip("builds generated code")
	}
	same := func(t *testing.T, names []string, run func(name string) string) {
		want := run(names[0])
		if n := strings.Count(want, "\n"); n < 4 {
			t.Fatalf("under the secret %s:\n%s", names[0], want)
		}
		for _, name := range names[1:] {
			if got := run(name); got != want {
				t.Errorf("under the secret %s the parses report\n%s\nwant\n%s", name, got, want)
			}
		}
	}
	for _, walks := range []bool{false, true} {
		src, text := hashSecretGrammar(walks), hashSecretText(walks)
		t.Run(fmt.Sprintf("go/walks=%v", walks), func(t *testing.T) {
			t.Parallel()
			// The library draws the numbers of its secret from a function that the program sets.
			const draw = "\treturn &hashSecret{rand.Uint64N(hashPrime), rand.Uint64N(hashPrime), rand.Uint64N(hashPrime), rand.Uint64N(hashPrime)}\n}\n"
			lib := codegentest.LibCopyWith(t, func(name, src string) string {
				if name != "memo_index.go" {
					return src
				}
				if !strings.Contains(src, draw) {
					t.Errorf("%s does not draw the secret as %q", name, draw)
				}
				return strings.Replace(src, draw, "\treturn &hashSecret{DrawForTest(), DrawForTest(), DrawForTest(), DrawForTest()}\n}\n\n"+
					"// DrawForTest draws a number of the secret.\nvar DrawForTest = func() uint64 { return rand.Uint64N(hashPrime) }\n", 1)
			}, nil)
			dir := t.TempDir()
			write := func(name, s string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			write("go.mod", codegentest.GoModAt("hashsecret", lib))
			g, err := parseTest(src)
			if err != nil {
				t.Fatal(err)
			}
			codegentest.GeneratePackageIn(t, dir, "hashsecret", "node", g, common.GenOptions{Start: "main", Document: true, Lib: common.LibImport})
			codegentest.GeneratePackageIn(t, dir, "hashsecret", "typed", g, common.GenOptions{Start: "main", Document: true, Types: true, Lib: common.LibImport})
			write("text", text)
			write("main.go", hashSecretMain)
			bin := filepath.Join(dir, "main.exe")
			build := childexec.Command("go", "build", "-o", bin, ".")
			build.Dir = dir
			build.Env = append(os.Environ(), "GOFLAGS="+codegentest.WithWitnessTag("-mod=mod -trimpath"), "GOTOOLCHAIN=local")
			if out, err := build.CombinedOutput(); err != nil {
				t.Fatalf("go build: %v\n%s", err, out)
			}
			same(t, []string{"12345678901234567", "98765432109876543", "0"}, func(name string) string {
				cmd := childexec.Command(bin, name)
				cmd.Dir = dir
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%v\n%s", err, out)
				}
				return string(out)
			})
		})
		t.Run(fmt.Sprintf("ts/walks=%v", walks), func(t *testing.T) {
			t.Parallel()
			tooltest.RequireNode(t)
			g, err := parseTest(src)
			if err != nil {
				t.Fatal(err)
			}
			cryptos := map[string]string{
				"counting": "{ getRandomValues(a: Uint32Array) { a[0] = (n = Math.imul(n, 1664525) + 1013904223); return a; } }",
				"zero":     "{ getRandomValues(a: Uint32Array) { a[0] = 0; return a; } }",
				"host":     "globalThis.crypto",
				"none":     "undefined",
				"refusing": `{ getRandomValues() { throw new Error("no random numbers"); } }`,
			}
			same(t, []string{"counting", "zero", "host", "none", "refusing"}, func(name string) string {
				script := strings.NewReplacer("CRYPTO", cryptos[name], "TEXT", fmt.Sprintf("%q", text)).Replace(hashSecretTS)
				return codegentest.RunTSGrammarScriptWith(t, g, script, common.GenOptions{Start: "main", Document: true})
			})
		})
	}
}

// hashSecretMain reports what the parses of a session of each package count: from scratch, after an edit
// in the middle and after one that deletes the last number, and the least Memory limit that they need.
const hashSecretMain = `package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"hashsecret/node"
	"hashsecret/typed"
	sxirruntime "syntaxir.dev/sxir/pkg/runtime"
	"syntaxir.dev/sxir/pkg/runtime/libgo"
)

type document struct {
	edit  func(start, end int, text string) error
	parse func(...sxirruntime.ParseOption) error
	stats func() sxirruntime.ParseStats
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	seed, err := strconv.ParseUint(os.Args[1], 10, 60)
	must(err)
	libgo.DrawForTest = func() uint64 { seed = seed * 48271 % (1<<61 - 1); return seed }
	b, err := os.ReadFile("text")
	must(err)
	text := string(b)
	last := strings.LastIndex(text, ",") + 1
	for _, pkg := range []struct {
		name string
		open func() document
	}{
		{"node", func() document {
			d, err := node.NewDocument(text)
			must(err)
			return document{d.Edit, func(o ...sxirruntime.ParseOption) error { _, err := d.Parse(o...); return err }, d.Stats}
		}},
		{"typed", func() document {
			d, err := typed.NewDocument(text)
			must(err)
			return document{d.Edit, func(o ...sxirruntime.ParseOption) error { _, err := d.ParseValue(o...); return err }, d.Stats}
		}},
	} {
		session := func(memory uint64) (seen []string, err error) {
			d := pkg.open()
			for i := range 3 {
				switch i {
				case 1:
					must(d.edit(100, 101, "7"))
				case 2:
					must(d.edit(last-3, last, ""))
				}
				var units uint64
				if err := d.parse(sxirruntime.WithComputeReport(&units), sxirruntime.WithLimits(sxirruntime.Limits{Memory: memory})); err != nil {
					return nil, err
				}
				seen = append(seen, fmt.Sprintf("%s: %d units, %+v", pkg.name, units, d.stats()))
			}
			return seen, nil
		}
		seen, err := session(sxirruntime.Unlimited)
		must(err)
		lo, hi := uint64(0), uint64(1<<32)
		for hi-lo > 1 {
			mid := lo + (hi-lo)/2
			_, err := session(mid)
			var limit *sxirruntime.LimitError
			if err == nil {
				hi = mid
			} else if errors.As(err, &limit) && limit.Kind == sxirruntime.LimitMemory {
				lo = mid
			} else {
				panic(err)
			}
		}
		fmt.Printf("%s\n%s needs %d bytes\n", strings.Join(seen, "\n"), pkg.name, hi)
	}
}
`

// hashSecretTS sets the source of random numbers before the first key is hashed, which draws the secret,
// and gives the host its own back at the end, since other scripts run in the same process.
const hashSecretTS = `let n = 1;
const own = Object.getOwnPropertyDescriptor(globalThis, "crypto")!;
Object.defineProperty(globalThis, "crypto", { value: CRYPTO, configurable: true });
import { createDocument } from "./parser.ts";
const text = TEXT, last = text.lastIndexOf(",") + 1;
function session(memory: number | null): string[] | null {
  const { document: d, error } = createDocument(text);
  if (error !== null) throw error;
  const seen: string[] = [];
  for (let i = 0; i < 3; i++) {
    const failed = i === 1 ? d!.edit(100, 101, "7") : i === 2 ? d!.edit(last - 3, last, "") : null;
    if (failed !== null) throw failed;
    const report = { units: 0 };
    const r = d!.parse({ computeReport: report, ...(memory === null ? {} : { limits: { memory } }) });
    if (r.error !== null) {
      if (memory !== null && (r.error as any).kind === "memory-limit") return null;
      throw r.error;
    }
    seen.push("parse " + i + ": " + report.units + " units, " + JSON.stringify(d!.stats()));
  }
  return seen;
}
console.log(session(null)!.join("\n"));
let lo = 0, hi = 2 ** 32;
while (hi - lo > 1) {
  const mid = Math.floor((lo + hi) / 2);
  if (session(mid) === null) lo = mid;
  else hi = mid;
}
console.log("needs " + hi + " bytes");
Object.defineProperty(globalThis, "crypto", own);
`
