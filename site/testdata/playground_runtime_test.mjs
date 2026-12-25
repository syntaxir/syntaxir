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

// cancelled is the response to a parse that cancel stopped.
const cancelled = () => ({ ...parsed(), matched: false, cancelled: true, error: "context canceled" });

// hang returns a reply that leaves the calls of method unanswered, and finish, which answers them.
function hang(method) {
  const held = [];
  const state = { on: false };
  return {
    state,
    reply: (m) => (state.on && m === method ? new Promise((resolve) => held.push(resolve)) : undefined),
    finish: (res) => held.splice(0).forEach((resolve) => resolve(res)),
  };
}
const tick = () => new Promise((resolve) => setImmediate(resolve));

test("the Cancel button is shown while a parse runs, and cancels it", async () => {
  const h0 = hang("parse");
  const h = await playground({ state: base, reply: h0.reply });
  h0.state.on = true;
  const typed = type(h, "héllo!");
  await tick();
  await h.flush(300);
  assert.equal(h.el("pg-cancel").hidden, false);
  await h.event("pg-cancel", "click");
  assert.equal(h.cancellation.cancels, 1);
  h0.finish(cancelled());
  await typed;
  assert.equal(h.el("pg-cancel").hidden, true);
  assert.match(h.el("pg-status").innerHTML, /Cancelled/);
});

test("a cancelled parse is not run again for the trace, profile or stream tab", async () => {
  for (const method of ["trace", "profile", "stream"]) {
    let cancel = false;
    const h = await playground({ state: { ...base, t: method }, reply: (m) => (cancel && m === "parse" ? cancelled() : undefined) });
    const calls = () => h.calls.filter((c) => c.method === method).length;
    const before = calls();
    cancel = true;
    await type(h, "héllo!");
    assert.equal(calls(), before, method);
    assert.equal(h.el("pg-" + method).textContent, "Cancelled", method);
  }
});

test("Cancel drops the trace, profile and stream that wait for the running parse", async () => {
  const h = await playground({ state: { ...base, t: "trace" } });
  h.cancellation.dropped = 1;
  await h.event("pg-cancel", "click");
  assert.deepEqual(h.cancellation.drops, [["trace", "profile", "stream"]]);
  assert.equal(h.el("pg-trace").textContent, "Cancelled");
});

test("Cancel is offered while backends are compared, and ends the comparison", async () => {
  const h0 = hang("parse");
  const h = await playground({ state: base, reply: h0.reply });
  h0.state.on = true;
  const compared = h.event("pg-compare-run", "click");
  await tick();
  await h.flush(300);
  assert.equal(h.el("pg-cancel").hidden, false);
  const before = h.calls.length;
  h0.finish(cancelled());
  await compared;
  assert.equal(h.calls.length, before);
  assert.equal(h.el("pg-compare-summary").children[0].textContent, "⚠ Cancelled");
});

test("a Document that the worker no longer holds is opened again", async () => {
  const reply = (method) => {
    if (method === "documentEdit") return { error: "no document is open" };
    return method === "documentOpen" ? parsed({ reused: 0, evaluated: 2 }) : undefined;
  };
  const h = await playground({ state: { ...base, in: 1 }, reply });
  await type(h, "héllo!");
  assert.deepEqual(h.calls.slice(-2).map((c) => [c.method, c.req.input]), [["documentEdit", undefined], ["documentOpen", "héllo!"]]);
});

test("the trace, profile and stream tabs show their results", async () => {
  for (const [method, res, want] of [
    ["trace", { text: "main 1:1\n", events: 1, truncated: true }, "main 1:1\n… the first 1 events are shown"],
    ["profile", { text: "result: ok\n\nWhat to look at:\n- none\n" }, "result: ok\n\nWhat to look at:\n- none"],
    ["stream", { elements: [{ sexpr: "(a)", read: 2 }], count: 1 }, "after 2 code points: (a)\n1 elements"],
    ["trace", { errors: [{ line: 1, col: 2, message: "expected x" }], text: "main 1:1\n" }, "1:2: expected x\n\nmain 1:1"],
  ]) {
    const h = await playground({ state: { ...base, t: method }, reply: (m) => (m === method ? { ...parsed(), ...res } : undefined) });
    assert.equal(h.el("pg-" + method).textContent, want, method);
  }
});
