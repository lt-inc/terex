"use client";
import { useCallback, useEffect, useState } from "react";
import { fetchLAIDocuments, fetchLAISearch, saveLAIDocuments, saveLAISearch } from "@/lib/legendary-ai";
import type { LAIDocuments, LAISearch } from "@/types/legendary-ai";
import { btn, Card, field, msg, useNotice } from "./shared";

// Web search and documents: the two things the chat can do besides answering.
export default function SearchDocsSettings() {
  const [search, setSearch] = useState<LAISearch | null>(null);
  const [docs, setDocs] = useState<LAIDocuments | null>(null);
  const [saved, setSaved] = useState({ search: "", docs: "" });
  const [busy, setBusy] = useState<string | null>(null);
  const n = useNotice();
  const { fail } = n;

  const load = useCallback(async () => {
    try {
      const [s, d] = await Promise.all([fetchLAISearch(), fetchLAIDocuments()]);
      setSearch(s.search); setDocs(d.documents);
      setSaved({ search: JSON.stringify(s.search), docs: JSON.stringify(d.documents) });
    } catch (e) { fail(msg(e)); }
  }, [fail]);
  // Initial fetch; state is set after the awaited requests.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { void load(); }, [load]);

  async function run(name: string, fn: () => Promise<void>) {
    setBusy(name); n.clear();
    try { await fn(); n.ok(); } catch (e) { fail(e, "Значения вне допустимых границ"); } finally { setBusy(null); }
  }

  return (
    <>
      {n.view}
      {search && (
        <Card title="Веб-поиск">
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
        </Card>
      )}
      {docs && (
        <Card title="Документы (PDF, DOCX)">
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
        </Card>
      )}
    </>
  );
}
