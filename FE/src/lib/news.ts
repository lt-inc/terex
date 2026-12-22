import { request } from "./api";
import type {
  NewsAdInput,
  NewsAdItem,
  NewsAdNews,
  NewsAdPost,
  NewsAdPreview,
  NewsAdRecipient,
  NewsAdStatus,
  NewsAdTemplate,
  NewsArticle,
  NewsChannel,
  ChannelStats,
  NewsFeedPreview,
  NewsImageCandidate,
  NewsImageEdit,
  NewsFlow,
  NewsPost,
  NewsPostStatus,
  NewsSiteArticle,
  NewsSiteEdit,
  NewsSiteStatus,
  NewsSource,
  NewsStatus,
  NewsStory,
} from "@/types/news";

function json(method: string, data: unknown): RequestInit {
  return { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(data) };
}
const base = "/news";

export const fetchNewsStatus = (signal?: AbortSignal) => request<NewsStatus>(`${base}/status`, { signal });

export const fetchNewsSources = (signal?: AbortSignal) => request<NewsSource[]>(`${base}/sources`, { signal });
export const createNewsSource = (source: Partial<NewsSource>) => request<NewsSource>(`${base}/sources`, json("POST", source));
export const updateNewsSource = (id: number, patch: Partial<NewsSource>) => request<NewsSource>(`${base}/sources/${id}`, json("PATCH", patch));
export const deleteNewsSource = (id: number) => request<{ ok: boolean }>(`${base}/sources/${id}`, { method: "DELETE" });
export const testNewsSource = (source: Partial<NewsSource>) => request<NewsFeedPreview>(`${base}/sources/test`, json("POST", source));
export const fetchNewsSourceNow = (id: number) => request<{ new_articles: number }>(`${base}/sources/${id}/fetch`, json("POST", {}));

export const fetchChannelStats = (days: number, signal?: AbortSignal) =>
  request<ChannelStats[]>(`${base}/channel-stats?days=${days}`, { signal });
export const fetchNewsChannels = (signal?: AbortSignal) => request<NewsChannel[]>(`${base}/channels`, { signal });
export const createNewsChannel = (input: { title: string; chat_id: string; bot_token?: string }) =>
  request<NewsChannel>(`${base}/channels`, json("POST", input));
export const updateNewsChannel = (id: number, patch: { title?: string; chat_id?: string; bot_token?: string }) =>
  request<NewsChannel>(`${base}/channels/${id}`, json("PATCH", patch));
export const deleteNewsChannel = (id: number) => request<{ ok: boolean }>(`${base}/channels/${id}`, { method: "DELETE" });
export const verifyNewsChannel = (id: number) => request<NewsChannel>(`${base}/channels/${id}/verify`, json("POST", {}));
export const testNewsChannel = (id: number) => request<{ ok: boolean }>(`${base}/channels/${id}/test`, json("POST", {}));

export const fetchNewsFlows = (signal?: AbortSignal) => request<NewsFlow[]>(`${base}/flows`, { signal });
export const fetchNewsFlow = (id: number, signal?: AbortSignal) => request<NewsFlow>(`${base}/flows/${id}`, { signal });
export const createNewsFlow = (flow: Partial<NewsFlow>) => request<NewsFlow>(`${base}/flows`, json("POST", flow));
export const updateNewsFlow = (id: number, patch: Partial<NewsFlow>) => request<NewsFlow>(`${base}/flows/${id}`, json("PATCH", patch));
export const deleteNewsFlow = (id: number) => request<{ ok: boolean }>(`${base}/flows/${id}`, { method: "DELETE" });
export const generateNewsPost = (id: number) => request<NewsPost | null>(`${base}/flows/${id}/generate`, json("POST", {}));
export const fetchNewsStories = (id: number, signal?: AbortSignal) => request<NewsStory[]>(`${base}/flows/${id}/stories`, { signal });
export const fetchNewsArticles = (flowID = 0, signal?: AbortSignal) =>
  request<NewsArticle[]>(`${base}/articles?limit=50${flowID ? `&flow_id=${flowID}` : ""}`, { signal });

// Calendar mode: posts by their publication time (published, else scheduled) inside [from, to).
export const fetchNewsCalendar = (from: string, to: string, flowID = 0, signal?: AbortSignal) => {
  const query = new URLSearchParams({ from, to, limit: "1000" });
  if (flowID) query.set("flow_id", String(flowID));
  return request<NewsPost[]>(`${base}/posts?${query}`, { signal });
};
export const holdNewsPost = (id: number) => request<NewsPost>(`${base}/posts/${id}/hold`, json("POST", {}));
export const fetchNewsPosts = (status: NewsPostStatus | "" = "", flowID = 0, signal?: AbortSignal) => {
  const query = new URLSearchParams({ limit: "100" });
  if (status) query.set("status", status);
  if (flowID) query.set("flow_id", String(flowID));
  return request<NewsPost[]>(`${base}/posts?${query}`, { signal });
};
export const editNewsPost = (
  id: number,
  patch: { title?: string; text?: string; emoji?: string; hashtags?: string; image?: NewsImageEdit },
) => request<NewsPost>(`${base}/posts/${id}`, json("PATCH", patch));
export const fetchNewsPostImages = (id: number, query = "", signal?: AbortSignal) =>
  request<NewsImageCandidate[]>(`${base}/posts/${id}/images${query ? `?query=${encodeURIComponent(query)}` : ""}`, { signal });
export const approveNewsPost = (id: number, scheduledAt?: string) =>
  request<NewsPost>(`${base}/posts/${id}/approve`, json("POST", scheduledAt ? { scheduled_at: scheduledAt } : {}));
export const rejectNewsPost = (id: number) => request<NewsPost>(`${base}/posts/${id}/reject`, json("POST", {}));
export const previewNewsPost = (id: number) => request<{ html: string }>(`${base}/posts/${id}/preview`);

// Public site articles: a review queue separate from the Telegram posts.
export const fetchNewsSiteArticles = (status: NewsSiteStatus | "" = "", flowID = 0, signal?: AbortSignal) => {
  const query = new URLSearchParams({ limit: "100" });
  if (status) query.set("status", status);
  if (flowID) query.set("flow_id", String(flowID));
  return request<NewsSiteArticle[]>(`${base}/site/articles?${query}`, { signal });
};
export const editNewsSiteArticle = (id: number, patch: NewsSiteEdit) => request<NewsSiteArticle>(`${base}/site/articles/${id}`, json("PATCH", patch));
export const publishNewsSiteArticle = (id: number) => request<NewsSiteArticle>(`${base}/site/articles/${id}/publish`, json("POST", {}));
export const rejectNewsSiteArticle = (id: number) => request<NewsSiteArticle>(`${base}/site/articles/${id}/reject`, json("POST", {}));
export const generateNewsSiteArticle = (flowID: number) => request<NewsSiteArticle | null>(`${base}/flows/${flowID}/generate-site`, json("POST", {}));

// ---- advertising posts ----

export const fetchAdTemplates = (signal?: AbortSignal) => request<NewsAdTemplate[]>(`${base}/ads/templates`, { signal });
export const createAdTemplate = (t: Partial<NewsAdTemplate>) => request<NewsAdTemplate>(`${base}/ads/templates`, json("POST", t));
export const updateAdTemplate = (id: number, patch: Partial<NewsAdTemplate>) =>
  request<NewsAdTemplate>(`${base}/ads/templates/${id}`, json("PATCH", patch));
export const deleteAdTemplate = (id: number) => request<{ ok: boolean }>(`${base}/ads/templates/${id}`, { method: "DELETE" });

export const uploadAdImage = (dataBase64: string) => request<{ id: number }>(`${base}/ads/images`, json("POST", { data_base64: dataBase64 }));
export const adImageURL = (id: number) => `/api${base}/ads/images/${id}`;

export const fetchAdChannelNews = (channelID: number, signal?: AbortSignal) =>
  request<NewsAdNews[]>(`${base}/ads/channels/${channelID}/news?limit=20`, { signal });
export const fetchAdRecipients = (signal?: AbortSignal) => request<NewsAdRecipient[]>(`${base}/ads/recipients`, { signal });
export const previewAd = (input: NewsAdInput) => request<NewsAdPreview>(`${base}/ads/preview`, json("POST", input));
export const generateAdTeasers = (templateID: number, postIDs: number[]) =>
  request<NewsAdItem[]>(`${base}/ads/teasers`, json("POST", { template_id: templateID, post_ids: postIDs }));

export const fetchAds = (status: NewsAdStatus | "" = "", signal?: AbortSignal) =>
  request<NewsAdPost[]>(`${base}/ads${status ? `?status=${status}` : ""}`, { signal });
export const fetchAd = (id: number, signal?: AbortSignal) => request<NewsAdPost>(`${base}/ads/${id}`, { signal });
export const createAd = (input: NewsAdInput & { title: string }) => request<NewsAdPost>(`${base}/ads`, json("POST", input));
export const editAd = (
  id: number,
  patch: { title?: string; items?: { post_id: number; text: string }[]; html?: string; image_id?: number },
) => request<NewsAdPost>(`${base}/ads/${id}`, json("PATCH", patch));
export const sendAd = (id: number, userID: number) => request<{ sent_to: string }>(`${base}/ads/${id}/send`, json("POST", { user_id: userID }));
export const archiveAd = (id: number, archived: boolean) =>
  request<NewsAdPost>(`${base}/ads/${id}/${archived ? "archive" : "restore"}`, json("POST", {}));
export const revokeAd = (id: number) => request<NewsAdPost>(`${base}/ads/${id}/revoke`, json("POST", {}));
