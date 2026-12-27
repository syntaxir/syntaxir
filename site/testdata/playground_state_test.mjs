import assert from "node:assert/strict";
import { test } from "node:test";
import { playground } from "./playground_harness.mjs";

const base = { g: 'rule main = "é" $$\nrule alt = "x" $$', i: "é" };
const app = process.env.SXIR_PLAYGROUND_APP;
const parseCalls = (h) => h.calls.filter((c) => c.method === "parse");

for (const [name, field, value, request] of [
  ["closure backend", "b", "closure", "backend"],
  ["bytecode backend", "b", "bytecode", "backend"],
  ["iterative backend", "b", "bytecode-iterative", "backend"],
  ["byte positions", "u", "bytes", "unit"],
  ["recognition", "r", 1, "recognize"],
  ["missing tokens", "mt", 2, "missingTokens"],
  ["no recovery", "nr", 1, "noRecovery"],
  ["start rule", "s", "alt", "start"],
  ["missing start rule", "s", "missing", "start"],
]) test(`incoming shared link changes only ${name}`, async () => {
  const h = await playground({ state: base, app });
  await h.hash({ ...base, [field]: value });
  assert.equal(parseCalls(h).length, 2, "one new parse for changed options");
  const box = field === "r" || field === "nr";
  assert.equal(parseCalls(h).at(-1).req[request], box ? true : value);
  const control = { b: "pg-backend", u: "pg-unit", r: "pg-recognize", mt: "pg-missing-tokens", nr: "pg-no-recovery", s: "pg-start" }[field];
  assert.equal(box ? h.el(control).checked : h.el(control).value, box ? true : field === "mt" ? String(value) : value);
  if (field === "s") assert.match(h.el("pg-status").innerHTML, new RegExp(`start ${value}`));
  if (field === "r") assert.match(h.el("pg-status").innerHTML, /The input matches/);
  // Removing the option from the next link restores the default and reparses.
  await h.hash(base);
  assert.equal(parseCalls(h).length, 3);
  assert.equal(parseCalls(h).at(-1).req[request], { backend: "", unit: "codepoints", recognize: false, missingTokens: 0, noRecovery: false, start: "" }[request]);
});

for (const tab of ["json", "sexpr", "grammar", "go"]) test(`tab-only link selects ${tab} without a parse`, async () => {
  const h = await playground({ state: base, app });
  h.el("pg-grammar").scrollTop = 31;
  h.el("pg-input").scrollLeft = 17;
  await h.hash({ ...base, t: tab });
  assert.equal(h.el("tab-" + tab).getAttribute("aria-selected"), "true");
  assert.equal(h.el("panel-" + tab).hidden, false);
  assert.equal(h.el("panel-tree").hidden, true);
  assert.equal(parseCalls(h).length, 1);
  assert.equal(h.el("pg-grammar").scrollTop, 31);
  assert.equal(h.el("pg-input").scrollLeft, 17);
  if (tab === "go") assert.equal(h.calls.filter((c) => c.method === "generate").length, 1);
  await h.hash(base);
  assert.equal(h.el("tab-tree").getAttribute("aria-selected"), "true");
  assert.equal(parseCalls(h).length, 1);
});

test("unchanged and normalized default links do not parse again", async () => {
  const h = await playground({ state: base, app });
  await h.hash(base);
  await h.hash({ ...base, s: "", b: "unsupported", u: "unsupported", r: 0, t: "unsupported" });
  assert.equal(parseCalls(h).length, 1);
  assert.equal(h.el("pg-backend").value, "");
  assert.equal(h.el("pg-unit").value, "codepoints");
});

test("grammar/input changes and named examples still parse", async () => {
  const h = await playground({ state: base, app });
  await h.hash({ ...base, g: 'rule main = "a"' });
  assert.equal(parseCalls(h).at(-1).req.grammar, 'rule main = "a"');
  await h.hash({ ...base, i: "x" });
  assert.equal(parseCalls(h).at(-1).req.input, "x");
  await h.hash({ example: "sample" });
  assert.equal(parseCalls(h).at(-1).req.input, "a");
  assert.equal(h.el("pg-example").value, "sample");
  assert.equal(parseCalls(h).length, 4);
});

for (const text of ["-1", "abc", "2.7", "1e300"]) test(`the page refuses ${text} as the missing-token limit`, async () => {
  const h = await playground({ state: base, app });
  h.el("pg-missing-tokens").value = text;
  await h.event("pg-missing-tokens", "change");
  await h.flush(0);
  assert.equal(parseCalls(h).length, 1, "no parse with another number");
  assert.match(h.el("pg-missing-tokens-error").textContent, /whole number/);
  assert.equal(h.el("pg-missing-tokens").getAttribute("aria-invalid"), "true");
  assert.match(h.el("pg-status").innerHTML, /Not parsed/);
  assert.equal(h.el("pg-missing-tokens").value, text);
  await h.event("pg-share", "click");
  assert.equal(h.copies.length, 0, "no link with another number");
  h.el("pg-missing-tokens").value = "3";
  await h.event("pg-missing-tokens", "change");
  await h.flush(0);
  assert.equal(parseCalls(h).at(-1).req.missingTokens, 3);
  assert.equal(h.el("pg-missing-tokens-error").textContent, "");
});

test("a link with an invalid missing-token limit is refused in the field", async () => {
  const h = await playground({ state: { ...base, mt: -1 }, app });
  assert.equal(parseCalls(h).length, 0);
  assert.equal(h.el("pg-missing-tokens").value, "-1");
  assert.match(h.el("pg-missing-tokens-error").textContent, /whole number/);
});

test("a binary without the recovery settings gets a notice and disabled controls", async () => {
  const h = await playground({ state: base, app, recoveryOptions: false });
  assert.equal(h.el("pg-missing-tokens").disabled, true);
  assert.equal(h.el("pg-no-recovery").disabled, true);
  assert.match(h.el("pg-recovery-unsupported").textContent, /no effect/);
});
