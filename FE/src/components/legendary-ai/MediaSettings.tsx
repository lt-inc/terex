"use client";
import { useCallback, useEffect, useState } from "react";
import { audioItem, fetchLAIMedia, fetchLAIMediaModels, saveLAIMedia, videoItem, type PickerItem } from "@/lib/legendary-ai";
import type { LAIMedia } from "@/types/legendary-ai";
import ModelListPicker from "./ModelListPicker";
import { btn, btnGhost, Card, field, msg, useNotice } from "./shared";

// Video and music in the Telegram bot: which models users may pick, prices and limits. With no model chosen the feature is off.
export default function MediaSettings() {
  const [m, setM] = useState<LAIMedia | null>(null);
  const [saved, setSaved] = useState("");
  const [video, setVideo] = useState<PickerItem[]>([]);
  const [audio, setAudio] = useState<PickerItem[]>([]);
  const [catalogBusy, setCatalogBusy] = useState(true);
  const [busy, setBusy] = useState(false);
  const n = useNotice();
  const { fail } = n;

  const normalize = (x: LAIMedia): LAIMedia => ({ ...x, video_models: x.video_models ?? [], music_models: x.music_models ?? [] });

  const load = useCallback(async () => {
    try {
      const r = await fetchLAIMedia();
      const media = { ...r.media, video_models: r.media.video_models ?? [], music_models: r.media.music_models ?? [] };
      setM(media); setSaved(JSON.stringify(media));
    } catch (e) { fail(msg(e)); return; }
    try {
      const c = await fetchLAIMediaModels();
      setVideo((c.video ?? []).map(videoItem)); setAudio((c.audio ?? []).map(audioItem));
    } catch { /* the catalogue is a convenience: ids can still be typed */ } finally { setCatalogBusy(false); }
  }, [fail]);
  // Initial fetch; state is set after the awaited requests.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { void load(); }, [load]);

  if (!m) return <>{n.view}</>;
  const dirty = JSON.stringify(m) !== saved;
  const set = <K extends keyof LAIMedia>(k: K, v: LAIMedia[K]) => setM({ ...m, [k]: v });

  async function save() {
    if (!m) return;
    setBusy(true); n.clear();
    try {
      const r = normalize((await saveLAIMedia(m)).media);
      setM(r); setSaved(JSON.stringify(r)); n.ok();
    } catch (e) {
      fail(e, "Значения вне допустимых границ: не больше 10 моделей в списке, длительность 1-60 с (максимум не меньше стандартной), формат вида 9:16");
    } finally { setBusy(false); }
  }

  return (
    <>
      {n.view}
      <Card title="Какими моделями делать видео и музыку">
        <ModelListPicker
          title="Видео"
          hint="Для /video и /animate (оживить фото). Если в списке несколько моделей, пользователь выбирает между первыми четырьмя. Для оживления фото нужна модель с пометкой «фото → видео»."
          chosen={m.video_models} items={video} loading={catalogBusy} onChange={(ids) => set("video_models", ids)}
        />
        <ModelListPicker
          title="Музыка и аудио"
          hint="Для /music и /song (песня в подарок). Нужны модели с пометкой «музыка». Музыка в бете: формат ответа OpenRouter для аудио не описан в документации."
          chosen={m.music_models} items={audio} loading={catalogBusy} onChange={(ids) => set("music_models", ids)}
        />
      </Card>

      <Card title="Цены и лимиты">
        <div className="grid gap-4 sm:grid-cols-3">
          <label className="text-xs text-slate-400">Наценка, %<input type="number" min={0} max={1000} className={field} value={m.markup_pct} onChange={(e) => set("markup_pct", Number(e.target.value))} /></label>
          <label className="text-xs text-slate-400">Длительность видео по умолчанию, с<input type="number" min={1} max={60} className={field} value={m.default_duration} onChange={(e) => set("default_duration", Number(e.target.value))} /></label>
          <label className="text-xs text-slate-400">Максимум, с<input type="number" min={1} max={60} className={field} value={m.max_duration} onChange={(e) => set("max_duration", Number(e.target.value))} /></label>
          <label className="text-xs text-slate-400">Формат видео по умолчанию
            <select className={field} value={m.default_aspect} onChange={(e) => set("default_aspect", e.target.value)}>
              <option value="9:16">9:16 вертикальное</option><option value="16:9">16:9 горизонтальное</option><option value="1:1">1:1 квадрат</option>
            </select></label>
          <label className="text-xs text-slate-400">Цена трека для удержания, $<input type="number" min={0.01} max={5} step={0.01} className={field} value={m.music_usd} onChange={(e) => set("music_usd", Number(e.target.value))} />
            <span className="mt-1 block">Столько кредитов держится при запуске, списывается реальная цена</span></label>
          <label className="text-xs text-slate-400">Одновременных задач на человека<input type="number" min={1} max={10} className={field} value={m.max_active_per_user} onChange={(e) => set("max_active_per_user", Number(e.target.value))} /></label>
          <label className="text-xs text-slate-400 sm:col-span-2">Модель, которая пишет текст песни для /song
            <input className={`${field} font-mono`} value={m.lyrics_model} onChange={(e) => set("lyrics_model", e.target.value)} />
            <span className="mt-1 block">Обычная текстовая модель OpenRouter, дешёвая и умеющая по-русски</span></label>
          <label className="flex items-center gap-2 self-end text-sm text-slate-200"><input type="checkbox" checked={m.audio} onChange={(e) => set("audio", e.target.checked)} />Просить у видео-моделей звук</label>
        </div>
      </Card>

      <div className="flex items-center gap-3">
        <button type="button" className={btn} disabled={!dirty || busy} onClick={() => void save()}>{busy ? "Сохраняю…" : "Сохранить видео и музыку"}</button>
        {dirty && <button type="button" className={btnGhost} onClick={() => void load()}>Сбросить</button>}
      </div>
    </>
  );
}
