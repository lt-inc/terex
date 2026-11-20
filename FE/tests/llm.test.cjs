const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const assert = require("node:assert/strict");
const ts = require("typescript");

const calls = [];
function load(file) {
  const filename = path.resolve(__dirname, "..", "src", file);
  const source = ts.transpileModule(fs.readFileSync(filename, "utf8"), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText;
  const exports = {};
  new Function("exports", "require", source)(exports, () => ({ request: (url, init) => (calls.push({ url, init }), Promise.resolve({})) }));
  return exports;
}
const llm = load("lib/llm.ts");

test("the quedula scope is labelled and has its own usage source", () => {
  assert.match(llm.SCOPE_LABEL.quedula, /Quedula/);
  assert.ok(llm.USAGE_SOURCES.includes("quedula"));
  assert.equal(llm.USAGE_LABEL.quedula, "Quedula");
  assert.deepEqual(Object.keys(llm.SCOPE_LABEL).sort(), ["clips", "news", "quedula", "stories"]);
});

test("each scope and usage source talks to its own endpoint", async () => {
  calls.length = 0;
  await llm.fetchLLMOverview("quedula");
  await llm.saveLLMSettings("quedula", { provider: "openrouter", openrouter_model: "m", anthropic_model: "", effort: "" });
  await llm.fetchLLMUsage("quedula", 30);
  await llm.fetchLLMUsage("main", 7);
  await llm.fetchLLMUsage("news", 7);
  await llm.fetchLLMOverview("news");
  assert.deepEqual(
    calls.map((c) => c.url),
    ["/llm/quedula", "/llm/quedula/settings", "/llm/quedula/usage?days=30", "/llm/usage?days=7", "/news/llm/usage?days=7", "/news/llm"],
  );
  assert.equal(calls[1].init.method, "PUT");
});
