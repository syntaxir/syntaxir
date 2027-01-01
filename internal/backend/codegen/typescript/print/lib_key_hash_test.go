package print

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"syntaxir.dev/sxir/internal/testing/mutanttest"
	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestKeyHashesFollowTheProof checks the hash of the TypeScript library against the hashes that the
// formula of its proof gives (spec/proofs/keyed-hash.md), for the keys and secrets on which the library of
// generated Go is checked too (pkg/runtime/libgo/testdata/key_hashes.json).
func TestKeyHashesFollowTheProof(t *testing.T) {
	hashes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "pkg", "runtime", "libgo", "testdata", "key_hashes.json"))
	if err != nil {
		t.Fatal(err)
	}
	if output, err := runWithLibrary(t, "\nconst want = "+string(hashes)+keyHashTypeScriptTest, nil); err != nil {
		t.Fatalf("node: %v\n%s", err, output)
	}
}

// runWithLibrary runs the script behind the source of the TypeScript library, with the edit of a mutant
// unless it is nil.
func runWithLibrary(t *testing.T, script string, mutant *mutanttest.Edit) ([]byte, error) {
	t.Helper()
	node := tooltest.RequireNode(t)
	source := ""
	for _, name := range []string{"budget.ts", tsLibFileName} {
		part, err := os.ReadFile(filepath.Join(libDir, name))
		if err != nil {
			t.Fatal(err)
		}
		if mutant != nil && name == filepath.Base(mutant.File) {
			edited, err := mutant.Apply(string(part))
			if err != nil {
				t.Fatal(err)
			}
			part = []byte(edited)
		}
		source += string(part)
	}
	path := filepath.Join(t.TempDir(), "key_hashes.ts")
	if err := os.WriteFile(path, []byte(source+script), 0o600); err != nil {
		t.Fatal(err)
	}
	return tooltest.NodeCombinedOutput(t, node, filepath.Dir(path), filepath.Base(path))
}

const keyHashTypeScriptTest = `
// An int of the parser is a number where a double holds it safely, and a bigint elsewhere.
function value(v: any): Binding {
  if (v === null) return null as any;
  if ("int" in v) {
    const n = BigInt(v.int);
    return Number.isSafeInteger(Number(n)) ? Number(n) : (n as any);
  }
  if ("assigned" in v) return new Assigned("", Number(v.assigned));
  return "string" in v ? v.string : v.bool;
}
let checked = 0;
(want.secrets as any[]).forEach((s, j) => {
  let n = 0;
  const secret = new HashSecret(() => s.typescript[n++] * 2);
  (want.keys as any[]).forEach((k, i) => {
    const got = secret.key(k.rule, k.min, k.env.map(value));
    if (got !== s.typescriptHashes[i]) {
      throw new Error("key " + i + ", secret " + j + ": the hash is " + got + ", and " + s.typescriptHashes[i] + " by the formula");
    }
    checked++;
  });
});
if (checked === 0) throw new Error("no key was checked");
`

// keyHashLib is the file that the mutants of TestKeyHashesAreExact change. It is a constant of the package,
// where the check of the mutants' anchors finds it.
const keyHashLib = "internal/backend/codegen/typescript/lib/lib.ts"

// TestKeyHashesAreExact checks the arithmetic of the hash of the TypeScript library against the formula of
// its proof in BigInt: the steps at the ends of the ranges that they are written for, and the hashes of keys
// whose words lie at the ends of theirs, under every secret made of 0, 1 and the largest number. A library
// that leaves out one of the subtractions, or the coefficient before the rule, must fail.
func TestKeyHashesAreExact(t *testing.T) {
	if output, err := runWithLibrary(t, exactHashTypeScriptTest, nil); err != nil {
		t.Fatalf("node: %v\n%s", err, output)
	}
	for _, m := range []struct {
		name string
		edit mutanttest.Edit
	}{
		{"no remainder by the prime", mutanttest.Edit{File: keyHashLib, Old: "  if (v >= hashPrime) v -= hashPrime;\n"}},
		{"no remainder by the number of hashes", mutanttest.Edit{File: keyHashLib, Old: "  if (v >= hashCount) v -= hashCount;\n"}},
		{"no second subtraction of the number of hashes", mutanttest.Edit{File: keyHashLib, Old: "return v === hashCount ? 1 : v + 1;", New: "return v + 1;"}},
		{"no fold of a product", mutanttest.Edit{File: keyHashLib, Old: "return u - Math.floor(u / 2147483648) * hashPrime;", New: "return u;"}},
		{"no coefficient before the rule", mutanttest.Edit{File: keyHashLib, Old: "this.h1 = n[0]! + rule;", New: "this.h1 = rule;"}},
	} {
		t.Run(m.name, func(t *testing.T) {
			if output, err := runWithLibrary(t, exactHashTypeScriptTest, &m.edit); err == nil || !strings.Contains(string(output), "by the formula") {
				t.Errorf("the changed library passes, or fails otherwise: %v\n%s", err, output)
			}
		})
	}
}

const exactHashTypeScriptTest = `
const P = 2n ** 31n - 1n, M = 2n ** 30n - 1n, p = 2 ** 31 - 1;
function same(got: number, want: bigint, what: string): void {
  if (!Number.isSafeInteger(got) || BigInt(got) !== want) throw new Error(what + " is " + got + ", and " + want + " by the formula");
}
// The steps, up to the largest arguments that they are written for.
const largest = 2 ** 31 + 2 ** 18 - 1;
const edges = [0, 1, 65535, 65536, p - 1, p, p + 1, largest - 1, largest];
for (const h of [...edges, 2 * p - 1, 2 * p, 2 ** 32 - 1]) {
  for (const m of edges) {
    for (const x of edges) {
      const got = hashMulAdd(h, m, x), what = "hashMulAdd(" + h + ", " + m + ", " + x + ")";
      if (!(got >= 0 && got <= largest)) throw new Error(what + " is " + got + ", out of the range by the formula");
      same(Number(BigInt(got) % P), (BigInt(h) * BigInt(m) + BigInt(x)) % P, what);
    }
  }
}
for (const e of [0, 2 ** 30 - 1, p, largest, 2 * p - 1]) {
  for (let v = Math.max(e - 3, 0); v <= Math.min(e + 3, 2 * p - 1); v++) {
    same(hashNumber(v), 1n + ((BigInt(v) % P) % M), "hashNumber(" + v + ")");
  }
}
// The keys, with the words of their values.
const mark = 2n ** 30n;
const int = (v: bigint): bigint[] =>
  v >= 0n && v < mark ? [v] : [mark + 2n, BigInt.asUintN(22, v), BigInt.asUintN(22, v >> 22n), BigInt.asIntN(22, v >> 44n) + 2n ** 21n];
const values: [any, bigint[]][] = [
  [null, [mark]],
  [false, [0n]],
  [true, [1n]],
  ["", [0n]],
  ["\uffff\u0000", [2n, 65535n, 0n]],
  [new Assigned("", Number.MAX_SAFE_INTEGER), [mark + 3n, 2n ** 30n - 1n, 2n ** 23n - 1n]],
];
for (const v of [0n, 1n, mark - 1n, mark, 2n ** 53n - 1n, -1n, -(2n ** 53n) + 1n, 2n ** 63n - 1n, -(2n ** 63n)]) {
  values.push([Number.isSafeInteger(Number(v)) ? Number(v) : v, int(v)]);
}
const envs: [any, bigint[]][] = [[null, []], [[], []]];
for (const [v, w] of values) envs.push([[v], w]);
envs.push([values.map(([v]) => v), values.flatMap(([, w]) => w)]);
const heads = [0, 1, 2, p - 2, p - 1];
let checked = 0;
for (let i = 0; i < 3 ** 7; i++) {
  const s = Array.from({ length: 7 }, (_, k) => [0, 1, p - 1][Math.floor(i / 3 ** k) % 3]!);
  let drawn = 0;
  const secret = new HashSecret(() => s[drawn++]! * 2);
  const [x1, x2, a1, b1, a2, b2, c] = s.map(BigInt) as [bigint, bigint, bigint, bigint, bigint, bigint, bigint];
  // Every key without values, and one rule and level, by turns, with each list of values.
  const check = (rule: number, min: number, [env, words]: [any, bigint[]]): void => {
    let h1 = 1n, h2 = 1n;
    for (const w of [BigInt(rule), BigInt(min), ...words]) {
      h1 = (h1 * x1 + w) % P;
      h2 = (h2 * x2 + w) % P;
    }
    const u = (a1 * h1 * h1 + b1 * h1 + a2 * h2 * h2 + b2 * h2 + c) % P;
    same(secret.key(rule, min, env), 1n + (u % M), "the hash of key " + rule + ", " + min + ", " + words + " under " + s);
    checked++;
  };
  for (const rule of heads) for (const min of heads) check(rule, min, envs[0]!);
  envs.forEach((e, k) => check(heads[(i + k) % 5]!, heads[(i + 2 * k) % 5]!, e));
}
if (checked < 90000) throw new Error("only " + checked + " keys were checked");
`
