export type StoryStatus = "queued" | "running" | "rendered" | "submitted" | "skipped" | "failed";
export type ApproveMode = "by_approve" | "auto_approve";

export interface StoryFlow {
  id: string;
  name: string;
  language: string;
  category?: string;
  topics?: string[];
  theme?: string;
  voice?: string;
  rate?: string;
  extra?: string;
  account_ids?: number[];
  daily_limit: number;
  approve_mode?: ApproveMode;
  enabled: boolean;
  publish_delay_hours?: number;
  updated?: string;
}

export interface StoryPicture {
  title: string;
  url: string;
  page_url: string;
  width: number;
  height: number;
  license: string;
  author: string;
}

export interface StorySentence {
  text: string;
  tts_text?: string;
  visual?: { query?: string; file?: string };
}

export interface StoryScript {
  title: string;
  kicker?: string;
  description?: string;
  hashtags?: string[];
  sources?: string[];
  voice?: string;
  sentences: StorySentence[];
}

export interface StoryPublication {
  terex_job_id: string;
  account_ids: number[];
  approve_mode: ApproveMode;
  start_at?: string;
  by: "flow" | "panel";
  at: string;
}

export interface StoryPublishRequest {
  account_ids: number[];
  approve_mode: ApproveMode;
  start_at?: string;
}

export interface Story {
  id: string;
  flow_id: string;
  topic: string;
  query?: string;
  lang: string;
  status: StoryStatus;
  stage?: string;
  error?: string;
  cost_usd: number;
  script?: StoryScript;
  pictures?: StoryPicture[];
  dropped?: string[];
  wiki_url?: string;
  seconds?: number;
  terex_job_id?: string;
  publications?: StoryPublication[];
  attempts: number;
  publish_at?: string;
  created: string;
  updated: string;
}
