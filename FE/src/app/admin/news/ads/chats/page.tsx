"use client";
import { useCallback, useEffect, useState } from "react";
import NewsNav from "@/components/news/NewsNav";
import AdsNav from "@/components/news/AdsNav";
import ConfirmAction from "@/components/ui/ConfirmAction";
import { relativeTime } from "@/lib/news-flow";
import { bulkBroadcastChats, chatLink, chatMatches, deleteBroadcastChat, fetchBlacklistedChats, fetchBroadcastChats, importBroadcastChats, keywordsFromText, restoreBroadcastChat, toggleID, updateBroadcastChat } from "@/lib/news-broadcast";
import { fetchNewsChannels } from "@/lib/news";
import type { BroadcastChat } from "@/types/broadcast";
import type { NewsChannel } from "@/types/news";

const input = "w-full rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm";
const button = "rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

type Draft = Pick<BroadcastChat, "id" | "ref" | "note" | "rules_url" | "cooldown_hours" | "enabled" | "all_channels" | "channel_ids"> & { keywords: string; subscribe: boolean; moderator: string };

export default function BroadcastChatsPage() {
  const [chats, setChats] = useState<BroadcastChat[]>([]);
  const [blacklisted, setBlacklisted] = useState<BroadcastChat[]>([]);
  const [showBlacklist, setShowBlacklist] = useState(false);
  const [channels, setChannels] = useState<NewsChannel[]>([]);
  const [query, setQuery] = useState("");
  const [scope, setScope] = useState("");
  const [enabledFilter, setEnabledFilter] = useState("");
  const [page, setPage] = useState(0);
  const [selected, setSelected] = useState<number[]>([]);
  const [bulkChannel, setBulkChannel] = useState(0);
  const [importScope, setImportScope] = useState("");
  const [text, setText] = useState("");
  const [kw, setKw] = useState("");
  const [cooldown, setCooldown] = useState(3);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [remove, setRemove] = useState<BroadcastChat | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(async () => {
    try {
      const [rows, excluded, managed] = await Promise.all([fetchBroadcastChats(), fetchBlacklistedChats(), fetchNewsChannels()]);
      setChats(rows ?? []);
      setBlacklisted((excluded ?? []).filter((chat) => chat.blacklisted_at));
      setChannels(managed ?? []);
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
  const filtered = chats.filter((c) => chatMatches(c, query) &&
    (!enabledFilter || (enabledFilter === "restricted" ? !!c.restricted_accounts : c.enabled === (enabledFilter === "enabled"))) &&
    (!scope || (scope === "common" ? c.all_channels : scope === "unassigned"
      ? !c.all_channels && !c.channel_ids?.length : c.channel_ids?.includes(Number(scope)))));
  const lastPage = Math.max(0, Math.ceil(filtered.length / 50) - 1);
  const shownPage = Math.min(page, lastPage);
  const visible = filtered.slice(shownPage * 50, (shownPage + 1) * 50);
  function bulk(patch: Parameters<typeof bulkBroadcastChats>[1]) {
    void run(async () => {
      const r = await bulkBroadcastChats(selected, patch);
      setSelected([]);
      return `Чатов обновлено: ${r.updated}`;
    });
  }

  if (showBlacklist) return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Чёрный список чатов</h1>
      <NewsNav />
      <AdsNav />
      <button type="button" className={`${button} self-start`} disabled={busy} onClick={() => setShowBlacklist(false)}>К списку чатов</button>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}
      {blacklisted.length === 0 && <p className="text-sm text-slate-400">Чёрный список пуст.</p>}
      <ul className="divide-y divide-slate-700">
        {blacklisted.map((chat) => (
          <li key={chat.id} className="flex flex-wrap items-center justify-between gap-3 py-3">
            <div className="text-sm">
              <a href={chatLink(chat.ref)} target="_blank" rel="noreferrer" className="text-sky-300 underline">{chat.title || chat.ref}</a>
              <p className="text-slate-400">{chat.blacklist_reason}{chat.blacklisted_at && ` · ${relativeTime(chat.blacklisted_at)}`}</p>
            </div>
            <button type="button" className={button} disabled={busy} onClick={() => void run(async () => {
              await restoreBroadcastChat(chat.id);
              return "Чат возвращён в общий список.";
            })}>Вернуть в список</button>
          </li>
        ))}
      </ul>
    </div>
  );

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Чаты для рассылки</h1>
      <NewsNav />
      <AdsNav />
      <button type="button" className={`${button} self-start`} disabled={busy} onClick={() => setShowBlacklist(true)}>
        Чёрный список{blacklisted.length > 0 && ` · ${blacklisted.length}`}
      </button>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}

      <details className="max-w-3xl space-y-3 rounded-xl border border-slate-700 bg-slate-800/60 p-4">
        <summary className="cursor-pointer font-medium">Добавить проверенные чаты списком</summary>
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
        <label className="block text-sm">Куда добавить
          <select className={input} value={importScope} onChange={(e) => setImportScope(e.target.value)}>
            <option value="">Без привязки</option><option value="common">Общие для всех каналов</option>
            {channels.map((c) => <option key={c.id} value={c.id}>{c.title}</option>)}
          </select>
        </label>
        <div>
          <button
            type="button"
            className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40"
            disabled={busy || !text.trim()}
            onClick={() =>
              void run(async () => {
                const r = await importBroadcastChats(text, keywordsFromText(kw), cooldown, {
                  all_channels: importScope === "common", channel_ids: Number(importScope) > 0 ? [Number(importScope)] : [],
                });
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
      </details>

      <p className="text-sm text-slate-400">
        Чатов: <b className="text-white">{chats.length}</b>, включено: <b className="text-white">{enabled}</b>. Отправлено: <b className="text-white">{sent}</b>, из них удалено модерацией:{" "}
        <b className="text-white">{lost}</b>.
      </p>

      <div className="grid gap-3 sm:grid-cols-3">
        <input className={input} aria-label="Поиск чатов" placeholder="Название или @имя" value={query} onChange={(e) => { setQuery(e.target.value); setPage(0); setSelected([]); }} />
        <select className={input} aria-label="Область чата" value={scope} onChange={(e) => { setScope(e.target.value); setPage(0); setSelected([]); }}>
          <option value="">Все области</option><option value="common">Общие</option><option value="unassigned">Без привязки</option>
          {channels.map((c) => <option key={c.id} value={c.id}>{c.title}</option>)}
        </select>
        <select className={input} aria-label="Включение рассылки" value={enabledFilter} onChange={(e) => { setEnabledFilter(e.target.value); setPage(0); setSelected([]); }}>
          <option value="">Любой статус</option><option value="enabled">Включены</option><option value="disabled">Выключены</option><option value="restricted">Есть ограничения аккаунтов</option>
        </select>
      </div>
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <button className={button} disabled={!filtered.length} onClick={() => setSelected(filtered.map((c) => c.id))}>Выбрать все по фильтру ({filtered.length})</button>
        <button className={button} disabled={!selected.length} onClick={() => setSelected([])}>Снять выбор</button>
        <span>Выбрано: {selected.length}</span>
        {selected.length > 0 && <>
          <button className={button} disabled={busy} onClick={() => bulk({ enabled: true })}>Включить</button>
          <button className={button} disabled={busy} onClick={() => bulk({ enabled: false })}>Выключить</button>
          <button className={button} disabled={busy} onClick={() => bulk({ all_channels: true })}>Сделать общими</button>
          <button className={button} disabled={busy} onClick={() => bulk({ all_channels: false })}>Убрать общий статус</button>
          <select className="rounded bg-slate-700 px-2 py-2" aria-label="Канал для массового назначения" value={bulkChannel} onChange={(e) => setBulkChannel(Number(e.target.value))}>
            <option value={0}>Выбери канал</option>{channels.map((c) => <option key={c.id} value={c.id}>{c.title}</option>)}
          </select>
          <button className={button} disabled={busy || !bulkChannel} onClick={() => bulk({ add_channel_ids: [bulkChannel] })}>Привязать</button>
          <button className={button} disabled={busy || !bulkChannel} onClick={() => bulk({ remove_channel_ids: [bulkChannel] })}>Снять привязку</button>
        </>}
      </div>

      <div className="overflow-x-auto rounded-xl border border-slate-700">
        <table className="w-full min-w-[900px] text-left text-sm">
          <thead className="bg-slate-800 text-xs text-slate-400">
            <tr>
              <th className="w-8 p-3"><span className="sr-only">Выбор</span></th>
              <th className="p-3">Чат</th>
              <th className="p-3">Каналы</th>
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
            {visible.length === 0 && (
              <tr>
                <td colSpan={10} className="p-4 text-slate-400">Чатов по выбранным фильтрам нет.</td>
              </tr>
            )}
            {visible.map((c) => (
              <tr key={c.id} className={`border-t border-slate-700 align-top ${c.enabled ? "" : "opacity-60"}`}>
                <td className="p-3"><input type="checkbox" aria-label={`Выбрать ${c.title || c.ref}`} checked={selected.includes(c.id)} onChange={() => setSelected(toggleID(selected, c.id))} /></td>
                <td className="p-3">
                  <a className="font-medium text-sky-300 hover:underline" href={chatLink(c.ref)} target="_blank" rel="noreferrer">{c.title || c.ref}</a>
                  <div className="break-all text-xs text-slate-500">{c.title ? c.ref : c.joined_at ? "" : "ещё не вступали"}</div>
                  {c.note && <div className="mt-1 text-xs text-slate-400">{c.note}</div>}
                  {!!c.restricted_accounts && <p className="text-xs text-amber-300">Ограничено аккаунтов в этом чате · {c.restricted_accounts}</p>}
                  {c.last_error && <div className="mt-1 text-xs text-amber-300">{c.last_error}</div>}
                </td>
                <td className="p-3 text-xs text-slate-300">{c.all_channels ? "Общий" : c.channel_ids?.map((id) => channels.find((ch) => ch.id === id)?.title ?? id).join(", ") || "Без привязки"}</td>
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
                  <button type="button" className={`${button} mr-1 !px-2 !py-1 text-xs`} disabled={busy} onClick={() => setDraft({ ...c, channel_ids: c.channel_ids ?? [], keywords: c.keywords.join(", "), subscribe: Boolean(c.subscription_moderator_id), moderator: c.subscription_moderator_id ? String(c.subscription_moderator_id) : "" })}>
                    Изменить
                  </button>
                  <button type="button" className={`${button} !px-2 !py-1 text-xs`} disabled={busy} onClick={() => setRemove(c)}>Удалить</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {lastPage > 0 && <div className="flex items-center gap-2 text-sm">
        <button className={button} disabled={!shownPage} onClick={() => setPage(shownPage - 1)}>Назад</button>
        <span>{shownPage + 1} / {lastPage + 1}</span>
        <button className={button} disabled={shownPage >= lastPage} onClick={() => setPage(shownPage + 1)}>Дальше</button>
      </div>}

      {draft && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4" onClick={(e) => e.target === e.currentTarget && setDraft(null)}>
          <form
            role="dialog"
            aria-modal="true"
            aria-label="Чат"
            className="flex max-h-[90vh] w-full max-w-lg flex-col gap-3 overflow-y-auto rounded-xl border border-slate-600 bg-slate-800 p-5"
            onSubmit={(e) => {
              e.preventDefault();
              const d = draft;
              const moderator = d.subscribe ? Number(d.moderator) : 0;
              if (d.subscribe && (!Number.isSafeInteger(moderator) || moderator <= 0)) {
                setError("Укажите действительный числовой ID бота-модератора.");
                return;
              }
              void run(async () => {
                await updateBroadcastChat(d.id, { keywords: keywordsFromText(d.keywords), note: d.note, rules_url: d.rules_url, cooldown_hours: d.cooldown_hours, enabled: d.enabled, all_channels: d.all_channels, channel_ids: d.channel_ids, subscription_moderator_id: moderator });
                setDraft(null);
                return "Чат сохранён.";
              });
            }}
          >
            <h2 className="font-medium">Чат</h2>
            <label className="text-sm">
              <span className="mb-1 block text-slate-300">Ссылка или @имя</span>
              <input className={input} value={draft.ref} readOnly />
            </label>
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={draft.all_channels} onChange={(e) => setDraft({ ...draft, all_channels: e.target.checked })} />
              Общий для всех каналов
            </label>
            {!draft.all_channels && <fieldset className="flex flex-col gap-1 text-sm">
              <legend>Рекламируемые каналы</legend>
              {channels.map((c) => <label key={c.id} className="flex items-center gap-2">
                <input type="checkbox" checked={draft.channel_ids.includes(c.id)} onChange={() => setDraft({ ...draft, channel_ids: toggleID(draft.channel_ids, c.id) })} /> {c.title}
              </label>)}
            </fieldset>}
            <label className="flex items-center gap-2 text-sm">
              <input type="checkbox" checked={draft.subscribe} onChange={(e) => setDraft({ ...draft, subscribe: e.target.checked })} />
              Выполнять обязательную подписку
            </label>
            {draft.subscribe && <label className="text-sm">
              <span className="mb-1 block text-slate-300">Числовой ID бота-модератора</span>
              <input className={input} inputMode="numeric" pattern="[1-9][0-9]*" required value={draft.moderator} onChange={(e) => setDraft({ ...draft, moderator: e.target.value })} />
              <span className="text-xs text-slate-400">Укажите проверенного бота с правами администратора в этом чате.</span>
            </label>}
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
            <label className="text-sm">
              <span className="mb-1 block text-slate-300">Ссылка на правила</span>
              <input className={input} type="url" value={draft.rules_url} onChange={(e) => setDraft({ ...draft, rules_url: e.target.value })} />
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
          message={`Чат ${remove.title || remove.ref} исчезнет из каталога, если у него нет истории проходов. Чат с историей можно выключить.`}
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
