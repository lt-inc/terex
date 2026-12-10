"use client";
import { useCallback, useEffect, useState } from "react";
import {
  fetchLAIApiLimits, saveLAIApiLimits, fetchLAIDocuments, fetchLAIPresets, fetchLAISearch, movePreset, saveLAIDocuments, saveLAIPresets, saveLAISearch,
} from "@/lib/legendary-ai";
import MediaSettings from "./MediaSettings";
import type { LAIApiLimits, LAIDocuments, LAIPreset, LAIPresetKind, LAISearch } from "@/types/legendary-ai";

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const field = "w-full rounded-lg border border-slate-600 bg-slate-900 px-3 py-2 text-sm";
const btn = "rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40";
const KIND_TITLE: Record<LAIPresetKind, string> = { role: "Роли чата", style: "Стили картинок" };

// Settings of the Telegram bot that live in the service rather than in ltID: web search, documents, roles and styles.
export default function BotSettings() {
  const [search, setSearch] = useState<LAISearch | null>(null);
  const [docs, setDocs] = useState<LAIDocuments | null>(null);
  const [apiLim, setApiLim] = useState<LAIApiLimits | null>(null);
  const [presets, setPresets] = useState<LAIPreset[] | null>(null);
  const [saved, setSaved] = useState<{ search: string; docs: string; presets: string; api: string }>({ search: "", docs: "", presets: "", api: "" });
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const [s, d, p, a] = await Promise.all([fetchLAISearch(), fetchLAIDocuments(), fetchLAIPresets(), fetchLAIApiLimits()]);
      setSearch(s.search); setDocs(d.documents); setPresets(p.presets); setApiLim(a.api_limits);
      setSaved({ search: JSON.stringify(s.search), docs: JSON.stringify(d.documents), presets: JSON.stringify(p.presets), api: JSON.stringify(a.api_limits) });
    } catch (e) { setError(msg(e)); }
  }, []);
  // Initial fetch; state is set after the awaited requests.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { void load(); }, [load]);

  async function run(name: string, fn: () => Promise<void>) {
    setBusy(name); setError(null); setNotice(null);
    try { await fn(); setNotice("Сохранено. Бот подхватит в течение 30 секунд."); } catch (e) {
      setError(msg(e) === "bad_request" ? "Значения вне допустимых границ или список пресетов некорректен (проверьте slug, названия и тексты)" : msg(e));
    } finally { setBusy(null); }
  }

  const updatePreset = (i: number, patch: Partial<LAIPreset>) => setPresets((p) => (p ? p.map((x, k) => (k === i ? { ...x, ...patch } : x)) : p));
  const addPreset = (kind: LAIPresetKind) => setPresets((p) => (p ? [...p, { kind, slug: "", emoji: "", title: "", prompt: "", enabled: true }] : p));

  return (
    <section className="flex flex-col gap-5 rounded-xl border border-slate-700 bg-slate-800 p-4">
      <h2 className="text-base font-semibold">Telegram-бот: поиск, документы, пресеты</h2>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}

      {search && (
        <div className="flex flex-col gap-3">
          <h3 className="text-sm font-semibold">Веб-поиск</h3>
          <div className="grid gap-4 sm:grid-cols-3">
            <label className="text-xs text-slate-400">Поисков в день на пользователя
              <input type="number" min={0} max={1000} className={field} value={search.daily_per_user} onChange={(e) => setSearch({ ...search, daily_per_user: Number(e.target.value) })} />
              <span className="mt-1 block">0 выключает поиск. Каждый поиск стоит денег, она входит в списание ответа</span>
            </label>
            <label className="text-xs text-slate-400">Страниц на один поиск
              <input type="number" min={1} max={10} className={field} value={search.results} onChange={(e) => setSearch({ ...search, results: Number(e.target.value) })} />
            </label>
            <label className="text-xs text-slate-400">Модель, которая читает страницы
              <input className={`${field} font-mono`} value={search.model} onChange={(e) => setSearch({ ...search, model: e.target.value })} />
              <span className="mt-1 block">Дешёвая модель OpenRouter, например google/gemini-2.5-flash</span>
            </label>
          </div>
          <div><button type="button" className={btn} disabled={busy !== null || JSON.stringify(search) === saved.search}
            onClick={() => void run("search", async () => { const r = await saveLAISearch(search); setSearch(r.search); setSaved((s) => ({ ...s, search: JSON.stringify(r.search) })); })}>
            {busy === "search" ? "Сохраняю…" : "Сохранить поиск"}</button></div>
        </div>
      )}

      {docs && (
        <div className="flex flex-col gap-3">
          <h3 className="text-sm font-semibold">Документы (PDF, DOCX)</h3>
          <div className="grid gap-4 sm:grid-cols-3">
            <label className="text-xs text-slate-400">Максимальный размер файла, МБ
              <input type="number" min={1} max={20} className={field} value={docs.max_mb} onChange={(e) => setDocs({ ...docs, max_mb: Number(e.target.value) })} />
              <span className="mt-1 block">Telegram отдаёт ботам файлы до 20 МБ</span>
            </label>
            <label className="text-xs text-slate-400">Символов документов в одном запросе
              <input type="number" min={2000} max={400000} step={1000} className={field} value={docs.context_chars} onChange={(e) => setDocs({ ...docs, context_chars: Number(e.target.value) })} />
              <span className="mt-1 block">Каждый вопрос заново оплачивает эти токены</span>
            </label>
            <label className="text-xs text-slate-400">Документов в диалоге одновременно
              <input type="number" min={1} max={10} className={field} value={docs.keep} onChange={(e) => setDocs({ ...docs, keep: Number(e.target.value) })} />
            </label>
          </div>
          <div><button type="button" className={btn} disabled={busy !== null || JSON.stringify(docs) === saved.docs}
            onClick={() => void run("docs", async () => { const r = await saveLAIDocuments(docs); setDocs(r.documents); setSaved((s) => ({ ...s, docs: JSON.stringify(r.documents) })); })}>
            {busy === "docs" ? "Сохраняю…" : "Сохранить документы"}</button></div>
        </div>
      )}

      <MediaSettings />

      {apiLim && (
        <div className="flex flex-col gap-3">
          <h3 className="text-sm font-semibold">API: режим FREE</h3>
          <label className="max-w-sm text-xs text-slate-400">Токенов в день на пользователя
            <input type="number" min={0} step={10000} className={field} value={apiLim.free_daily_tokens} onChange={(e) => setApiLim({ free_daily_tokens: Number(e.target.value) })} />
            <span className="mt-1 block">Промпт и ответ вместе, день по Москве. Лимит проверяется перед запросом, поэтому последний запрос может выйти за него. 0 закрывает режим legendary-ai/free</span>
          </label>
          <div><button type="button" className={btn} disabled={busy !== null || JSON.stringify(apiLim) === saved.api}
            onClick={() => void run("api", async () => { const r = await saveLAIApiLimits(apiLim); setApiLim(r.api_limits); setSaved((s) => ({ ...s, api: JSON.stringify(r.api_limits) })); })}>
            {busy === "api" ? "Сохраняю…" : "Сохранить лимит"}</button></div>
        </div>
      )}

      {presets && (
        <div className="flex flex-col gap-4">
          <h3 className="text-sm font-semibold">Пресеты</h3>
          <p className="text-xs text-slate-400">Роль добавляется к системному промпту чата, стиль дописывается к промпту каждой картинки (по-английски работает лучше). slug: латиница, цифры, «_» и «-», до 24 символов; после выбора пользователем менять slug нельзя без потери выбора. Порядок кнопок — как в списке.</p>
          {(["role", "style"] as LAIPresetKind[]).map((kind) => (
            <div key={kind} className="flex flex-col gap-2">
              <div className="text-sm font-medium text-slate-200">{KIND_TITLE[kind]}</div>
              {presets.map((p, i) => p.kind !== kind ? null : (
                <div key={i} className="grid gap-2 rounded-lg border border-slate-700 p-3 sm:grid-cols-[4rem_8rem_1fr_auto]">
                  <input aria-label="Эмодзи" className={field} placeholder="🙂" value={p.emoji} onChange={(e) => updatePreset(i, { emoji: e.target.value })} />
                  <input aria-label="slug" className={`${field} font-mono`} placeholder="slug" value={p.slug} onChange={(e) => updatePreset(i, { slug: e.target.value })} />
                  <input aria-label="Название" className={field} placeholder="Название кнопки" value={p.title} onChange={(e) => updatePreset(i, { title: e.target.value })} />
                  <div className="flex items-center gap-2 text-xs">
                    <label className="flex items-center gap-1"><input type="checkbox" checked={p.enabled} onChange={(e) => updatePreset(i, { enabled: e.target.checked })} />показывать</label>
                    <button type="button" aria-label="Выше" className="rounded bg-slate-700 px-2 py-1 hover:bg-slate-600" onClick={() => setPresets(movePreset(presets, i, -1))}>↑</button>
                    <button type="button" aria-label="Ниже" className="rounded bg-slate-700 px-2 py-1 hover:bg-slate-600" onClick={() => setPresets(movePreset(presets, i, 1))}>↓</button>
                    <button type="button" aria-label="Удалить" className="rounded bg-slate-700 px-2 py-1 text-red-300 hover:bg-slate-600" onClick={() => setPresets(presets.filter((_, k) => k !== i))}>✕</button>
                  </div>
                  <textarea aria-label="Промпт" className={`${field} sm:col-span-4`} rows={2} maxLength={2000} placeholder={kind === "role" ? "Как должна вести себя модель" : "Style: ... (суффикс к промпту картинки)"} value={p.prompt} onChange={(e) => updatePreset(i, { prompt: e.target.value })} />
                </div>
              ))}
              <div><button type="button" className="rounded-lg bg-slate-700 px-3 py-1.5 text-sm hover:bg-slate-600" onClick={() => addPreset(kind)}>+ Добавить</button></div>
            </div>
          ))}
          <div className="flex items-center gap-3">
            <button type="button" className={btn} disabled={busy !== null || JSON.stringify(presets) === saved.presets}
              onClick={() => void run("presets", async () => { const r = await saveLAIPresets(presets); setPresets(r.presets); setSaved((s) => ({ ...s, presets: JSON.stringify(r.presets) })); })}>
              {busy === "presets" ? "Сохраняю…" : "Сохранить пресеты"}</button>
            {JSON.stringify(presets) !== saved.presets && <button type="button" className="rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600" onClick={() => void load()}>Сбросить</button>}
          </div>
        </div>
      )}
    </section>
  );
}
