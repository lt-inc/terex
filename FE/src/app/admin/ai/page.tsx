"use client";
import { useCallback, useEffect, useState } from "react";
import LegendaryKeyCard from "@/components/legendary-ai/KeyCard";
import ProviderCard from "@/components/llm/ProviderCard";
import UsageDashboard from "@/components/llm/UsageDashboard";
import { SCOPE_LABEL, USAGE_LABEL, USAGE_SOURCES, fetchLLMModels, fetchLLMOverview, fetchLLMUsage } from "@/lib/llm";
import type { LLMModels, LLMOverview, LLMScope, LLMUsageRow } from "@/types/llm";

const SCOPES: LLMScope[] = ["clips", "stories", "news", "quedula"];
const PERIODS = [1, 7, 30, 90];
const button = "rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

export default function AIPage() {
  const [overviews, setOverviews] = useState<Partial<Record<LLMScope, LLMOverview>>>({});
  const [models, setModels] = useState<LLMModels | null>(null);
  const [rows, setRows] = useState<LLMUsageRow[]>([]);
  const [days, setDays] = useState(7);
  const [errors, setErrors] = useState<string[]>([]);
  const [usageErrors, setUsageErrors] = useState<string[]>([]);

  const loadUsage = useCallback(async (period: number) => {
    const res = await Promise.allSettled(USAGE_SOURCES.map((s) => fetchLLMUsage(s, period)));
    setRows(res.flatMap((r) => (r.status === "fulfilled" ? r.value.rows : [])));
    setUsageErrors(res.flatMap((r, i) => (r.status === "rejected" ? [`Расход (${USAGE_LABEL[USAGE_SOURCES[i]]}): ${msg(r.reason)}`] : [])));
  }, []);

  const loadOverviews = useCallback(async () => {
    const res = await Promise.allSettled(SCOPES.map((s) => fetchLLMOverview(s)));
    const next: Partial<Record<LLMScope, LLMOverview>> = {};
    const errs: string[] = [];
    res.forEach((r, i) => {
      if (r.status === "fulfilled") next[SCOPES[i]] = r.value;
      else errs.push(`${SCOPE_LABEL[SCOPES[i]]}: ${msg(r.reason)}`);
    });
    setOverviews(next);
    setErrors(errs);
  }, []);

  useEffect(() => {
    void loadOverviews();
  }, [loadOverviews]);
  useEffect(() => {
    void loadUsage(days);
  }, [days, loadUsage]);
  useEffect(() => {
    fetchLLMModels().then(setModels, () => setModels(null));
  }, []);

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">ИИ: провайдеры, модели и расход</h1>
        <button type="button" className={button} onClick={() => void Promise.all([loadOverviews(), loadUsage(days)])}>Обновить</button>
      </div>
      {[...errors, ...usageErrors].length > 0 && <p role="alert" className="text-sm text-red-400">{[...errors, ...usageErrors].join(" · ")}</p>}
      {models?.error && <p className="text-xs text-amber-300">Список моделей OpenRouter недоступен ({models.error}) — id можно ввести вручную.</p>}

      <div className="grid gap-4 xl:grid-cols-2">
        {SCOPES.map((s) => {
          const o = overviews[s];
          return o ? (
            <ProviderCard key={s} overview={o} models={models} onSaved={(v) => setOverviews((prev) => ({ ...prev, [s]: v }))} />
          ) : null;
        })}
      </div>

      <LegendaryKeyCard />

      <div className="flex flex-wrap items-center gap-2">
        <h2 className="mr-2 text-lg font-semibold">Расход</h2>
        {PERIODS.map((p) => (
          <button key={p} type="button" aria-pressed={days === p}
            className={`rounded-lg px-3 py-1.5 text-sm ${days === p ? "bg-indigo-600 text-white" : "bg-slate-700 hover:bg-slate-600"}`}
            onClick={() => setDays(p)}>
            {p === 1 ? "Сегодня" : `${p} дн.`}
          </button>
        ))}
      </div>
      <UsageDashboard rows={rows} days={days} />
    </div>
  );
}
