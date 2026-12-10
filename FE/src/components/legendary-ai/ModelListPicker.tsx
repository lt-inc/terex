"use client";
import { useEffect, useRef, useState } from "react";
import { filterItems, moveId, type PickerItem } from "@/lib/legendary-ai";
import { field } from "./shared";

// A list of chosen models (in order: the first is the default) and a searchable drop-down to add more from a catalogue.
// Every row says what the model is for, so nobody has to guess from its id.
export default function ModelListPicker({ title, hint, chosen, items, loading, onChange }: {
  title: string; hint?: string; chosen: string[]; items: PickerItem[]; loading: boolean; onChange: (ids: string[]) => void;
}) {
  const [q, setQ] = useState("");
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  const byId = new Map(items.map((it) => [it.id, it]));
  const rows = filterItems(items, q, chosen);
  const typedId = q.trim();
  const canAddTyped = typedId.includes("/") && !chosen.includes(typedId) && !byId.has(typedId);

  useEffect(() => {
    const close = (e: MouseEvent) => { if (box.current && !box.current.contains(e.target as Node)) setOpen(false); };
    document.addEventListener("mousedown", close);
    return () => document.removeEventListener("mousedown", close);
  }, []);

  const add = (id: string) => { onChange([...chosen, id]); setQ(""); setOpen(false); };

  return (
    <div className="flex flex-col gap-2">
      <div className="text-sm font-medium">{title}</div>
      {hint && <p className="text-xs text-slate-400">{hint}</p>}
      {chosen.length === 0 ? (
        <p className="rounded-lg border border-dashed border-slate-600 p-3 text-xs text-slate-400">Моделей нет, эта возможность в боте выключена. Добавьте модель из списка ниже.</p>
      ) : (
        <ol className="flex flex-col gap-1.5">
          {chosen.map((id, i) => {
            const it = byId.get(id);
            return (
              <li key={id} className="flex flex-wrap items-center gap-2 rounded-lg border border-slate-700 bg-slate-900/50 px-3 py-2">
                <span className="text-xs text-slate-500">{i + 1}</span>
                <span className="min-w-0 flex-1">
                  <span className="block break-all text-sm">{it?.name ?? id}{i === 0 && <span className="ml-2 rounded bg-indigo-600/30 px-1.5 py-0.5 text-[11px] text-indigo-200">по умолчанию</span>}</span>
                  <span className="block break-all font-mono text-[11px] text-slate-400">{id}</span>
                  {it && <span className="mt-0.5 flex flex-wrap gap-1">{it.badges.map((b) => <span key={b} className="rounded bg-slate-700 px-1.5 py-0.5 text-[11px]">{b}</span>)}</span>}
                  {!it && !loading && <span className="block text-[11px] text-amber-300">Нет в каталоге OpenRouter: проверьте id</span>}
                </span>
                <span className="flex items-center gap-1 text-xs">
                  <button type="button" aria-label="Выше" className="rounded bg-slate-700 px-2 py-1 hover:bg-slate-600" onClick={() => onChange(moveId(chosen, i, -1))}>↑</button>
                  <button type="button" aria-label="Ниже" className="rounded bg-slate-700 px-2 py-1 hover:bg-slate-600" onClick={() => onChange(moveId(chosen, i, 1))}>↓</button>
                  <button type="button" aria-label="Убрать" className="rounded bg-slate-700 px-2 py-1 text-red-300 hover:bg-slate-600" onClick={() => onChange(chosen.filter((x) => x !== id))}>✕</button>
                </span>
              </li>
            );
          })}
        </ol>
      )}

      <div ref={box} className="relative">
        <input
          className={field} aria-label={`Добавить: ${title}`} autoComplete="off" spellCheck={false}
          placeholder={loading ? "Загружаю каталог OpenRouter…" : "Найти модель и добавить (название, id или тип)"}
          value={q}
          onFocus={() => setOpen(true)}
          onChange={(e) => { setQ(e.target.value); setOpen(true); }}
        />
        {open && (
          <div className="absolute z-30 mt-1 max-h-80 w-full overflow-auto rounded-lg border border-slate-600 bg-slate-800 shadow-xl" role="listbox">
            {canAddTyped && (
              <button type="button" role="option" aria-selected={false} className="block w-full px-3 py-2 text-left text-sm hover:bg-slate-700" onClick={() => add(typedId)}>
                Добавить «{typedId}» по id
              </button>
            )}
            {loading && rows.length === 0 && <p className="p-3 text-sm text-slate-400">Загрузка…</p>}
            {!loading && rows.length === 0 && !canAddTyped && <p className="p-3 text-sm text-slate-400">{items.length === 0 ? "Каталог не загрузился: введите id вида vendor/model" : "Ничего не найдено"}</p>}
            {rows.map((it) => (
              <button key={it.id} type="button" role="option" aria-selected={false} className="block w-full px-3 py-2 text-left hover:bg-slate-700" onClick={() => add(it.id)}>
                <span className="block break-all text-sm">{it.name}</span>
                <span className="block break-all font-mono text-[11px] text-slate-400">{it.id}</span>
                <span className="mt-0.5 flex flex-wrap gap-1">{it.badges.map((b) => <span key={b} className="rounded bg-slate-700 px-1.5 py-0.5 text-[11px]">{b}</span>)}</span>
                {it.detail && <span className="mt-0.5 block text-[11px] text-slate-400">{it.detail}</span>}
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
