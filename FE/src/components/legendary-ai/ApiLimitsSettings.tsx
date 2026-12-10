"use client";
import { useCallback, useEffect, useState } from "react";
import { fetchLAIApiLimits, saveLAIApiLimits } from "@/lib/legendary-ai";
import type { LAIApiLimits } from "@/types/legendary-ai";
import { btn, Card, field, msg, useNotice } from "./shared";

// The limits of the API's FREE mode (the model legendary-ai/free).
export default function ApiLimitsSettings() {
  const [v, setV] = useState<LAIApiLimits | null>(null);
  const [saved, setSaved] = useState("");
  const [busy, setBusy] = useState(false);
  const n = useNotice();
  const { fail } = n;

  const load = useCallback(async () => {
    try { const r = await fetchLAIApiLimits(); setV(r.api_limits); setSaved(JSON.stringify(r.api_limits)); } catch (e) { fail(msg(e)); }
  }, [fail]);
  // Initial fetch; state is set after the awaited request.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { void load(); }, [load]);

  if (!v) return <>{n.view}</>;
  async function save() {
    if (!v) return;
    setBusy(true); n.clear();
    try { const r = await saveLAIApiLimits(v); setV(r.api_limits); setSaved(JSON.stringify(r.api_limits)); n.ok("Сохранено."); } catch (e) { fail(e, "Значение вне допустимых границ"); } finally { setBusy(false); }
  }
  return (
    <>
      {n.view}
      <Card title="Режим FREE">
        <label className="max-w-sm text-xs text-slate-400">Токенов в день на пользователя
          <input type="number" min={0} step={10000} className={field} value={v.free_daily_tokens} onChange={(e) => setV({ free_daily_tokens: Number(e.target.value) })} />
          <span className="mt-1 block">Промпт и ответ вместе, день по Москве. Лимит проверяется перед запросом, поэтому последний запрос может выйти за него. 0 закрывает режим legendary-ai/free</span>
        </label>
        <div><button type="button" className={btn} disabled={busy || JSON.stringify(v) === saved} onClick={() => void save()}>{busy ? "Сохраняю…" : "Сохранить лимит"}</button></div>
      </Card>
    </>
  );
}
