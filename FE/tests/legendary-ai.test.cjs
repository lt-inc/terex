const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const assert = require("node:assert/strict");
const ts = require("typescript");

function load(file) {
  const filename = path.resolve(__dirname, "..", "src", file);
  const source = ts.transpileModule(fs.readFileSync(filename, "utf8"), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText;
  const exports = {};
  new Function("exports", "require", "Buffer", "AbortSignal", source)(
    exports,
    (name) => (name.startsWith("node:") ? require(name) : load(path.relative(path.resolve(__dirname, "..", "src"), path.resolve(path.dirname(filename), `${name}.ts`)))),
    Buffer, AbortSignal,
  );
  return exports;
}

const proxy = load("lib/legendary-ai-proxy.ts");
const lai = load("lib/legendary-ai.ts");

const auth = { mode: "ltid", username: "u", password: "p", publicURL: "https://admin.example.test" };
const base = { url: "http://legendary-ai-be.admin.svc:8080", token: "t".repeat(24), auth, session: { email: "ceo@legendary-trio.me" } };
const req = (method, p, init = {}) => new Request(`https://admin.example.test/api/legendary-ai/${p}`, { method, headers: { origin: "https://admin.example.test", host: "admin.example.test", ...(init.headers ?? {}) }, body: init.body });

test("only allow-listed routes resolve, and never outside /internal/admin", () => {
  assert.equal(proxy.legendaryTarget(base.url, ["settings"], "").href, "http://legendary-ai-be.admin.svc:8080/internal/admin/settings");
  assert.equal(proxy.legendaryTarget(base.url, ["openrouter", "key"], "").pathname, "/internal/admin/openrouter/key");
  assert.equal(proxy.legendaryTarget(base.url, ["spend"], "?days=30").search, "?days=30");
  for (const bad of [["..", "x"], ["settings", ".."], ["users"], ["settings/../spend"], [""], ["a\nb"]]) assert.equal(proxy.legendaryTarget(base.url, bad, ""), null, JSON.stringify(bad));
  assert.equal(proxy.legendaryTarget(base.url, ["spend"], "?days=1;drop"), null);
  assert.equal(proxy.legendaryTarget("http://user:pw@host/", ["spend"], ""), null);
  assert.equal(proxy.legendaryTarget(undefined, ["spend"], ""), null);
});

test("signed-out requests never reach the service", async () => {
  let called = false;
  const res = await proxy.proxyLegendaryAI(req("GET", "spend"), ["spend"], { ...base, session: null }, async () => { called = true; return new Response("{}"); });
  assert.equal(res.status, 401);
  assert.equal(called, false);
});

test("operator requests carry the bearer token, and the response passes through", async () => {
  let seen;
  const res = await proxy.proxyLegendaryAI(req("GET", "spend"), ["spend"], base, async (url, init) => { seen = { url: String(url), auth: init.headers.get("Authorization") }; return new Response('{"ok":1}', { status: 200 }); });
  assert.equal(res.status, 200);
  assert.equal(seen.url, "http://legendary-ai-be.admin.svc:8080/internal/admin/spend");
  assert.equal(seen.auth, `Bearer ${base.token}`);
  assert.deepEqual(await res.json(), { ok: 1 });
});

test("wrong methods, missing token and cross-origin writes are refused", async () => {
  const never = async () => { throw new Error("must not call"); };
  assert.equal((await proxy.proxyLegendaryAI(req("DELETE", "spend"), ["spend"], base, never)).status, 405);
  assert.equal((await proxy.proxyLegendaryAI(req("GET", "spend"), ["spend"], { ...base, token: "" }, never)).status, 503);
  const cross = new Request("https://admin.example.test/api/legendary-ai/settings", { method: "PUT", headers: { origin: "https://evil.test", host: "admin.example.test" }, body: "{}" });
  assert.equal((await proxy.proxyLegendaryAI(cross, ["settings"], base, never)).status, 403);
});

test("a rejected admin token is reported as our misconfiguration, not an operator error", async () => {
  const res = await proxy.proxyLegendaryAI(req("GET", "spend"), ["spend"], base, async () => new Response("{}", { status: 401 }));
  assert.equal(res.status, 502);
});

test("margin and aggregation", () => {
  const m = lai.margin(1, 130000, 100); // $1 cost = 100 credits; charged 130 credits
  assert.equal(Math.round(m.marginCredits), 30);
  assert.equal(Math.round(m.marginPct), 23);
  assert.equal(lai.margin(0, 0, 100).marginPct, null);
  const rows = [
    { day: "2026-11-01T00:00:00Z", model: "a/x", requests: 1, input_tokens: 1, output_tokens: 1, upstream_usd: 1, charged_milli: 1000 },
    { day: "2026-11-02T00:00:00Z", model: "a/x", requests: 2, input_tokens: 1, output_tokens: 1, upstream_usd: 2, charged_milli: 2000 },
    { day: "2026-11-02T00:00:00Z", model: "b/y", requests: 1, input_tokens: 1, output_tokens: 1, upstream_usd: 5, charged_milli: 6000 },
  ];
  assert.deepEqual(lai.byModel(rows).map((r) => [r.model, r.requests]), [["b/y", 1], ["a/x", 3]]);
  assert.deepEqual(lai.byDay(rows).map((r) => [r.day, r.requests]), [["2026-11-02", 3], ["2026-11-01", 1]]);
});

test("bot settings routes are allow-listed; presets may carry a bigger body than the rest", async () => {
  for (const p of ["search", "documents", "presets", "api-limits", "media"]) {
    assert.equal(proxy.legendaryTarget(base.url, [p], "").href, `http://legendary-ai-be.admin.svc:8080/internal/admin/${p}`);
  }
  const seen = [];
  const ok = async (url, init) => { seen.push(init.body.length); return new Response("{}", { status: 200 }); };
  const big = JSON.stringify({ presets: [{ prompt: "я".repeat(60 * 1024) }] });
  assert.equal((await proxy.proxyLegendaryAI(req("PUT", "presets", { body: big }), ["presets"], base, ok)).status, 200);
  assert.equal((await proxy.proxyLegendaryAI(req("PUT", "search", { body: big }), ["search"], base, ok)).status, 413);
  assert.equal((await proxy.proxyLegendaryAI(req("DELETE", "presets"), ["presets"], base, ok)).status, 405);
});

test("movePreset swaps within a kind and never crosses into the other one", () => {
  const p = (kind, slug) => ({ kind, slug, emoji: "", title: slug, prompt: "x", enabled: true });
  const list = [p("role", "a"), p("style", "s"), p("role", "b"), p("style", "t")];
  assert.deepEqual(lai.movePreset(list, 2, -1).map((x) => x.slug), ["b", "s", "a", "t"]);
  assert.deepEqual(lai.movePreset(list, 0, -1).map((x) => x.slug), ["a", "s", "b", "t"]);
  assert.deepEqual(lai.movePreset(list, 3, 1).map((x) => x.slug), ["a", "s", "b", "t"]);
});

test("the media model list is reachable as a nested path and only for GET", async () => {
  assert.equal(proxy.legendaryTarget(base.url, ["media", "models"], "").href, "http://legendary-ai-be.admin.svc:8080/internal/admin/media/models");
  const ok = async () => new Response("{}", { status: 200 });
  assert.equal((await proxy.proxyLegendaryAI(req("GET", "media/models"), ["media", "models"], base, ok)).status, 200);
  assert.equal((await proxy.proxyLegendaryAI(req("PUT", "media/models", { body: "{}" }), ["media", "models"], base, ok)).status, 405);
});

test("moveId reorders a list of model ids and ignores moves off the ends", () => {
  assert.deepEqual(lai.moveId(["a", "b", "c"], 1, -1), ["b", "a", "c"]);
  assert.deepEqual(lai.moveId(["a", "b", "c"], 1, 1), ["a", "c", "b"]);
  assert.deepEqual(lai.moveId(["a", "b"], 0, -1), ["a", "b"]);
  assert.deepEqual(lai.moveId(["a", "b"], 1, 1), ["a", "b"]);
  assert.deepEqual(lai.moveId([], 0, 1), []);
});

test("video and audio rows say what the model is for", () => {
  const v = lai.videoItem({ id: "google/veo-3.1", name: "Veo 3.1", durations: [4, 6, 8], aspect_ratios: ["16:9", "9:16"], first_frame: true, per_second_usd: 0.4, audio: true });
  assert.deepEqual(v.badges, ["🎬 видео", "🖼 фото → видео", "🔊 со звуком"]);
  assert.equal(v.detail, "$0.40/с · 4, 6, 8 с · 16:9, 9:16");
  const plain = lai.videoItem({ id: "x/plain", name: "", durations: [], aspect_ratios: [], first_frame: false, per_second_usd: 0, audio: false });
  assert.deepEqual(plain.badges, ["🎬 видео"]);
  assert.equal(plain.name, "x/plain");
  const music = lai.audioItem({ id: "google/lyria-3-pro-preview", name: "Lyria 3 Pro", description: "Songs", kind: "music", prices: { request: 0.08 } });
  assert.deepEqual(music.badges, ["🎵 музыка"]);
  assert.equal(music.detail, "$0.08 за запрос · Songs");
  const speech = lai.audioItem({ id: "openai/gpt-audio", name: "GPT Audio", description: "", kind: "audio", prices: { prompt: 0.0000025, completion: 0.00001 } });
  assert.deepEqual(speech.badges, ["🔊 речь и звук"]);
  assert.equal(speech.detail, "вход $2.50/1M · выход $10.00/1M");
});

test("filterItems matches name, id, badge and detail and leaves out what is already chosen", () => {
  const items = [
    { id: "google/veo-3.1", name: "Veo 3.1", badges: ["🎬 видео"], detail: "$0.40/с" },
    { id: "bytedance/seedance", name: "Seedance", badges: ["🎬 видео", "🖼 фото → видео"], detail: "" },
    { id: "google/lyria", name: "Lyria", badges: ["🎵 музыка"], detail: "songs" },
  ];
  const ids = (q, chosen = []) => lai.filterItems(items, q, chosen).map((x) => x.id);
  assert.deepEqual(ids(""), ["google/veo-3.1", "bytedance/seedance", "google/lyria"]);
  assert.deepEqual(ids("GOOGLE"), ["google/veo-3.1", "google/lyria"]);
  assert.deepEqual(ids("музыка"), ["google/lyria"]);
  assert.deepEqual(ids("фото"), ["bytedance/seedance"]);
  assert.deepEqual(ids("", ["google/veo-3.1"]), ["bytedance/seedance", "google/lyria"]);
  assert.deepEqual(ids("nothing"), []);
  assert.equal(lai.filterItems(Array.from({ length: 100 }, (_, i) => ({ id: `a/${i}`, name: "n", badges: [], detail: "" })), "", [], 40).length, 40);
});
