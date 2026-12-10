"use client";
import { useCallback, useEffect, useState } from "react";
import { fetchLAIPresets, movePreset, saveLAIPresets } from "@/lib/legendary-ai";
import type { LAIPreset, LAIPresetKind } from "@/types/legendary-ai";
import { btn, btnGhost, Card, field, msg, useNotice } from "./shared";

const KIND_TITLE: Record<LAIPresetKind, string> = { role: "Роли чата", style: "Стили картинок" };

// Roles of the chat and picture styles users pick in the bot.
export default function PresetsEditor() {
  const [presets, setPresets] = useState<LAIPreset[] | null>(null);
  const [saved, setSaved] = useState("");
  const [busy, setBusy] = useState(false);
  const n = useNotice();
  const { fail } = n;

  const load = useCallback(async () => {
    try { const p = await fetchLAIPresets(); setPresets(p.presets ?? []); setSaved(JSON.stringify(p.presets ?? [])); } catch (e) { fail(msg(e)); }
  }, [fail]);
  // Initial fetch; state is set after the awaited request.
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useEffect(() => { void load(); }, [load]);

  if (!presets) return <>{n.view}</>;
  const update = (i: number, patch: Partial<LAIPreset>) => setPresets(presets.map((x, k) => (k === i ? { ...x, ...patch } : x)));
  const add = (kind: LAIPresetKind) => setPresets([...presets, { kind, slug: "", emoji: "", title: "", prompt: "", enabled: true }]);
  const dirty = JSON.stringify(presets) !== saved;

  async function save() {
    if (!presets) return;
    setBusy(true); n.clear();
    try { const r = await saveLAIPresets(presets); setPresets(r.presets ?? []); setSaved(JSON.stringify(r.presets ?? [])); n.ok(); }
    catch (e) { fail(e, "Список пресетов некорректен: проверьте slug (латиница, цифры, «_» и «-», до 24 символов, без повторов), названия и тексты"); }
    finally { setBusy(false); }
  }

  return (
    <>
      {n.view}
      <p className="text-xs text-slate-400">Роль добавляется к системному промпту чата, стиль дописывается к промпту каждой картинки (по-английски работает лучше). Менять slug у пресета, который уже выбирали, нельзя без потери выбора. Порядок кнопок как в списке.</p>
      {(["role", "style"] as LAIPresetKind[]).map((kind) => (
        <Card key={kind} title={KIND_TITLE[kind]}>
          {presets.map((p, i) => p.kind !== kind ? null : (
            <div key={i} className="grid gap-2 rounded-lg border border-slate-700 p-3 sm:grid-cols-[4rem_8rem_1fr_auto]">
              <input aria-label="Эмодзи" className={field} placeholder="🙂" value={p.emoji} onChange={(e) => update(i, { emoji: e.target.value })} />
              <input aria-label="slug" className={`${field} font-mono`} placeholder="slug" value={p.slug} onChange={(e) => update(i, { slug: e.target.value })} />
              <input aria-label="Название" className={field} placeholder="Название кнопки" value={p.title} onChange={(e) => update(i, { title: e.target.value })} />
              <div className="flex items-center gap-2 text-xs">
                <label className="flex items-center gap-1"><input type="checkbox" checked={p.enabled} onChange={(e) => update(i, { enabled: e.target.checked })} />показывать</label>
                <button type="button" aria-label="Выше" className="rounded bg-slate-700 px-2 py-1 hover:bg-slate-600" onClick={() => setPresets(movePreset(presets, i, -1))}>↑</button>
                <button type="button" aria-label="Ниже" className="rounded bg-slate-700 px-2 py-1 hover:bg-slate-600" onClick={() => setPresets(movePreset(presets, i, 1))}>↓</button>
                <button type="button" aria-label="Удалить" className="rounded bg-slate-700 px-2 py-1 text-red-300 hover:bg-slate-600" onClick={() => setPresets(presets.filter((_, k) => k !== i))}>✕</button>
              </div>
              <textarea aria-label="Промпт" className={`${field} sm:col-span-4`} rows={2} maxLength={2000} placeholder={kind === "role" ? "Как должна вести себя модель" : "Style: ... (суффикс к промпту картинки)"} value={p.prompt} onChange={(e) => update(i, { prompt: e.target.value })} />
            </div>
          ))}
          <div><button type="button" className={btnGhost} onClick={() => add(kind)}>+ Добавить</button></div>
        </Card>
      ))}
      <div className="flex items-center gap-3">
        <button type="button" className={btn} disabled={!dirty || busy} onClick={() => void save()}>{busy ? "Сохраняю…" : "Сохранить пресеты"}</button>
        {dirty && <button type="button" className={btnGhost} onClick={() => void load()}>Сбросить</button>}
      </div>
    </>
  );
}
