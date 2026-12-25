// Runs the page's Web Worker, site/static/playground/worker.js, in a Node worker thread, with the
// parts of a browser worker's global scope that it uses. smoke.mjs gives it to the page's client as
// its Worker, so that the client, the worker and sxir.wasm run as they do in a page.
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import vm from "node:vm";
import { isMainThread, parentPort, Worker, workerData } from "node:worker_threads";

if (!isMainThread) {
  globalThis.self = globalThis;
  self.postMessage = (message) => parentPort.postMessage(message);
  // The worker script names wasm_exec.js by its URL in the site.
  self.importScripts = () => createRequire(import.meta.url)(workerData.wasmExec);
  // As in a browser, an error that no handler catches goes to self.onerror and leaves the worker running.
  process.on("uncaughtException", (err) => self.onerror?.(String(err)));
  vm.runInThisContext(readFileSync(workerData.worker, "utf8"), { filename: workerData.worker });
  parentPort.on("message", (data) => self.onmessage({ data }));
}

// workerClass returns a Worker class for SXIRClient that runs the script worker with the Go runtime
// support wasmExec.
export function workerClass({ worker, wasmExec }) {
  return class {
    constructor() {
      this.thread = new Worker(new URL(import.meta.url), { workerData: { worker, wasmExec } });
      this.thread.on("message", (data) => this.onmessage?.({ data }));
      this.thread.on("error", (err) => this.onerror?.({ message: String(err), preventDefault() {} }));
    }
    postMessage(message) {
      this.thread.postMessage(message);
    }
    terminate() {
      this.thread.terminate();
    }
  };
}
