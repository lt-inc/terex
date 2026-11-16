"use client";
import { useSearchParams } from "next/navigation";
import { Suspense, useCallback, useEffect, useState } from "react";
import NewsNav from "@/components/news/NewsNav";
import SitePreview from "@/components/news/SitePreview";
import ConfirmAction from "@/components/ui/ConfirmAction";
import { editNewsSiteArticle, fetchNewsFlows, fetchNewsSiteArticles, publishNewsSiteArticle, rejectNewsSiteArticle } from "@/lib/news";
import { parseSiteTags, relativeTime, SITE_DESCRIPTION_MAX, SITE_STATUS_LABEL, SITE_STATUS_STYLE, SITE_TITLE_MAX } from "@/lib/news-flow";
import type { NewsFlow, NewsSiteArticle, NewsSiteStatus } from "@/types/news";

const input = "w-full rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm";
const button = "rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600 disabled:opacity-40";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const TABS: (NewsSiteStatus | "")[] = ["draft", "published", "rejected", ""];

function ArticleCard({ article, busy, onAction, onUnpublish }: {
  article: NewsSiteArticle;
  busy: boolean;
  onAction: (work: () => Promise<unknown>, done: string) => void;
  onUnpublish: (article: NewsSiteArticle) => void;
}) {
  const [title, setTitle] = useState(article.title);
  const [description, setDescription] = useState(article.description);
  const [body, setBody] = useState(article.body ?? "");
  const [tags, setTags] = useState(article.tags.join(", "));
  const [editing, setEditing] = useState(article.status === "draft");
  const savedTags = article.tags.join(", ");
  const dirty = title !== article.title || description !== article.description || body !== (article.body ?? "") || tags !== savedTags;
  useEffect(() => {
    setTitle(article.title);
    setDescription(article.description);
    setBody(article.body ?? "");
    setTags(savedTags);
  }, [article.title, article.description, article.body, savedTags]);

  const edits = { title, description, body, tags: parseSiteTags(tags) };
  // Saving edits first guarantees that what goes live is what the operator is looking at.
  const withEdits = async (next: () => Promise<unknown>) => {
    if (dirty) await editNewsSiteArticle(article.id, edits);
    return next();
  };

  return (
    <article className="flex flex-col gap-3 rounded-xl border border-slate-700 bg-slate-800 p-4">
      <div className="flex flex-wrap items-center gap-3 text-xs text-slate-400">
        <span className={`rounded-full px-2 py-0.5 ${SITE_STATUS_STYLE[article.status]}`}>{SITE_STATUS_LABEL[article.status]}</span>
        <span>{article.flow_name}</span>
        <span className="font-mono">/{article.section}/{article.slug}</span>
        <span>изданий {article.source_count}</span>
        {article.revision > 1 && <span>редакция {article.revision}</span>}
        <span>создана {relativeTime(article.created_at)}</span>
        {article.content_updated_at && article.revision > 1 && <span>обновлена {relativeTime(article.content_updated_at)}</span>}
        {article.published_at && <span>опубликована {new Date(article.published_at).toLocaleString("ru-RU")}</span>}
      </div>

      <SitePreview title={title} description={description} body={body} tags={parseSiteTags(tags)} sources={article.sources}
        sectionTitle={article.section_title} credit={article.image_id ? article.image_credit : ""} creditURL={article.image_credit_url} />

      {editing ? (
        <>
          <input className={`${input} font-semibold`} value={title} onChange={(e) => setTitle(e.target.value)} aria-label="Заголовок" />
          <p className={`-mt-2 text-xs ${title.length > SITE_TITLE_MAX ? "text-amber-300" : "text-slate-500"}`}>
            {title.length} / {SITE_TITLE_MAX} символов{title.length > SITE_TITLE_MAX && " — длиннее будет обрезано"}
          </p>
          <textarea className={input} rows={2} value={description} onChange={(e) => setDescription(e.target.value)} aria-label="Описание для поисковиков" placeholder="Описание для поисковиков и соцсетей" />
          <p className={`-mt-2 text-xs ${description.length > SITE_DESCRIPTION_MAX ? "text-amber-300" : "text-slate-500"}`}>
            {description.length} / {SITE_DESCRIPTION_MAX} символов · показывается в выдаче поисковика
          </p>
          <textarea className={input} rows={Math.min(24, Math.max(8, body.split("\n").length + 2))} value={body} onChange={(e) => setBody(e.target.value)} aria-label="Текст статьи" />
          <p className="-mt-2 text-xs text-slate-500">
            {body.length} символов · разметка: «## » подзаголовок, **жирный**, __курсив__, «- » список, «&gt; » цитата. Источники добавляются автоматически.
          </p>
          <input className={input} value={tags} onChange={(e) => setTags(e.target.value)} aria-label="Теги" placeholder="биткоин, регулирование, ЕЦБ" />
        </>
      ) : (
        <button type="button" className={`${button} self-start`} disabled={busy} onClick={() => setEditing(true)}>Редактировать</button>
      )}

      <div className="flex flex-wrap items-center gap-2">
        {article.status !== "published" && (
          <button type="button" className="rounded-lg bg-emerald-600 px-4 py-2 text-sm text-white hover:bg-emerald-500 disabled:opacity-40" disabled={busy || !title.trim() || !body.trim()}
            onClick={() => onAction(() => withEdits(() => publishNewsSiteArticle(article.id)), "Статья опубликована на сайте.")}>
            {article.status === "rejected" ? "Вернуть на сайт" : "Опубликовать"}
          </button>
        )}
        {editing && dirty && (
          <button type="button" className={button} disabled={busy || !title.trim() || !body.trim()}
            onClick={() => onAction(() => editNewsSiteArticle(article.id, edits), article.status === "published" ? "Правки сохранены и уже на сайте." : "Правки сохранены.")}>
            Сохранить правки
          </button>
        )}
        {article.status === "draft" && (
          <button type="button" className="ml-auto rounded-lg bg-red-900/60 px-3 py-2 text-sm text-red-200 hover:bg-red-800 disabled:opacity-40" disabled={busy}
            onClick={() => onAction(() => rejectNewsSiteArticle(article.id), "Статья отклонена.")}>
            Отклонить
          </button>
        )}
        {article.status === "published" && (
          <button type="button" className="ml-auto rounded-lg bg-red-900/60 px-3 py-2 text-sm text-red-200 hover:bg-red-800 disabled:opacity-40" disabled={busy}
            onClick={() => onUnpublish(article)}>
            Снять с сайта
          </button>
        )}
      </div>
    </article>
  );
}

function SiteArticles() {
  const params = useSearchParams();
  const [flowID, setFlowID] = useState(Number(params.get("flow")) || 0);
  const initialStatus = params.get("status");
  const [status, setStatus] = useState<NewsSiteStatus | "">(TABS.includes(initialStatus as NewsSiteStatus) && initialStatus ? (initialStatus as NewsSiteStatus) : "draft");
  const [articles, setArticles] = useState<NewsSiteArticle[]>([]);
  const [flows, setFlows] = useState<NewsFlow[]>([]);
  const [unpublish, setUnpublish] = useState<NewsSiteArticle | null>(null);
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setArticles((await fetchNewsSiteArticles(status, flowID)) ?? []);
      setError("");
    } catch (e) {
      setError(msg(e));
    } finally {
      setLoading(false);
    }
  }, [status, flowID]);
  useEffect(() => {
    void load();
  }, [load]);
  useEffect(() => {
    void fetchNewsFlows().then((f) => setFlows(f ?? [])).catch(() => undefined);
  }, []);

  async function act(work: () => Promise<unknown>, done: string) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await work();
      setNotice(done);
    } catch (e) {
      setError(msg(e));
    } finally {
      setBusy(false);
      await load();
    }
  }

  const siteFlows = flows.filter((f) => f.site_enabled);

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <h1 className="text-xl font-semibold">Статьи для сайта</h1>
      <NewsNav />
      <p className="text-xs text-slate-400">
        Развёрнутые статьи для публичного сайта пишутся из тех же сюжетов, что и посты, но проходят отдельное ревью. Опубликованная статья сразу появляется на сайте и отправляется поисковикам;
        правки опубликованной статьи тоже сразу видны на сайте.
      </p>
      {flows.length > 0 && siteFlows.length === 0 && (
        <p className="text-sm text-amber-300">Сайт не включён ни в одном потоке — включите его в настройках потока (раздел «Сайт»).</p>
      )}
      <div className="flex flex-wrap items-center gap-2">
        {TABS.map((s) => (
          <button key={s || "all"} type="button" onClick={() => setStatus(s)}
            className={`rounded-lg border px-3 py-2 text-sm ${status === s ? "border-indigo-500 bg-indigo-600 text-white" : "border-slate-700 bg-slate-800 text-slate-300 hover:bg-slate-700"}`}>
            {s ? SITE_STATUS_LABEL[s] : "Все"}
          </button>
        ))}
        <select className="rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm" value={flowID} onChange={(e) => setFlowID(Number(e.target.value))} aria-label="Поток">
          <option value={0}>Все потоки</option>
          {flows.map((f) => <option key={f.id} value={f.id}>{f.name}{f.site_enabled ? "" : " (сайт выключен)"}</option>)}
        </select>
        <button type="button" className={button} onClick={() => void load()} disabled={loading}>{loading ? "Загружаем…" : "Обновить"}</button>
      </div>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {notice && <p role="status" className="text-sm text-emerald-400">{notice}</p>}
      {!loading && articles.length === 0 && <p className="text-sm text-slate-400">В этом разделе статей нет.</p>}
      <div className="grid gap-4 xl:grid-cols-2">
        {articles.map((a) => <ArticleCard key={a.id} article={a} busy={busy} onAction={(work, done) => void act(work, done)} onUnpublish={setUnpublish} />)}
      </div>
      {unpublish && (
        <ConfirmAction
          title="Снять статью с сайта?"
          message={`«${unpublish.title}» перестанет открываться на сайте, и поисковики уберут её из выдачи при следующем обходе. Вернуть её можно во вкладке «Снята».`}
          confirmLabel="Снять"
          onCancel={() => setUnpublish(null)}
          onConfirm={() => {
            const target = unpublish;
            setUnpublish(null);
            void act(() => rejectNewsSiteArticle(target.id), "Статья снята с сайта.");
          }}
        />
      )}
    </div>
  );
}

export default function NewsSitePage() {
  return (
    <Suspense fallback={<p className="p-6 text-slate-400">Загрузка…</p>}>
      <SiteArticles />
    </Suspense>
  );
}
