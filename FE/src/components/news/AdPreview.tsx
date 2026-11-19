"use client";
import { useState, type ReactNode } from "react";
import { parseTelegramHTML, type TgNode } from "@/lib/news-ads";

function Spoiler({ children }: { children: ReactNode }) {
  const [open, setOpen] = useState(false);
  return (
    <span
      role="button"
      tabIndex={0}
      title="Спойлер"
      onClick={() => setOpen(!open)}
      onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && setOpen(!open)}
      className={open ? "rounded bg-slate-700/60" : "cursor-pointer select-none rounded bg-slate-600 text-transparent"}
    >
      {children}
    </span>
  );
}

function render(nodes: TgNode[]): ReactNode[] {
  return nodes.map((n, i) => {
    if (typeof n === "string") return n;
    const kids = render(n.children);
    switch (n.tag) {
      case "b":
        return <strong key={i} className="font-semibold text-white">{kids}</strong>;
      case "i":
        return <em key={i}>{kids}</em>;
      case "u":
        return <u key={i}>{kids}</u>;
      case "s":
        return <s key={i}>{kids}</s>;
      case "code":
        return <code key={i} className="rounded bg-slate-800 px-1 font-mono text-xs">{kids}</code>;
      case "pre":
        return <pre key={i} className="overflow-x-auto rounded bg-slate-800 p-2 font-mono text-xs">{kids}</pre>;
      case "blockquote":
        return <blockquote key={i} className="border-l-2 border-sky-400 pl-3 text-slate-300">{kids}</blockquote>;
      case "spoiler":
        return <Spoiler key={i}>{kids}</Spoiler>;
      case "a":
        return n.href && !n.href.startsWith("{{") ? (
          <a key={i} className="text-sky-300 underline" href={n.href} target="_blank" rel="noopener noreferrer">{kids}</a>
        ) : (
          <span key={i} className="text-sky-300 underline">{kids}</span>
        );
    }
  });
}

// A Telegram-style card for an advert: picture on top, caption below. Spoilers open on click.
export default function AdPreview({ html, imageURL }: { html: string; imageURL?: string }) {
  const parsed = parseTelegramHTML(html);
  return (
    <div className="max-w-md overflow-hidden rounded-xl border border-slate-700 bg-slate-900 text-sm text-slate-200">
      {imageURL && (
        // eslint-disable-next-line @next/next/no-img-element
        <img src={imageURL} alt="" className="max-h-72 w-full object-cover" />
      )}
      <div className="whitespace-pre-wrap break-words p-3 leading-relaxed">{render(parsed.nodes)}</div>
      {parsed.error && <p className="border-t border-slate-700 p-3 text-xs text-red-400">{parsed.error}</p>}
    </div>
  );
}
