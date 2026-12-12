package print_test

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/backend/codegen"
	"syntaxir.dev/sxir/internal/backend/codegen/common"
	"syntaxir.dev/sxir/internal/testing/codegentest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestTSKeepAndMergeMatchReference runs random sequences of the operations on the expectation
// record of the TypeScript library through the methods printed from Exec IR (expect, keep,
// mergeExpected, mergeKept) and through hand-written forms kept in the test, in parses that record
// expectations and parses that do not, with and without limit controls, inside isolations and
// lookaheads. After each operation it compares the record (farthest position, base, top and the stack
// below the top), the set kept last, whether a kept set is the one kept last, and the compute units
// counted, which are none: expectations are no event.
func TestTSKeepAndMergeMatchReference(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs generated TypeScript")
	}
	node := tooltest.RequireNode(t)
	g, err := parseTest(`rule main = "a"*`)
	if err != nil {
		t.Fatal(err)
	}
	// The whole library (used-features off): the test code drives the library with limit controls
	// that the parser of this grammar does not use.
	code, err := codegentest.GenerateTSBundle(g, common.GenOptions{Start: "main", NoOpt: []string{codegen.UsedFeatures}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	code = append(code, []byte(tsExpectedReference)...)
	for file, data := range map[string][]byte{"parser.ts": code, "test.mjs": []byte(`import {testExpectedReference} from "./parser.ts";
testExpectedReference();
console.log("ok");
`)} {
		if err := os.WriteFile(filepath.Join(dir, file), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := tooltest.NodeCombinedOutput(t, node, dir, "test.mjs"); err != nil || string(out) != "ok\n" {
		t.Fatalf("%v\n%s", err, out)
	}
}

// tsExpectedReference holds hand-written forms of expect, keep, mergeExpected and mergeKept, and the
// random comparison. It is appended to a bundle, which declares Parser, G, BudgetControl and noExp.
// The farthest failure position is the same whether a parse records expectations or not; a failure
// before it changes nothing, and a merge at or past it moves it even with no expectation to record.
const tsExpectedReference = `
function refExpect(p: Parser, pos: number, id: number): void {
  if (pos < p.farthest) {
    return;
  }
  if (!p.expectations || p.silent > 0) {
    p.farthest = pos;
    return;
  }
  if (pos > p.farthest) {
    p.farthest = pos;
    p.expTop = p.expBase;
  }
  for (let i = p.expBase; i < p.expTop; i++) {
    if (p.exp[i] === id) {
      return;
    }
  }
  p.exp[p.expTop++] = id;
}

function refKeep(p: Parser, from: number, to: number): number[] {
  if (from === to) {
    return noExp;
  }
  const last = p.lastKept;
  if (last.length === to - from) {
    let same = true;
    for (let i = 0; i < last.length; i++) {
      if (last[i] !== p.exp[from + i]) {
        same = false;
        break;
      }
    }
    if (same) {
      return last;
    }
  }
  p.lastKept = p.exp.slice(from, to);
  return p.lastKept;
}

function refMergeExpected(p: Parser, far: number, from: number, to: number): void {
  refMergeKept(p, far, p.exp.slice(from, to));
}

function refMergeKept(p: Parser, far: number, k: number[]): void {
  if (far < p.farthest) {
    return;
  }
  if (far > p.farthest) {
    p.farthest = far;
    p.expTop = p.expBase;
  }
  for (let i = 0; i < k.length; i++) {
    refExpect(p, far, k[i]!);
  }
}

function used(p: Parser): number {
  return p.units;
}

export function testExpectedReference(): void {
  let seed = 7;
  const rnd = (n: number): number => {
    seed = (Math.imul(seed, 1103515245) + 12345) >>> 0;
    return (seed >>> 8) % n;
  };
  for (const recording of [false, true]) {
    for (const controlled of [false, true]) {
      for (let round = 0; round < 300; round++) {
        const mk = (): Parser => {
          const c = controlled ? new BudgetControl({signal: null, profiles: [], budget: 2 ** 40} as any) : null;
          const p = new Parser(G, "", CodePoints, 1, G.maxDepth, c);
          p.expectations = recording;
          return p;
        };
        const a = mk(), b = mk();
        // frames are the open isolations (iso true, with the marks of a and b) and lookaheads (iso
        // false, with the positions that silence returned), innermost last.
        const frames: {iso: boolean, a: number, b: number}[] = [];
        const silenced = (): boolean => frames.some((f) => !f.iso);
        const check = (step: number, what: string): void => {
          let same = a.farthest === b.farthest && a.expBase === b.expBase && a.expTop === b.expTop &&
            a.silent === b.silent && used(a) === 0 && used(b) === 0 && a.lastKept.length === b.lastKept.length;
          for (let i = 0; same && i < a.expTop; i++) same = a.exp[i] === b.exp[i];
          for (let i = 0; same && i < a.lastKept.length; i++) same = a.lastKept[i] === b.lastKept[i];
          if (!same) {
            throw new Error("recording " + recording + " controlled " + controlled + " round " + round + " step " + step +
              " after " + what + ": far " + a.farthest + "/" + b.farthest + " base " + a.expBase + "/" + b.expBase +
              " top " + a.expTop + "/" + b.expTop + " exp " + a.exp.slice(0, a.expTop) + " / " + b.exp.slice(0, b.expTop) +
              " used " + used(a) + "/" + used(b) + " kept " + a.lastKept + " / " + b.lastKept);
          }
        };
        // end ends the isolation m of p as unisolateMerge does, merging with merge, or keeping the
        // set with keep and merging it then, as a memo entry does.
        const end = (p: Parser, m: number, keep: boolean, merge: (far: number, from: number, to: number) => void,
          kept: (from: number, to: number) => number[]): number[] | null => {
          const far = p.farthest, from = p.expBase, to = p.expTop;
          p.expTop = from;
          p.expBase = p.isoStack[m + 1]!;
          p.farthest = p.isoStack[m]!;
          p.isoStack.length = m;
          const k = keep ? kept(from, to) : null;
          merge(far, from, to);
          return k;
        };
        for (let step = 0; step < 60; step++) {
          const pos = rnd(6);
          const id = 1 + rnd(90);
          switch (rnd(10)) {
            case 0: case 1: case 9:
              a.expect(pos, id);
              refExpect(b, pos, id);
              check(step, "expect");
              break;
            case 2:
              if (frames.length < 4) {
                a.pos = pos;
                b.pos = pos;
                frames.push({iso: true, a: a.isolate(), b: b.isolate()});
              }
              check(step, "isolate");
              break;
            case 3: {
              const f = frames.pop();
              if (f !== undefined && f.iso) {
                const keep = rnd(3) !== 0;
                const ka = end(a, f.a, keep, (x, y, z) => a.mergeExpected(x, y, z), (x, y) => a.keep(x, y));
                const kb = end(b, f.b, keep, (x, y, z) => refMergeExpected(b, x, y, z), (x, y) => refKeep(b, x, y));
                if (keep && (ka!.join() !== kb!.join() || (ka === a.lastKept) !== (kb === b.lastKept) ||
                  (ka === noExp) !== (kb === noExp))) {
                  throw new Error("keep differs at step " + step + ": " + ka + " / " + kb);
                }
                check(step, "unisolate");
              } else if (f !== undefined) {
                a.farthest = f.a;
                b.farthest = f.b;
                a.silent--;
                b.silent--;
                check(step, "the end of a lookahead");
              }
              break;
            }
            case 8:
              if (frames.length < 4) {
                a.silent++;
                b.silent++;
                const fa = a.silence(), fb = b.farthest;
                b.farthest = Number.MAX_SAFE_INTEGER;
                frames.push({iso: false, a: fa, b: fb});
              }
              check(step, "a lookahead");
              break;
            case 4: {
              // Keep the current record twice, so that the second keep finds the first.
              for (let i = 0; i < 2; i++) {
                const ka = a.keep(a.expBase, a.expTop), kb = refKeep(b, b.expBase, b.expTop);
                if (ka.join() !== kb.join() || (ka === a.lastKept) !== (kb === b.lastKept)) {
                  throw new Error("keep differs at step " + step);
                }
              }
              check(step, "keep");
              break;
            }
            case 5:
              // A predicate that is not a lookahead (a trivia or a not of a terminal) silences the
              // record without silence; it is never open inside a lookahead frame here.
              if (!silenced()) {
                a.silent = rnd(2);
                b.silent = a.silent;
              }
              check(step, "silent");
              break;
            case 6: {
              // Merge a set held above the top of the stack, as a finished isolation leaves it.
              const ids = [id, 1 + rnd(90), 1 + rnd(90)].slice(0, rnd(4));
              for (const p of [a, b]) {
                for (let i = 0; i < ids.length; i++) p.exp[p.expTop + 8 + i] = ids[i]!;
              }
              a.mergeExpected(pos, a.expTop + 8, a.expTop + 8 + ids.length);
              refMergeExpected(b, pos, b.expTop + 8, b.expTop + 8 + ids.length);
              check(step, "mergeExpected");
              break;
            }
            case 7: {
              // Merge a kept set, as a memo hit merges the set its entry kept: a set kept from the
              // current record, or a set of random expectations.
              const kept = rnd(2) === 0;
              const ids = [id, 1 + rnd(90), 1 + rnd(90)].slice(0, rnd(4));
              const ka = kept ? a.keep(a.expBase, a.expTop) : ids;
              const kb = kept ? refKeep(b, b.expBase, b.expTop) : ids.slice();
              a.mergeKept(pos, ka);
              refMergeKept(b, pos, kb);
              check(step, "mergeKept");
              break;
            }
          }
        }
      }
    }
  }
}
`
