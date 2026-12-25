// Smoke test of the playground's WebAssembly API in Node.
//
//   node smoke.mjs --wasm sxir.wasm --wasm-exec wasm_exec.js --cli path/to/sxir --repo path/to/repository
//
// It loads sxir.wasm, and for each example of cmd/playground/examples.txt compiles the grammar, parses the
// sample input and checks that the results match what the sxir command prints: the JSON tree, the
// S-expression, the errors, recognition (-recognize), other backends and units, fmt and gen -types.
// It exits with status 1 if any check fails. cmd/playground/wasm_test.go runs it as part of go test.

import { spawnSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import os from "node:os";
import { createRequire } from "node:module";
import path from "node:path";
import { pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { workerClass } from "./nodeworker.mjs";

const { values: args } = parseArgs({
  options: {
    wasm: { type: "string" },
    "wasm-exec": { type: "string" },
    cli: { type: "string" },
    repo: { type: "string" },
  },
});
for (const k of ["wasm", "wasm-exec", "cli", "repo"]) {
  if (!args[k]) {
    console.error(`missing --${k}`);
    process.exit(2);
  }
}

let failures = 0;
let checks = 0;
function check(name, ok, detail = "") {
  checks++;
  if (!ok) {
    failures++;
    console.log(`FAIL ${name}${detail ? "\n" + detail : ""}`);
  }
}
function diff(got, want) {
  const g = String(got).split("\n");
  const w = String(want).split("\n");
  for (let i = 0; i < Math.max(g.length, w.length); i++) {
    if (g[i] !== w[i]) return `  line ${i + 1}:\n    got  ${JSON.stringify(g[i])}\n    want ${JSON.stringify(w[i])}`;
  }
  return "";
}

// Load the Go runtime support and start the program, which installs globalThis.sxir.
createRequire(import.meta.url)(path.resolve(args["wasm-exec"]));
const go = new globalThis.Go();
const { instance } = await WebAssembly.instantiate(readFileSync(args.wasm), go.importObject);
const exited = go.run(instance);
if (!globalThis.sxir) {
  await Promise.race([exited, new Promise((r) => setTimeout(r, 100))]);
}
if (!globalThis.sxir) {
  console.error("sxir.wasm did not install globalThis.sxir");
  process.exit(1);
}
// The methods that parse return a promise; the others return the response.
const call = async (method, req) => JSON.parse(await globalThis.sxir[method](JSON.stringify(req ?? {})));

// cli runs the sxir command and returns its standard output, error (without the "sxir: " prefix) and
// exit status.
function cli(...argv) {
  const r = spawnSync(args.cli, argv, { cwd: args.repo, encoding: "utf8", maxBuffer: 1 << 28 });
  if (r.error) throw r.error;
  return { out: r.stdout, err: r.stderr.replace(/^sxir: /, "").replace(/\n$/, ""), status: r.status };
}

// errorText renders syntax errors as the sxir command prints them.
const errorText = (res) => (res.errors ?? []).map((e) => `${e.line}:${e.col}: ${e.message}`).join("\n");

const manifest = readFileSync(path.join(args.repo, "cmd", "playground", "examples.txt"), "utf8")
  .split("\n")
  .filter((l) => l.trim() && !l.startsWith("#"))
  .map((l) => {
    const [name, grammar, input] = l.trim().split(/\s+/);
    return { name, grammar, input };
  });
check("manifest has examples", manifest.length >= 6, `got ${manifest.length}`);

for (const ex of manifest) {
  const grammar = readFileSync(path.join(args.repo, ex.grammar), "utf8");
  const input = readFileSync(path.join(args.repo, ex.input), "utf8");
  const tag = `${ex.name}:`;

  const info = await call("compile", { grammar });
  check(`${tag} compile`, info.ok && info.diagnostics.length === 0, JSON.stringify(info.diagnostics));
  check(`${tag} rules`, info.rules.some((r) => r.name === "main") && info.start === "main");

  const res = await call("parse", { grammar, input });
  const want = cli("parse", "-g", ex.grammar, "-i", input);
  check(`${tag} json`, (res.json ?? "") + (res.json ? "\n" : "") === want.out, diff(res.json, want.out.replace(/\n$/, "")));
  check(`${tag} errors`, (res.error || errorText(res)) === want.err, `  got  ${errorText(res)}\n  want ${want.err}`);
  check(`${tag} matched`, res.matched === (want.out !== ""));

  const sexpr = cli("parse", "-g", ex.grammar, "-f", "sexpr", "-i", input);
  check(`${tag} sexpr`, (res.sexpr ? res.sexpr + "\n" : "") === sexpr.out, diff(res.sexpr, sexpr.out.replace(/\n$/, "")));

  const rec = await call("parse", { grammar, input, recognize: true });
  const wantRec = cli("parse", "-g", ex.grammar, "-recognize", "-i", input);
  check(`${tag} recognize`, (rec.matched && rec.errors === undefined) === (wantRec.out === "ok\n") && rec.json === undefined,
    `  got ${JSON.stringify(rec)}\n  want ${JSON.stringify(wantRec)}`);

  for (const backend of ["closure", "bytecode", "bytecode-iterative"]) {
    const b = await call("parse", { grammar, input, backend });
    check(`${tag} backend ${backend}`, b.json === res.json && errorText(b) === errorText(res), diff(b.json, res.json));
  }

  const bytes = await call("parse", { grammar, input, unit: "bytes" });
  const wantBytes = cli("parse", "-g", ex.grammar, "-unit", "bytes", "-i", input);
  check(`${tag} bytes`, (bytes.json ? bytes.json + "\n" : "") === wantBytes.out && errorText(bytes) === wantBytes.err,
    diff(bytes.json, wantBytes.out.replace(/\n$/, "")));

  const fmt = await call("format", { grammar });
  check(`${tag} fmt`, fmt.formatted === cli("fmt", ex.grammar).out, diff(fmt.formatted, cli("fmt", ex.grammar).out));

  const gen = await call("generate", { grammar, package: "parser", types: true });
  // The playground shows the generated files one after another, each under a banner, and offers each on its own.
  const outDir = mkdtempSync(path.join(os.tmpdir(), "sxir-smoke-"));
  const wantGen = cli("gen", "-g", ex.grammar, "-module", "example.com/parser", "-lib", "import", "-types", "-o", outDir);
  const goFiles = ["parser.go", "api.go", "types/types.go"];
  const wantCode = goFiles
    .map((f) => `// ===== ${f} =====\n\n` + readFileSync(path.join(outDir, f), "utf8"))
    .join("\n");
  const wantFiles = goFiles.map((f) => ({ path: f, content: readFileSync(path.join(outDir, f), "utf8") }));
  rmSync(outDir, { recursive: true, force: true });
  check(`${tag} gen -types`, wantGen.status === 0 && gen.code === wantCode, wantGen.status !== 0 ? wantGen.err : diff(gen.code, wantCode));
  // The files are also offered separately: the joined text above is not a compilable file.
  check(`${tag} gen files`, JSON.stringify(gen.files) === JSON.stringify(wantFiles), diff(JSON.stringify(gen.files), JSON.stringify(wantFiles)));
}

// Deep nesting ends with an error instead of overflowing the JavaScript stack, which would stop the
// program (every later call would then fail).
{
  const grammar = readFileSync(path.join(args.repo, "testdata/grammars/json/json.sxir"), "utf8");
  for (const n of [400, 5000]) {
    const input = "[".repeat(n) + "]".repeat(n);
    for (const backend of ["", "closure", "bytecode"]) {
      let res;
      try {
        res = await call("parse", { grammar, input, backend });
      } catch (err) {
        res = { crash: String(err) };
      }
      check(`nesting ${n} ${backend || "default"}`, res.matched === false && /^nesting too deep: more than \d+ nested recursive rule calls$/.test(res.error),
        JSON.stringify(res).slice(0, 300));
    }
    let res;
    try {
      res = await call("parse", { grammar, input, backend: "bytecode-iterative" });
    } catch (err) {
      res = { crash: String(err) };
    }
    check(`nesting ${n} bytecode-iterative`, res.matched === true && res.json === undefined && /^the tree is nested \d+ levels deep/.test(res.error),
      JSON.stringify(res).slice(0, 300));
    const rec = await call("parse", { grammar, input, backend: "bytecode-iterative", recognize: true });
    check(`nesting ${n} recognize`, rec.matched === true && !rec.error, JSON.stringify(rec).slice(0, 300));
  }
  const ok = await call("parse", { grammar, input: "[".repeat(100) + "]".repeat(100) });
  check("moderate nesting", ok.matched && ok.json && !ok.error, JSON.stringify(ok).slice(0, 300));
}

// The playground's limits are 350 nested rule calls and 350 levels of a tree: one more of either is
// refused. The k letters below make k+1 nested calls and a tree k+1 levels deep.
{
  const grammar = '@start\nrule main = "a" main?\n';
  const parse = (k, req) => call("parse", { grammar, input: "a".repeat(k), ...req });
  const calls = await parse(349, { recognize: true });
  check("350 rule calls", calls.matched === true && !calls.error, JSON.stringify(calls).slice(0, 300));
  check("351 rule calls", (await parse(350, { recognize: true })).error === "nesting too deep: more than 350 nested recursive rule calls");
  const tree = await parse(349, { backend: "bytecode-iterative" });
  check("350 levels", tree.depth === 350 && !!tree.json && !!tree.sexpr, JSON.stringify(tree).slice(0, 300));
  check("351 levels", (await parse(350, { backend: "bytecode-iterative" })).error ===
    "the tree is nested 351 levels deep, more than the 350 levels the playground can show");
}

// The runtime features: a Document edit, a stream, a trace, a profile and limits.
{
  const grammar = readFileSync(path.join(args.repo, "testdata/grammars/json/json.sxir"), "utf8");
  const input = "[" + "1,".repeat(100) + "2]";
  const opened = await call("documentOpen", { grammar, input });
  const edited = await call("documentEdit", { start: 1, end: 2, text: "7" });
  const fresh = await call("parse", { grammar, input: "[7" + input.slice(2) });
  check("document edit", opened.matched && edited.json === fresh.json && edited.stats.reused > 0, JSON.stringify(edited.stats));
  await call("documentClose");
  check("document closed", (await call("documentEdit", { start: 0, end: 0, text: "" })).error === "no document is open");

  const csv = readFileSync(path.join(args.repo, "testdata/grammars/csv/csv.sxir"), "utf8");
  const records = readFileSync(path.join(args.repo, "testdata/grammars/csv/basic.txt"), "utf8");
  const stream = await call("stream", { grammar: csv, input: records, chunkSize: 4 });
  check("stream", stream.matched && stream.elements.length > 1 && stream.elements[0].read < stream.elements.at(-1).read, JSON.stringify(stream).slice(0, 300));

  // Trace and profile are printed as the command prints them with the same backend: the calls that a
  // parse makes differ between backends. A request that names none runs on bytecode, where the
  // command uses closure for a grammar, so the command is given the backend.
  const json = "testdata/grammars/json/json.sxir";
  // The times of two parses differ.
  const untimed = (text) => text.replace(/[\d.]+(µs|ms|s)\b/g, "T").replace(/ +[\d.]+(?= +\d+ *$)/gm, " S").replace(/ +/g, " ")
    .split("\n").filter((l) => !l.startsWith("- ")).sort().join("\n");
  for (const [backend, flag] of [["", "bytecode"], ["closure", "closure"]]) {
    const trace = await call("trace", { grammar, input: "[1]", backend });
    const wantTrace = cli("trace", "-g", json, "-backend", flag, "-i", "[1]").out;
    check(`trace ${flag}`, trace.events > 0 && trace.text === wantTrace, diff(trace.text, wantTrace));
    const profile = await call("profile", { grammar, input: "[1]", backend });
    const wantProfile = cli("profile", "-g", json, "-backend", flag, "-n", "0", "-i", "[1]").out;
    check(`profile ${flag}`, profile.profile.calls > 0 && untimed(profile.text) === untimed(wantProfile), diff(untimed(profile.text), untimed(wantProfile)));
  }
  const limited = await call("parse", { grammar, input, limits: { compute: 10 } });
  check("compute limit", limited.limit?.kind === "compute", JSON.stringify(limited).slice(0, 300));
}

// The page's client and Web Worker with the binary.
{
  const json = readFileSync(path.join(args.repo, "testdata/grammars/json/json.sxir"), "utf8");
  const csv = readFileSync(path.join(args.repo, "testdata/grammars/csv/csv.sxir"), "utf8");
  const { SXIRClient } = await import(pathToFileURL(path.join(args.repo, "site/static/assets/sxir-client.js")));
  const binary = readFileSync(args.wasm);
  const client = new SXIRClient("file:///playground/", {
    timeout: 60000,
    wasm: "file:///playground/sxir.wasm",
    compile: async () => new WebAssembly.Module(binary),
    Worker: workerClass({ worker: path.join(args.repo, "site/static/playground/worker.js"), wasmExec: path.resolve(args["wasm-exec"]) }),
  });
  let restarts = 0;
  client.onrestart = () => restarts++;
  check("client version", (await client.start()).api === 2);

  // A parse that takes long returns control, so that the worker receives a cancel and stops it.
  const long = "[" + "1,".repeat(1_000_000) + "2]";
  const cancel = async (name, method, req) => {
    const running = client.call(method, req);
    setTimeout(() => client.cancel(), 100);
    let res;
    try {
      res = await running;
    } catch (err) {
      res = { crash: String(err) };
    }
    check(`cancel ${name}`, res.cancelled === true && !res.matched, JSON.stringify(res).slice(0, 300));
  };
  await cancel("parse", "parse", { grammar: json, input: long });
  await cancel("trace", "trace", { grammar: json, input: long });
  await cancel("profile", "profile", { grammar: json, input: long });
  await cancel("stream", "stream", { grammar: csv, input: "a,b\n".repeat(500_000) });
  await cancel("documentOpen", "documentOpen", { grammar: json, input: long });
  check("document small", (await client.call("documentOpen", { grammar: json, input: "[1]" })).matched);
  await cancel("documentEdit", "documentEdit", { start: 0, end: 3, text: long });
  const after = await client.call("documentEdit", { start: 0, end: long.length, text: "[2]" });
  check("edit after cancel", after.matched === true && after.sexpr !== "", JSON.stringify(after).slice(0, 300));
  check("parse after cancel", (await client.call("parse", { grammar: json, input: "[1]" })).matched);
  check("no restart for a cancel", restarts === 0, `${restarts} restarts`);

  // A limit that the request sets overrides the playground's, so that a parse overflows the stack
  // after it has returned control. The worker reports the error and the client replaces it.
  const deep = "[".repeat(200_000) + "]".repeat(200_000);
  let overflow = "answered";
  try {
    overflow = JSON.stringify(await client.call("parse", { grammar: json, input: deep, limits: { depth: 1_000_000_000 } })).slice(0, 300);
  } catch (err) {
    overflow = err.message;
  }
  check("stack overflow", /needed more stack than the browser provides/.test(overflow) && restarts === 1, `${restarts} restarts: ${overflow}`);
  check("parse after restart", (await client.call("parse", { grammar: json, input: "[1]" })).matched);
  check("no document after restart", (await client.call("documentEdit", { start: 0, end: 0, text: "" })).error === "no document is open");
  client.restart("end of test");
}

// Grammar errors come back as diagnostics with positions.
const bad = await call("compile", { grammar: "rule main = (\n" });
check("diagnostic position", bad.ok === false && bad.diagnostics[0]?.line === 2 && bad.diagnostics[0]?.col === 1,
  JSON.stringify(bad));
// The program keeps running after an error response.
const invalid = JSON.parse(await globalThis.sxir.parse("{"));
check("invalid request", invalid.error?.startsWith("invalid request"), JSON.stringify(invalid));
check("version", (await call("version")).go?.startsWith("go"));

console.log(`${checks - failures}/${checks} checks passed`);
process.exit(failures ? 1 : 0);
