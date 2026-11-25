"use client";
import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import NewsNav from "@/components/news/NewsNav";
import AdsNav from "@/components/news/AdsNav";
import AdPreview from "@/components/news/AdPreview";
import AdNewsPicker, { type PickedNews } from "@/components/news/AdNewsPicker";
import ConfirmAction from "@/components/ui/ConfirmAction";
import { adImageURL, archiveAd, editAd, fetchAd, fetchAdRecipients, fetchAdTemplates, revokeAd, sendAd } from "@/lib/news";
import { CAPTION_LIMIT, MESSAGE_LIMIT, parseTelegramHTML, retention, visibleLength } from "@/lib/news-ads";
import { relativeTime } from "@/lib/news-flow";
import type { NewsAdPost, NewsAdRecipient, NewsAdTemplate } from "@/types/news";

const input = "w-full rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm";
const button = "rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

const STATUS: Record<NewsAdPost["status"], [string, string]> = {
  active: ["Активен", "bg-emerald-500/15 text-emerald-300"],
  archived: ["В архиве (ссылка работает)", "bg-slate-500/20 text-slate-300"],
  revoked: ["Ссылка отозвана", "bg-red-500/15 text-red-300"],
};

export default function AdPage() {
  const id = Number(useParams<{ id: string }>().id);
  const [ad, setAd] = useState<NewsAdPost | null>(null);
  const [tpl, setTpl] = useState<NewsAdTemplate | null>(null);
  const [recipients, setRecipients] = useState<NewsAdRecipient[]>([]);
  const [recipient, setRecipient] = useState(0);
  const [title, setTitle] = useState("");
  const [items, setItems] = useState<PickedNews[] | null>(null);
  const [html, setHTML] = useState("");
  const [mode, setMode] = useState<"news" | "text">("news");
  const [confirm, setConfirm] = useState(false);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const apply = useCallback((a: NewsAdPost) => {
    setAd(a);
    setTitle(a.title);
    setItems(a.items);
    setHTML(a.html);
  }, []);

  useEffect(() => {
    if (!id) return;
    void (async () => {
      const [a, t, r] = await Promise.allSettled([fetchAd(id), fetchAdTemplates(), fetchAdRecipients()]);
      if (a.status === "rejected") {
        setError(msg(a.reason));
        return;
      }
      apply(a.value);
      if (t.status === "fulfilled") setTpl(t.value.find((x) => x.id === a.value.template_id) ?? null);
      if (r.status === "fulfilled") {
        setRecipients(r.value ?? []);
        setRecipient(r.value?.[0]?.user_id ?? 0);
      }
    })();
  }, [id, apply]);

  async function run(key: string, work: () => Promise<string | void>) {
    setBusy(key);
    setError("");
    setNotice("");
    try {
      const done = await work();
      if (done) setNotice(done);
    } catch (e) {
      setError(msg(e));
    } finally {
      setBusy("");
    }
  }

  if (!ad) {
    return (
      <div className="flex flex-col gap-5 p-4 sm:p-6">
        <NewsNav />
        <AdsNav />
        {error ? <p role="alert" className="text-sm text-red-400">{error}</p> : <p className="text-sm text-slate-400">Загрузка…</p>}
      </div>
    );
  }

  const limit = ad.image_id ? CAPTION_LIMIT : MESSAGE_LIMIT;
  const textError = parseTelegramHTML(html).error;
  const changedItems = JSON.stringify(items?.map((i) => [i.post_id, i.text])) !== JSON.stringify(ad.items.map((i) => [i.post_id, i.text]));
  const [label, style] = STATUS[ad.status];

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">{ad.title}</h1>
        <span className={`rounded-full px-2 py-0.5 text-xs ${style}`}>{label}</span>
        <Link href="/admin/news/ads" className="text-sm text-sky-300 hover:underline">← к рекламным постам</Link>
      </div>
      <NewsNav />
      <AdsNav />
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}

      <section className="grid gap-3 rounded-xl border border-slate-700 bg-slate-800 p-4 sm:grid-cols-4">
        <div>
          <p className="text-xs text-slate-400">Вступило по ссылке</p>
          <p className="text-2xl font-semibold">{ad.joins}</p>
        </div>
        <div>
          <p className="text-xs text-slate-400">Подписаны сейчас</p>
          <p className="text-2xl font-semibold">{ad.active} <span className="text-sm text-slate-400">{retention(ad.joins, ad.active)}</span></p>
        </div>
        <div>
          <p className="text-xs text-slate-400">Последнее вступление</p>
          <p className="text-sm">{ad.last_join_at ? relativeTime(ad.last_join_at) : "—"}</p>
        </div>
        <div className="min-w-0">
          <p className="text-xs text-slate-400">Канал · ссылка</p>
          <p className="truncate text-sm">{ad.channel_title}</p>
          <code className="block truncate text-xs text-sky-300">{ad.invite_link}</code>
        </div>
      </section>

      <div className="grid gap-5 lg:grid-cols-2">
        <section className="flex flex-col gap-4 rounded-xl border border-slate-700 bg-slate-800 p-4">
          <label className="text-xs text-slate-400">Название (видно только в панели)
            <div className="flex gap-2">
              <input className={input} value={title} maxLength={120} onChange={(e) => setTitle(e.target.value)} />
              <button type="button" className={button} disabled={busy !== "" || !title.trim() || title === ad.title} onClick={() => void run("title", async () => { apply(await editAd(ad.id, { title })); return "Название сохранено."; })}>
                Сохранить
              </button>
            </div>
          </label>
          <div className="flex gap-1">
            {(["news", "text"] as const).map((m) => (
              <button key={m} type="button" onClick={() => setMode(m)} className={`rounded-lg px-3 py-1.5 text-sm ${mode === m ? "bg-indigo-600 text-white" : "bg-slate-700 text-slate-300"}`}>
                {m === "news" ? "Новости" : "Текст целиком"}
              </button>
            ))}
          </div>
          {mode === "news" ? (
            ad.template_id ? (
              <>
                <AdNewsPicker channelID={ad.channel_id} templateID={ad.template_id} defaultCount={tpl?.news_count ?? 4} value={items} onChange={setItems} onError={setError} />
                <button
                  type="button"
                  className="self-start rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40"
                  disabled={busy !== "" || !changedItems || !items}
                  onClick={() => void run("items", async () => { apply(await editAd(ad.id, { items: (items ?? []).map((i) => ({ post_id: i.post_id, text: i.text })) })); return "Новости обновлены, ссылка прежняя."; })}
                >
                  Пересобрать текст по шаблону
                </button>
              </>
            ) : (
              <p className="text-sm text-slate-400">Шаблон этого поста удалён — правьте текст целиком.</p>
            )
          ) : (
            <>
              <p className="text-xs text-amber-300">Ручная правка заменяет текст, собранный по шаблону. Ссылку {"{{invite}}"} здесь уже подставлять не нужно — она в тексте.</p>
              <textarea className={`${input} min-h-[18rem] font-mono`} spellCheck={false} value={html} onChange={(e) => setHTML(e.target.value)} />
              {textError && <p className="text-sm text-red-400">{textError}</p>}
              <button
                type="button"
                className="self-start rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40"
                disabled={busy !== "" || html === ad.html || !!textError || visibleLength(html) > limit}
                onClick={() => void run("html", async () => { apply(await editAd(ad.id, { html })); return "Текст сохранён."; })}
              >
                Сохранить текст
              </button>
            </>
          )}
        </section>

        <section className="flex flex-col gap-3">
          <h2 className="text-sm font-semibold">Как увидят подписчики</h2>
          <p className={`text-xs ${visibleLength(ad.html) > limit ? "text-red-400" : "text-slate-400"}`}>{visibleLength(ad.html)} / {limit} символов</p>
          <AdPreview html={ad.html} imageURL={ad.image_id ? adImageURL(ad.image_id) : undefined} />
          <div className="flex flex-col gap-2 rounded-xl border border-slate-700 bg-slate-800 p-4">
            <h3 className="text-sm font-semibold">Отправить себе в Telegram</h3>
            {recipients.length === 0 ? (
              <p className="text-xs text-slate-400">Напишите боту канала /start в личных сообщениях — после этого получатель появится здесь (в течение минуты).</p>
            ) : (
              <div className="flex flex-wrap gap-2">
                <select className="rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm" value={recipient} onChange={(e) => setRecipient(Number(e.target.value))}>
                  {recipients.map((r) => (
                    <option key={`${r.bot_id}:${r.user_id}`} value={r.user_id}>{r.username ? `@${r.username}` : r.first_name || r.user_id}</option>
                  ))}
                </select>
                <button type="button" className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40" disabled={busy !== "" || !recipient} onClick={() => void run("send", async () => { await sendAd(ad.id, recipient); return "Пост отправлен — перешлите его продавцу рекламы."; })}>
                  {busy === "send" ? "Отправляем…" : "Отправить в бота"}
                </button>
              </div>
            )}
          </div>
          <div className="flex flex-wrap gap-2">
            {ad.status !== "revoked" && (
              <button type="button" className={button} disabled={busy !== ""} onClick={() => void run("archive", async () => { apply(await archiveAd(ad.id, ad.status === "active")); })}>
                {ad.status === "active" ? "В архив" : "Вернуть из архива"}
              </button>
            )}
            {ad.status !== "revoked" && (
              <button type="button" className="rounded-lg bg-red-900/60 px-3 py-2 text-sm text-red-200 hover:bg-red-800 disabled:opacity-40" disabled={busy !== ""} onClick={() => setConfirm(true)}>
                Отозвать ссылку
              </button>
            )}
          </div>
        </section>
      </div>
      {confirm && (
        <ConfirmAction
          title="Отозвать ссылку?"
          message="По этой ссылке больше никто не сможет вступить, даже если реклама ещё висит. Отменить нельзя. Уже вступившие останутся в статистике."
          confirmLabel="Отозвать"
          onCancel={() => setConfirm(false)}
          onConfirm={() => {
            setConfirm(false);
            void run("revoke", async () => { apply(await revokeAd(ad.id)); return "Ссылка отозвана."; });
          }}
        />
      )}
    </div>
  );
}
