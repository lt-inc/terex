"use client";
import Link from "next/link";
import { useState } from "react";
import AccountPicker from "@/components/story/AccountPicker";
import { DEFAULT_TIMEZONE, formatInZone, zonePartsToISO } from "@/lib/datetime";
import { APPROVE_LABEL, publishStory } from "@/lib/story";
import type { AccountRecord } from "@/types";
import type { ApproveMode, Story } from "@/types/story";

const input = "rounded-lg border border-slate-600 bg-slate-900 px-3 py-2 text-sm text-slate-100 focus:border-indigo-500 focus:outline-none";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

// PublishPanel hands a finished story to terex: one job (its clip shows up in Clips) with a publication
// per chosen account, visible in the calendar once the clip is approved.
export default function PublishPanel({ story, accounts, onPublished }: {
  story: Story;
  accounts: AccountRecord[];
  onPublished: (s: Story) => void;
}) {
  const [ids, setIds] = useState<number[]>([]);
  const [mode, setMode] = useState<ApproveMode>("by_approve");
  const [when, setWhen] = useState<"now" | "at">("now");
  const [date, setDate] = useState("");
  const [time, setTime] = useState("12:00");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const used = new Map<number, string>();
  (story.publications ?? []).forEach((p) => p.account_ids.forEach((a) => used.set(a, p.terex_job_id)));
  const name = (id: number) => accounts.find((a) => a.id === id)?.name ?? `#${id}`;

  async function submit(e: React.FormEvent) {
    e.preventDefault();
    setError("");
    setBusy(true);
    try {
      const startAt = when === "at" ? zonePartsToISO(date, time, DEFAULT_TIMEZONE) : undefined;
      onPublished(await publishStory(story.id, { account_ids: ids, approve_mode: mode, start_at: startAt }));
      setIds([]);
    } catch (err) {
      setError(msg(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="flex flex-col gap-3 rounded-xl border border-slate-700 bg-slate-800 p-4">
      <h2 className="text-sm font-semibold uppercase tracking-wide text-slate-400">Публикация</h2>

      {!!story.publications?.length && (
        <ul className="flex flex-col gap-1.5 text-sm">
          {story.publications.map((p) => (
            <li key={p.terex_job_id} className="flex flex-wrap items-center gap-x-2 text-slate-300">
              <span className="text-slate-500">{formatInZone(p.at)}</span>
              <span>{p.by === "flow" ? "поток" : "вручную"} →</span>
              <span className="text-slate-100">{p.account_ids.map(name).join(", ")}</span>
              <span className="text-slate-500">· {APPROVE_LABEL[p.approve_mode]}{p.start_at ? ` · с ${formatInZone(p.start_at)}` : ""}</span>
              <Link href="/admin/jobs" className="text-indigo-300 hover:underline">задача {p.terex_job_id}</Link>
            </li>
          ))}
          <li className="text-xs text-slate-500">
            Клип появится в <Link href="/admin/clips" className="text-indigo-300 hover:underline">Clips</Link>, когда Terex скачает ролик; после одобрения публикации видны в{" "}
            <Link href="/admin/calendar" className="text-indigo-300 hover:underline">календаре</Link>.
          </li>
        </ul>
      )}

      <form onSubmit={submit} className="flex flex-col gap-3">
        <AccountPicker accounts={accounts} selected={ids} onChange={setIds}
          disabled={(a) => (used.has(a.id) ? `уже отправлен, задача ${used.get(a.id)}` : undefined)} />
        <div className="flex flex-wrap items-end gap-3 text-sm">
          <label className="flex flex-col gap-1 text-xs text-slate-400">
            Одобрение
            <select className={input} value={mode} onChange={(e) => setMode(e.target.value as ApproveMode)}>
              <option value="by_approve">Ручное — {APPROVE_LABEL.by_approve}</option>
              <option value="auto_approve">Автоматическое — {APPROVE_LABEL.auto_approve}</option>
            </select>
          </label>
          <label className="flex flex-col gap-1 text-xs text-slate-400">
            Когда
            <select className={input} value={when} onChange={(e) => setWhen(e.target.value as "now" | "at")}>
              <option value="now">Как только будет одобрено</option>
              <option value="at">В заданное время ({DEFAULT_TIMEZONE})</option>
            </select>
          </label>
          {when === "at" && (
            <>
              <input type="date" className={input} value={date} onChange={(e) => setDate(e.target.value)} aria-label="Дата" />
              <input type="time" className={input} value={time} onChange={(e) => setTime(e.target.value)} aria-label="Время" />
            </>
          )}
          <button type="submit" disabled={busy || ids.length === 0} className="rounded-lg bg-indigo-600 px-4 py-2 text-white hover:bg-indigo-500 disabled:opacity-40">
            {busy ? "Отправляю…" : `Опубликовать (${ids.length})`}
          </button>
        </div>
        {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      </form>
    </section>
  );
}
