"use client";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useCallback, useEffect, useState } from "react";
import PublishPanel from "@/components/story/PublishPanel";
import StatusBadge from "@/components/story/StatusBadge";
import { fetchAccountsList } from "@/lib/api";
import { fetchStory, fetchStoryVideo, isActive, retryStory, seconds, usd } from "@/lib/story";
import type { StoryVideoLinks } from "@/lib/story";
import type { AccountRecord } from "@/types";
import type { Story } from "@/types/story";

const msg = (e: unknown) => (e instanceof Error ? e.message : String(e));
const card = "rounded-xl border border-slate-700 bg-slate-800 p-4";

export default function StoryPage() {
  const { id } = useParams<{ id: string }>();
  const [story, setStory] = useState<Story | undefined>();
  const [error, setError] = useState("");
  const [links, setLinks] = useState<StoryVideoLinks | undefined>();
  const [copied, setCopied] = useState(false);
  const [videoError, setVideoError] = useState(false);
  const [accounts, setAccounts] = useState<AccountRecord[]>([]);

  const load = useCallback(async () => {
    try {
      setStory(await fetchStory(id));
      setError("");
    } catch (e) {
      setError(msg(e));
    }
  }, [id]);

  useEffect(() => {
    void load();
  }, [load]);
  useEffect(() => {
    fetchAccountsList().then(setAccounts, () => setAccounts([]));
  }, []);

  // Links are short-lived and only exist once the video does; ask again when the story changes.
  const hasVideo = story?.status === "rendered" || story?.status === "submitted";
  useEffect(() => {
    if (!hasVideo) {
      setLinks(undefined);
      return;
    }
    let cancelled = false;
    fetchStoryVideo(id)
      .then((l) => {
        if (!cancelled) {
          setLinks(l);
          setVideoError(false);
        }
      })
      .catch((e) => !cancelled && setError(msg(e)));
    return () => {
      cancelled = true;
    };
  }, [id, hasVideo]);

  async function copyCredits() {
    if (!links) return;
    try {
      const text = await (await fetch(links.credits_url)).text();
      await navigator.clipboard.writeText(text);
      setCopied(true);
      setTimeout(() => setCopied(false), 2500);
    } catch {
      window.open(links.credits_url, "_blank", "noopener,noreferrer");
    }
  }

  const active = story ? isActive(story.status) : false;
  useEffect(() => {
    if (!active) return;
    const t = setInterval(() => void load(), 4000);
    return () => clearInterval(t);
  }, [active, load]);

  async function retry() {
    try {
      await retryStory(id);
      await load();
    } catch (e) {
      setError(msg(e));
    }
  }

  if (!story) return <div className="p-6">{error ? <p role="alert" className="text-red-400">{error}</p> : <p className="text-slate-400">Загрузка…</p>}</div>;
  const script = story.script;

  return (
    <div className="flex flex-col gap-5 p-4 sm:p-6">
      <Link href="/admin/stories" className="text-sm text-slate-400 hover:text-slate-200">← Все истории</Link>
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">{script?.title ?? story.topic}</h1>
        <StatusBadge status={story.status} stage={story.stage} />
        {(story.status === "failed" || story.status === "skipped") && (
          <button type="button" onClick={() => void retry()} className="rounded-lg bg-slate-700 px-3 py-2 text-sm hover:bg-slate-600">Повторить</button>
        )}
      </div>
      {error && <p role="alert" className="text-sm text-red-400">{error}</p>}
      {story.error && <p className="rounded-lg border border-red-700/50 bg-red-900/20 p-3 text-sm text-red-200">{story.error}</p>}

      {links && (
        <section className={`${card} flex flex-col items-start gap-3`}>
          <h2 className="text-sm font-semibold uppercase tracking-wide text-slate-400">Превью</h2>
          <video src={links.video_url} controls playsInline preload="metadata" onError={() => setVideoError(true)} onLoadedMetadata={() => setVideoError(false)} className="max-h-[70vh] rounded-xl bg-black" />
          {videoError && (
            <p role="alert" className="max-w-xl text-sm text-amber-200">
              Браузер не смог загрузить видео по ссылке хранилища ({new URL(links.video_url).host}). Обычно это значит, что у story-engine
              S3_PUBLIC_ENDPOINT указывает не на S3 API MinIO (нужен тот же адрес, что у gpu-be), или ссылка истекла — обновите страницу.
            </p>
          )}
          <div className="flex flex-wrap gap-2 text-sm">
            <a href={links.video_url} download className="rounded-lg bg-slate-700 px-3 py-2 hover:bg-slate-600">Скачать mp4</a>
            <button type="button" onClick={() => void copyCredits()} className="rounded-lg bg-slate-700 px-3 py-2 hover:bg-slate-600">
              {copied ? "Скопировано" : "Скопировать описание и авторов"}
            </button>
          </div>
        </section>
      )}

      {hasVideo && <PublishPanel story={story} accounts={accounts} onPublished={setStory} />}

      <section className={`${card} grid gap-3 text-sm sm:grid-cols-2 lg:grid-cols-4`}>
        <Fact label="Статья">{story.wiki_url ? <a href={story.wiki_url} target="_blank" rel="noopener noreferrer" className="text-indigo-300 hover:underline">{story.topic}</a> : story.topic}</Fact>
        <Fact label="Длина">{seconds(story.seconds)}</Fact>
        <Fact label="Стоимость">{story.cost_usd > 0 ? usd(story.cost_usd) : "—"}</Fact>
        <Fact label="Попыток">{story.attempts}</Fact>
        <Fact label="Поток">{story.flow_id}</Fact>
        <Fact label="Голос">{script?.voice ?? "—"}</Fact>
        <Fact label="Слот потока">{story.publish_at ? new Date(story.publish_at).toLocaleString("ru-RU") : "сразу после готовности"}</Fact>
        <Fact label="Запрос">{story.query ? `«${story.query}» → найдена статья` : "название статьи"}</Fact>
      </section>

      {script && (
        <section className={card}>
          <h2 className="mb-3 text-sm font-semibold uppercase tracking-wide text-slate-400">Сценарий</h2>
          {script.kicker && <p className="text-xs uppercase tracking-widest text-amber-300">{script.kicker}</p>}
          <ol className="mt-2 flex flex-col gap-3">
            {script.sentences.map((s, i) => {
              const pic = story.pictures?.[i];
              return (
                <li key={i} className="flex gap-3">
                  {pic ? (
                    <a href={pic.page_url} target="_blank" rel="noopener noreferrer" className="shrink-0">
                      {/* eslint-disable-next-line @next/next/no-img-element */}
                      <img src={thumb(pic.url)} alt={pic.title} loading="lazy" className="h-20 w-32 rounded-md object-cover" />
                    </a>
                  ) : (
                    <div className="h-20 w-32 shrink-0 rounded-md bg-slate-700/60" />
                  )}
                  <div className="min-w-0 text-sm">
                    <p className="text-slate-100"><span className="mr-2 text-slate-500">{i + 1}.</span>{s.text}</p>
                    {pic && <p className="mt-1 truncate text-xs text-slate-500" title={`${pic.title} · ${pic.author} · ${pic.license}`}>{pic.title.replace(/^File:/, "")} · {pic.license}</p>}
                  </div>
                </li>
              );
            })}
          </ol>
        </section>
      )}

      {!!story.dropped?.length && (
        <section className={card}>
          <h2 className="mb-2 text-sm font-semibold uppercase tracking-wide text-slate-400">Отброшено при проверке фактов</h2>
          <ul className="list-disc pl-5 text-sm text-amber-200">
            {story.dropped.map((d, i) => <li key={i}>{d}</li>)}
          </ul>
        </section>
      )}

      {script && (script.description || !!script.hashtags?.length) && (
        <section className={card}>
          <h2 className="mb-2 text-sm font-semibold uppercase tracking-wide text-slate-400">Описание</h2>
          {script.description && <p className="text-sm text-slate-200">{script.description}</p>}
          {!!script.hashtags?.length && <p className="mt-2 text-sm text-indigo-300">{script.hashtags.join(" ")}</p>}
        </section>
      )}
    </div>
  );
}

function Fact({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div>
      <p className="text-xs text-slate-500">{label}</p>
      <p className="mt-0.5 break-words text-slate-200">{children}</p>
    </div>
  );
}

// The engine stores 1280 px pictures; the list only needs a small preview of the same file.
function thumb(url: string): string {
  return url.includes("/thumb/") ? url.replace(/\/\d+px-/, "/330px-") : url;
}
