"use client";
import { useState } from "react";
import AccountPicker from "@/components/story/AccountPicker";
import { APPROVE_LABEL, VOICES, deleteStoryFlow, saveStoryFlow } from "@/lib/story";
import type { AccountRecord } from "@/types";
import type { ApproveMode, StoryFlow } from "@/types/story";

const input = "w-full rounded-lg border border-slate-600 bg-slate-900 px-3 py-2 text-sm text-slate-100 placeholder:text-slate-500 focus:border-indigo-500 focus:outline-none";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

function Field({ label, hint, children, wide }: { label: string; hint?: string; children: React.ReactNode; wide?: boolean }) {
  return (
    <label className={`flex flex-col gap-1 text-xs text-slate-400 ${wide ? "sm:col-span-2" : ""}`}>
      {label}
      {children}
      {hint && <span className="text-[11px] leading-snug text-slate-500">{hint}</span>}
    </label>
  );
}

// FlowEditor creates or edits an automatic flow: where topics come from, how the video sounds and
// where (and how) it is published.
export default function FlowEditor({ flow, accounts, onSaved, onDeleted, onCancel }: {
  flow: StoryFlow;
  accounts: AccountRecord[];
  onSaved: (f: StoryFlow) => void;
  onDeleted: (id: string) => void;
  onCancel: () => void;
}) {
  const [draft, setDraft] = useState<StoryFlow>(flow);
  const [topics, setTopics] = useState((flow.topics ?? []).join("\n"));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const set = <K extends keyof StoryFlow>(k: K, v: StoryFlow[K]) => setDraft((d) => ({ ...d, [k]: v }));

  async function save(e: React.FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError("");
    try {
      onSaved(await saveStoryFlow({ ...draft, topics: topics.split("\n").map((t) => t.trim()).filter(Boolean) }));
    } catch (err) {
      setError(msg(err));
    } finally {
      setBusy(false);
    }
  }

  async function remove() {
    if (!flow.id || !window.confirm(`Удалить поток «${flow.name}»? Готовые истории останутся.`)) return;
    setBusy(true);
    try {
      await deleteStoryFlow(flow.id);
      onDeleted(flow.id);
    } catch (err) {
      setError(msg(err));
      setBusy(false);
    }
  }

  const accountIDs = draft.account_ids ?? [];
  return (
    <form onSubmit={save} className="flex flex-col gap-4 rounded-xl border border-indigo-700/60 bg-slate-800 p-4">
      <div className="flex flex-wrap items-center gap-3">
        <h2 className="text-lg font-semibold">{flow.id ? `Поток «${flow.name}»` : "Новый поток"}</h2>
        <label className="ml-auto flex items-center gap-2 text-sm text-slate-300">
          <input type="checkbox" className="accent-indigo-500" checked={draft.enabled} onChange={(e) => set("enabled", e.target.checked)} />
          Работает сам (запускает истории каждый день)
        </label>
      </div>

      <div className="grid gap-4 sm:grid-cols-2">
        <Field label="Название">
          <input className={input} value={draft.name} onChange={(e) => set("name", e.target.value)} maxLength={80} required />
        </Field>
        <Field label="Историй в сутки (UTC)" hint="Сколько роликов поток запускает сам за сутки.">
          <input className={input} type="number" min={0} max={24} value={draft.daily_limit} onChange={(e) => set("daily_limit", Number(e.target.value))} />
        </Field>
      </div>

      <fieldset className="grid gap-4 rounded-lg border border-slate-700 p-3 sm:grid-cols-2">
        <legend className="px-1 text-sm font-medium text-slate-200">Откуда темы</legend>
        <Field label="Тема канала (свободный запрос)" wide
          hint="Например: «великие сражения XX века» или «история космонавтики». Когда список и категория закончатся, ИИ предложит статьи Википедии по теме, а поток возьмёт существующие и ещё не использованные.">
          <textarea className={`${input} min-h-[60px]`} value={draft.theme ?? ""} onChange={(e) => set("theme", e.target.value)} maxLength={500} />
        </Field>
        <Field label="Категория Википедии" hint="Без «Категория:». Берутся статьи этой категории.">
          <input className={input} value={draft.category ?? ""} onChange={(e) => set("category", e.target.value)} placeholder="Операции в Великой Отечественной войне" />
        </Field>
        <Field label="Список статей (по одной в строке)" hint="Используются первыми, в случайном порядке.">
          <textarea className={`${input} min-h-[60px]`} value={topics} onChange={(e) => setTopics(e.target.value)} />
        </Field>
      </fieldset>

      <fieldset className="grid gap-4 rounded-lg border border-slate-700 p-3 sm:grid-cols-2">
        <legend className="px-1 text-sm font-medium text-slate-200">Как звучит</legend>
        <Field label="Голос">
          <select className={input} value={draft.voice ?? "eugene"} onChange={(e) => set("voice", e.target.value)}>
            {VOICES.map((v) => <option key={v.id} value={v.id}>{v.label}</option>)}
          </select>
        </Field>
        <Field label="Язык Википедии и озвучки" hint="Озвучка Silero сейчас только русская.">
          <input className={input} value={draft.language} onChange={(e) => set("language", e.target.value.toLowerCase())} maxLength={2} />
        </Field>
        <Field label="Указания автору сценария" wide hint="Тон, аудитория, о чём не говорить.">
          <textarea className={`${input} min-h-[60px]`} value={draft.extra ?? ""} onChange={(e) => set("extra", e.target.value)} maxLength={2000} />
        </Field>
      </fieldset>

      <fieldset className="flex flex-col gap-3 rounded-lg border border-slate-700 p-3">
        <legend className="px-1 text-sm font-medium text-slate-200">Куда публиковать</legend>
        <AccountPicker accounts={accounts} selected={accountIDs} onChange={(ids) => set("account_ids", ids)} />
        <p className="text-xs text-slate-500">
          {accountIDs.length === 0
            ? "Аккаунты не выбраны: готовые ролики остаются в хранилище, публикуйте их со страницы истории."
            : "Каждый готовый ролик попадает в Terex как задача: клип в Clips, публикации в календаре."}
        </p>
        <div className="grid gap-4 sm:grid-cols-2">
          <Field label="Публикация">
            <select className={input} value={draft.approve_mode ?? "by_approve"} onChange={(e) => set("approve_mode", e.target.value as ApproveMode)}>
              {(Object.keys(APPROVE_LABEL) as ApproveMode[]).map((m) => <option key={m} value={m}>{m === "by_approve" ? "Ручная — " : "Автоматическая — "}{APPROVE_LABEL[m]}</option>)}
            </select>
          </Field>
          <Field label="Интервал между роликами дня, часов" hint="0 = публиковать сразу после готовности (или одобрения).">
            <input className={input} type="number" min={0} max={72} value={draft.publish_delay_hours ?? 0} onChange={(e) => set("publish_delay_hours", Number(e.target.value))} />
          </Field>
        </div>
      </fieldset>

      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      <div className="flex flex-wrap gap-2">
        <button type="submit" disabled={busy} className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40">
          {busy ? "Сохраняю…" : "Сохранить"}
        </button>
        <button type="button" onClick={onCancel} className="rounded-lg bg-slate-700 px-4 py-2 text-sm hover:bg-slate-600">Отмена</button>
        {flow.id && (
          <button type="button" disabled={busy} onClick={() => void remove()} className="ml-auto rounded-lg bg-red-700/70 px-4 py-2 text-sm text-red-50 hover:bg-red-600 disabled:opacity-40">
            Удалить поток
          </button>
        )}
      </div>
    </form>
  );
}
