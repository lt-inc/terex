"use client";
import { useCallback, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import NewsNav from "@/components/news/NewsNav";
import AdsNav from "@/components/news/AdsNav";
import AdPreview from "@/components/news/AdPreview";
import ConfirmAction from "@/components/ui/ConfirmAction";
import { adImageURL, createAdTemplate, deleteAdTemplate, fetchAdTemplates, fetchNewsChannels, updateAdTemplate, uploadAdImage } from "@/lib/news";
import {
  AD_PLACEHOLDERS,
  AD_TEMPLATE_EXAMPLE,
  CAPTION_LIMIT,
  MESSAGE_LIMIT,
  SAMPLE_NEWS,
  readFileBase64,
  renderAdLocal,
  validateAdTemplate,
  visibleLength,
} from "@/lib/news-ads";
import type { NewsAdTemplate, NewsChannel } from "@/types/news";

const input = "w-full rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm";
const button = "rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

type Draft = { id: number; channel_id: number; name: string; body: string; image_id: number | null; news_count: number; teaser_prompt: string };
const EMPTY: Draft = { id: 0, channel_id: 0, name: "", body: AD_TEMPLATE_EXAMPLE, image_id: null, news_count: 4, teaser_prompt: "" };

export default function AdTemplatesPage() {
  const [templates, setTemplates] = useState<NewsAdTemplate[]>([]);
  const [channels, setChannels] = useState<NewsChannel[]>([]);
  const [draft, setDraft] = useState<Draft | null>(null);
  const [remove, setRemove] = useState<NewsAdTemplate | null>(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(async () => {
    const [t, c] = await Promise.allSettled([fetchAdTemplates(), fetchNewsChannels()]);
    if (t.status === "fulfilled") setTemplates(t.value ?? []);
    if (c.status === "fulfilled") setChannels(c.value ?? []);
    setError(t.status === "rejected" ? msg(t.reason) : c.status === "rejected" ? msg(c.reason) : "");
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  async function run(key: string, work: () => Promise<string | void>) {
    setBusy(key);
    setError("");
    setNotice("");
    try {
      const done = await work();
      if (done) setNotice(done);
      await load();
    } catch (e) {
      setError(msg(e));
    } finally {
      setBusy("");
    }
  }

  const channel = channels.find((c) => c.id === draft?.channel_id);
  const problem = draft ? validateAdTemplate(draft.body) : null;
  const sample = useMemo(() => {
    if (!draft || problem) return "";
    return renderAdLocal(draft.body, { invite: "https://t.me/+example", channel: channel?.title ?? "Канал", items: SAMPLE_NEWS.slice(0, draft.news_count) });
  }, [draft, problem, channel]);
  const limit = draft?.image_id ? CAPTION_LIMIT : MESSAGE_LIMIT;
  const length = sample ? visibleLength(sample) : 0;

  async function upload(file: File) {
    if (!draft) return;
    const data = await readFileBase64(file);
    const { id } = await uploadAdImage(data);
    setDraft({ ...draft, image_id: id });
  }

  function save() {
    if (!draft) return;
    const body = { channel_id: draft.channel_id, name: draft.name, body: draft.body, image_id: draft.image_id, news_count: draft.news_count, teaser_prompt: draft.teaser_prompt };
    void run("save", async () => {
      if (draft.id) await updateAdTemplate(draft.id, body);
      else await createAdTemplate(body);
      setDraft(null);
      return "Шаблон сохранён.";
    });
  }

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">Шаблоны рекламных постов</h1>
        <Link href="/admin/news/ads" className="text-sm text-sky-300 hover:underline">← к рекламным постам</Link>
      </div>
      <NewsNav />
      <AdsNav />
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}

      {!draft && (
        <div>
          <button type="button" className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500" onClick={() => setDraft({ ...EMPTY, channel_id: channels[0]?.id ?? 0 })}>
            Новый шаблон
          </button>
        </div>
      )}

      {draft && (
        <section className="grid gap-5 rounded-xl border border-slate-700 bg-slate-800 p-4 lg:grid-cols-2">
          <div className="flex flex-col gap-3">
            <h2 className="text-sm font-semibold">{draft.id ? "Редактирование шаблона" : "Новый шаблон"}</h2>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="text-xs text-slate-400">Рекламируемый канал
                <select className={input} value={draft.channel_id} onChange={(e) => setDraft({ ...draft, channel_id: Number(e.target.value) })}>
                  <option value={0} disabled>Выберите канал</option>
                  {channels.map((c) => <option key={c.id} value={c.id}>{c.title} ({c.chat_id})</option>)}
                </select>
              </label>
              <label className="text-xs text-slate-400">Название шаблона
                <input className={input} value={draft.name} maxLength={120} onChange={(e) => setDraft({ ...draft, name: e.target.value })} placeholder="Основной" />
              </label>
              <label className="text-xs text-slate-400">Новостей по умолчанию
                <input className={input} type="number" min={0} max={5} value={draft.news_count} onChange={(e) => setDraft({ ...draft, news_count: Math.max(0, Math.min(5, Number(e.target.value) || 0)) })} />
              </label>
              <div className="text-xs text-slate-400">Картинка
                <div className="mt-1 flex flex-wrap items-center gap-2">
                  <input
                    type="file"
                    accept="image/jpeg,image/png,image/webp"
                    className="max-w-full text-xs"
                    disabled={busy !== ""}
                    onChange={(e) => {
                      const f = e.target.files?.[0];
                      e.target.value = "";
                      if (f) void run("upload", async () => { await upload(f); return "Картинка загружена."; });
                    }}
                  />
                  {draft.image_id && <button type="button" className={button} onClick={() => setDraft({ ...draft, image_id: null })}>Убрать</button>}
                </div>
              </div>
            </div>
            <label className="text-xs text-slate-400">Текст (Telegram HTML)
              <textarea className={`${input} min-h-[18rem] font-mono`} value={draft.body} onChange={(e) => setDraft({ ...draft, body: e.target.value })} spellCheck={false} />
            </label>
            {problem && <p className="text-sm text-red-400">{problem}</p>}
            <details className="rounded-lg border border-slate-700 p-3 text-xs text-slate-400">
              <summary className="cursor-pointer text-slate-300">Подстановки и разметка</summary>
              <ul className="mt-2 space-y-1">
                {AD_PLACEHOLDERS.map(([k, v]) => <li key={k}><code className="text-sky-300">{k}</code> — {v}</li>)}
              </ul>
              <p className="mt-2">
                Разметка: <code>&lt;b&gt;</code>, <code>&lt;i&gt;</code>, <code>&lt;u&gt;</code>, <code>&lt;s&gt;</code>, <code>&lt;tg-spoiler&gt;</code>,
                <code> &lt;a href=&quot;…&quot;&gt;</code>, <code>&lt;blockquote&gt;</code>, <code>&lt;code&gt;</code>. Знаки &lt; &gt; &amp; в тексте пишите как <code>&amp;lt; &amp;gt; &amp;amp;</code>.
                Перенос строки внутри блока новостей ставьте в начале блока, как в примере, — тогда после последней новости не будет пустой строки.
              </p>
            </details>
            <label className="text-xs text-slate-400">Инструкция для тизеров (для кнопки «Сгенерировать тизеры»)
              <textarea
                className={`${input} min-h-[5rem]`}
                maxLength={2000}
                value={draft.teaser_prompt}
                onChange={(e) => setDraft({ ...draft, teaser_prompt: e.target.value })}
                placeholder="Например: строка — интригующий вопрос, ответ (имя) спрятан в <tg-spoiler>"
              />
            </label>
            <div className="flex flex-wrap gap-2">
              <button
                type="button"
                className="rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40"
                disabled={busy !== "" || !!problem || !draft.name.trim() || !draft.channel_id}
                onClick={save}
              >
                {busy === "save" ? "Сохраняем…" : "Сохранить"}
              </button>
              <button type="button" className={button} disabled={busy !== ""} onClick={() => setDraft(null)}>Отмена</button>
            </div>
          </div>
          <div className="flex flex-col gap-2">
            <h2 className="text-sm font-semibold">Превью с примерами новостей</h2>
            <p className={`text-xs ${length > limit ? "text-red-400" : "text-slate-400"}`}>
              {length} / {limit} символов {draft.image_id ? "(подпись к фото)" : "(сообщение)"}
            </p>
            {sample ? <AdPreview html={sample} imageURL={draft.image_id ? adImageURL(draft.image_id) : undefined} /> : <p className="text-sm text-slate-400">Исправьте ошибку в шаблоне, чтобы увидеть превью.</p>}
          </div>
        </section>
      )}

      <section className="flex flex-col gap-3">
        {templates.length === 0 && <p className="text-sm text-slate-400">Шаблонов пока нет.</p>}
        {templates.map((t) => (
          <article key={t.id} className="flex flex-wrap items-center gap-3 rounded-xl border border-slate-700 bg-slate-800 p-4">
            {t.image_id && (
              // eslint-disable-next-line @next/next/no-img-element
              <img src={adImageURL(t.image_id)} alt="" className="h-12 w-20 rounded object-cover" />
            )}
            <div className="min-w-0 flex-1">
              <h3 className="font-medium">{t.name}</h3>
              <p className="text-xs text-slate-400">{t.channel_title} · новостей: {t.news_count} · постов создано: {t.posts}</p>
            </div>
            <Link href={`/admin/news/ads/new?template=${t.id}`} className="rounded-lg bg-indigo-600 px-3 py-2 text-sm text-white hover:bg-indigo-500">Создать пост</Link>
            <button
              type="button"
              className={button}
              disabled={busy !== ""}
              onClick={() => setDraft({ id: t.id, channel_id: t.channel_id, name: t.name, body: t.body, image_id: t.image_id, news_count: t.news_count, teaser_prompt: t.teaser_prompt })}
            >
              Изменить
            </button>
            <button type="button" className="rounded-lg bg-red-900/60 px-3 py-2 text-sm text-red-200 hover:bg-red-800 disabled:opacity-40" disabled={busy !== ""} onClick={() => setRemove(t)}>
              Удалить
            </button>
          </article>
        ))}
      </section>
      {remove && (
        <ConfirmAction
          title="Удалить шаблон?"
          message={`Шаблон «${remove.name}» будет удалён. Уже созданные по нему посты останутся вместе со ссылками и статистикой, но новости в них можно будет менять только правкой текста.`}
          confirmLabel="Удалить"
          onCancel={() => setRemove(null)}
          onConfirm={() => {
            const target = remove;
            setRemove(null);
            void run(`d${target.id}`, async () => { await deleteAdTemplate(target.id); return "Шаблон удалён."; });
          }}
        />
      )}
    </div>
  );
}
