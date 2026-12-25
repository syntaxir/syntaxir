// Tests of SXIRClient (static/assets/sxir-client.js) with a fake worker. Run by TestJavaScript.

import assert from "node:assert/strict";
import { test } from "node:test";

import { gzipSync } from "node:zlib";

import { API_VERSION, SXIRClient, wasmBytes } from "../static/assets/sxir-client.js";

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// fakeWorkers returns a Worker class whose instances, like the real worker, handle one message at a
// time: they answer {method: "echo"} after req.ms milliseconds, never finish "hang", and fail fatally
// on "overflow"; "crash" raises the error event of the worker instead of answering.
function fakeWorkers() {
  const workers = [];
  class FakeWorker {
    constructor(url) {
      this.url = url;
      this.terminated = false;
      this.received = [];
      this.busy = Promise.resolve();
      workers.push(this);
    }
    postMessage(msg) {
      this.received.push(msg);
      this.busy = this.busy.then(() => this.handle(msg));
    }
    async handle(msg) {
      const reply = (data) => !this.terminated && this.onmessage?.({ data });
      await sleep(0);
      if (msg.type === "init") return reply({ type: "ready", version: { go: "fake" } });
      if (msg.method === "echo") {
        await sleep(msg.req.ms ?? 0);
        return reply({ id: msg.id, out: JSON.stringify(msg.req) });
      }
      if (msg.method === "overflow") return reply({ id: msg.id, error: "InternalError: too much recursion" });
      if (msg.method === "crash") return !this.terminated && this.onerror?.({ message: "too much recursion", preventDefault() {} });
      await new Promise(() => {}); // "hang"
    }
    terminate() {
      this.terminated = true;
    }
  }
  return { FakeWorker, workers };
}

const client = (opts) => new SXIRClient("https://example.test/playground/", { compile: async () => ({}), ...opts });

test("a timeout keeps the calls queued behind the stuck one", async () => {
  const { FakeWorker, workers } = fakeWorkers();
  const c = client({ Worker: FakeWorker, timeout: 50 });
  const stuck = c.call("hang", {});
  const latest = c.call("echo", { input: "corrected" });
  await assert.rejects(stuck, /stopped after/);
  assert.deepEqual(await latest, { input: "corrected" });
  assert.equal(workers.length, 2);
  assert.ok(workers[0].terminated);
});

// withVirtualTime runs fn with setTimeout on a clock that only advance moves, so that a test of a
// timeout does not depend on how fast the machine runs timers. advance(ms) moves the clock one
// millisecond at a time and lets the promise callbacks that each step starts run before the next.
async function withVirtualTime(t, fn) {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const drain = () => new Promise((resolve) => setImmediate(resolve));
  const advance = async (ms) => {
    for (let i = 0; i < ms; i++) {
      await drain();
      t.mock.timers.tick(1);
    }
    await drain();
  };
  await fn(advance);
}

test("the timeout counts only the time the worker spends on a call", async (t) => {
  await withVirtualTime(t, async (advance) => {
    const { FakeWorker } = fakeWorkers();
    const c = client({ Worker: FakeWorker, timeout: 100 });
    const a = c.call("echo", { ms: 70, n: 1 });
    const b = c.call("echo", { ms: 70, n: 2 }); // waits 70 ms, then runs 70 ms: 140 ms in all, 70 on the call
    const results = Promise.all([a, b]);
    await advance(200);
    const [ra, rb] = await results;
    assert.equal(ra.n, 1);
    assert.equal(rb.n, 2);
  });
});

test("the timeout stops a call that itself takes longer than the timeout", async (t) => {
  await withVirtualTime(t, async (advance) => {
    const { FakeWorker } = fakeWorkers();
    const c = client({ Worker: FakeWorker, timeout: 100 });
    const a = c.call("echo", { ms: 70, n: 1 });
    const b = c.call("echo", { ms: 130, n: 2 });
    const rejected = assert.rejects(b, /stopped after/);
    await advance(300);
    assert.equal((await a).n, 1);
    await rejected;
  });
});

test("a keyed call replaces a queued one with the same key", async () => {
  const { FakeWorker, workers } = fakeWorkers();
  const c = client({ Worker: FakeWorker });
  const first = c.call("echo", { ms: 30, n: 1 }, { key: "parse" });
  await sleep(5); // first is running
  const second = c.call("echo", { n: 2 }, { key: "parse" });
  const other = c.call("echo", { n: 9 }, { key: "generate" });
  const third = c.call("echo", { n: 3 }, { key: "parse" });
  await assert.rejects(second, { name: "SupersededError" });
  assert.equal((await first).n, 1);
  assert.equal((await third).n, 3);
  assert.equal((await other).n, 9);
  const sent = workers[0].received.filter((m) => m.method).map((m) => m.req.n);
  assert.deepEqual(sent, [1, 9, 3]);
});

test("a worker that fails to start is started again by the next call", async () => {
  const { FakeWorker } = fakeWorkers();
  let attempts = 0;
  const c = client({
    Worker: FakeWorker,
    compile: async () => {
      if (++attempts === 1) throw new Error("network down");
      return {};
    },
  });
  await assert.rejects(c.call("echo", {}), /network down/);
  assert.deepEqual(await c.call("echo", { n: 1 }), { n: 1 });
});

test("the client loads the binary the page names", async () => {
  const { FakeWorker, workers } = fakeWorkers();
  let compiled = null;
  const c = client({ Worker: FakeWorker, wasm: "wasm/sxir-0123456789abcdef.wasm", compile: async (url) => ((compiled = url), {}) });
  await c.call("echo", {});
  assert.equal(compiled, "https://example.test/playground/wasm/sxir-0123456789abcdef.wasm");
  assert.equal(workers[0].received[0].wasm, compiled);
  assert.equal(new SXIRClient("https://example.test/playground/", { wasm: null }).wasm, "https://example.test/playground/sxir.wasm");
});

test("a stack overflow restarts the worker", async () => {
  const { FakeWorker, workers } = fakeWorkers();
  const c = client({ Worker: FakeWorker });
  let reason = null;
  c.onrestart = (r) => (reason = r);
  await assert.rejects(c.call("overflow", {}), /more stack than the browser provides/);
  assert.match(reason, /too much recursion/);
  assert.deepEqual(await c.call("echo", { n: 1 }), { n: 1 });
  assert.equal(workers.length, 2);
});

test("an error the worker did not catch restarts it", async () => {
  const { FakeWorker, workers } = fakeWorkers();
  const c = client({ Worker: FakeWorker });
  await assert.rejects(c.call("crash", {}), /more stack than the browser provides/);
  assert.deepEqual(await c.call("echo", { n: 1 }), { n: 1 });
  assert.equal(workers.length, 2);
});

function deferred() {
  let resolve, reject;
  const promise = new Promise((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}

test("default compilation shares a pending module only for the same resolved URL", async (t) => {
  const { FakeWorker, workers } = fakeWorkers();
  const modules = new Map(), fetched = [];
  t.mock.method(globalThis, "fetch", async (url) => { fetched.push(url); return { url }; });
  t.mock.method(WebAssembly, "compileStreaming", async (response) => {
    const { url } = await response;
    const pending = deferred(); modules.set(url, pending);
    return pending.promise;
  });
  const make = (wasm) => new SXIRClient("https://cache.test/playground/", { wasm, Worker: FakeWorker });
  const a = make("a.wasm"), same = make("./a.wasm"), b = make("b.wasm");
  const starts = [a.start(), same.start(), b.start()];
  await Promise.resolve(); await Promise.resolve();
  assert.deepEqual(fetched, [a.wasm, b.wasm]);
  const moduleA = { binary: "a" }, moduleB = { binary: "b" };
  modules.get(b.wasm).resolve(moduleB); modules.get(a.wasm).resolve(moduleA);
  await Promise.all(starts);
  assert.deepEqual(workers.map((w) => w.received[0].module), [moduleB, moduleA, moduleA]);
  const cached = make("a.wasm"); await cached.start();
  assert.equal(fetched.length, 2);
  assert.equal(workers.at(-1).received[0].module, moduleA);
});

test("a failed compilation can retry without evicting a different URL", async (t) => {
  const { FakeWorker, workers } = fakeWorkers();
  const failed = deferred(), fetched = [];
  let fail = true;
  const stableModule = { binary: "stable" }, retriedModule = { binary: "retry" };
  t.mock.method(globalThis, "fetch", async (url) => {
    fetched.push(url);
    return { url, ok: true, arrayBuffer: async () => { throw new Error("network down"); } };
  });
  t.mock.method(WebAssembly, "compileStreaming", async (response) => {
    const { url } = await response;
    if (url.endsWith("failed.wasm")) return fail ? failed.promise : retriedModule;
    return stableModule;
  });
  const make = (wasm) => new SXIRClient("https://retry.test/playground/", { wasm, Worker: FakeWorker });
  const bad = make("failed.wasm"), same = make("failed.wasm"), stable = make("stable.wasm");
  const failures = [assert.rejects(bad.start(), /network down/), assert.rejects(same.start(), /network down/)];
  await stable.start();
  failed.reject(new Error("stream failed"));
  await Promise.all(failures);
  fail = false;
  await bad.start();
  await make("stable.wasm").start();
  assert.equal(fetched.filter((url) => url === stable.wasm).length, 1);
  assert.equal(fetched.filter((url) => url === bad.wasm).length, 3); // stream, fallback, retry
  assert.equal(workers.at(-2).received[0].module, retriedModule);
  assert.equal(workers.at(-1).received[0].module, stableModule);
});

const fakeModule = Uint8Array.from([0, 0x61, 0x73, 0x6d, 1, 0, 0, 0, 7, 7]);

test("wasmBytes decompresses a gzip body and passes a WebAssembly body through", async () => {
  const gz = gzipSync(fakeModule);
  assert.deepEqual(new Uint8Array(await wasmBytes(new Response(gz))), fakeModule);
  // A server that decoded the stored gzip itself (Content-Encoding) delivers the module.
  assert.deepEqual(new Uint8Array(await wasmBytes(new Response(fakeModule))), fakeModule);
  await assert.rejects(wasmBytes(new Response(Uint8Array.from([0x1f, 0x8b, 1, 2, 3]))));
});

test("a compressed binary is fetched once, decompressed and compiled", async (t) => {
  const { FakeWorker, workers } = fakeWorkers();
  const fetched = [], compiled = [];
  t.mock.method(globalThis, "fetch", async (url) => { fetched.push(url); return new Response(gzipSync(fakeModule)); });
  t.mock.method(WebAssembly, "compileStreaming", async () => { throw new Error("compileStreaming used"); });
  t.mock.method(WebAssembly, "compile", async (bytes) => { compiled.push(new Uint8Array(bytes)); return { binary: "gz" }; });
  const c = new SXIRClient("https://gz.test/playground/", { wasm: "wasm/sxir-0123456789abcdef.wasm.gz", Worker: FakeWorker });
  await c.start();
  assert.deepEqual(fetched, ["https://gz.test/playground/wasm/sxir-0123456789abcdef.wasm.gz"]);
  assert.deepEqual(compiled, [fakeModule]);
  assert.deepEqual(workers[0].received[0].module, { binary: "gz" });
});

test("cancel reaches the worker only while it runs a call", async () => {
  const { FakeWorker, workers } = fakeWorkers();
  const c = client({ Worker: FakeWorker });
  c.cancel();
  const call = c.call("echo", { ms: 20 });
  while (!c.active) await sleep(1);
  c.cancel();
  await call;
  assert.deepEqual(workers[0].received.map((m) => m.type), ["init", undefined, "cancel"]);
});

test("an error that escapes a resumed parse restarts the worker and explains it", async () => {
  const { FakeWorker, workers } = fakeWorkers();
  const c = client({ Worker: FakeWorker });
  const call = c.call("hang", {});
  while (!c.active) await sleep(1);
  workers[0].onmessage({ data: { type: "exit", error: "Uncaught RangeError: Maximum call stack size exceeded" } });
  await assert.rejects(call, /more stack than the browser provides/);
  assert.ok(workers[0].terminated);
});

test("drop rejects the queued calls with the keys, and no others", async () => {
  const { FakeWorker, workers } = fakeWorkers();
  const c = client({ Worker: FakeWorker });
  const running = c.call("echo", { ms: 20, n: 1 });
  const trace = c.call("echo", { n: 2 }, { key: "trace" });
  const parse = c.call("echo", { n: 3 }, { key: "parse" });
  assert.equal(c.drop(["trace", "profile"]), 1);
  await assert.rejects(trace, { name: "SupersededError" });
  assert.deepEqual(await running, { ms: 20, n: 1 });
  assert.deepEqual(await parse, { n: 3 });
  assert.equal(workers[0].received.filter((m) => m.method).length, 2);
});

test("the client names the API version it needs to the worker", async () => {
  const { FakeWorker, workers } = fakeWorkers();
  const c = client({ Worker: FakeWorker });
  await c.start();
  assert.equal(workers[0].received[0].api, API_VERSION);
});
