package print

import (
	"os"
	"path/filepath"
	"testing"

	"syntaxir.dev/sxir/internal/testing/tooltest"
)

// TestKeyHashesFollowTheProof checks the hash of the TypeScript library against the hashes that the
// formula of its proof gives (spec/proofs/keyed-hash.md), for the keys and secrets on which the library of
// generated Go is checked too (pkg/runtime/libgo/testdata/key_hashes.json).
func TestKeyHashesFollowTheProof(t *testing.T) {
	node := tooltest.RequireNode(t)
	source := []byte{}
	for _, name := range []string{"budget.ts", tsLibFileName} {
		part, err := os.ReadFile(filepath.Join(libDir, name))
		if err != nil {
			t.Fatal(err)
		}
		source = append(source, part...)
	}
	hashes, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "pkg", "runtime", "libgo", "testdata", "key_hashes.json"))
	if err != nil {
		t.Fatal(err)
	}
	source = append(source, "\nconst want = "...)
	source = append(source, hashes...)
	source = append(source, keyHashTypeScriptTest...)
	path := filepath.Join(t.TempDir(), "key_hashes.ts")
	if err := os.WriteFile(path, source, 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := tooltest.NodeCombinedOutput(t, node, filepath.Dir(path), filepath.Base(path)); err != nil {
		t.Fatalf("node: %v\n%s", err, output)
	}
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
