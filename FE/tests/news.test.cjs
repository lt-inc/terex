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
  new Function("exports", "require", source)(exports, () => ({}));
  return exports;
}
const news = load("lib/news-flow.ts");
const valid = () => ({ ...news.DEFAULT_NEWS_FLOW, name: "Crypto" });

test("a default flow with a name is valid and starts disabled in review mode", () => {
  const flow = valid();
  assert.equal(news.validateNewsFlow(flow), null);
  assert.equal(flow.enabled, false);
  assert.equal(flow.approve_mode, "by_approve");
});

test("validation mirrors the collector's limits", () => {
  const bad = (patch) => news.validateNewsFlow({ ...valid(), ...patch });
  assert.match(bad({ name: " " }), /название/i);
  assert.ok(bad({ posts_per_day: 0 }));
  assert.ok(bad({ posts_per_day: 49 }));
  assert.ok(bad({ window_start_hour: 22, window_end_hour: 9 }));
  assert.ok(bad({ window_end_hour: 25 }));
  assert.ok(bad({ min_relevance: 1.5 }));
  assert.ok(bad({ max_chars: 100 }));
  assert.ok(bad({ model: "two words" }));
  assert.ok(bad({ posts_per_day: 1.5 }));
  assert.match(bad({ comment_rate: 101 }), /админа/i);
  assert.ok(bad({ comment_rate: -1 }));
  assert.ok(bad({ comment_prompt: "я".repeat(1001) }));
  assert.equal(bad({ comment_rate: 15, comment_prompt: "Ироничный геймер" }), null);
});

test("a flow cannot be enabled without a channel and sources", () => {
  assert.match(news.validateNewsFlow({ ...valid(), enabled: true }), /канал/i);
  assert.match(news.validateNewsFlow({ ...valid(), enabled: true, channel_id: 1 }), /источник/i);
  assert.equal(news.validateNewsFlow({ ...valid(), enabled: true, channel_id: 1, source_ids: [3] }), null);
});

test("blockers explain why a flow is silent", () => {
  const flow = { ...valid(), id: 1 };
  assert.equal(news.flowBlockers(flow, true).length, 3);
  assert.ok(news.flowBlockers({ ...flow, enabled: true, channel_id: 1, source_ids: [1] }, false)[0].includes("OPENROUTER_API_KEY"));
  assert.deepEqual(news.flowBlockers({ ...flow, enabled: true, channel_id: 1, source_ids: [1] }, true), []);
});

test("relative time is readable and tolerant", () => {
  const now = Date.parse("2026-10-12T12:00:00Z");
  assert.equal(news.relativeTime(null, now), "—");
  assert.equal(news.relativeTime("garbage", now), "—");
  assert.equal(news.relativeTime("2026-10-12T11:59:40Z", now), "только что");
  assert.equal(news.relativeTime("2026-10-12T11:30:00Z", now), "30 мин назад");
  assert.equal(news.relativeTime("2026-10-12T09:00:00Z", now), "3 ч назад");
  assert.equal(news.relativeTime("2026-10-10T12:00:00Z", now), "2 дн назад");
});

test("every post status has a label and a style", () => {
  for (const status of ["pending", "approved", "published", "failed", "rejected", "expired"]) {
    assert.ok(news.POST_STATUS_LABEL[status] && news.POST_STATUS_STYLE[status], status);
  }
});

test("a flow may publish only to the site, but the site needs a section", () => {
  const siteOnly = { ...valid(), enabled: true, source_ids: [3], site_enabled: true };
  assert.match(news.validateNewsFlow(siteOnly), /раздел/i);
  assert.equal(news.validateNewsFlow({ ...siteOnly, site_section: "tech", site_section_title: "Технологии" }), null);
  assert.deepEqual(news.flowBlockers({ ...siteOnly, id: 1, site_section: "tech" }, true), []);
});

test("site settings mirror the collector's limits", () => {
  const bad = (patch) => news.validateNewsFlow({ ...valid(), ...patch });
  assert.ok(bad({ site_section: "Tech News" }));
  assert.ok(bad({ site_section: "-tech" }));
  assert.equal(bad({ site_section: "tech-2" }), null);
  assert.ok(bad({ site_telegram_url: "https://example.com/x" }));
  assert.equal(bad({ site_telegram_url: "https://t.me/my_news" }), null);
  assert.ok(bad({ site_per_day: 0 }));
  assert.ok(bad({ site_per_day: 51 }));
  assert.ok(bad({ site_min_sources: 21 }));
  assert.ok(bad({ site_prompt: "x".repeat(2001) }));
});

test("site markup keeps subheadings and the post markup", () => {
  const blocks = news.parseSiteMarkup("Lead **fact**.\n\n## What next\n- one\n> quote\n### Deep");
  assert.deepEqual(blocks.map((b) => b.kind), ["p", "p", "heading", "bullet", "quote", "heading"]);
  assert.equal(blocks[2].inlines[0].text, "What next");
  assert.equal(blocks[5].inlines[0].text, "Deep");
  assert.ok(blocks[0].inlines.some((i) => i.bold && i.text === "fact"));
});

test("site tags are split, trimmed and deduplicated", () => {
  assert.deepEqual(news.parseSiteTags(" #Bitcoin, ECB ;bitcoin,,  rate   cut "), ["Bitcoin", "ECB", "rate cut"]);
  assert.deepEqual(news.parseSiteTags(""), []);
});

test("every site status has a label and a style", () => {
  for (const status of ["draft", "published", "rejected"]) {
    assert.ok(news.SITE_STATUS_LABEL[status] && news.SITE_STATUS_STYLE[status], status);
  }
});

test("YouTube flow destinations reuse the account of a listed Telegram channel", () => {
  const fs = require("node:fs");
  const path = require("node:path");
  const ts = require("typescript");
  const source = ts.transpileModule(fs.readFileSync(path.resolve(__dirname, "..", "src", "lib", "telegram.ts"), "utf8"), {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2022 },
  }).outputText;
  const lib = {};
  new Function("exports", source)(lib);
  const accounts = [
    { id: 1, platform: "youtube", name: "Main", connection_state: "connected" },
    { id: 2, platform: "telegram", name: "GTA VI", connection_state: "connected", remote_account_id: "-1001", remote_account_name: "GTA VI Hot news (@GTA6_hot_hub)" },
    { id: 3, platform: "telegram", name: "Old", connection_state: "connected", remote_account_id: "-1009" },
  ];
  const channels = [
    { id: 10, title: "GTA VI Hot news", chat_id: "@gta6_hot_hub", status: "ok" },
    { id: 11, title: "IT Hot", chat_id: "@it_hot_hub", status: "ok" },
    { id: 12, title: "Broken", chat_id: "@broken", status: "error" },
  ];
  const opts = lib.flowDestinations(accounts, channels);
  assert.deepEqual(opts.map((o) => o.value), ["a:1", "a:2", "c:11", "c:12", "a:3"]);
  assert.equal(opts.find((o) => o.value === "c:11").chat, "@it_hot_hub");
  assert.equal(opts.find((o) => o.value === "c:12").disabled, true);
  assert.equal(lib.telegramChannelURL(accounts[1]), "https://t.me/GTA6_hot_hub");
  assert.equal(lib.telegramChannelURL(accounts[2]), "https://t.me/c/9");
});
