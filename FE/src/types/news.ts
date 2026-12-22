export type NewsApprove = "by_approve" | "auto";
export type NewsLanguage = "ru" | "en";
export type NewsImageMode = "none" | "article" | "web" | "auto";
export type NewsPostStatus = "pending" | "approved" | "published" | "failed" | "rejected" | "expired";
export type NewsSiteStatus = "draft" | "published" | "rejected";

export interface NewsSource {
  id: number;
  name: string;
  kind: "rss" | "gnews";
  url: string;
  query: string;
  lang: NewsLanguage;
  enabled: boolean;
  fetch_interval_min: number;
  last_fetched_at: string | null;
  last_error: string;
  articles: number;
  created_at: string;
}

export interface NewsChannel {
  id: number;
  title: string;
  chat_id: string;
  bot_username: string;
  chat_title: string;
  status: "unverified" | "ok" | "error";
  last_error: string;
  verified_at: string | null;
  has_token: boolean;
  created_at: string;
}

export interface NewsFlow {
  id: number;
  name: string;
  enabled: boolean;
  topic: string;
  language: NewsLanguage;
  channel_id: number | null;
  approve_mode: NewsApprove;
  posts_per_day: number;
  window_start_hour: number;
  window_end_hour: number;
  timezone: string;
  min_interval_min: number;
  min_sources: number;
  min_relevance: number;
  window_hours: number;
  max_pending: number;
  style_prompt: string;
  include_link: boolean;
  max_chars: number;
  model: string;
  image_mode: NewsImageMode;
  use_emoji: boolean;
  use_hashtags: boolean;
  footer: string;
  // Share of drafts (0-100 %) that may end with a short remark "from the admin", and the admin's voice.
  comment_rate: number;
  comment_prompt: string;
  source_ids: number[];
  // Public site: long-form articles from the same stories, with their own review queue.
  site_enabled: boolean;
  site_section: string;
  site_section_title: string;
  site_telegram_url: string;
  site_approve_mode: NewsApprove;
  site_per_day: number;
  site_min_sources: number;
  site_prompt: string;
  last_generated_at: string | null;
  last_error: string;
  channel_title?: string;
  pending_posts?: number;
  posted_today?: number;
  open_clusters?: number;
  site_drafts?: number;
}

export interface NewsLink {
  title: string;
  url: string;
}

export interface NewsPost {
  id: number;
  flow_id: number;
  flow_name?: string;
  cluster_id: number | null;
  channel_id: number | null;
  title: string;
  text: string;
  links: NewsLink[];
  status: NewsPostStatus;
  scheduled_at: string | null;
  published_at: string | null;
  message_id: number | null;
  error: string;
  attempts: number;
  score: number;
  emoji: string;
  hashtags: string;
  image_url: string;
  image_source: "article" | "pexels" | "pixabay" | "manual" | "";
  image_credit: string;
  image_credit_url: string;
  image_query: string;
  created_at: string;
}

// A page of the public site. A growing story updates the same page (revision, source_count).
export interface NewsSiteArticle {
  id: number;
  flow_id: number;
  flow_name?: string;
  cluster_ids: number[];
  slug: string;
  section: string;
  section_title: string;
  telegram_url: string;
  lang: NewsLanguage;
  title: string;
  description: string;
  body?: string;
  tags: string[];
  sources: NewsLink[];
  image_id: number | null;
  image_credit: string;
  image_credit_url: string;
  status: NewsSiteStatus;
  revision: number;
  source_count: number;
  published_at: string | null;
  content_updated_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface NewsSiteEdit {
  title?: string;
  description?: string;
  body?: string;
  tags?: string[];
}

export interface NewsImageCandidate {
  url: string;
  thumb: string;
  credit: string;
  credit_url: string;
  source: "article" | "pexels" | "pixabay";
  description: string;
}

export interface NewsImageEdit {
  url: string;
  source?: string;
  credit?: string;
  credit_url?: string;
}

export interface NewsStory {
  id: number;
  title: string;
  relevance: number;
  sources: number;
  articles: number;
  first_at: string;
  last_at: string;
  score: number;
}

export interface NewsArticle {
  id: number;
  source_name: string;
  publisher: string;
  url: string;
  title: string;
  lang: string;
  published_at: string;
  status: "new" | "extracted" | "ready" | "duplicate" | "failed";
}

export interface NewsStatus {
  llm_ready: boolean;
  llm_provider?: string;
  stock_ready: boolean;
  secret_key_ready: boolean;
  shared_bot_ready?: boolean;
  flows: number;
  enabled_flows: number;
  sources: number;
  channels: number;
  articles_24h: number;
  unembedded: number;
  pending_posts: number;
  last_fetch_at: string | null;
  last_tick_at: string | null;
  last_tick_error: string;
  ad_bots?: NewsBotPollState[];
}

export interface NewsFeedPreview {
  title: string;
  items: { title: string; link: string; published: string }[];
}

// ---- advertising posts ----

export interface NewsBotPollState {
  bot_id: number;
  bot_username: string;
  last_ok_at: string | null;
  last_error: string;
}

export interface NewsAdTemplate {
  id: number;
  channel_id: number;
  channel_title?: string;
  name: string;
  body: string;
  image_id: number | null;
  news_count: number;
  teaser_prompt: string;
  posts: number;
  created_at: string;
  updated_at: string;
}

export interface NewsAdItem {
  post_id: number;
  url: string;
  text: string;
}

export type NewsAdStatus = "active" | "archived" | "revoked";

export interface NewsAdPost {
  id: number;
  template_id: number | null;
  template_name: string;
  channel_id: number;
  channel_title: string;
  title: string;
  items: NewsAdItem[];
  html: string;
  image_id: number | null;
  invite_link: string;
  status: NewsAdStatus;
  joins: number;
  active: number;
  last_join_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface NewsAdNews {
  post_id: number;
  title: string;
  url: string;
  published_at: string;
}

export interface NewsAdRecipient {
  user_id: number;
  bot_id: number;
  username: string;
  first_name: string;
  created_at: string;
}

export interface NewsAdPreview {
  html: string;
  items: NewsAdItem[];
  image_id: number | null;
  length: number;
  limit: number;
}

export interface NewsAdInput {
  template_id: number;
  title?: string;
  items?: { post_id: number; text: string }[];
  image_id?: number | null;
}

export interface ChannelStats {
  id: number;
  title: string;
  chat_id: string;
  checked: string | null;
  issue: string;
  polling: boolean;
  members: number | null;
  as_of: string | null;
  change: number | null;
  start: string | null;
  trend: number[] | null;
  joined: number;
  left: number;
  reach: { posts: number; views: number; comments: number; forwards: number; partial: boolean } | null;
  reach_at: string | null;
}
