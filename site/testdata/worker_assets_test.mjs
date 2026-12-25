import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { gzipSync } from "node:zlib";
import vm from "node:vm";
import { test } from "node:test";

const source = readFileSync(new URL("../static/playground/worker.js", import.meta.url), "utf8");
const base = "https://site.test/playground/";
const a = { wasm: "wasm/sxir-0123456789abcdef.wasm", runtime: "runtime/wasm_exec-1111111111111111.js" };
const b = { wasm: "wasm/sxir-fedcba9876543210.wasm", runtime: "runtime/wasm_exec-2222222222222222.js" };
const tiny = { wasm: "wasm/sxir-3333333333333333.wasm", runtime: "runtime/wasm_exec-4444444444444444.js" };

function worker(manifest, { ok = true } = {}) {
  const imported = [], fetched = [], messages = [];
  const self = { sxir: { version: () => '{"go":"test"}' }, postMessage: (m) => messages.push(m) };
  const ctx = vm.createContext({ self, URL, JSON, Error, Uint8Array, Blob, Response, DecompressionStream,
    importScripts: (url) => imported.push(url),
    fetch: async (url, opts) => { fetched.push({ url, opts }); return { ok, status: ok ? 200 : 503, json: async () => manifest }; },
    Go: class { importObject = {}; run() { return new Promise(() => {}); } },
    WebAssembly: { instantiate: async () => ({}) },
  });
  vm.runInContext(source, ctx);
  return { imported, fetched, messages, init: (wasm, api) => vm.runInContext(`init(${JSON.stringify({base, wasm, api, module:{}})})`, ctx) };
}

for (const [name, asset] of [["current", b], ["previous", a]]) {
  test(`worker selects the ${name} binary's own Go runtime`, async () => {
    const w = worker({ version: 1, current: b, previous: a });
    await w.init(base + asset.wasm);
    assert.deepEqual(w.imported, [base + asset.runtime]);
    assert.equal(w.fetched[0].url, base + "assets.json");
    assert.equal(w.fetched[0].opts.cache, "no-cache");
    assert.equal(w.messages[0].type, "ready");
  });
}
test("worker selects the TinyGo binary's own runtime", async () => {
  const w = worker({ version: 1, current: b, previous: a, tinygoCurrent: tiny });
  await w.init(base + tiny.wasm);
  assert.deepEqual(w.imported, [base + tiny.runtime]);
});
test("worker retains a preceding TinyGo binary in a Go-only build", async () => {
  const w = worker({ version: 1, current: b, tinygoPrevious: tiny });
  await w.init(base + tiny.wasm);
  assert.deepEqual(w.imported, [base + tiny.runtime]);
});
test("unhashed external WASM retains the explicit stable-runtime convention", async () => {
  const w = worker(null);
  await w.init(base + "sxir.wasm");
  assert.deepEqual(w.imported, [base + "wasm_exec.js"]);
  assert.equal(w.fetched.length, 0);
});
for (const [name, manifest, opts, error] of [
  ["expired generation", {version:1,current:b}, {}, /reload this page/],
  ["manifest version", {version:2,current:a}, {}, /reload this page/],
  ["runtime traversal", {version:1,current:{...a,runtime:"../private.js"}}, {}, /reload this page/],
  ["unavailable manifest", {}, {ok:false}, /assets: 503/],
]) {
  test(name, async () => {
    const w = worker(manifest,opts);
    await assert.rejects(w.init(base+a.wasm),error);
    assert.equal(w.imported.length,0);
  });
}

const gz = { wasm: "wasm/sxir-5555555555555555.wasm.gz", runtime: "runtime/wasm_exec-6666666666666666.js" };
test("worker selects the runtime of a compressed binary", async () => {
  const w = worker({ version: 1, current: gz, previous: a });
  await w.init(base + gz.wasm);
  assert.deepEqual(w.imported, [base + gz.runtime]);
  assert.equal(w.messages[0].type, "ready");
});

test("worker decompresses a compressed binary it has to fetch itself", async () => {
  const module = Uint8Array.from([0, 0x61, 0x73, 0x6d, 1, 0, 0, 0, 9]);
  const instantiated = [], messages = [];
  const ctx = vm.createContext({ URL, JSON, Error, Uint8Array, Blob, Response, DecompressionStream,
    self: { sxir: { version: () => '{"go":"test"}' }, postMessage: (m) => messages.push(m) },
    importScripts: () => {},
    fetch: async (url) => url.endsWith("assets.json")
      ? new Response(JSON.stringify({ version: 1, current: gz }))
      : new Response(gzipSync(module)),
    Go: class { importObject = {}; run() { return new Promise(() => {}); } },
    WebAssembly: { instantiate: async (bytes) => { instantiated.push(new Uint8Array(bytes)); return { instance: {} }; } },
  });
  vm.runInContext(source, ctx);
  await vm.runInContext(`init(${JSON.stringify({ base, wasm: base + gz.wasm })})`, ctx);
  assert.deepEqual(instantiated, [module]);
  assert.equal(messages[0].type, "ready");
});

// The stub binary reports no version of its API, as the binaries before the first version did.
test("worker refuses a binary of another API version than the page uses", async () => {
  const w = worker(null);
  await assert.rejects(w.init(base + "sxir.wasm", 2), /needs version 2 .* has version 1; reload/);
  assert.ok(!w.messages.some((m) => m.type === "ready"));
});
