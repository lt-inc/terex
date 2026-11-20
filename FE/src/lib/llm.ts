import { request } from "./api";
import type { LLMModels, LLMOverview, LLMScope, LLMSettings, LLMUsageReport, LLMUsageRow } from "@/types/llm";

function json(method: string, data: unknown): RequestInit {
  return { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) };
}

// Clips (gpu-be) and stories (story-engine) are configured in main-be, news in news-collector (through
// the /api/news proxy), quedula in Quedula itself (main-be proxies its cluster-internal API).
const base: Record<LLMScope, string> = { clips: "/llm", stories: "/llm/stories", news: "/news/llm", quedula: "/llm/quedula" };

export const SCOPE_LABEL: Record<LLMScope, string> = {
  clips: "Клипы",
  stories: "Истории",
  news: "Новости",
  quedula: "Quedula: AI-редактор видео",
};

// Usage lives where it is recorded: main-be's report covers gpu-be and story-engine, news-collector and
// Quedula each report their own.
export type UsageSource = "main" | "news" | "quedula";
export const USAGE_SOURCES: UsageSource[] = ["main", "news", "quedula"];
export const USAGE_LABEL: Record<UsageSource, string> = { main: "клипы и истории", news: "новости", quedula: "Quedula" };

const USAGE_BASE: Record<UsageSource, string> = { main: "/llm", news: "/news/llm", quedula: "/llm/quedula" };

export const fetchLLMOverview = (scope: LLMScope, signal?: AbortSignal) => request<LLMOverview>(base[scope], { signal });
export const saveLLMSettings = (scope: LLMScope, settings: LLMSettings) =>
  request<LLMOverview>(`${base[scope]}/settings`, json("PUT", settings));
export const fetchLLMUsage = (source: UsageSource, days: number, signal?: AbortSignal) =>
  request<LLMUsageReport>(`${USAGE_BASE[source]}/usage?days=${days}`, { signal });
export const fetchLLMModels = (signal?: AbortSignal) => request<LLMModels>("/llm/models", { signal });

export const EFFORTS = ["", "low", "medium", "high", "xhigh", "max"] as const;

export interface UsageTotals {
  requests: number;
  failed: number;
  input_tokens: number;
  output_tokens: number;
  cost_usd: number;
  priced_requests: number;
}

const zero = (): UsageTotals => ({ requests: 0, failed: 0, input_tokens: 0, output_tokens: 0, cost_usd: 0, priced_requests: 0 });

function add(t: UsageTotals, r: UsageTotals) {
  t.requests += r.requests;
  t.failed += r.failed;
  t.input_tokens += r.input_tokens;
  t.output_tokens += r.output_tokens;
  t.cost_usd += r.cost_usd;
  t.priced_requests += r.priced_requests;
}

export function totals(rows: LLMUsageRow[]): UsageTotals {
  const t = zero();
  rows.forEach((r) => add(t, r));
  return t;
}

// One entry per UTC day from `since` to today, empty days included (the chart needs the gaps).
export function byDay(rows: LLMUsageRow[], days: number, today = new Date()): { day: string; totals: UsageTotals }[] {
  const out = new Map<string, UsageTotals>();
  const end = Date.UTC(today.getUTCFullYear(), today.getUTCMonth(), today.getUTCDate());
  for (let i = days - 1; i >= 0; i--) out.set(new Date(end - i * 86400000).toISOString().slice(0, 10), zero());
  rows.forEach((r) => {
    const t = out.get(r.day);
    if (t) add(t, r);
  });
  return [...out].map(([day, t]) => ({ day, totals: t }));
}

export type ModelRow = UsageTotals & { service: string; provider: string; model: string };

// Rows grouped by service × provider × model, the most expensive (then the busiest) first.
export function byModel(rows: LLMUsageRow[]): ModelRow[] {
  const out = new Map<string, ModelRow>();
  rows.forEach((r) => {
    const key = `${r.service}\u0000${r.provider}\u0000${r.model}`;
    let m = out.get(key);
    if (!m) {
      m = { ...zero(), service: r.service, provider: r.provider, model: r.model };
      out.set(key, m);
    }
    add(m, r);
  });
  return [...out.values()].sort((a, b) => b.cost_usd - a.cost_usd || b.requests - a.requests);
}

export const usd = (v: number) => (v === 0 ? "$0" : v < 0.01 ? `$${v.toFixed(4)}` : `$${v.toFixed(2)}`);
export const tokens = (v: number) =>
  v >= 1e6 ? `${(v / 1e6).toFixed(v >= 1e7 ? 0 : 1)}M` : v >= 1e3 ? `${(v / 1e3).toFixed(v >= 1e4 ? 0 : 1)}k` : String(v);
