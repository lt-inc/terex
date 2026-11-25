"use client";
import { useCallback, useEffect, useState } from "react";
import NewsNav from "@/components/news/NewsNav";
import AdsNav from "@/components/news/AdsNav";
import ConfirmAction from "@/components/ui/ConfirmAction";
import { relativeTime } from "@/lib/news-flow";
import { deleteBroadcastChat, fetchBroadcastChats, importBroadcastChats, keywordsFromText, updateBroadcastChat } from "@/lib/news-broadcast";
import type { BroadcastChat } from "@/types/broadcast";

const input = "w-full rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm";
const button = "rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

type Draft = { id: number; ref: string; keywords: string; note: string; cooldown_hours: number; enabled: boolean };

export default function BroadcastChatsPage() {
  const [chats, setChats] = useState<BroadcastChat[]>([]);
  const [text, setText] = useState("");
  const [kw, setKw] = useState("");
  const [cooldown, setCooldown] = useState(24);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [remove, setRemove] = useState<BroadcastChat | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(async () => {
    try {
      setChats((await fetchBroadcastChats()) ?? []);
      setError("");
    } catch (e) {
      setError(msg(e));
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  async function run(work: () => Promise<string | void>) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const done = await work();
      if (done) setNotice(done);
      await load();
    } catch (e) {
      setError(msg(e));
    } finally {
      setBusy(false);
    }
  }

  const enabled = chats.filter((c) => c.enabled).length;
  const lost = chats.reduce((n, c) => n + c.deleted, 0);
  const sent = chats.reduce((n, c) => n + c.sent, 0);

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Чаты для рассылки</h1>
      <NewsNav />
      <AdsNav />
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}

      <section className="flex max-w-3xl flex-col gap-3 rounded-xl border border-slate-700 bg-slate-800/60 p-4">
        <h2 className="font-medium">Добавить списком</h2>
        <label htmlFor="bc-text" className="text-sm text-slate-300">
          По чату в строке: <code>@chat</code>, <code>t.me/chat</code> или приглашение <code>t.me/+…</code>. После <code>|</code> можно дать ключевые слова только для этого чата.
        </label>
        <textarea id="bc-text" className={`${input} h-32 font-mono`} value={text} onChange={(e) => setText(e.target.value)} placeholder={"@chat_one\nt.me/chat_two | #реклама, продам\nhttps://t.me/+AbCdEf..."} />
        <div className="grid gap-3 sm:grid-cols-2">
          <div>
            <label htmlFor="bc-kw" className="mb-1 block text-sm text-slate-300">Ключевые слова для строк без своих</label>
            <input id="bc-kw" className={input} value={kw} onChange={(e) => setKw(e.target.value)} placeholder="#реклама, #pr" />
          </div>
          <div>
            <label htmlFor="bc-cd" className="mb-1 block text-sm text-slate-300">Пауза между рекламами в одном чате, часов</label>
            <input id="bc-cd" type="number" min={0} max={8760} className={input} value={cooldown} onChange={(e) => setCooldown(Math.max(0, Number(e.target.value) || 0))} />
          </div>
        </div>
        <div>
          <button
            type="button"
            className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40"
            disabled={busy || !text.trim()}
            onClick={() =>
              void run(async () => {
                const r = await importBroadcastChats(text, keywordsFromText(kw), cooldown);
                setText(r.errors.join("\n"));
                const bad = r.errors.length ? ` Не разобрано строк: ${r.errors.length} (остались в поле).` : "";
                return `Добавлено: ${r.created}, уже были: ${r.skipped}.${bad}`;
              })
            }
          >
            Добавить
          </button>
        </div>
        <p className="text-xs text-slate-500">
          Ключевые слова — то, что требует модерация чата. Если в рекламе такого слова нет, оно дописывается последней строкой, чтобы сообщение не удалили сразу.
        </p>
      </section>

      <p className="text-sm text-slate-400">
        Чатов: <b className="text-white">{chats.length}</b>, включено: <b className="text-white">{enabled}</b>. Отправлено: <b className="text-white">{sent}</b>, из них удалено модерацией:{" "}
        <b className="text-white">{lost}</b>.
      </p>

      <div className="overflow-x-auto rounded-xl border border-slate-700">
        <table className="w-full min-w-[900px] text-left text-sm">
          <thead className="bg-slate-800 text-xs text-slate-400">
            <tr>
              <th className="p-3">Чат</th>
              <th className="p-3">Ключевые слова</th>
              <th className="p-3 text-right">Пауза, ч</th>
              <th className="p-3 text-right">Отправлено</th>
              <th className="p-3 text-right">Удалено</th>
              <th className="p-3 text-right">Вступило</th>
              <th className="p-3">Последняя реклама</th>
              <th className="p-3" />
            </tr>
          </thead>
          <tbody>
            {chats.length === 0 && (
              <tr>
                <td colSpan={8} className="p-4 text-slate-400">Чатов нет.</td>
              </tr>
            )}
            {chats.map((c) => (
              <tr key={c.id} className={`border-t border-slate-700 align-top ${c.enabled ? "" : "opacity-60"}`}>
                <td className="p-3">
                  <div className="font-medium">{c.title || c.ref}</div>
                  <div className="break-all text-xs text-slate-500">{c.title ? c.ref : c.joined_at ? "" : "ещё не вступали"}</div>
                  {c.note && <div className="mt-1 text-xs text-slate-400">{c.note}</div>}
                  {c.last_error && <div className="mt-1 text-xs text-amber-300">{c.last_error}</div>}
                </td>
                <td className="p-3">
                  <div className="flex flex-wrap gap-1">
                    {c.keywords.length === 0 && <span className="text-slate-500">—</span>}
                    {c.keywords.map((k) => (
                      <span key={k} className="rounded bg-slate-700 px-2 py-0.5 text-xs">{k}</span>
                    ))}
                  </div>
                </td>
                <td className="p-3 text-right">{c.cooldown_hours}</td>
                <td className="p-3 text-right">{c.sent}</td>
                <td className="p-3 text-right">{c.deleted > 0 ? <span className="text-amber-300">{c.deleted}</span> : 0}</td>
                <td className="p-3 text-right font-semibold">{c.joins}</td>
                <td className="p-3 whitespace-nowrap text-slate-400">{c.last_sent_at ? relativeTime(c.last_sent_at) : "—"}</td>
                <td className="p-3 whitespace-nowrap text-right">
                  <button type="button" className={`${button} mr-1 !px-2 !py-1 text-xs`} disabled={busy} onClick={() => setDraft({ id: c.id, ref: c.ref, keywords: c.keywords.join(", "), note: c.note, cooldown_hours: c.cooldown_hours, enabled: c.enabled })}>
                    Изменить
                  </button>
                  <button type="button" className={`${button} !px-2 !py-1 text-xs`} disabled={busy} onClick={() => setRemove(c)}>Удалить</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {draft && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4" onClick={(e) => e.target === e.currentTarget && setDraft(null)}>
          <form
            role="dialog"
            aria-modal="true"
            aria-label="Чат"
            className="flex w-full max-w-lg flex-col gap-3 rounded-xl border border-slate-600 bg-slate-800 p-5"
            onSubmit={(e) => {
              e.preventDefault();
              const d = draft;
              void run(async () => {
                await updateBroadcastChat(d.id, { ref: d.ref, keywords: keywordsFromText(d.keywords), note: d.note, cooldown_hours: d.cooldown_hours, enabled: d.enabled });
                setDraft(null);
                return "Чат сохранён.";
              });
            }}
          >
            <h2 className="font-medium">Чат</h2>
            <label className="text-sm">
              <span className="mb-1 block text-slate-300">Ссылка или @имя</span>
              <input className={input} value={draft.ref} onChange={(e) => setDraft({ ...draft, ref: e.target.value })} />
            </label>
            <label className="text-sm">
              <span className="mb-1 block text-slate-300">Ключевые слова (через запятую)</span>
              <input className={input} value={draft.keywords} onChange={(e) => setDraft({ ...draft, keywords: e.target.value })} placeholder="#реклама, продам" />
              <span className="mt-1 block text-xs text-slate-500">Отсутствующие в тексте рекламы слова будут дописаны последней строкой.</span>
            </label>
            <label className="text-sm">
              <span className="mb-1 block text-slate-300">Пауза между рекламами в этом чате, часов</span>
              <input type="number" min={0} max={8760} className={input} value={draft.cooldown_hours} onChange={(e) => setDraft({ ...draft, cooldown_hours: Math.max(0, Number(e.target.value) || 0) })} />
            </label>
            <label className="text-sm">
              <span className="mb-1 block text-slate-300">Заметка (правила чата и т.п.)</span>
              <textarea className={`${input} h-20`} value={draft.note} onChange={(e) => setDraft({ ...draft, note: e.target.value })} />
            </label>
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={draft.enabled} onChange={(e) => setDraft({ ...draft, enabled: e.target.checked })} />
              Включён в рассылку
            </label>
            <div className="flex justify-end gap-2">
              <button type="button" className={button} onClick={() => setDraft(null)}>Отмена</button>
              <button type="submit" className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40" disabled={busy || !draft.ref.trim()}>Сохранить</button>
            </div>
          </form>
        </div>
      )}
      {remove && (
        <ConfirmAction
          title="Удалить чат?"
          message={`Чат ${remove.title || remove.ref} исчезнет из списка вместе с историей отправок в него. Вступления по уже размещённым ссылкам останутся в статистике постов.`}
          confirmLabel="Удалить"
          onCancel={() => setRemove(null)}
          onConfirm={() => {
            const target = remove;
            setRemove(null);
            void run(async () => {
              await deleteBroadcastChat(target.id);
              return "Чат удалён.";
            });
          }}
        />
      )}
    </div>
  );
}
