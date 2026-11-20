"use client";
import { useEffect, useState } from "react";
import { EFFORTS, saveLLMSettings, usd } from "@/lib/llm";
import type { LLMModels, LLMOverview, LLMProvider, LLMScope, LLMSettings } from "@/types/llm";

const input = "w-full rounded-lg border border-slate-600 bg-slate-900 px-3 py-2 text-sm text-slate-100 focus:border-indigo-500 focus:outline-none";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

const TITLES: Record<LLMScope, { title: string; hint: string }> = {
  clips: { title: "Клипы", hint: "gpu-be: выбор хайлайтов и перевод субтитров" },
  stories: { title: "Истории", hint: "story-engine: сценарий, проверка фактов и подбор тем (проверка кадров — своей моделью STORY_MODEL_VISION)" },
  news: { title: "Новости", hint: "news-collector: посты и статьи сайта (эмбеддинги всегда через OpenRouter)" },
  quedula: { title: "Quedula: AI-редактор видео", hint: "naeb-be: планировщик правок видео (цветокор, эффекты, субтитры по текстовому запросу)" },
};
const PROVIDERS: { id: LLMProvider; label: string }[] = [
  { id: "openrouter", label: "OpenRouter" },
  { id: "anthropic", label: "Anthropic" },
];

function draftOf(o: LLMOverview): LLMSettings {
  const s = o.settings ?? o.effective;
  return { provider: s.provider || "openrouter", openrouter_model: s.openrouter_model, anthropic_model: s.anthropic_model, effort: s.effort };
}

export default function ProviderCard({ overview, models, onSaved }: { overview: LLMOverview; models: LLMModels | null; onSaved: (o: LLMOverview) => void }) {
  const [draft, setDraft] = useState<LLMSettings>(() => draftOf(overview));
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  useEffect(() => setDraft(draftOf(overview)), [overview]);

  const keys = overview.status?.providers;
  const defaults = overview.status?.defaults;
  const modelField = draft.provider === "anthropic" ? "anthropic_model" : "openrouter_model";
  const listID = `llm-models-${overview.scope}-${draft.provider}`;
  const dirty = JSON.stringify(draft) !== JSON.stringify(draftOf(overview));
  const selected = models?.openrouter.find((m) => m.id === (draft.openrouter_model || defaults?.openrouter_model));
  const key = overview.status?.openrouter_key;
  const balance = key?.total_credits != null && key.total_usage != null ? key.total_credits - key.total_usage : null;

  async function save() {
    setSaving(true);
    setError("");
    setNotice("");
    try {
      onSaved(await saveLLMSettings(overview.scope, draft));
      setNotice("Сохранено — следующие запросы пойдут через новую модель.");
    } catch (e) {
      setError(msg(e));
    } finally {
      setSaving(false);
    }
  }

  return (
    <section className="flex flex-col gap-4 rounded-xl border border-slate-700 bg-slate-800 p-4">
      <div>
        <h2 className="text-lg font-semibold">{TITLES[overview.scope].title}</h2>
        <p className="text-xs text-slate-400">{TITLES[overview.scope].hint}</p>
      </div>
      {overview.error && <p role="alert" className="text-sm text-amber-300">{overview.error}</p>}

      <fieldset className="flex flex-wrap gap-2">
        <legend className="mb-1 text-xs text-slate-400">Провайдер</legend>
        {PROVIDERS.map((p) => {
          const missing = keys ? !keys[p.id] : false;
          return (
            <label key={p.id} className={`flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-sm ${draft.provider === p.id ? "border-indigo-500 bg-indigo-500/10" : "border-slate-600"} ${missing ? "cursor-not-allowed opacity-50" : ""}`}>
              <input type="radio" name={`provider-${overview.scope}`} value={p.id} checked={draft.provider === p.id} disabled={missing}
                onChange={() => setDraft({ ...draft, provider: p.id })} />
              {p.label}
              {missing && <span className="text-xs text-slate-400">(нет ключа)</span>}
            </label>
          );
        })}
      </fieldset>

      <div className="grid gap-3 sm:grid-cols-3">
        <label className="text-xs text-slate-400 sm:col-span-2">
          Модель {draft.provider === "anthropic" ? "Anthropic" : "OpenRouter"}
          <input className={input} list={listID} value={draft[modelField]} spellCheck={false}
            placeholder={`по умолчанию: ${defaults?.[modelField] || "из env"}`}
            onChange={(e) => setDraft({ ...draft, [modelField]: e.target.value.trim() })} />
          <datalist id={listID}>
            {draft.provider === "anthropic"
              ? models?.anthropic.map((m) => <option key={m} value={m} />)
              : models?.openrouter.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
          </datalist>
        </label>
        <label className="text-xs text-slate-400">
          Reasoning effort
          <select className={input} value={draft.effort} onChange={(e) => setDraft({ ...draft, effort: e.target.value })}>
            {EFFORTS.map((e) => <option key={e} value={e}>{e || `по умолчанию${defaults?.effort ? ` (${defaults.effort})` : ""}`}</option>)}
          </select>
        </label>
      </div>
      {draft.provider === "openrouter" && selected && (
        <p className="text-xs text-slate-400">
          {selected.name} · контекст {selected.context_length.toLocaleString("ru-RU")} ·
          {selected.prompt_per_m != null && selected.completion_per_m != null
            ? ` $${selected.prompt_per_m.toFixed(2)} / $${selected.completion_per_m.toFixed(2)} за 1M вход/выход`
            : " цена зависит от маршрута"}
        </p>
      )}

      <div className="flex flex-wrap items-center gap-3">
        <button type="button" disabled={!dirty || saving} onClick={() => void save()}
          className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40">
          {saving ? "Сохраняю…" : "Сохранить"}
        </button>
        <span className="text-xs text-slate-400">
          Сейчас: <span className="text-slate-200">{overview.effective.provider} · {(overview.effective.provider === "anthropic" ? overview.effective.anthropic_model : overview.effective.openrouter_model) || "—"}</span>
          {overview.settings?.updated_at ? ` · изменено ${new Date(overview.settings.updated_at).toLocaleString("ru-RU")}` : " · значения из env"}
        </span>
      </div>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}

      {key && (
        <dl className="grid grid-cols-2 gap-2 border-t border-slate-700 pt-3 text-xs sm:grid-cols-4">
          <div><dt className="text-slate-400">OpenRouter сегодня</dt><dd className="text-sm text-slate-100">{usd(key.usage_daily)}</dd></div>
          <div><dt className="text-slate-400">За неделю</dt><dd className="text-sm text-slate-100">{usd(key.usage_weekly)}</dd></div>
          <div><dt className="text-slate-400">За месяц</dt><dd className="text-sm text-slate-100">{usd(key.usage_monthly)}</dd></div>
          <div>
            <dt className="text-slate-400">{balance != null ? "Баланс кредитов" : "Остаток лимита ключа"}</dt>
            <dd className="text-sm text-slate-100">{balance != null ? usd(balance) : key.limit_remaining != null ? usd(key.limit_remaining) : "без лимита"}</dd>
          </div>
        </dl>
      )}
      {overview.status?.key_error && <p className="text-xs text-amber-300">OpenRouter: {overview.status.key_error}</p>}
    </section>
  );
}
