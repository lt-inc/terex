"use client";
import { useCallback, useEffect, useState } from "react";
import { byDay, byModel, credits, fetchLAISettings, fetchLAISpend, margin, saveLAISettings, usd } from "@/lib/legendary-ai";
import type { LAISettings, LAISpend } from "@/types/legendary-ai";

const PERIODS = [1, 7, 30, 90];
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const field = "w-full rounded-lg border border-slate-600 bg-slate-900 px-3 py-2 text-sm";
const num = (n: number) => n.toLocaleString("ru-RU");

function Stat({ label, value, hint }: { label: string; value: string; hint?: string }) {
  return (
    <div className="rounded-xl border border-slate-700 bg-slate-800 p-4">
      <div className="text-xs text-slate-400">{label}</div>
      <div className="mt-1 text-xl font-semibold text-slate-100">{value}</div>
      {hint && <div className="mt-1 text-xs text-slate-400">{hint}</div>}
    </div>
  );
}

export default function LegendaryAIPage() {
  const [settings, setSettings] = useState<LAISettings | null>(null);
  const [saved, setSaved] = useState<LAISettings | null>(null);
  const [days, setDays] = useState(30);
  const [spend, setSpend] = useState<LAISpend | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const loadSettings = useCallback(async () => {
    try { const r = await fetchLAISettings(); setSettings(r.settings); setSaved(r.settings); } catch (e) { setError(msg(e)); }
  }, []);
  const loadSpend = useCallback(async (d: number) => {
    try { setSpend(await fetchLAISpend(d)); } catch (e) { setError(msg(e)); }
  }, []);
  // Initial loads; state is set after the awaited requests.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { void loadSettings(); }, [loadSettings]);
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { void loadSpend(days); }, [days, loadSpend]);

  const dirty = !!settings && !!saved && JSON.stringify(settings) !== JSON.stringify(saved);
  const set = <K extends keyof LAISettings>(k: K, v: LAISettings[K]) => setSettings((s) => (s ? { ...s, [k]: v } : s));

  async function save() {
    if (!settings) return;
    setSaving(true); setError(null); setNotice(null);
    try {
      const r = await saveLAISettings(settings);
      setSaved(r.settings); setSettings(r.settings);
      setNotice("Сохранено. Применится в течение 15 секунд.");
      void loadSpend(days);
    } catch (e) {
      setError(msg(e) === "bad_request" ? "Значения вне допустимых границ (наценка 1–20, курс 1–100000, RPM ≥ 1)" : msg(e));
    } finally { setSaving(false); }
  }

  const rate = spend?.settings.credits_per_usd ?? settings?.credits_per_usd ?? 100;
  const total = spend ? margin(spend.totals.upstream_usd, spend.totals.charged_milli, rate) : null;
  const models = spend ? byModel(spend.rows) : [];
  const daysRows = spend ? byDay(spend.rows) : [];

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">Legendary AI: настройки и расход</h1>
        <a href="https://ai.legendary-trio.me" target="_blank" rel="noopener noreferrer" className="text-xs text-indigo-300 hover:underline">ai.legendary-trio.me ↗</a>
        <span className="text-xs text-slate-400">Ключ OpenRouter задаётся во вкладке AI.</span>
      </div>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}

      {settings && (
        <section className="flex flex-col gap-4 rounded-xl border border-slate-700 bg-slate-800 p-4">
          <h2 className="text-base font-semibold">Настройки сайта</h2>
          <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
            <label className="text-xs text-slate-400">Наценка (×)
              <input type="number" step="0.05" min={1} max={20} className={field} value={settings.markup} onChange={(e) => set("markup", Number(e.target.value))} />
              <span className="mt-1 block">1.3 = клиент платит на 30% больше, чем списал OpenRouter</span>
            </label>
            <label className="text-xs text-slate-400">Кредитов за $1 расхода
              <input type="number" step="1" min={1} className={field} value={settings.credits_per_usd} onChange={(e) => set("credits_per_usd", Number(e.target.value))} />
              <span className="mt-1 block">Курс «внутренней валюты»; цены в каталоге пересчитываются сами</span>
            </label>
            <label className="text-xs text-slate-400">Минимальный баланс для запроса (милликредитов)
              <input type="number" step="100" min={0} className={field} value={settings.min_balance_milli} onChange={(e) => set("min_balance_milli", Number(e.target.value))} />
              <span className="mt-1 block">1000 = 1 кредит. Ниже — ответ 402</span>
            </label>
            <label className="text-xs text-slate-400">Лимит запросов в минуту на ключ
              <input type="number" step="10" min={1} className={field} value={settings.rpm_per_key} onChange={(e) => set("rpm_per_key", Number(e.target.value))} />
              <span className="mt-1 block">Защита от зацикленных агентов</span>
            </label>
          </div>
          <label className="flex items-center gap-2 text-sm text-slate-200">
            <input type="checkbox" checked={settings.maintenance} onChange={(e) => set("maintenance", e.target.checked)} />
            Режим обслуживания: прокси отвечает 503 (ключи и балансы не затрагиваются)
          </label>
          <div className="flex items-center gap-3">
            <button type="button" disabled={!dirty || saving} onClick={() => void save()} className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40">{saving ? "Сохраняю…" : "Сохранить"}</button>
            {dirty && <button type="button" onClick={() => setSettings(saved)} className="rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600">Сбросить</button>}
          </div>
        </section>
      )}

      <div className="flex flex-wrap items-center gap-2">
        <h2 className="mr-2 text-lg font-semibold">Расход и выручка</h2>
        {PERIODS.map((p) => (
          <button key={p} type="button" aria-pressed={days === p} onClick={() => setDays(p)}
            className={`rounded-lg px-3 py-1.5 text-sm ${days === p ? "bg-indigo-600 text-white" : "bg-slate-700 hover:bg-slate-600"}`}>
            {p === 1 ? "Сегодня" : `${p} дн.`}
          </button>
        ))}
      </div>

      {spend && total && (
        <>
          <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
            <Stat label="Запросов" value={num(spend.totals.requests)} hint={`${num(spend.totals.active_users)} активных пользователей`} />
            <Stat label="Токены вход / выход" value={`${num(spend.totals.input_tokens)} / ${num(spend.totals.output_tokens)}`} />
            <Stat label="Затраты OpenRouter" value={usd(spend.totals.upstream_usd)} hint={`≈ ${credits(total.costCredits * 1000)} кр. по курсу ${rate}`} />
            <Stat label="Списано с клиентов" value={`${credits(spend.totals.charged_milli)} кр.`} />
            <Stat label="Маржа" value={`${total.marginCredits >= 0 ? "+" : ""}${credits(total.marginCredits * 1000)} кр.`} hint={total.marginPct != null ? `${total.marginPct.toFixed(1)}% от выручки` : "нет списаний"} />
          </div>
          <p className="text-xs text-slate-400">Маржа — по текущему курсу кредита. Выручка в рублях зависит от цен пакетов (ltID, дашборд), поэтому здесь считается в кредитах.</p>

          <div className="grid gap-4 xl:grid-cols-2">
            <section className="overflow-x-auto rounded-xl border border-slate-700 bg-slate-800 p-4">
              <h3 className="mb-2 text-sm font-semibold">По моделям</h3>
              <table className="w-full text-left text-xs">
                <thead className="text-slate-400"><tr><th className="pb-2 pr-3">Модель</th><th className="pb-2 pr-3">Запр.</th><th className="pb-2 pr-3">OpenRouter</th><th className="pb-2 pr-3">Клиенты</th><th className="pb-2">Маржа</th></tr></thead>
                <tbody className="divide-y divide-slate-700">
                  {models.map((r) => { const m = margin(r.upstream_usd, r.charged_milli, rate); return (
                    <tr key={r.model}><td className="py-1.5 pr-3 font-mono">{r.model}</td><td className="pr-3">{num(r.requests)}</td><td className="pr-3">{usd(r.upstream_usd)}</td><td className="pr-3">{credits(r.charged_milli)}</td><td className={m.marginCredits < 0 ? "text-red-400" : ""}>{credits(m.marginCredits * 1000)}</td></tr>); })}
                  {models.length === 0 && <tr><td colSpan={5} className="py-3 text-slate-400">Запросов за период не было.</td></tr>}
                </tbody>
              </table>
            </section>
            <section className="overflow-x-auto rounded-xl border border-slate-700 bg-slate-800 p-4">
              <h3 className="mb-2 text-sm font-semibold">По дням</h3>
              <table className="w-full text-left text-xs">
                <thead className="text-slate-400"><tr><th className="pb-2 pr-3">День</th><th className="pb-2 pr-3">Запр.</th><th className="pb-2 pr-3">OpenRouter</th><th className="pb-2">Клиенты, кр.</th></tr></thead>
                <tbody className="divide-y divide-slate-700">
                  {daysRows.map((r) => (<tr key={r.day}><td className="py-1.5 pr-3">{r.day}</td><td className="pr-3">{num(r.requests)}</td><td className="pr-3">{usd(r.upstream_usd)}</td><td>{credits(r.charged_milli)}</td></tr>))}
                </tbody>
              </table>
            </section>
          </div>

          <section className="overflow-x-auto rounded-xl border border-slate-700 bg-slate-800 p-4">
            <h3 className="mb-2 text-sm font-semibold">Топ пользователей по затратам</h3>
            <table className="w-full text-left text-xs">
              <thead className="text-slate-400"><tr><th className="pb-2 pr-3">ltID user</th><th className="pb-2 pr-3">Запр.</th><th className="pb-2 pr-3">OpenRouter</th><th className="pb-2">Списано, кр.</th></tr></thead>
              <tbody className="divide-y divide-slate-700">
                {(spend.top_users ?? []).map((u) => (<tr key={u.user_id}><td className="py-1.5 pr-3 font-mono">{u.user_id}</td><td className="pr-3">{num(u.requests)}</td><td className="pr-3">{usd(u.upstream_usd)}</td><td>{credits(u.charged_milli)}</td></tr>))}
              </tbody>
            </table>
          </section>
        </>
      )}
    </div>
  );
}
