"use client";
import { parseSiteMarkup } from "@/lib/news-flow";
import type { Inline } from "@/lib/news-flow";
import type { NewsLink } from "@/types/news";

function Inlines({ items }: { items: Inline[] }) {
  return (
    <>
      {items.map((it, i) => (
        <span key={i} className={`${it.bold ? "font-semibold text-white" : ""} ${it.italic ? "italic" : ""}`}>{it.text}</span>
      ))}
    </>
  );
}

// Roughly how the public page reads: heading, lead, body with subheadings, tags and sources.
// Text is rendered as React nodes, never as HTML.
export default function SitePreview(props: {
  title: string;
  description: string;
  body: string;
  tags: string[];
  sources: NewsLink[];
  sectionTitle: string;
  credit: string;
  creditURL: string;
}) {
  return (
    <div className="overflow-hidden rounded-xl border border-slate-700 bg-slate-900 p-4 text-sm text-slate-200">
      {props.sectionTitle && <p className="text-xs uppercase tracking-wide text-indigo-300">{props.sectionTitle}</p>}
      <h3 className="mt-1 text-lg font-semibold leading-snug text-white">{props.title || "Без заголовка"}</h3>
      {props.description && <p className="mt-2 text-slate-300">{props.description}</p>}
      <div className="mt-3 space-y-2 leading-relaxed">
        {parseSiteMarkup(props.body).map((b, i) =>
          b.inlines.length === 0 ? null : b.kind === "heading" ? (
            <h4 key={i} className="pt-2 text-base font-semibold text-white"><Inlines items={b.inlines} /></h4>
          ) : b.kind === "quote" ? (
            <blockquote key={i} className="whitespace-pre-wrap border-l-2 border-sky-400 pl-3 text-slate-300"><Inlines items={b.inlines} /></blockquote>
          ) : b.kind === "bullet" ? (
            <p key={i} className="pl-1">• <Inlines items={b.inlines} /></p>
          ) : (
            <p key={i}><Inlines items={b.inlines} /></p>
          ),
        )}
      </div>
      {props.tags.length > 0 && (
        <p className="mt-3 flex flex-wrap gap-1">
          {props.tags.map((t) => <span key={t} className="rounded-full bg-slate-800 px-2 py-0.5 text-xs text-sky-300">{t}</span>)}
        </p>
      )}
      {props.sources.length > 0 && (
        <div className="mt-3 text-xs text-slate-400">
          <p>Источники:</p>
          <ul className="list-disc pl-5">
            {props.sources.map((l) => <li key={l.url}><a className="text-sky-300 underline" href={l.url} target="_blank" rel="noopener noreferrer">{l.title || l.url}</a></li>)}
          </ul>
        </div>
      )}
      {props.credit && (
        <p className="mt-2 text-xs text-slate-400">
          Фото: {props.creditURL ? <a className="text-sky-300 underline" href={props.creditURL} target="_blank" rel="noopener noreferrer">{props.credit}</a> : props.credit}
        </p>
      )}
    </div>
  );
}
