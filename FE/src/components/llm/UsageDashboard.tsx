"use client";
import { useMemo, useState } from "react";
import { byDay, byModel, tokens, totals, usd } from "@/lib/llm";
import type { LLMUsageRow } from "@/types/llm";

const SERVICE: Record<string, string> = { "gpu-be": "Клипы", "story-engine": "Истории", "news-collector": "Новости", quedula: "Quedula" };

function Tile({ label, value, note }: { label: string; value: string; note?: string }) {
  return (
    <div className="rounded-xl border border-slate-700 bg-slate-800 p-4">
      <p className="text-xs text-slate-400">{label}</p>
      <p className="mt-1 text-2xl font-semibold tabular-nums text-slate-100">{value}</p>
      {note && <p className="mt-1 text-xs text-slate-400">{note}</p>}
    </div>
  );
}

// Daily spend: one series, so no legend; each bar has its own hover/focus tooltip and the table below
// is the text view of the same data.
function DailyChart({ rows, days }: { rows: LLMUsageRow[]; days: number }) {
  const data = useMemo(() => byDay(rows, days), [rows, days]);
  const [hover, setHover] = useState<number | null>(null);
  const byCost = data.some((d) => d.totals.cost_usd > 0);
  const value = (i: number) => (byCost ? data[i].totals.cost_usd : data[i].totals.input_tokens + data[i].totals.output_tokens);
  const top = Math.max(...data.map((_, i) => value(i)), 0);
  const h = hover != null ? data[hover] : null;
  return (
    <section className="rounded-xl border border-slate-700 bg-slate-800 p-4">
      <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="text-sm font-semibold">{byCost ? "Расход по дням, $" : "Токены по дням"}</h3>
        <p className="min-h-4 text-xs tabular-nums text-slate-300" aria-live="polite">
          {h ? `${h.day}: ${usd(h.totals.cost_usd)} · ${h.totals.requests} запр. · ${tokens(h.totals.input_tokens)} вход / ${tokens(h.totals.output_tokens)} выход` : `макс. ${byCost ? usd(top) : tokens(top)}`}
        </p>
      </div>
      <div className="flex h-40 items-end gap-0.5 border-b border-slate-600" onMouseLeave={() => setHover(null)}>
        {data.map((d, i) => {
          const v = value(i);
          const pct = top > 0 ? Math.max((v / top) * 100, v > 0 ? 2 : 0) : 0;
          return (
            <button key={d.day} type="button" aria-label={`${d.day}: ${usd(d.totals.cost_usd)}, ${d.totals.requests} запросов`}
              className="group flex h-full min-w-0 flex-1 items-end focus:outline-none" onMouseEnter={() => setHover(i)} onFocus={() => setHover(i)} onBlur={() => setHover(null)}>
              <span className={`block w-full rounded-t ${hover === i ? "bg-indigo-300" : "bg-indigo-400"} group-focus-visible:ring-2 group-focus-visible:ring-indigo-200`} style={{ height: `${pct}%` }} />
            </button>
          );
        })}
      </div>
      <div className="mt-1 flex justify-between text-xs text-slate-400 tabular-nums">
        <span>{data[0]?.day}</span>
        <span>{data[data.length - 1]?.day}</span>
      </div>
    </section>
  );
}

export default function UsageDashboard({ rows, days }: { rows: LLMUsageRow[]; days: number }) {
  const t = useMemo(() => totals(rows), [rows]);
  const models = useMemo(() => byModel(rows), [rows]);
  const unpriced = t.requests - t.priced_requests;
  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Tile label="Запросы" value={t.requests.toLocaleString("ru-RU")} note={t.failed ? `из них с ошибкой: ${t.failed}` : undefined} />
        <Tile label="Токены на входе" value={tokens(t.input_tokens)} />
        <Tile label="Токены на выходе" value={tokens(t.output_tokens)} />
        <Tile label="Стоимость" value={usd(t.cost_usd)} note={unpriced > 0 ? `без цены: ${unpriced} запр.` : undefined} />
      </div>
      <DailyChart rows={rows} days={days} />
      <section className="overflow-x-auto rounded-xl border border-slate-700 bg-slate-800">
        <table className="w-full text-sm">
          <thead className="text-left text-xs text-slate-400">
            <tr className="border-b border-slate-700">
              <th className="px-3 py-2 font-medium">Сервис</th>
              <th className="px-3 py-2 font-medium">Провайдер</th>
              <th className="px-3 py-2 font-medium">Модель</th>
              <th className="px-3 py-2 text-right font-medium">Запросы</th>
              <th className="px-3 py-2 text-right font-medium">Вход</th>
              <th className="px-3 py-2 text-right font-medium">Выход</th>
              <th className="px-3 py-2 text-right font-medium">Стоимость</th>
              <th className="px-3 py-2 text-right font-medium">$ / запрос</th>
            </tr>
          </thead>
          <tbody className="tabular-nums">
            {models.length === 0 && (
              <tr><td colSpan={8} className="px-3 py-6 text-center text-slate-400">Запросов к LLM за период не было</td></tr>
            )}
            {models.map((m) => (
              <tr key={`${m.service}/${m.provider}/${m.model}`} className="border-b border-slate-700/60 last:border-0">
                <td className="px-3 py-2">{SERVICE[m.service] ?? m.service}</td>
                <td className="px-3 py-2">{m.provider}</td>
                <td className="px-3 py-2 font-mono text-xs">{m.model}</td>
                <td className="px-3 py-2 text-right">{m.requests}{m.failed ? <span className="text-red-400"> ({m.failed} ош.)</span> : null}</td>
                <td className="px-3 py-2 text-right">{tokens(m.input_tokens)}</td>
                <td className="px-3 py-2 text-right">{tokens(m.output_tokens)}</td>
                <td className="px-3 py-2 text-right">{m.priced_requests ? usd(m.cost_usd) : "—"}</td>
                <td className="px-3 py-2 text-right">{m.priced_requests ? usd(m.cost_usd / m.priced_requests) : "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
      <p className="text-xs text-slate-400">
        Стоимость OpenRouter — та, что провайдер вернул в ответе; Anthropic — по прайс-листу модели (баланс Anthropic через обычный API-ключ недоступен).
      </p>
    </div>
  );
}
