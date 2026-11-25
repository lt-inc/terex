"use client";
import { Suspense, useEffect, useMemo, useState } from "react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import NewsNav from "@/components/news/NewsNav";
import AdsNav from "@/components/news/AdsNav";
import AdPreview from "@/components/news/AdPreview";
import AdNewsPicker, { type PickedNews } from "@/components/news/AdNewsPicker";
import { adImageURL, createAd, fetchAdTemplates } from "@/lib/news";
import { CAPTION_LIMIT, MESSAGE_LIMIT, parseTelegramHTML, renderAdLocal, validateAdTemplate, visibleLength } from "@/lib/news-ads";
import type { NewsAdTemplate } from "@/types/news";

const input = "w-full rounded-lg border border-slate-600 bg-slate-700 px-3 py-2 text-sm";
const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));

function NewAd() {
  const router = useRouter();
  const params = useSearchParams();
  const [templates, setTemplates] = useState<NewsAdTemplate[] | null>(null);
  const [templateID, setTemplateID] = useState(Number(params.get("template")) || 0);
  const [title, setTitle] = useState("");
  const [items, setItems] = useState<PickedNews[] | null>(null);
  const [withImage, setWithImage] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    fetchAdTemplates()
      .then((t) => {
        setTemplates(t ?? []);
        setTemplateID((id) => (id && t.some((x) => x.id === id) ? id : (t[0]?.id ?? 0)));
      })
      .catch((e) => {
        setTemplates([]);
        setError(msg(e));
      });
  }, []);

  const tpl = templates?.find((t) => t.id === templateID);
  const image = withImage && tpl?.image_id ? tpl.image_id : null;
  const html = useMemo(() => {
    if (!tpl || validateAdTemplate(tpl.body)) return "";
    return renderAdLocal(tpl.body, { invite: "https://t.me/+будет_создана", channel: tpl.channel_title ?? "", items: items ?? [] });
  }, [tpl, items]);
  const limit = image ? CAPTION_LIMIT : MESSAGE_LIMIT;
  const length = html ? visibleLength(html) : 0;
  const itemError = (items ?? []).some((i) => parseTelegramHTML(i.text).error);

  async function create() {
    if (!tpl || !items) return;
    setBusy(true);
    setError("");
    try {
      const ad = await createAd({ template_id: tpl.id, title, items: items.map((i) => ({ post_id: i.post_id, text: i.text })), image_id: image ?? 0 });
      router.push(`/admin/news/ads/${ad.id}`);
    } catch (e) {
      setError(msg(e));
      setBusy(false);
    }
  }

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">Новый рекламный пост</h1>
        <Link href="/admin/news/ads" className="text-sm text-sky-300 hover:underline">← к рекламным постам</Link>
      </div>
      <NewsNav />
      <AdsNav />
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {templates === null && <p className="text-sm text-slate-400">Загрузка…</p>}
      {templates?.length === 0 && (
        <p className="text-sm text-slate-400">
          Сначала создайте шаблон на странице <Link href="/admin/news/ads/templates" className="text-sky-300 underline">«Шаблоны»</Link>.
        </p>
      )}
      {tpl && (
        <div className="grid gap-5 lg:grid-cols-2">
          <section className="flex flex-col gap-4 rounded-xl border border-slate-700 bg-slate-800 p-4">
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="text-xs text-slate-400">Шаблон
                <select
                  className={input}
                  value={templateID}
                  onChange={(e) => {
                    setTemplateID(Number(e.target.value));
                    setItems(null);
                  }}
                >
                  {(templates ?? []).map((t) => <option key={t.id} value={t.id}>{t.channel_title} — {t.name}</option>)}
                </select>
              </label>
              <label className="text-xs text-slate-400">Название поста (видно только в панели)
                <input className={input} value={title} maxLength={120} onChange={(e) => setTitle(e.target.value)} placeholder="Например: @channel_x, 20.11" />
              </label>
            </div>
            {tpl.image_id && (
              <label className="flex items-center gap-2 text-sm text-slate-300">
                <input type="checkbox" checked={withImage} onChange={(e) => setWithImage(e.target.checked)} /> С картинкой шаблона
              </label>
            )}
            <AdNewsPicker key={tpl.id} channelID={tpl.channel_id} templateID={tpl.id} defaultCount={tpl.news_count} value={items} onChange={setItems} onError={setError} />
            <p className="text-xs text-slate-400">
              При создании бот сделает в канале новую пригласительную ссылку с этим названием. Вступления по ней будут видны в списке постов.
            </p>
            <button
              type="button"
              className="self-start rounded-lg bg-indigo-600 px-4 py-2 text-sm text-white hover:bg-indigo-500 disabled:opacity-40"
              disabled={busy || !title.trim() || items === null || itemError || length > limit}
              onClick={() => void create()}
            >
              {busy ? "Создаём ссылку…" : "Создать пост"}
            </button>
          </section>
          <section className="flex flex-col gap-2">
            <h2 className="text-sm font-semibold">Превью</h2>
            <p className={`text-xs ${length > limit ? "text-red-400" : "text-slate-400"}`}>
              {length} / {limit} символов {image ? "(подпись к фото)" : "(сообщение)"}
            </p>
            {html && <AdPreview html={html} imageURL={image ? adImageURL(image) : undefined} />}
          </section>
        </div>
      )}
    </div>
  );
}

export default function NewAdPage() {
  return (
    <Suspense fallback={<p className="p-6 text-sm text-slate-400">Загрузка…</p>}>
      <NewAd />
    </Suspense>
  );
}
