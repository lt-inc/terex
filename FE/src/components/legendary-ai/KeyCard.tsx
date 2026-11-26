"use client";
import { useCallback, useEffect, useState } from "react";
import { deleteLAIKey, fetchLAIKeyStatus, saveLAIKey, usd } from "@/lib/legendary-ai";
import type { LAIKeyStatus } from "@/types/legendary-ai";

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const SOURCE: Record<string, string> = { none: "не задан", env: "из окружения (запасной)", terex: "задан в terex" };

// The OpenRouter key Legendary AI resells with. Write-only: the service returns a masked value, never the key.
export default function LegendaryKeyCard() {
  const [status, setStatus] = useState<LAIKeyStatus | null>(null);
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setStatus(await fetchLAIKeyStatus());
      setError(null);
    } catch (e) {
      setError(msg(e));
    }
  }, []);
  // Initial fetch; state is set after the awaited request.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { void load(); }, [load]);

  async function save() {
    setBusy(true); setError(null); setNotice(null);
    try {
      await saveLAIKey(draft.trim());
      setDraft("");
      setNotice("Ключ проверен в OpenRouter и сохранён (шифруется в БД Legendary AI). Применится в течение 15 секунд.");
      await load();
    } catch (e) {
      setError(msg(e) === "key_rejected_by_openrouter" ? "OpenRouter отклонил ключ" : msg(e) === "invalid_key_format" ? "Ключ должен начинаться с sk-or-" : msg(e));
    } finally { setBusy(false); }
  }

  async function remove() {
    if (!confirm("Удалить ключ? Прокси Legendary AI перестанет работать (вернётся запасной ключ из окружения, если он есть).")) return;
    setBusy(true); setError(null); setNotice(null);
    try { await deleteLAIKey(); await load(); } catch (e) { setError(msg(e)); } finally { setBusy(false); }
  }

  const k = status?.key;
  const c = status?.credits;
  const balance = c?.total_credits != null && c?.total_usage != null ? c.total_credits - c.total_usage : null;
  const state = status?.openrouter;

  return (
    <section className="flex flex-col gap-3 rounded-xl border border-slate-700 bg-slate-800 p-4">
      <div>
        <h2 className="text-base font-semibold">Legendary AI: ключ OpenRouter</h2>
        <p className="text-xs text-slate-400">Ключ, которым сайт ai.legendary-trio.me ходит в OpenRouter и перепродаёт модели. Отдельный от внутренних сервисов terex: расход не смешивается.</p>
      </div>
      <p className="text-sm text-slate-300">
        Сейчас: <span className="text-slate-100">{state ? SOURCE[state.source] : "…"}</span>
        {state?.masked && <span className="ml-2 font-mono text-xs text-slate-400">{state.masked}</span>}
      </p>
      <div className="flex flex-wrap gap-2">
        <input type="password" autoComplete="off" spellCheck={false} placeholder="sk-or-v1-…" value={draft} onChange={(e) => setDraft(e.target.value)}
          className="min-w-0 flex-1 rounded-lg border border-slate-600 bg-slate-900 px-3 py-2 text-sm" aria-label="Ключ OpenRouter" />
        <button type="button" disabled={busy || draft.trim().length < 20} onClick={() => void save()}
          className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40">
          {busy ? "Проверяю…" : "Сохранить ключ"}
        </button>
        {state?.source === "terex" && (
          <button type="button" disabled={busy} onClick={() => void remove()} className="rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40">Удалить</button>
        )}
      </div>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}
      {status?.key_error && <p className="text-xs text-amber-300">{status.key_error}</p>}
      {k && (
        <dl className="grid grid-cols-2 gap-2 border-t border-slate-700 pt-3 text-xs sm:grid-cols-4">
          <div><dt className="text-slate-400">Сегодня</dt><dd className="text-sm text-slate-100">{usd(k.usage_daily)}</dd></div>
          <div><dt className="text-slate-400">За неделю</dt><dd className="text-sm text-slate-100">{usd(k.usage_weekly)}</dd></div>
          <div><dt className="text-slate-400">За месяц</dt><dd className="text-sm text-slate-100">{usd(k.usage_monthly)}</dd></div>
          <div>
            <dt className="text-slate-400">{balance != null ? "Баланс кредитов" : "Остаток лимита ключа"}</dt>
            <dd className="text-sm text-slate-100">{balance != null ? usd(balance) : k.limit_remaining != null ? usd(k.limit_remaining) : "без лимита"}</dd>
          </div>
        </dl>
      )}
    </section>
  );
}
