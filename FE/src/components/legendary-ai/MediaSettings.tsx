"use client";
import { useCallback, useEffect, useState } from "react";
import { fetchLAIMedia, fetchLAIMediaModels, saveLAIMedia } from "@/lib/legendary-ai";
import type { LAIMedia, LAIVideoModel } from "@/types/legendary-ai";

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const field = "w-full rounded-lg border border-slate-600 bg-slate-900 px-3 py-2 text-sm";
const btn = "rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40";
const lines = (s: string) => s.split("\n").map((x) => x.trim()).filter(Boolean);

// Video and music in the Telegram bot: which models users may pick, prices and limits. With no model chosen the feature is off.
export default function MediaSettings() {
  const [m, setM] = useState<LAIMedia | null>(null);
  const [saved, setSaved] = useState("");
  const [video, setVideo] = useState("");
  const [music, setMusic] = useState("");
  const [catalog, setCatalog] = useState<LAIVideoModel[]>([]);
  const [hints, setHints] = useState<string[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      const r = await fetchLAIMedia();
      setM(r.media); setVideo(r.media.video_models.join("\n")); setMusic(r.media.music_models.join("\n"));
      setSaved(JSON.stringify(r.media));
    } catch (e) { setError(msg(e)); return; }
    try { const c = await fetchLAIMediaModels(); setCatalog(c.video); setHints(c.music_hints); } catch { /* the catalogue is a convenience */ }
  }, []);
  // Initial fetch; state is set after the awaited requests.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { void load(); }, [load]);

  if (!m) return error ? <p role="alert" className="text-sm text-red-400">{error}</p> : null;
  const current: LAIMedia = { ...m, video_models: lines(video), music_models: lines(music) };
  const dirty = JSON.stringify(current) !== saved;
  const set = <K extends keyof LAIMedia>(k: K, v: LAIMedia[K]) => setM({ ...m, [k]: v });
  const add = (text: string, id: string, setText: (s: string) => void) => { if (!lines(text).includes(id)) setText([...lines(text), id].join("\n")); };

  async function save() {
    setBusy(true); setError(null); setNotice(null);
    try {
      const r = await saveLAIMedia(current);
      setM(r.media); setVideo(r.media.video_models.join("\n")); setMusic(r.media.music_models.join("\n")); setSaved(JSON.stringify(r.media));
      setNotice("Сохранено. Бот подхватит в течение 30 секунд.");
    } catch (e) {
      setError(msg(e) === "bad_request" ? "Значения вне допустимых границ: не больше 10 моделей, длительность 1-60 с (максимум не меньше стандартной), формат вида 9:16" : msg(e));
    } finally { setBusy(false); }
  }

  return (
    <div className="flex flex-col gap-3">
      <h3 className="text-sm font-semibold">Видео и музыка в боте</h3>
      <p className="text-xs text-slate-400">Команды /video, /animate (оживить фото), /music, /song (песня в подарок). Без выбранных моделей возможность выключена. Кредиты держатся при запуске, а списываются по факту. Музыка в бете: формат ответа OpenRouter для аудио не описан в документации.</p>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}
      <div className="grid gap-4 sm:grid-cols-2">
        <label className="text-xs text-slate-400">Модели видео (по одной в строке, первая по умолчанию)
          <textarea className={`${field} font-mono`} rows={4} value={video} onChange={(e) => setVideo(e.target.value)} />
        </label>
        <label className="text-xs text-slate-400">Модели музыки (по одной в строке)
          <textarea className={`${field} font-mono`} rows={4} value={music} onChange={(e) => setMusic(e.target.value)} />
          <span className="mt-1 flex flex-wrap gap-2">{hints.map((h) => <button key={h} type="button" className="rounded bg-slate-700 px-2 py-0.5 hover:bg-slate-600" onClick={() => add(music, h, setMusic)}>+ {h}</button>)}</span>
        </label>
      </div>
      {catalog.length > 0 && (
        <div className="max-h-56 overflow-auto rounded-lg border border-slate-700">
          <table className="w-full text-left text-xs">
            <thead className="text-slate-400"><tr><th className="p-2">Модель OpenRouter</th><th className="p-2">$/с (макс.)</th><th className="p-2">Длительности</th><th className="p-2">Фото</th><th className="p-2" /></tr></thead>
            <tbody className="divide-y divide-slate-700">
              {catalog.map((c) => (
                <tr key={c.id}>
                  <td className="p-2 font-mono">{c.id}</td><td className="p-2">{c.per_second_usd || "—"}</td>
                  <td className="p-2">{c.durations?.join(", ") || "—"}</td><td className="p-2">{c.first_frame ? "да" : "нет"}</td>
                  <td className="p-2"><button type="button" className="rounded bg-slate-700 px-2 py-0.5 hover:bg-slate-600" onClick={() => add(video, c.id, setVideo)}>+ в список</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <div className="grid gap-4 sm:grid-cols-3">
        <label className="text-xs text-slate-400">Наценка, %<input type="number" min={0} max={1000} className={field} value={m.markup_pct} onChange={(e) => set("markup_pct", Number(e.target.value))} /></label>
        <label className="text-xs text-slate-400">Длительность по умолчанию, с<input type="number" min={1} max={60} className={field} value={m.default_duration} onChange={(e) => set("default_duration", Number(e.target.value))} /></label>
        <label className="text-xs text-slate-400">Максимум, с<input type="number" min={1} max={60} className={field} value={m.max_duration} onChange={(e) => set("max_duration", Number(e.target.value))} /></label>
        <label className="text-xs text-slate-400">Формат по умолчанию
          <select className={field} value={m.default_aspect} onChange={(e) => set("default_aspect", e.target.value)}>
            <option value="9:16">9:16 вертикальное</option><option value="16:9">16:9 горизонтальное</option><option value="1:1">1:1 квадрат</option>
          </select></label>
        <label className="text-xs text-slate-400">Цена трека для удержания, $<input type="number" min={0.01} max={5} step={0.01} className={field} value={m.music_usd} onChange={(e) => set("music_usd", Number(e.target.value))} /></label>
        <label className="text-xs text-slate-400">Одновременных задач на человека<input type="number" min={1} max={10} className={field} value={m.max_active_per_user} onChange={(e) => set("max_active_per_user", Number(e.target.value))} /></label>
        <label className="text-xs text-slate-400 sm:col-span-2">Модель, которая пишет текст песни
          <input className={`${field} font-mono`} value={m.lyrics_model} onChange={(e) => set("lyrics_model", e.target.value)} /></label>
        <label className="flex items-center gap-2 self-end text-sm text-slate-200"><input type="checkbox" checked={m.audio} onChange={(e) => set("audio", e.target.checked)} />Просить у видео-моделей звук</label>
      </div>
      <div className="flex items-center gap-3">
        <button type="button" className={btn} disabled={!dirty || busy} onClick={() => void save()}>{busy ? "Сохраняю…" : "Сохранить видео и музыку"}</button>
        {dirty && <button type="button" className="rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600" onClick={() => void load()}>Сбросить</button>}
      </div>
    </div>
  );
}
