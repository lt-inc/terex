"use client";
import { useEffect, useState } from "react";
import { fetchAdChannelNews, generateAdTeasers } from "@/lib/news";
import { escapeHTML, parseTelegramHTML } from "@/lib/news-ads";
import { relativeTime } from "@/lib/news-flow";
import type { NewsAdNews } from "@/types/news";

export type PickedNews = { post_id: number; url: string; text: string };

const input = "w-full rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm";

// Picks the channel news an advert links to and edits their teasers (inline Telegram HTML).
export default function AdNewsPicker(props: {
  channelID: number;
  templateID: number | null;
  defaultCount: number;
  value: PickedNews[] | null; // null: choose the template's number of latest news once loaded
  onChange: (v: PickedNews[]) => void;
  onError: (e: string) => void;
}) {
  const { channelID, templateID, defaultCount, value, onChange, onError } = props;
  const [news, setNews] = useState<NewsAdNews[]>([]);
  const [loading, setLoading] = useState(false);
  const [generating, setGenerating] = useState(false);

  useEffect(() => {
    if (!channelID) return;
    const ctl = new AbortController();
    setLoading(true);
    fetchAdChannelNews(channelID, ctl.signal)
      .then((n) => {
        setNews(n ?? []);
        if (value === null) onChange((n ?? []).slice(0, defaultCount).map((x) => ({ post_id: x.post_id, url: x.url, text: escapeHTML(x.title) })));
      })
      .catch((e) => {
        if (!ctl.signal.aborted) onError(e instanceof Error ? e.message : String(e));
      })
      .finally(() => setLoading(false));
    return () => ctl.abort();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [channelID]);

  const picked = value ?? [];
  const isPicked = (id: number) => picked.some((p) => p.post_id === id);
  const toggle = (n: NewsAdNews) => {
    if (isPicked(n.post_id)) onChange(picked.filter((p) => p.post_id !== n.post_id));
    else if (picked.length < 10) onChange([...picked, { post_id: n.post_id, url: n.url, text: escapeHTML(n.title) }]);
  };
  const move = (i: number, d: number) => {
    const j = i + d;
    if (j < 0 || j >= picked.length) return;
    const next = [...picked];
    [next[i], next[j]] = [next[j], next[i]];
    onChange(next);
  };

  async function teasers() {
    if (!templateID || picked.length === 0) return;
    setGenerating(true);
    onError("");
    try {
      const out = await generateAdTeasers(templateID, picked.map((p) => p.post_id));
      const byID = new Map(out.map((x) => [x.post_id, x.text]));
      onChange(picked.map((p) => ({ ...p, text: byID.get(p.post_id) || p.text })));
    } catch (e) {
      onError(e instanceof Error ? e.message : String(e));
    } finally {
      setGenerating(false);
    }
  }

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-sm font-semibold">Новости в посте ({picked.length})</h2>
        <button
          type="button"
          className="ml-auto rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40"
          disabled={generating || !templateID || picked.length === 0}
          onClick={() => void teasers()}
          title={templateID ? "" : "Шаблон удалён — тизеры недоступны"}
        >
          {generating ? "Генерируем…" : "✨ Сгенерировать тизеры"}
        </button>
      </div>
      {picked.length === 0 && <p className="text-sm text-slate-400">Отметьте новости ниже.</p>}
      {picked.map((p, i) => {
        const err = parseTelegramHTML(p.text).error;
        return (
          <div key={p.post_id} className="rounded-lg border border-slate-700 p-2">
            <div className="flex items-center gap-2">
              <span className="text-xs text-slate-400">{i + 1}.</span>
              <input className={`${input} font-mono`} value={p.text} onChange={(e) => onChange(picked.map((x) => (x.post_id === p.post_id ? { ...x, text: e.target.value } : x)))} />
              <button type="button" aria-label="Выше" className="rounded bg-slate-700 px-2 py-1 text-xs disabled:opacity-30" disabled={i === 0} onClick={() => move(i, -1)}>↑</button>
              <button type="button" aria-label="Ниже" className="rounded bg-slate-700 px-2 py-1 text-xs disabled:opacity-30" disabled={i === picked.length - 1} onClick={() => move(i, 1)}>↓</button>
            </div>
            <a href={p.url} target="_blank" rel="noopener noreferrer" className="ml-5 text-xs text-sky-300 hover:underline">{p.url}</a>
            {err && <p className="ml-5 text-xs text-red-400">{err}</p>}
          </div>
        );
      })}
      <details className="rounded-lg border border-slate-700 p-3" open={picked.length === 0}>
        <summary className="cursor-pointer text-sm text-slate-300">Последние публикации канала {loading && "…"}</summary>
        <ul className="mt-2 flex max-h-80 flex-col gap-1 overflow-y-auto">
          {news.length === 0 && !loading && <li className="text-sm text-slate-400">У канала нет опубликованных постов.</li>}
          {news.map((n) => (
            <li key={n.post_id}>
              <label className="flex cursor-pointer items-start gap-2 rounded p-1 text-sm hover:bg-slate-700/50">
                <input type="checkbox" className="mt-1" checked={isPicked(n.post_id)} onChange={() => toggle(n)} />
                <span className="flex-1">{n.title}</span>
                <span className="whitespace-nowrap text-xs text-slate-400">{relativeTime(n.published_at)}</span>
              </label>
            </li>
          ))}
        </ul>
      </details>
    </div>
  );
}
