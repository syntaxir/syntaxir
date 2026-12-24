import assert from "node:assert/strict";
import test from "node:test";
import { playground } from "./playground_harness.mjs";

const base = { g: 'rule main = "a"', i: "héllo" };

test("limits are sent with a parse", async () => {
  const h = await playground({ state: { ...base, l: { compute: 7, depth: 3 } } });
  const parse = h.calls.findLast((c) => c.method === "parse");
  assert.deepEqual(parse.req.limits, { compute: 7, depth: 3 });
});

// parsed is a parse response; a Document's also has statistics.
const parsed = (stats) => ({ compile: { ok: true, diagnostics: [], rules: [], types: [], start: "main" }, matched: true, json: "", sexpr: "", errors: [], stats });

async function type(h, text) {
  h.el("pg-input").value = text;
  await h.event("pg-input", "input");
  await h.flush(150);
}

test("an incremental parse opens a Document and then edits it", async () => {
  const reply = (method) => method.startsWith("document") ? parsed({ reused: 1, evaluated: 2 }) : undefined;
  const h = await playground({ state: { ...base, in: 1, u: "bytes" }, reply });
  assert.equal(h.calls.at(-1).method, "documentOpen");
  await type(h, "héLlo");
  assert.deepEqual(h.calls.at(-1), { method: "documentEdit", req: { start: 3, end: 4, text: "L" } });
});

test("an answer without statistics leaves no Document to edit", async () => {
  const h = await playground({ state: { ...base, in: 1 } });
  await type(h, "héllo!");
  assert.equal(h.calls.at(-1).method, "documentOpen");
});

test("the trace, profile and stream tabs call their methods", async () => {
  for (const method of ["trace", "profile", "stream"]) {
    const h = await playground({ state: { ...base, t: method } });
    assert.ok(h.calls.some((c) => c.method === method), method);
  }
});
