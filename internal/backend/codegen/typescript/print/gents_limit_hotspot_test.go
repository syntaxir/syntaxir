package print_test

import (
	"fmt"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
)

// A compute-limit error names the rule that the profile of the parse ranks first, and has no hotspot
// where no rule evaluated twice at one position, or for a parse without a profile.
func TestGeneratedTSLimitHotspot(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, src, in, hotspot string }{
		// k matches at most two characters, so it stores no threshold entry and its second call at 0
		// evaluates it again.
		{"evaluated twice", `rule main = k "a" / k "b" / k "c"
rule k = "x" "x"`, "xxc", "k"},
		// The first call of x stores its threshold entry at 0, and the later calls take it.
		{"threshold entry", `rule main = y / x "a" / x "b" / x "c"
rule y = "x"+ "!"
rule x = "x"+`, strings.Repeat("x", 40) + "c", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			g, err := parseTest(c.src)
			if err != nil {
				t.Fatal(err)
			}
			out := codegentest.RunTSGrammarScriptWith(t, g, fmt.Sprintf(`import * as p from "./parser.ts";
declare const process: { exit(code: number): never };
function fail(why: string): never { console.log(why); return process.exit(0); }
const input = %q, hotspot: string = %q;
// One unit less than the parse needs, so the check that fails comes after every evaluation.
let need = 1;
while (p.parseWithOptions(input, { limits: { compute: need } }).error !== null) { if (++need > 5000) fail("needs more than 5000 units"); }
const profile = new p.Profile();
const e = p.parseWithOptions(input, { limits: { compute: need - 1 }, profile }).error;
if (!(e instanceof p.ParseInterruptionError) || e.kind !== "compute-limit") fail("error " + e);
if (e.hotspot !== hotspot || e.message.includes("hotspot rule " + hotspot) !== (hotspot !== "")) fail("hotspot " + e.hotspot + ": " + e.message);
const f = p.parseWithOptions(input, { limits: { compute: need - 1 } }).error;
if (!(f instanceof p.ParseInterruptionError) || f.hotspot !== "" || f.message.includes("hotspot")) fail("without a profile: " + f);
console.log("ok");
`, c.in, c.hotspot), common.GenOptions{Start: "main", Observability: true, Types: true, Recognize: true})
			if out != "ok\n" {
				t.Fatalf("got %q", out)
			}
		})
	}
}
