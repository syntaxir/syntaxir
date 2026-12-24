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
import { parseArgs } from "node:util";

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

  const trace = await call("trace", { grammar, input: "[1]" });
  check("trace", trace.events.length > 0 && trace.events[0].rule === "main", JSON.stringify(trace).slice(0, 300));
  const profile = await call("profile", { grammar, input: "[1]" });
  check("profile", profile.profile.calls > 0 && profile.hints.length > 0, JSON.stringify(profile).slice(0, 300));
  const limited = await call("parse", { grammar, input, limits: { compute: 10 } });
  check("compute limit", limited.limit?.kind === "compute", JSON.stringify(limited).slice(0, 300));

  // A parse that takes long returns control, so that cancel stops it.
  const long = "[" + "1,".repeat(1_000_000) + "2]";
  const running = call("parse", { grammar, input: long });
  setTimeout(() => globalThis.sxir.cancel(), 100);
  const cancelled = await running;
  check("cancel", cancelled.cancelled === true && !cancelled.matched, JSON.stringify(cancelled).slice(0, 300));
  check("parse after cancel", (await call("parse", { grammar, input: "[1]" })).matched);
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
